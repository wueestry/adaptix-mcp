package adaptix

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestReadMethodsHitExpectedEndpoints(t *testing.T) {
	var (
		mu   sync.Mutex
		uris []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			writeJSON(w, http.StatusUnauthorized, `{"message":"bad token","ok":false}`)
			return
		}
		mu.Lock()
		uris = append(uris, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		writeJSON(w, http.StatusOK, `[{"marker":"value"}]`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)
	ctx := context.Background()

	calls := []struct {
		name string
		call func() ([]map[string]any, error)
		want string
	}{
		{"ListAgents", func() ([]map[string]any, error) { return client.ListAgents(ctx) }, "GET " + testEndpoint + "/agent/list"},
		{"ListListeners", func() ([]map[string]any, error) { return client.ListListeners(ctx) }, "GET " + testEndpoint + "/listener/list"},
		{"ListCredentials", func() ([]map[string]any, error) { return client.ListCredentials(ctx) }, "GET " + testEndpoint + "/creds/list"},
		{"ListTargets", func() ([]map[string]any, error) { return client.ListTargets(ctx) }, "GET " + testEndpoint + "/targets/list"},
		{"ListTunnels", func() ([]map[string]any, error) { return client.ListTunnels(ctx) }, "GET " + testEndpoint + "/tunnel/list"},
		{"ListServices", func() ([]map[string]any, error) { return client.ListServices(ctx) }, "GET " + testEndpoint + "/service/list"},
		{"ListDownloads", func() ([]map[string]any, error) { return client.ListDownloads(ctx) }, "GET " + testEndpoint + "/download/list"},
		{"ListScreenshots", func() ([]map[string]any, error) { return client.ListScreenshots(ctx) }, "GET " + testEndpoint + "/screen/list"},
		{"ListCompletedTasks", func() ([]map[string]any, error) { return client.ListCompletedTasks(ctx, "agent-1", 25, 5) }, "GET " + testEndpoint + "/agent/task/list?agent_id=agent-1&limit=25&offset=5"},
	}

	for _, tc := range calls {
		got, err := tc.call()
		if err != nil {
			t.Fatalf("%s error = %v", tc.name, err)
		}
		if len(got) != 1 || got[0]["marker"] != "value" {
			t.Errorf("%s result = %#v, want one decoded item", tc.name, got)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(uris) != len(calls) {
		t.Fatalf("requests = %v, want %d", uris, len(calls))
	}
	for i, tc := range calls {
		if uris[i] != tc.want {
			t.Errorf("%s request = %q, want %q", tc.name, uris[i], tc.want)
		}
	}
}

func TestReadMethodsPropagateAPIErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"message":"database is locked","ok":false}`)
	})
	mux.HandleFunc(testEndpoint+"/creds/list", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusInternalServerError, `server error`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	_, err := client.ListAgents(context.Background())
	if !errors.Is(err, ErrAPI) {
		t.Errorf("ListAgents error = %v, want ErrAPI", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "database is locked" {
		t.Errorf("ListAgents APIError = %#v, want message %q", apiErr, "database is locked")
	}

	_, err = client.ListCredentials(context.Background())
	if err == nil || errors.Is(err, ErrAPI) {
		t.Errorf("ListCredentials error = %v, want HTTP error", err)
	}
}

func TestListCompletedTasksRejectsEmptyAgentID(t *testing.T) {
	client := &Client{}
	if _, err := client.ListCompletedTasks(context.Background(), "  ", 10, 0); err == nil {
		t.Fatal("ListCompletedTasks with blank agent_id error = nil, want error")
	}
}

func TestReadMethodsHandleUnparseableJSON(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/targets/list", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	_, err := client.ListTargets(context.Background())
	if err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("ListTargets error = %v, want decode error", err)
	}
}
