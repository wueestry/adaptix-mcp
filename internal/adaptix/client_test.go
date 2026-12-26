package adaptix

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

const testEndpoint = "/endpoint"

func newTLSServer(t *testing.T, handler http.Handler) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)

	certPath := filepath.Join(t.TempDir(), "server.crt")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(certPath, pemData, 0o600); err != nil {
		t.Fatalf("write test certificate: %v", err)
	}
	return srv, certPath
}

func testConfig(srv *httptest.Server, certPath string) config.Config {
	return config.Config{
		URL:            srv.URL + testEndpoint,
		User:           "operator1",
		Pass:           "test-pass",
		Version:        "v1.2",
		CACert:         certPath,
		RequestTimeout: 5 * time.Second,
		MaxOutput:      4096,
	}
}

func newTestClient(t *testing.T, srv *httptest.Server, certPath string) *Client {
	t.Helper()
	client, err := New(testConfig(srv, certPath))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return client
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func fakeJWT(exp time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"username":"operator1","exp":%d}`, exp.Unix())))
	return header + "." + payload + ".sig"
}

func TestLoginRequestStoresTokens(t *testing.T) {
	var (
		mu        sync.Mutex
		hits      int
		gotMethod string
		gotPath   string
		gotCT     string
		gotBody   map[string]any
	)
	srv, cert := newTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotCT = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	}))

	client := newTestClient(t, srv, cert)
	tok, err := client.accessTokenFor(context.Background())
	if err != nil {
		t.Fatalf("accessTokenFor() error = %v", err)
	}
	if tok != "access-1" {
		t.Errorf("token = %q, want %q", tok, "access-1")
	}

	mu.Lock()
	defer mu.Unlock()
	if hits != 1 {
		t.Errorf("login hits = %d, want 1", hits)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("login method = %q, want POST", gotMethod)
	}
	if gotPath != testEndpoint+"/login" {
		t.Errorf("login path = %q, want %q", gotPath, testEndpoint+"/login")
	}
	if !strings.HasPrefix(gotCT, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", gotCT)
	}
	wantBody := map[string]string{"username": "operator1", "password": "test-pass", "version": "v1.2"}
	for k, want := range wantBody {
		if got, _ := gotBody[k].(string); got != want {
			t.Errorf("login body[%q] = %v, want %q", k, gotBody[k], want)
		}
	}

	if client.accessToken != "access-1" || client.refreshToken != "refresh-1" {
		t.Errorf("stored tokens = (%q, %q), want (access-1, refresh-1)", client.accessToken, client.refreshToken)
	}
	if minExp := time.Now().Add(unknownTokenLifetime - time.Minute); client.accessExp.Before(minExp) {
		t.Errorf("accessExp = %v, want about %v (fallback lifetime for non-JWT token)", client.accessExp, time.Now().Add(unknownTokenLifetime))
	}
}

func TestAuthenticatedRequestUsesBearerAndDecodes(t *testing.T) {
	var (
		mu         sync.Mutex
		loginHits  int
		refreshHit int
		auths      []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		loginHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHit++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"should-not-be-used"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		writeJSON(w, http.StatusOK, `[{"id":"a1"}]`)
	})
	srv, cert := newTLSServer(t, mux)

	client := newTestClient(t, srv, cert)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		var out []map[string]any
		if err := client.do(ctx, http.MethodGet, "/agent/list", nil, &out); err != nil {
			t.Fatalf("do() call %d error = %v", i, err)
		}
		if len(out) != 1 || out[0]["id"] != "a1" {
			t.Errorf("do() call %d out = %#v, want one agent with id a1", i, out)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if loginHits != 1 {
		t.Errorf("login hits = %d, want 1", loginHits)
	}
	if refreshHit != 0 {
		t.Errorf("refresh hits = %d, want 0 (token cached and fresh)", refreshHit)
	}
	if len(auths) != 2 {
		t.Fatalf("protected requests = %d, want 2", len(auths))
	}
	for i, got := range auths {
		if got != "Bearer access-1" {
			t.Errorf("request %d Authorization = %q, want %q", i, got, "Bearer access-1")
		}
	}
}

func TestUnauthorizedRefreshesOnceAndRetries(t *testing.T) {
	var (
		mu          sync.Mutex
		loginHits   int
		refreshHits int
		refreshAuth string
		refreshPath string
		refreshMeth string
		listAuths   []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		loginHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		refreshAuth = r.Header.Get("Authorization")
		refreshPath = r.URL.Path
		refreshMeth = r.Method
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-2"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth := r.Header.Get("Authorization")
		listAuths = append(listAuths, auth)
		mu.Unlock()
		switch auth {
		case "Bearer access-1":
			writeJSON(w, http.StatusUnauthorized, `{"message":"expired","ok":false}`)
		case "Bearer access-2":
			writeJSON(w, http.StatusOK, `[{"id":"a1"}]`)
		default:
			writeJSON(w, http.StatusInternalServerError, `{"message":"unexpected auth","ok":false}`)
		}
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	var out []map[string]any
	if err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, &out); err != nil {
		t.Fatalf("do() error = %v", err)
	}
	if len(out) != 1 || out[0]["id"] != "a1" {
		t.Errorf("out = %#v, want one agent with id a1", out)
	}

	mu.Lock()
	defer mu.Unlock()
	if loginHits != 1 {
		t.Errorf("login hits = %d, want 1", loginHits)
	}
	if refreshHits != 1 {
		t.Errorf("refresh hits = %d, want 1", refreshHits)
	}
	if refreshAuth != "Bearer refresh-1" {
		t.Errorf("refresh Authorization = %q, want %q", refreshAuth, "Bearer refresh-1")
	}
	if refreshMeth != http.MethodPost || refreshPath != testEndpoint+"/refresh" {
		t.Errorf("refresh request = %s %s, want POST %s", refreshMeth, refreshPath, testEndpoint+"/refresh")
	}
	if len(listAuths) != 2 || listAuths[0] != "Bearer access-1" || listAuths[1] != "Bearer access-2" {
		t.Errorf("list auths = %v, want [Bearer access-1, Bearer access-2]", listAuths)
	}
	if client.accessToken != "access-2" {
		t.Errorf("stored access token = %q, want access-2", client.accessToken)
	}
}

func TestUnauthorizedAfterRefreshReturnsErrAuth(t *testing.T) {
	var (
		mu          sync.Mutex
		refreshHits int
		listHits    int
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-2"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		listHits++
		mu.Unlock()
		writeJSON(w, http.StatusUnauthorized, `{"message":"still rejected","ok":false}`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil)
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("do() error = %v, want ErrAuth", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshHits != 1 {
		t.Errorf("refresh hits = %d, want 1", refreshHits)
	}
	if listHits != 2 {
		t.Errorf("list hits = %d, want 2 (initial + one retry)", listHits)
	}
}

func TestRefreshFailureReturnsErrAuth(t *testing.T) {
	var (
		mu          sync.Mutex
		refreshHits int
		listHits    int
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "<html>404 not found</html>")
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		listHits++
		mu.Unlock()
		writeJSON(w, http.StatusUnauthorized, `{"message":"expired","ok":false}`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil)
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("do() error = %v, want ErrAuth", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshHits != 1 {
		t.Errorf("refresh hits = %d, want 1", refreshHits)
	}
	if listHits != 1 {
		t.Errorf("list hits = %d, want 1 (no retry after failed refresh)", listHits)
	}
}

func TestAdaptix404AuthPageTriggersRefresh(t *testing.T) {
	var (
		mu          sync.Mutex
		refreshHits int
		listAuths   []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-2"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth := r.Header.Get("Authorization")
		listAuths = append(listAuths, auth)
		mu.Unlock()
		if auth == "Bearer access-1" {
			// Adaptix's default auth-failure response is the configured
			// error page: HTTP 404 with HTML content.
			w.Header().Set("Content-Type", "text/html; charset=UTF-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<html>404 page not found</html>")
			return
		}
		writeJSON(w, http.StatusOK, `[{"id":"a1"}]`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	var out []map[string]any
	if err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, &out); err != nil {
		t.Fatalf("do() error = %v, want 404 auth page to trigger refresh and succeed", err)
	}
	if len(out) != 1 {
		t.Errorf("out = %#v, want one item", out)
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshHits != 1 {
		t.Errorf("refresh hits = %d, want 1", refreshHits)
	}
	if len(listAuths) != 2 || listAuths[1] != "Bearer access-2" {
		t.Errorf("list auths = %v, want retry with Bearer access-2", listAuths)
	}
}

func TestNonJSON404AfterRefreshReturnsHTTPError(t *testing.T) {
	var (
		mu          sync.Mutex
		refreshHits int
		listHits    int
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-2"}`)
	})
	mux.HandleFunc(testEndpoint+"/wrong/path", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		listHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "<html>missing</html>")
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	err := client.do(context.Background(), http.MethodGet, "/wrong/path", nil, nil)
	if err == nil {
		t.Fatal("do() error = nil, want HTTPError")
	}
	if errors.Is(err, ErrAuth) {
		t.Errorf("do() error = %v, must not be ErrAuth for a path that stays missing after refresh", err)
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusNotFound {
		t.Errorf("do() error = %v, want *HTTPError with status 404", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshHits != 1 || listHits != 2 {
		t.Errorf("refreshHits=%d listHits=%d, want 1 and 2", refreshHits, listHits)
	}
}

func TestOKFalseEnvelopeReturnsAPIError(t *testing.T) {
	var (
		mu       sync.Mutex
		listBody string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		body := listBody
		mu.Unlock()
		writeJSON(w, http.StatusOK, body)
	})
	srv, cert := newTLSServer(t, mux)

	t.Run("ok false", func(t *testing.T) {
		mu.Lock()
		listBody = `{"message":"agent not found","ok":false}`
		mu.Unlock()

		client := newTestClient(t, srv, cert)
		out := []string{"untouched"}
		err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, &out)
		if err == nil {
			t.Fatal("do() error = nil, want *APIError")
		}
		if !errors.Is(err, ErrAPI) {
			t.Errorf("errors.Is(err, ErrAPI) = false, err = %v", err)
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("errors.As(*APIError) = false, err = %v", err)
		}
		if apiErr.Message != "agent not found" {
			t.Errorf("APIError.Message = %q, want %q", apiErr.Message, "agent not found")
		}
		if !strings.Contains(err.Error(), "agent not found") {
			t.Errorf("error string = %q, want it to contain the server message", err.Error())
		}
		if len(out) != 1 || out[0] != "untouched" {
			t.Errorf("out modified on error: %v", out)
		}
	})

	t.Run("ok true envelope succeeds", func(t *testing.T) {
		mu.Lock()
		listBody = `{"message":"done","ok":true}`
		mu.Unlock()

		client := newTestClient(t, srv, cert)
		var env Envelope
		if err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, &env); err != nil {
			t.Fatalf("do() error = %v", err)
		}
		if !env.OK || env.Message != "done" {
			t.Errorf("decoded envelope = %+v, want ok=true message=done", env)
		}
	})
}

func TestNon2xxReturnsBoundedSnippet(t *testing.T) {
	var (
		mu          sync.Mutex
		refreshHits int
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"never"}`)
	})
	body := "boom " + strings.Repeat("A", 5000)
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, body)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil)
	if err == nil {
		t.Fatal("do() error = nil, want error for HTTP 500")
	}
	if errors.Is(err, ErrAuth) || errors.Is(err, ErrAPI) {
		t.Errorf("do() error = %v, want plain HTTP error", err)
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("errors.As(*HTTPError) = false, err = %v", err)
	}
	if httpErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("HTTPError.StatusCode = %d, want 500", httpErr.StatusCode)
	}
	if !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("error string = %q, want HTTP 500", err.Error())
	}
	if !strings.Contains(httpErr.Snippet, "boom") {
		t.Errorf("snippet = %q, want it to start with body prefix", httpErr.Snippet)
	}
	if len(httpErr.Snippet) > errorSnippetLimit+3 {
		t.Errorf("snippet length = %d, want bounded to about %d", len(httpErr.Snippet), errorSnippetLimit)
	}
	if strings.Count(err.Error(), "A") > errorSnippetLimit {
		t.Errorf("error contains too many body bytes (unbounded snippet): len=%d", len(err.Error()))
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshHits != 0 {
		t.Errorf("refresh hits = %d, want 0 for HTTP 500", refreshHits)
	}
}

func TestOversizedResponse(t *testing.T) {
	const maxOutput = 64
	limit := maxOutput + responseHeadroom

	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{
			name:    "at limit is accepted",
			body:    "[" + strings.Repeat(" ", limit-2) + "]",
			wantErr: false,
		},
		{
			name:    "over limit is rejected",
			body:    "[" + strings.Repeat(" ", limit-1) + "]",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
			})
			mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, tt.body)
			})
			srv, cert := newTLSServer(t, mux)

			cfg := testConfig(srv, cert)
			cfg.MaxOutput = maxOutput
			client, err := New(cfg)
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}

			var out []any
			err = client.do(context.Background(), http.MethodGet, "/agent/list", nil, &out)
			if tt.wantErr {
				if !errors.Is(err, ErrResponseTooLarge) {
					t.Fatalf("do() error = %v, want ErrResponseTooLarge", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("do() error = %v, want success at exact limit", err)
			}
			if len(out) != 0 {
				t.Errorf("out = %#v, want empty array", out)
			}
		})
	}
}

func TestTLSCustomCATrustsServer(t *testing.T) {
	srv, cert := newTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	}))
	client := newTestClient(t, srv, cert)
	if _, err := client.accessTokenFor(context.Background()); err != nil {
		t.Fatalf("accessTokenFor() with custom CA error = %v", err)
	}
}

func TestTLSInsecureSkipVerify(t *testing.T) {
	srv, _ := newTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	}))
	cfg := testConfig(srv, "")
	cfg.InsecureTLS = true
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if _, err := client.accessTokenFor(context.Background()); err != nil {
		t.Fatalf("accessTokenFor() with InsecureTLS error = %v", err)
	}
}

func TestTLSDefaultRejectsSelfSigned(t *testing.T) {
	var hits atomic.Int32
	srv, _ := newTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	}))
	cfg := testConfig(srv, "")
	cfg.InsecureTLS = false
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = client.accessTokenFor(context.Background())
	if err == nil {
		t.Fatal("accessTokenFor() error = nil, want TLS verification failure")
	}
	if errors.Is(err, ErrAuth) {
		t.Errorf("error = %v, want transport/TLS error, not ErrAuth", err)
	}
	if hits.Load() != 0 {
		t.Errorf("server hits = %d, want 0 (TLS handshake must fail before the request is handled)", hits.Load())
	}
	if strings.Contains(err.Error(), cfg.Pass) {
		t.Errorf("TLS error leaked the password: %v", err)
	}
}

func TestNewCACertErrors(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		_, err := New(config.Config{
			URL:    "https://127.0.0.1:4321/endpoint",
			CACert: filepath.Join(t.TempDir(), "missing.pem"),
			Pass:   "p",
		})
		if err == nil || !strings.Contains(err.Error(), "read CA certificate") {
			t.Fatalf("New() error = %v, want read CA certificate error", err)
		}
	})

	t.Run("no certificates in file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "garbage.pem")
		if err := os.WriteFile(path, []byte("not a pem certificate"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := New(config.Config{
			URL:    "https://127.0.0.1:4321/endpoint",
			CACert: path,
			Pass:   "p",
		})
		if err == nil || !strings.Contains(err.Error(), "no valid certificates") {
			t.Fatalf("New() error = %v, want no valid certificates error", err)
		}
	})
}

func TestNewRejectsCredentialsInURL(t *testing.T) {
	_, err := New(config.Config{
		URL:  "https://op:s3cret@host:4321/endpoint",
		Pass: "p",
	})
	if err == nil {
		t.Fatal("New() error = nil, want embedded credential rejection")
	}
	if !strings.Contains(err.Error(), "must not contain embedded credentials") {
		t.Errorf("error = %q, want embedded credentials message", err.Error())
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error leaked URL password: %q", err.Error())
	}
}

func TestProactiveRefreshNearExpiry(t *testing.T) {
	base := time.Now().Truncate(time.Second)
	firstToken := fakeJWT(base.Add(10 * time.Minute))
	secondToken := fakeJWT(base.Add(2 * time.Hour))

	var (
		mu          sync.Mutex
		refreshHits int
		refreshAuth string
		listAuths   []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q,"refresh_token":"refresh-1"}`, firstToken))
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		refreshAuth = r.Header.Get("Authorization")
		mu.Unlock()
		writeJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q}`, secondToken))
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		listAuths = append(listAuths, r.Header.Get("Authorization"))
		mu.Unlock()
		writeJSON(w, http.StatusOK, `[]`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)
	client.now = func() time.Time { return base }

	ctx := context.Background()
	if err := client.do(ctx, http.MethodGet, "/agent/list", nil, nil); err != nil {
		t.Fatalf("first do() error = %v", err)
	}

	mu.Lock()
	if refreshHits != 0 {
		t.Errorf("refresh hits after fresh login = %d, want 0", refreshHits)
	}
	mu.Unlock()

	// Move to 45 seconds before expiry: inside the 1 minute refresh margin.
	base = base.Add(9*time.Minute + 15*time.Second)
	if err := client.do(ctx, http.MethodGet, "/agent/list", nil, nil); err != nil {
		t.Fatalf("second do() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshHits != 1 {
		t.Errorf("refresh hits = %d, want 1 (proactive refresh near expiry)", refreshHits)
	}
	if refreshAuth != "Bearer refresh-1" {
		t.Errorf("refresh Authorization = %q, want Bearer refresh-1", refreshAuth)
	}
	if len(listAuths) != 2 {
		t.Fatalf("list requests = %d, want 2", len(listAuths))
	}
	if listAuths[0] != "Bearer "+firstToken {
		t.Errorf("first request used wrong token: %q", listAuths[0])
	}
	if listAuths[1] != "Bearer "+secondToken {
		t.Errorf("second request did not use refreshed token: %q", listAuths[1])
	}
	if client.accessToken != secondToken {
		t.Errorf("stored access token was not updated after refresh")
	}
}

func TestOpaqueTokenFallbackLifetime(t *testing.T) {
	base := time.Now()

	var (
		mu          sync.Mutex
		refreshHits int
		listAuths   []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"opaque-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		refreshHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"opaque-2"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		listAuths = append(listAuths, r.Header.Get("Authorization"))
		mu.Unlock()
		writeJSON(w, http.StatusOK, `[]`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)
	client.now = func() time.Time { return base }

	ctx := context.Background()
	if err := client.do(ctx, http.MethodGet, "/agent/list", nil, nil); err != nil {
		t.Fatalf("first do() error = %v", err)
	}

	// Opaque tokens get unknownTokenLifetime. Just past it, refresh must run.
	base = base.Add(unknownTokenLifetime + time.Minute)
	if err := client.do(ctx, http.MethodGet, "/agent/list", nil, nil); err != nil {
		t.Fatalf("second do() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshHits != 1 {
		t.Errorf("refresh hits = %d, want 1 after fallback lifetime passed", refreshHits)
	}
	if len(listAuths) != 2 || listAuths[0] != "Bearer opaque-1" || listAuths[1] != "Bearer opaque-2" {
		t.Errorf("list auths = %v, want Bearer opaque-1 then Bearer opaque-2", listAuths)
	}
}

func TestConcurrentRequestsLoginOnce(t *testing.T) {
	var (
		mu        sync.Mutex
		loginHits int
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		loginHits++
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			writeJSON(w, http.StatusUnauthorized, `{"message":"bad token","ok":false}`)
			return
		}
		writeJSON(w, http.StatusOK, `[]`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent do() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if loginHits != 1 {
		t.Errorf("login hits = %d, want 1 (login must be serialized)", loginHits)
	}
}

func TestTimeoutErrors(t *testing.T) {
	blockingHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	})

	t.Run("client request timeout", func(t *testing.T) {
		srv, cert := newTLSServer(t, blockingHandler)
		cfg := testConfig(srv, cert)
		cfg.RequestTimeout = 30 * time.Millisecond
		client, err := New(cfg)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		err = client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil)
		if err == nil {
			t.Fatal("do() error = nil, want timeout")
		}
		if !errors.Is(err, ErrTimeout) {
			t.Errorf("errors.Is(err, ErrTimeout) = false, err = %v", err)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("errors.Is(err, context.DeadlineExceeded) = false, err = %v", err)
		}
	})

	t.Run("caller context deadline", func(t *testing.T) {
		srv, cert := newTLSServer(t, blockingHandler)
		cfg := testConfig(srv, cert)
		cfg.RequestTimeout = 5 * time.Second
		client, err := New(cfg)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		err = client.do(ctx, http.MethodGet, "/agent/list", nil, nil)
		if err == nil {
			t.Fatal("do() error = nil, want timeout")
		}
		if !errors.Is(err, ErrTimeout) {
			t.Errorf("errors.Is(err, ErrTimeout) = false, err = %v", err)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("errors.Is(err, context.DeadlineExceeded) = false, err = %v", err)
		}
	})
}

func TestErrorsNeverContainSecrets(t *testing.T) {
	const (
		password     = "s3cret-pass-xyz"
		accessToken  = "secret-access-token-abc"
		refreshToken = "secret-refresh-token-def"
	)

	assertClean := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected an error")
		}
		msg := err.Error()
		for _, secret := range []string{password, accessToken, refreshToken} {
			if strings.Contains(msg, secret) {
				t.Errorf("error leaks secret %q: %s", secret, msg)
			}
		}
	}

	t.Run("login rejected", func(t *testing.T) {
		srv, cert := newTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<html>404</html>")
		}))
		cfg := testConfig(srv, cert)
		cfg.Pass = password
		client, err := New(cfg)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		err = client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil)
		if !errors.Is(err, ErrAuth) {
			t.Errorf("do() error = %v, want ErrAuth", err)
		}
		assertClean(t, err)
	})

	t.Run("refresh rejected", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q,"refresh_token":%q}`, accessToken, refreshToken))
		})
		mux.HandleFunc(testEndpoint+"/refresh", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<html>404</html>")
		})
		mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusUnauthorized, `{"message":"expired","ok":false}`)
		})
		srv, cert := newTLSServer(t, mux)
		cfg := testConfig(srv, cert)
		cfg.Pass = password
		client, err := New(cfg)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		err = client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil)
		if !errors.Is(err, ErrAuth) {
			t.Errorf("do() error = %v, want ErrAuth", err)
		}
		assertClean(t, err)
	})

	t.Run("HTTP error with body", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q,"refresh_token":%q}`, accessToken, refreshToken))
		})
		mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusInternalServerError, `server exploded`)
		})
		srv, cert := newTLSServer(t, mux)
		cfg := testConfig(srv, cert)
		cfg.Pass = password
		client, err := New(cfg)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		err = client.do(context.Background(), http.MethodGet, "/agent/list", nil, nil)
		if !errors.As(err, new(*HTTPError)) {
			t.Errorf("do() error = %v, want *HTTPError", err)
		}
		assertClean(t, err)
	})
}
