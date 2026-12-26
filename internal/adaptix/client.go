// Package adaptix implements the HTTPS client for the Adaptix teamserver's
// REST API: JWT login and refresh, custom-CA TLS, Adaptix's {ok,message}
// error convention, and bounded response reads.
package adaptix

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

const (
	// refreshMargin refreshes the access token proactively when it expires
	// within this window.
	refreshMargin = time.Minute

	// unknownTokenLifetime is used only when an access token's JWT exp claim
	// cannot be parsed. Real Adaptix access tokens are HS256 JWTs carrying
	// exp (default lifetime 12h, configurable via access_token_live_hours).
	// Assuming a conservative 30 minutes means proactive refresh happens
	// earlier than expiry rather than relying on the server's longer default.
	unknownTokenLifetime = 30 * time.Minute

	// maxResponseBytes is the default hard cap on a single HTTP response body.
	// It is deliberately much larger than config.MaxOutput, which limits only
	// what tools return to the model, so that list endpoints can be fetched
	// and trimmed by the tool layer instead of failing as oversized.
	maxResponseBytes int64 = 8 << 20

	// maxAgentGenerateResponseBytes is the response cap for POST
	// /agent/generate. The endpoint returns the agent binary base64-encoded
	// inside a JSON message, and realistic payloads (for example the bundled
	// Linux gopher agent) can exceed maxResponseBytes even though the decoded
	// binary is much smaller.
	maxAgentGenerateResponseBytes int64 = 64 << 20

	// errorSnippetLimit bounds the response excerpt included in HTTPError.
	errorSnippetLimit = 200
)

// Client is an authenticated Adaptix teamserver REST API client. It is safe
// for concurrent use.
type Client struct {
	baseURL string
	user    string
	pass    string
	version string
	http    *http.Client

	// now is time.Now in production and injectable in tests.
	now func() time.Time

	// tokenGate is a one-slot semaphore that serializes login/refresh and
	// guards the token fields. A channel is used instead of sync.Mutex so
	// callers waiting for the lock also honor their context deadline.
	tokenGate    chan struct{}
	accessToken  string
	refreshToken string
	accessExp    time.Time
}

// New builds a Client from cfg, configuring TLS trust (system roots plus
// ADAPTIX_CA_CERT when set, or InsecureSkipVerify only when explicitly
// requested) and an http.Client with the configured request timeout.
func New(cfg config.Config) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return nil, errors.New("adaptix: invalid base URL")
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return nil, errors.New("adaptix: base URL scheme must be http or https")
	}
	if u.User != nil {
		return nil, errors.New("adaptix: base URL must not contain embedded credentials")
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.CACert != "" {
		pemData, err := os.ReadFile(cfg.CACert)
		if err != nil {
			return nil, fmt.Errorf("adaptix: read CA certificate %q: %w", cfg.CACert, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("adaptix: CA certificate %q contains no valid certificates", cfg.CACert)
		}
		tlsConfig.RootCAs = pool
	}
	if cfg.InsecureTLS {
		// Explicit lab-only opt-in via ADAPTIX_INSECURE_TLS / -insecure.
		tlsConfig.InsecureSkipVerify = true
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig

	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = config.DefaultRequestTimeout
	}

	return &Client{
		baseURL: base,
		user:    cfg.User,
		pass:    cfg.Pass,
		version: cfg.Version,
		http: &http.Client{
			Timeout:   timeout,
			Transport: transport,
			// API routes do not use redirects. Refusing to follow them
			// prevents the login body (password) or Authorization header from
			// being forwarded to another URL, including over plain HTTP.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now:       time.Now,
		tokenGate: make(chan struct{}, 1),
	}, nil
}

// response is a fully read, size-bounded HTTP response.
type response struct {
	status int
	header http.Header
	body   []byte
}

// lockTokens acquires the token gate, aborting when ctx is done. The gate
// serializes login and refresh across concurrent callers.
func (c *Client) lockTokens(ctx context.Context) error {
	select {
	case c.tokenGate <- struct{}{}:
	case <-ctx.Done():
		return wrapTransportError(ctx.Err())
	}
	if err := ctx.Err(); err != nil {
		<-c.tokenGate
		return wrapTransportError(err)
	}
	return nil
}

func (c *Client) unlockTokens() { <-c.tokenGate }

// accessTokenFor returns a usable access token, logging in on first use and
// refreshing proactively when the token is within refreshMargin of expiry.
// Login and refresh are serialized by tokenGate.
func (c *Client) accessTokenFor(ctx context.Context) (string, error) {
	if err := c.lockTokens(ctx); err != nil {
		return "", err
	}
	defer c.unlockTokens()

	if c.accessToken == "" {
		if err := c.loginLocked(ctx); err != nil {
			return "", err
		}
		return c.accessToken, nil
	}
	if !c.accessExp.IsZero() && !c.now().Add(refreshMargin).Before(c.accessExp) {
		if err := c.refreshOrLoginLocked(ctx); err != nil {
			return "", err
		}
	}
	return c.accessToken, nil
}

// loginLocked performs POST {base}/login with {username,password,version}
// and stores the returned tokens. Caller must hold c.mu.
func (c *Client) loginLocked(ctx context.Context) error {
	payload, err := json.Marshal(LoginRequest{
		Username: c.user,
		Password: c.pass,
		Version:  c.version,
	})
	if err != nil {
		return fmt.Errorf("adaptix: encode login request: %w", err)
	}

	resp, err := c.rawRequest(ctx, http.MethodPost, "/login", payload, "", maxResponseBytes)
	if err != nil {
		return err
	}
	if resp.status != http.StatusOK {
		return fmt.Errorf("%w: login rejected by server (HTTP %d)", ErrAuth, resp.status)
	}
	if env, ok := parseEnvelope(resp.body); ok && !env.OK {
		msg := env.Message
		if msg == "" {
			msg = "server returned ok=false"
		}
		return fmt.Errorf("%w: %s", ErrAuth, msg)
	}

	var out LoginResponse
	if err := json.Unmarshal(resp.body, &out); err != nil || out.AccessToken == "" || out.RefreshToken == "" {
		return fmt.Errorf("%w: login response missing tokens", ErrAuth)
	}

	c.accessToken = out.AccessToken
	c.refreshToken = out.RefreshToken
	c.accessExp = c.expiryForLocked(out.AccessToken)
	return nil
}

// refreshLocked performs POST {base}/refresh and stores the new access token.
// Adaptix's RefreshTokenHandler requires the refresh token in the
// Authorization header as "Bearer <refresh_token>" (it strips the "Bearer "
// prefix and rejects the request otherwise). Caller must hold c.mu.
func (c *Client) refreshLocked(ctx context.Context) error {
	if c.refreshToken == "" {
		return fmt.Errorf("%w: no refresh token available", ErrAuth)
	}

	resp, err := c.rawRequest(ctx, http.MethodPost, "/refresh", nil, "Bearer "+c.refreshToken, maxResponseBytes)
	if err != nil {
		return err
	}
	if resp.status != http.StatusOK {
		return fmt.Errorf("%w: refresh token rejected by server (HTTP %d)", ErrAuth, resp.status)
	}
	if env, ok := parseEnvelope(resp.body); ok && !env.OK {
		msg := env.Message
		if msg == "" {
			msg = "server returned ok=false"
		}
		return fmt.Errorf("%w: %s", ErrAuth, msg)
	}

	var out RefreshResponse
	if err := json.Unmarshal(resp.body, &out); err != nil || out.AccessToken == "" {
		return fmt.Errorf("%w: refresh response missing access token", ErrAuth)
	}

	c.accessToken = out.AccessToken
	c.accessExp = c.expiryForLocked(out.AccessToken)
	return nil
}

// refreshOrLoginLocked refreshes the access token. If the server rejects the
// refresh token, both tokens are cleared and a single fresh login is
// attempted: Adaptix creates new signing keys on every teamserver start and
// refresh tokens expire, so old tokens can become unusable while credentials
// remain valid. Transport errors and timeouts leave the tokens intact and are
// returned without attempting a login. Caller must hold tokenGate.
func (c *Client) refreshOrLoginLocked(ctx context.Context) error {
	err := c.refreshLocked(ctx)
	if err == nil {
		return nil
	}
	if !errors.Is(err, ErrAuth) {
		return err
	}
	c.clearTokensLocked()
	return c.loginLocked(ctx)
}

func (c *Client) clearTokensLocked() {
	c.accessToken = ""
	c.refreshToken = ""
	c.accessExp = time.Time{}
}

// refreshAfterUnauthorized refreshes unless another goroutine already
// replaced failedToken while this caller was waiting for the gate. It also
// logs in again when a rejected refresh has left the client without tokens.
func (c *Client) refreshAfterUnauthorized(ctx context.Context, failedToken string) error {
	if err := c.lockTokens(ctx); err != nil {
		return err
	}
	defer c.unlockTokens()
	if c.accessToken != "" && c.accessToken != failedToken {
		return nil
	}
	return c.refreshOrLoginLocked(ctx)
}

// expiryForLocked derives the access token expiry from its JWT exp claim,
// falling back to unknownTokenLifetime from now when that is unavailable.
func (c *Client) expiryForLocked(token string) time.Time {
	if exp, ok := jwtExpiry(token); ok {
		return exp
	}
	return c.now().Add(unknownTokenLifetime)
}

// jwtExpiry extracts the exp claim from a JWT without verifying its signature.
// It returns false when token is not a JWT or has no numeric exp claim.
func jwtExpiry(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp *json.Number `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp == nil {
		return time.Time{}, false
	}
	sec, err := claims.Exp.Float64()
	if err != nil || sec <= 0 {
		return time.Time{}, false
	}
	return time.Unix(int64(sec), 0), true
}

// do performs an authenticated API request.
//
// Request bodies are JSON-marshaled. Responses with HTTP 401/403, or with
// Adaptix's non-JSON error page (the server's configurable response for an
// invalid or expired token), trigger one token refresh and one retry. If the
// refresh token itself is rejected, the client clears its tokens and logs in
// again once before retrying; timeouts and network errors do not trigger a
// re-login.
//
// For 2xx responses an {"ok": false, "message": "..."} envelope becomes an
// *APIError. Otherwise the raw JSON body is decoded into out when out is not
// nil. Non-2xx responses become *HTTPError with a bounded body snippet.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	return c.doWithLimit(ctx, method, path, in, out, maxResponseBytes)
}

// doWithLimit is do with a caller-specific response body cap. Most endpoints
// use maxResponseBytes; /agent/generate uses maxAgentGenerateResponseBytes
// because its base64-encoded payload is larger than the decoded binary.
func (c *Client) doWithLimit(ctx context.Context, method, path string, in, out any, limit int64) error {
	var body []byte
	if in != nil {
		var err error
		body, err = json.Marshal(in)
		if err != nil {
			return fmt.Errorf("adaptix: encode request body: %w", err)
		}
	}

	refreshed := false
	for {
		token, err := c.accessTokenFor(ctx)
		if err != nil {
			return err
		}

		resp, err := c.rawRequest(ctx, method, path, body, "Bearer "+token, limit)
		if err != nil {
			return err
		}

		if isAuthFailure(resp) {
			if !refreshed {
				if err := c.refreshAfterUnauthorized(ctx, token); err != nil {
					return err
				}
				refreshed = true
				continue
			}
			if resp.status == http.StatusUnauthorized || resp.status == http.StatusForbidden {
				return fmt.Errorf("%w: access token rejected after refresh (HTTP %d)", ErrAuth, resp.status)
			}
			// A non-JSON 404 that persists after a successful refresh is most
			// likely a wrong path; fall through to the normal HTTPError.
		}

		return c.decodeResponse(method, path, resp, out)
	}
}

// rawRequest sends one HTTP request and reads at most limit bytes of the
// response body. authorization is sent verbatim as the Authorization header
// when non-empty.
func (c *Client) rawRequest(ctx context.Context, method, path string, body []byte, authorization string, limit int64) (response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return response{}, fmt.Errorf("adaptix: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}

	httpResp, err := c.http.Do(req)
	if err != nil {
		return response{}, wrapTransportError(err)
	}
	defer httpResp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(httpResp.Body, limit+1))
	if err != nil {
		return response{}, wrapTransportError(err)
	}
	if int64(len(data)) > limit {
		return response{}, fmt.Errorf("%w: %s %s exceeded %d bytes", ErrResponseTooLarge, method, path, limit)
	}

	return response{status: httpResp.StatusCode, header: httpResp.Header, body: data}, nil
}

// decodeResponse converts a completed HTTP response into either an error or
// a decoded value in out.
func (c *Client) decodeResponse(method, path string, resp response, out any) error {
	if resp.status < 200 || resp.status > 299 {
		return &HTTPError{
			Method:     method,
			Path:       path,
			StatusCode: resp.status,
			Snippet:    bodySnippet(resp.body),
		}
	}
	if len(bytes.TrimSpace(resp.body)) == 0 {
		return nil
	}
	if env, ok := parseEnvelope(resp.body); ok && !env.OK {
		return &APIError{Message: env.Message}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.body, out); err != nil {
		return fmt.Errorf("adaptix: decode %s %s response: %w", method, path, err)
	}
	return nil
}

// isAuthFailure reports whether resp looks like an access token rejection.
// Adaptix's ValidateAccessToken middleware reports failure via the configured
// error page (HttpServer.error.status/page in profile.yaml), whose status is
// configurable and whose content is HTML/non-JSON by default. API endpoints
// return JSON, so any non-JSON 4xx/5xx response is treated as a possible auth
// failure in addition to HTTP 401/403.
func isAuthFailure(resp response) bool {
	if resp.status == http.StatusUnauthorized || resp.status == http.StatusForbidden {
		return true
	}
	// Success and redirect responses are never auth failures (redirects are
	// returned as-is because the client refuses to follow them).
	if resp.status < 400 {
		return false
	}
	return !isJSONContentType(resp.header.Get("Content-Type"))
}

func isJSONContentType(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "application/json") || strings.Contains(ct, "+json")
}

// parseEnvelope reports whether data is a JSON object containing a boolean
// "ok" field.
func parseEnvelope(data []byte) (*Envelope, bool) {
	var probe struct {
		OK      *bool  `json:"ok"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &probe); err != nil || probe.OK == nil {
		return nil, false
	}
	return &Envelope{OK: *probe.OK, Message: probe.Message}, true
}

// wrapTransportError converts request and body-read failures into errors that
// wrap ErrTimeout for timeouts and never include credentials or headers.
func wrapTransportError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrTimeout, err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%w: %w", ErrTimeout, context.DeadlineExceeded)
	}
	return fmt.Errorf("adaptix: request failed: %w", err)
}

// bodySnippet returns a single-line, UTF-8-safe excerpt of body bounded to
// errorSnippetLimit bytes.
func bodySnippet(body []byte) string {
	s := strings.ToValidUTF8(string(body), "")
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= errorSnippetLimit {
		return s
	}
	cut := errorSnippetLimit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}
