package adaptix

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type recordedRequest struct {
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

func TestWorkspaceMutationRequests(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name       string
		path       string
		wantBody   string
		response   string
		call       func(*Client) error
		wantTunnel string
	}{
		{
			name:     "listener create",
			path:     "/listener/create",
			wantBody: `{"name":"http1","type":"http","config":"{\"bind\":\"0.0.0.0:443\"}"}`,
			response: `{"ok":true,"message":"Listener started"}`,
			call: func(c *Client) error {
				return c.CreateListener(ctx, ListenerConfig{ListenerName: " http1 ", ConfigType: " http ", Config: `{"bind":"0.0.0.0:443"}`})
			},
		},
		{
			name:     "listener edit",
			path:     "/listener/edit",
			wantBody: `{"name":"http1","type":"http","config":"{}"}`,
			response: `{"ok":true,"message":"Listener Edited"}`,
			call: func(c *Client) error {
				return c.EditListener(ctx, ListenerConfig{ListenerName: "http1", ConfigType: "http", Config: "{}"})
			},
		},
		{
			name:     "listener stop",
			path:     "/listener/stop",
			wantBody: `{"name":"http1","type":"http","config":""}`,
			response: `{"ok":true,"message":"Listener stopped"}`,
			call: func(c *Client) error {
				return c.StopListener(ctx, "http1", "http")
			},
		},
		{
			name:     "listener pause",
			path:     "/listener/pause",
			wantBody: `{"name":"http1","type":"http","config":""}`,
			response: `{"ok":true,"message":"Listener paused"}`,
			call: func(c *Client) error {
				return c.PauseListener(ctx, "http1", "http")
			},
		},
		{
			name:     "listener resume",
			path:     "/listener/resume",
			wantBody: `{"name":"http1","type":"http","config":""}`,
			response: `{"ok":true,"message":"Listener resumed"}`,
			call: func(c *Client) error {
				return c.ResumeListener(ctx, "http1", "http")
			},
		},
		{
			name:     "creds add",
			path:     "/creds/add",
			wantBody: `{"creds":[{"username":"alice","password":"s3cr3t","realm":"CORP","type":"plain","tag":"t1","storage":"manual","host":"10.0.0.1","agent_id":"agent-1"}]}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.AddCredentials(ctx, CredentialsAddRequest{Creds: []CredentialAddEntry{{
					Username: "alice", Password: "s3cr3t", Realm: "CORP", Type: "plain", Tag: "t1",
					Storage: "manual", Host: "10.0.0.1", AgentID: "agent-1",
				}}})
			},
		},
		{
			name:     "creds edit",
			path:     "/creds/edit",
			wantBody: `{"cred_id":"c1","username":"alice","password":"newsecret","realm":"CORP","type":"plain","tag":"t2","storage":"manual","host":"10.0.0.2"}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.EditCredential(ctx, CredentialEditRequest{
					CredID: " c1 ", Username: "alice", Password: "newsecret", Realm: "CORP",
					Type: "plain", Tag: "t2", Storage: "manual", Host: "10.0.0.2",
				})
			},
		},
		{
			name:     "creds remove",
			path:     "/creds/remove",
			wantBody: `{"cred_id_array":["c1","c2"]}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.RemoveCredentials(ctx, CredentialsRemoveRequest{CredIDs: []string{" c1 ", "c2"}})
			},
		},
		{
			name:     "creds set tag",
			path:     "/creds/set/tag",
			wantBody: `{"id_array":["c1","c2"],"tag":"tag1"}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.SetCredentialTags(ctx, CredentialsSetTagRequest{IDs: []string{"c1", " c2 "}, Tag: "tag1"})
			},
		},
		{
			name:     "target add",
			path:     "/targets/add",
			wantBody: `{"targets":[{"computer":"host1","domain":"corp","address":"10.0.0.5","os":1,"os_desk":"Windows","tag":"t1","info":"info1","alive":true}]}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.AddTargets(ctx, TargetsAddRequest{Targets: []TargetAddEntry{{
					Computer: "host1", Domain: "corp", Address: "10.0.0.5", OS: 1,
					OSDesk: "Windows", Tag: "t1", Info: "info1", Alive: true,
				}}})
			},
		},
		{
			name:     "target edit",
			path:     "/targets/edit",
			wantBody: `{"t_target_id":"t1","t_computer":"host1","t_domain":"corp","t_address":"10.0.0.5","t_os":2,"t_os_desk":"Linux","t_tag":"t2","t_info":"info2","t_alive":false}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.EditTarget(ctx, TargetEditRequest{
					TargetID: " t1 ", Computer: "host1", Domain: "corp", Address: "10.0.0.5", OS: 2,
					OSDesk: "Linux", Tag: "t2", Info: "info2", Alive: false,
				})
			},
		},
		{
			name:     "target remove",
			path:     "/targets/remove",
			wantBody: `{"target_id_array":["t1","t2"]}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.RemoveTargets(ctx, TargetsRemoveRequest{TargetIDs: []string{" t1 ", "t2"}})
			},
		},
		{
			name:     "target set tag",
			path:     "/targets/set/tag",
			wantBody: `{"id_array":["t1"],"tag":"tag1"}`,
			response: `{"ok":true,"message":""}`,
			call: func(c *Client) error {
				return c.SetTargetTags(ctx, TargetsSetTagRequest{TargetIDs: []string{"t1"}, Tag: "tag1"})
			},
		},
		{
			name:       "tunnel start socks5",
			path:       "/tunnel/start/socks5",
			wantBody:   `{"agent_id":"agent-1","listen":true,"desc":"socks","l_host":"127.0.0.1","l_port":1080,"use_auth":true,"username":"user1","password":"pass1"}`,
			response:   `{"ok":true,"message":"tunnel-socks5"}`,
			wantTunnel: "tunnel-socks5",
			call: func(c *Client) error {
				id, err := c.StartSocks5Tunnel(ctx, Socks5TunnelRequest{
					AgentID: " agent-1 ", Listen: true, Description: "socks", LHost: " 127.0.0.1 ",
					LPort: 1080, UseAuth: true, Username: "user1", Password: "pass1",
				})
				if err == nil && id != "tunnel-socks5" {
					return errors.New("unexpected tunnel id: " + id)
				}
				return err
			},
		},
		{
			name:       "tunnel start socks4",
			path:       "/tunnel/start/socks4",
			wantBody:   `{"agent_id":"agent-1","listen":false,"desc":"socks4","l_host":"127.0.0.1","l_port":1081}`,
			response:   `{"ok":true,"message":"tunnel-socks4"}`,
			wantTunnel: "tunnel-socks4",
			call: func(c *Client) error {
				_, err := c.StartSocks4Tunnel(ctx, Socks4TunnelRequest{
					AgentID: "agent-1", Listen: false, Description: "socks4", LHost: "127.0.0.1", LPort: 1081,
				})
				return err
			},
		},
		{
			name:       "tunnel start lportfwd",
			path:       "/tunnel/start/lportfwd",
			wantBody:   `{"agent_id":"agent-1","listen":true,"desc":"lpf","l_host":"127.0.0.1","l_port":8080,"t_host":"10.0.0.9","t_port":80}`,
			response:   `{"ok":true,"message":"tunnel-lpf"}`,
			wantTunnel: "tunnel-lpf",
			call: func(c *Client) error {
				_, err := c.StartLocalPortForwardTunnel(ctx, LocalPortForwardRequest{
					AgentID: "agent-1", Listen: true, Description: "lpf", LHost: "127.0.0.1",
					LPort: 8080, THost: "10.0.0.9", TPort: 80,
				})
				return err
			},
		},
		{
			name:       "tunnel start rportfwd",
			path:       "/tunnel/start/rportfwd",
			wantBody:   `{"agent_id":"agent-1","listen":true,"desc":"rpf","port":9000,"t_host":"10.0.0.9","t_port":3389}`,
			response:   `{"ok":true,"message":"tunnel-rpf"}`,
			wantTunnel: "tunnel-rpf",
			call: func(c *Client) error {
				_, err := c.StartRemotePortForwardTunnel(ctx, RemotePortForwardRequest{
					AgentID: "agent-1", Listen: true, Description: "rpf", Port: 9000, THost: "10.0.0.9", TPort: 3389,
				})
				return err
			},
		},
		{
			name:     "tunnel stop",
			path:     "/tunnel/stop",
			wantBody: `{"p_tunnel_id":"tun-1"}`,
			response: `{"ok":true,"message":"Tunnel stopped"}`,
			call: func(c *Client) error {
				return c.StopTunnel(ctx, TunnelStopRequest{TunnelID: " tun-1 "})
			},
		},
		{
			name:     "tunnel set info",
			path:     "/tunnel/set/info",
			wantBody: `{"p_tunnel_id":"tun-1","p_info":"new info"}`,
			response: `{"ok":true,"message":"Tunnel info updated"}`,
			call: func(c *Client) error {
				return c.SetTunnelInfo(ctx, TunnelSetInfoRequest{TunnelID: " tun-1 ", Info: "new info"})
			},
		},
		{
			name:     "service call",
			path:     "/service/call",
			wantBody: `{"service":"svc1","command":"cmd1","args":"{\"x\":1}"}`,
			response: `{"message":"success","result":"ok"}`,
			call: func(c *Client) error {
				return c.CallService(ctx, ServiceCallRequest{Service: " svc1 ", Command: " cmd1 ", Args: `{"x":1}`})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu   sync.Mutex
				got  recordedRequest
				hits int
			)
			mux := http.NewServeMux()
			mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
			})
			mux.HandleFunc(testEndpoint+"/", func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				hits++
				got = recordedRequest{method: r.Method, path: r.URL.Path, auth: r.Header.Get("Authorization"), body: body}
				mu.Unlock()
				writeJSON(w, http.StatusOK, tc.response)
			})
			srv, cert := newTLSServer(t, mux)
			client := newTestClient(t, srv, cert)

			if err := tc.call(client); err != nil {
				t.Fatalf("call error = %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if hits != 1 {
				t.Fatalf("requests = %d, want 1", hits)
			}
			if got.method != http.MethodPost {
				t.Errorf("method = %q, want POST", got.method)
			}
			if got.path != testEndpoint+tc.path {
				t.Errorf("path = %q, want %q", got.path, testEndpoint+tc.path)
			}
			if got.auth != "Bearer access-1" {
				t.Errorf("Authorization = %q, want Bearer access-1", got.auth)
			}
			if gotBody, wantBody := canonicalJSON(t, got.body), canonicalJSON(t, []byte(tc.wantBody)); gotBody != wantBody {
				t.Errorf("body = %s, want %s", gotBody, wantBody)
			}
		})
	}
}

func TestWorkspaceMutationValidation(t *testing.T) {
	ctx := context.Background()
	client := &Client{}
	if err := client.CreateListener(ctx, ListenerConfig{ListenerName: " ", ConfigType: "http", Config: "{}"}); err == nil {
		t.Error("CreateListener blank name error = nil, want error")
	}
	if err := client.CreateListener(ctx, ListenerConfig{ListenerName: "l", ConfigType: "http", Config: "  "}); err == nil {
		t.Error("CreateListener blank config error = nil, want error")
	}
	if err := client.EditListener(ctx, ListenerConfig{ListenerName: "l", ConfigType: "", Config: "{}"}); err == nil {
		t.Error("EditListener blank type error = nil, want error")
	}
	if err := client.StopListener(ctx, "", "http"); err == nil {
		t.Error("StopListener blank name error = nil, want error")
	}
	if err := client.AddCredentials(ctx, CredentialsAddRequest{}); err == nil {
		t.Error("AddCredentials empty list error = nil, want error")
	}
	if err := client.EditCredential(ctx, CredentialEditRequest{CredID: " "}); err == nil {
		t.Error("EditCredential blank id error = nil, want error")
	}
	if err := client.RemoveCredentials(ctx, CredentialsRemoveRequest{}); err == nil {
		t.Error("RemoveCredentials empty ids error = nil, want error")
	}
	if err := client.RemoveCredentials(ctx, CredentialsRemoveRequest{CredIDs: []string{"c1", " "}}); err == nil {
		t.Error("RemoveCredentials blank id error = nil, want error")
	}
	if err := client.SetCredentialTags(ctx, CredentialsSetTagRequest{}); err == nil {
		t.Error("SetCredentialTags empty ids error = nil, want error")
	}
	if err := client.AddTargets(ctx, TargetsAddRequest{}); err == nil {
		t.Error("AddTargets empty list error = nil, want error")
	}
	if err := client.EditTarget(ctx, TargetEditRequest{TargetID: " "}); err == nil {
		t.Error("EditTarget blank id error = nil, want error")
	}
	if err := client.RemoveTargets(ctx, TargetsRemoveRequest{}); err == nil {
		t.Error("RemoveTargets empty ids error = nil, want error")
	}
	if err := client.SetTargetTags(ctx, TargetsSetTagRequest{}); err == nil {
		t.Error("SetTargetTags empty ids error = nil, want error")
	}
	if _, err := client.StartSocks5Tunnel(ctx, Socks5TunnelRequest{AgentID: "a", LHost: "h", LPort: 0}); err == nil {
		t.Error("StartSocks5Tunnel invalid port error = nil, want error")
	}
	if _, err := client.StartSocks5Tunnel(ctx, Socks5TunnelRequest{AgentID: "a", LHost: "h", LPort: 1080, UseAuth: true}); err == nil {
		t.Error("StartSocks5Tunnel missing auth error = nil, want error")
	}
	if _, err := client.StartSocks4Tunnel(ctx, Socks4TunnelRequest{AgentID: "a", LHost: "h", LPort: 70000}); err == nil {
		t.Error("StartSocks4Tunnel invalid port error = nil, want error")
	}
	if _, err := client.StartLocalPortForwardTunnel(ctx, LocalPortForwardRequest{AgentID: "a", LHost: "h", LPort: 1, THost: "", TPort: 2}); err == nil {
		t.Error("StartLocalPortForwardTunnel missing t_host error = nil, want error")
	}
	if _, err := client.StartRemotePortForwardTunnel(ctx, RemotePortForwardRequest{AgentID: "a", Port: 1, THost: "h", TPort: 0}); err == nil {
		t.Error("StartRemotePortForwardTunnel invalid t_port error = nil, want error")
	}
	if err := client.StopTunnel(ctx, TunnelStopRequest{}); err == nil {
		t.Error("StopTunnel blank id error = nil, want error")
	}
	if err := client.SetTunnelInfo(ctx, TunnelSetInfoRequest{}); err == nil {
		t.Error("SetTunnelInfo blank id error = nil, want error")
	}
	if err := client.CallService(ctx, ServiceCallRequest{Service: " ", Command: "cmd"}); err == nil {
		t.Error("CallService blank service error = nil, want error")
	}
	if err := client.CallService(ctx, ServiceCallRequest{Service: "svc", Command: " "}); err == nil {
		t.Error("CallService blank command error = nil, want error")
	}
}

func TestWorkspaceMutationAPIErrors(t *testing.T) {
	ctx := context.Background()
	newServer := func(t *testing.T, response string) *Client {
		t.Helper()
		mux := http.NewServeMux()
		mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
		})
		mux.HandleFunc(testEndpoint+"/", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, response)
		})
		srv, cert := newTLSServer(t, mux)
		return newTestClient(t, srv, cert)
	}

	t.Run("ok false envelope", func(t *testing.T) {
		client := newServer(t, `{"ok":false,"message":"listener already exists"}`)
		err := client.CreateListener(ctx, ListenerConfig{ListenerName: "l", ConfigType: "http", Config: "{}"})
		if !errors.Is(err, ErrAPI) || !strings.Contains(err.Error(), "listener already exists") {
			t.Fatalf("error = %v, want ErrAPI with server message", err)
		}
	})

	t.Run("service error response", func(t *testing.T) {
		client := newServer(t, `{"message":"error","error":"service not found"}`)
		err := client.CallService(ctx, ServiceCallRequest{Service: "missing", Command: "cmd"})
		if !errors.Is(err, ErrAPI) {
			t.Fatalf("error = %v, want ErrAPI", err)
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Message != "service not found" {
			t.Errorf("APIError = %#v, want service not found", apiErr)
		}
	})

	t.Run("unexpected service response", func(t *testing.T) {
		client := newServer(t, `{"message":"weird"}`)
		if err := client.CallService(ctx, ServiceCallRequest{Service: "svc", Command: "cmd"}); !errors.Is(err, ErrAPI) {
			t.Fatalf("error = %v, want ErrAPI", err)
		}
	})

	t.Run("tunnel start misc errors", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			response string
			want     string
		}{
			{"missing ok", `{"message":"tun-1"}`, "missing ok=true"},
			{"missing tunnel id", `{"ok":true,"message":"  "}`, "missing tunnel id"},
			{"api error", `{"ok":false,"message":"agent not found"}`, "agent not found"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				client := newServer(t, tc.response)
				_, err := client.StartSocks4Tunnel(ctx, Socks4TunnelRequest{AgentID: "a", LHost: "h", LPort: 1080})
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %v, want substring %q", err, tc.want)
				}
			})
		}
	})
}
