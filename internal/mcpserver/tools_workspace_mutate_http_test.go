package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
)

type recordedHTTPRequest struct {
	method string
	path   string
	auth   string
	body   []byte
}

func canonicalJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("json.Unmarshal(%q) error = %v", raw, err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal error = %v", err)
	}
	return string(b)
}

// newMutationHTTPServer starts a fake teamserver that records the first
// non-login request and answers it with response.
func newMutationHTTPServer(t *testing.T, response string) (*httptest.Server, <-chan recordedHTTPRequest) {
	t.Helper()
	recorded := make(chan recordedHTTPRequest, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/endpoint/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc("/endpoint/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		recorded <- recordedHTTPRequest{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			body:   body,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, recorded
}

func connectRealAdaptixClient(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client, err := adaptix.New(config.Config{
		URL:     ts.URL + "/endpoint",
		User:    "operator",
		Pass:    "test-password",
		Version: "v1.2",
	})
	if err != nil {
		t.Fatalf("adaptix.New() error = %v", err)
	}
	srv, err := New(client, config.Config{}, "test")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	session, _ := connectClient(t, srv)
	return session
}

func TestWorkspaceMutationToolsOverHTTP(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		tool      string
		args      map[string]any
		path      string
		response  string
		wantBody  string
		forbidden []string
		wantText  string
	}{
		{
			name:     "listener_create",
			tool:     "adaptix_listener_create",
			args:     map[string]any{"name": "http1", "type": "http", "config": `{"bind":"0.0.0.0:443"}`},
			path:     "/listener/create",
			wantBody: `{"name":"http1","type":"http","config":"{\"bind\":\"0.0.0.0:443\"}"}`,
		},
		{
			name:     "listener_edit",
			tool:     "adaptix_listener_edit",
			args:     map[string]any{"name": "http1", "type": "http", "config": "{}"},
			path:     "/listener/edit",
			wantBody: `{"name":"http1","type":"http","config":"{}"}`,
		},
		{
			name:     "listener_stop",
			tool:     "adaptix_listener_stop",
			args:     map[string]any{"name": "http1", "type": "http"},
			path:     "/listener/stop",
			wantBody: `{"name":"http1","type":"http"}`,
		},
		{
			name:     "listener_pause",
			tool:     "adaptix_listener_pause",
			args:     map[string]any{"name": "http1", "type": "http"},
			path:     "/listener/pause",
			wantBody: `{"name":"http1","type":"http"}`,
		},
		{
			name:     "listener_resume",
			tool:     "adaptix_listener_resume",
			args:     map[string]any{"name": "http1", "type": "http"},
			path:     "/listener/resume",
			wantBody: `{"name":"http1","type":"http"}`,
		},
		{
			name: "creds_add",
			tool: "adaptix_creds_add",
			args: map[string]any{"creds": []any{map[string]any{
				"username": "alice", "password": "s3cr3t", "realm": "CORP", "type": "plain",
				"tag": "t1", "storage": "manual", "host": "10.0.0.1", "agent_id": "agent-1",
			}}},
			path:      "/creds/add",
			wantBody:  `{"creds":[{"username":"alice","password":"s3cr3t","realm":"CORP","type":"plain","tag":"t1","storage":"manual","host":"10.0.0.1","agent_id":"agent-1"}]}`,
			forbidden: []string{"s3cr3t", "alice"},
		},
		{
			name: "creds_edit",
			tool: "adaptix_creds_edit",
			args: map[string]any{
				"cred_id": "c1", "username": "alice", "password": "new-secret", "realm": "CORP",
				"type": "plain", "tag": "t2", "storage": "manual", "host": "10.0.0.2",
			},
			path:      "/creds/edit",
			wantBody:  `{"cred_id":"c1","username":"alice","password":"new-secret","realm":"CORP","type":"plain","tag":"t2","storage":"manual","host":"10.0.0.2"}`,
			forbidden: []string{"new-secret"},
		},
		{
			name:     "creds_remove",
			tool:     "adaptix_creds_remove",
			args:     map[string]any{"cred_id_array": []any{"c1", "c2"}},
			path:     "/creds/remove",
			wantBody: `{"cred_id_array":["c1","c2"]}`,
		},
		{
			name:     "creds_set_tag",
			tool:     "adaptix_creds_set_tag",
			args:     map[string]any{"id_array": []any{"c1", "c2"}, "tag": "tag1"},
			path:     "/creds/set/tag",
			wantBody: `{"id_array":["c1","c2"],"tag":"tag1"}`,
		},
		{
			name: "target_add",
			tool: "adaptix_target_add",
			args: map[string]any{"targets": []any{map[string]any{
				"computer": "host1", "domain": "corp", "address": "10.0.0.5", "os": 1,
				"os_desk": "Windows", "tag": "t1", "info": "info1", "alive": true,
			}}},
			path:     "/targets/add",
			wantBody: `{"targets":[{"computer":"host1","domain":"corp","address":"10.0.0.5","os":1,"os_desk":"Windows","tag":"t1","info":"info1","alive":true}]}`,
		},
		{
			name: "target_edit",
			tool: "adaptix_target_edit",
			args: map[string]any{
				"t_target_id": "t1", "t_computer": "host1", "t_domain": "corp", "t_address": "10.0.0.5",
				"t_os": 2, "t_os_desk": "Linux", "t_tag": "t2", "t_info": "info2", "t_alive": false,
			},
			path:     "/targets/edit",
			wantBody: `{"t_target_id":"t1","t_computer":"host1","t_domain":"corp","t_address":"10.0.0.5","t_os":2,"t_os_desk":"Linux","t_tag":"t2","t_info":"info2","t_alive":false}`,
		},
		{
			name:     "target_remove",
			tool:     "adaptix_target_remove",
			args:     map[string]any{"target_id_array": []any{"t1", "t2"}},
			path:     "/targets/remove",
			wantBody: `{"target_id_array":["t1","t2"]}`,
		},
		{
			name:     "target_set_tag",
			tool:     "adaptix_target_set_tag",
			args:     map[string]any{"id_array": []any{"t1", "t2"}, "tag": "tag1"},
			path:     "/targets/set/tag",
			wantBody: `{"id_array":["t1","t2"],"tag":"tag1"}`,
		},
		{
			name: "tunnel_start_socks4",
			tool: "adaptix_tunnel_start_socks4",
			args: map[string]any{
				"agent_id": "agent-1", "listen": true, "desc": "s4", "l_host": "127.0.0.1", "l_port": 1081,
			},
			path:     "/tunnel/start/socks4",
			response: `{"ok":true,"message":"tunnel-socks4"}`,
			wantBody: `{"agent_id":"agent-1","listen":true,"desc":"s4","l_host":"127.0.0.1","l_port":1081}`,
			wantText: `"tunnel-socks4"`,
		},
		{
			name: "tunnel_start_socks5",
			tool: "adaptix_tunnel_start_socks5",
			args: map[string]any{
				"agent_id": "agent-1", "listen": true, "desc": "socks", "l_host": "127.0.0.1",
				"l_port": 1080, "use_auth": true, "username": "user1", "password": "pass1",
			},
			path:      "/tunnel/start/socks5",
			response:  `{"ok":true,"message":"tunnel-socks5"}`,
			wantBody:  `{"agent_id":"agent-1","listen":true,"desc":"socks","l_host":"127.0.0.1","l_port":1080,"use_auth":true,"username":"user1","password":"pass1"}`,
			forbidden: []string{"pass1", "user1"},
			wantText:  `"tunnel-socks5"`,
		},
		{
			name: "tunnel_start_lportfwd",
			tool: "adaptix_tunnel_start_lportfwd",
			args: map[string]any{
				"agent_id": "agent-1", "listen": true, "desc": "lpf", "l_host": "127.0.0.1",
				"l_port": 8080, "t_host": "10.0.0.9", "t_port": 80,
			},
			path:     "/tunnel/start/lportfwd",
			response: `{"ok":true,"message":"tunnel-lpf"}`,
			wantBody: `{"agent_id":"agent-1","listen":true,"desc":"lpf","l_host":"127.0.0.1","l_port":8080,"t_host":"10.0.0.9","t_port":80}`,
			wantText: `"tunnel-lpf"`,
		},
		{
			name: "tunnel_start_rportfwd",
			tool: "adaptix_tunnel_start_rportfwd",
			args: map[string]any{
				"agent_id": "agent-1", "listen": true, "desc": "rpf", "port": 9000,
				"t_host": "10.0.0.9", "t_port": 3389,
			},
			path:     "/tunnel/start/rportfwd",
			response: `{"ok":true,"message":"tunnel-rpf"}`,
			wantBody: `{"agent_id":"agent-1","listen":true,"desc":"rpf","port":9000,"t_host":"10.0.0.9","t_port":3389}`,
			wantText: `"tunnel-rpf"`,
		},
		{
			name:     "tunnel_stop",
			tool:     "adaptix_tunnel_stop",
			args:     map[string]any{"p_tunnel_id": "tun-1"},
			path:     "/tunnel/stop",
			wantBody: `{"p_tunnel_id":"tun-1"}`,
		},
		{
			name:     "tunnel_set_info",
			tool:     "adaptix_tunnel_set_info",
			args:     map[string]any{"p_tunnel_id": "tun-1", "p_info": "new info"},
			path:     "/tunnel/set/info",
			wantBody: `{"p_tunnel_id":"tun-1","p_info":"new info"}`,
		},
		{
			name:     "service_call",
			tool:     "adaptix_service_call",
			args:     map[string]any{"service": "svc1", "command": "cmd1", "args": `{"x":1}`},
			path:     "/service/call",
			response: `{"message":"success","result":"ok"}`,
			wantBody: `{"service":"svc1","command":"cmd1","args":"{\"x\":1}"}`,
			wantText: `"status":"dispatched"`,
		},
	}

	if len(cases) != 20 {
		t.Fatalf("test cases = %d, want one per workspace mutation tool", len(cases))
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			response := tc.response
			if response == "" {
				response = `{"ok":true,"message":""}`
			}
			ts, recorded := newMutationHTTPServer(t, response)
			session := connectRealAdaptixClient(t, ts)

			res, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      tc.tool,
				Arguments: tc.args,
			})
			if err != nil {
				t.Fatalf("CallTool() protocol error = %v", err)
			}
			if res.IsError {
				t.Fatalf("CallTool() IsError = true: %s", resultText(t, res))
			}

			var req recordedHTTPRequest
			select {
			case req = <-recorded:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for HTTP request")
			}
			if req.method != http.MethodPost {
				t.Errorf("method = %q, want POST", req.method)
			}
			if want := "/endpoint" + tc.path; req.path != want {
				t.Errorf("path = %q, want %q", req.path, want)
			}
			if req.auth != "Bearer access-1" {
				t.Errorf("Authorization = %q, want Bearer access-1", req.auth)
			}
			if got, want := canonicalJSON(t, req.body), canonicalJSON(t, []byte(tc.wantBody)); got != want {
				t.Errorf("body = %s, want %s", got, want)
			}

			text := resultText(t, res)
			for _, secret := range tc.forbidden {
				if strings.Contains(text, secret) {
					t.Errorf("tool result %q leaks %q", text, secret)
				}
			}
			if tc.wantText != "" && !strings.Contains(text, tc.wantText) {
				t.Errorf("tool result = %q, want substring %q", text, tc.wantText)
			}
		})
	}
}

func TestWorkspaceMutationToolHTTPError(t *testing.T) {
	ctx := context.Background()
	ts, recorded := newMutationHTTPServer(t, `{"ok":false,"message":"listener already exists"}`)
	session := connectRealAdaptixClient(t, ts)

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "adaptix_listener_create",
		Arguments: map[string]any{"name": "http1", "type": "http", "config": "{}"},
	})
	if err != nil {
		t.Fatalf("CallTool() protocol error = %v", err)
	}
	if !res.IsError {
		t.Fatal("CallTool() IsError = false, want true for ok:false response")
	}
	if text := resultText(t, res); !strings.Contains(text, "listener already exists") {
		t.Errorf("tool error = %q, want server message", text)
	}
	select {
	case <-recorded:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for HTTP request")
	}
}

func TestServiceCallHTTPResultMustBeOK(t *testing.T) {
	ctx := context.Background()
	ts, recorded := newMutationHTTPServer(t, `{"message":"success","result":"error"}`)
	session := connectRealAdaptixClient(t, ts)

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "adaptix_service_call",
		Arguments: map[string]any{"service": "svc1", "command": "cmd1"},
	})
	if err != nil {
		t.Fatalf("CallTool() protocol error = %v", err)
	}
	if !res.IsError {
		t.Fatal("CallTool() IsError = false, want true for unexpected service result")
	}
	select {
	case <-recorded:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for HTTP request")
	}
}
