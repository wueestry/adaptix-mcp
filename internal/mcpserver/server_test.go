package mcpserver

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

var wantReadToolNames = []string{
	"adaptix_get_agent_tasks",
	"adaptix_list_agents",
	"adaptix_list_credentials",
	"adaptix_list_downloads",
	"adaptix_list_listeners",
	"adaptix_list_screenshots",
	"adaptix_list_services",
	"adaptix_list_targets",
	"adaptix_list_tunnels",
}

var wantAllToolNames = []string{
	"adaptix_cancel_tasks",
	"adaptix_creds_add",
	"adaptix_creds_edit",
	"adaptix_creds_remove",
	"adaptix_creds_set_tag",
	"adaptix_delete_tasks",
	"adaptix_generate_agent",
	"adaptix_get_agent_tasks",
	"adaptix_list_agents",
	"adaptix_list_credentials",
	"adaptix_list_downloads",
	"adaptix_list_listeners",
	"adaptix_list_screenshots",
	"adaptix_list_services",
	"adaptix_list_targets",
	"adaptix_list_tunnels",
	"adaptix_listener_create",
	"adaptix_listener_edit",
	"adaptix_listener_pause",
	"adaptix_listener_resume",
	"adaptix_listener_stop",
	"adaptix_run_command",
	"adaptix_service_call",
	"adaptix_target_add",
	"adaptix_target_edit",
	"adaptix_target_remove",
	"adaptix_target_set_tag",
	"adaptix_tunnel_set_info",
	"adaptix_tunnel_start_lportfwd",
	"adaptix_tunnel_start_rportfwd",
	"adaptix_tunnel_start_socks4",
	"adaptix_tunnel_start_socks5",
	"adaptix_tunnel_stop",
}

func requiredFields(doc map[string]any) map[string]bool {
	out := make(map[string]bool)
	req, _ := doc["required"].([]any)
	for _, r := range req {
		if s, ok := r.(string); ok {
			out[s] = true
		}
	}
	return out
}

func propertySchema(t *testing.T, props map[string]any, name string) map[string]any {
	t.Helper()
	p, ok := props[name].(map[string]any)
	if !ok {
		t.Fatalf("property %q missing or not an object in schema %v", name, props)
	}
	return p
}

func schemaDescription(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["description"].(string)
	return s
}

func assertToolSchema(t *testing.T, toolName string, raw []byte, props map[string]any, req map[string]bool, wantProps, wantRequired, wantOptional []string) {
	t.Helper()
	for _, p := range wantProps {
		ps := propertySchema(t, props, p)
		if desc, _ := ps["description"].(string); strings.TrimSpace(desc) == "" {
			t.Errorf("%s schema property %q missing description: %s", toolName, p, raw)
		}
	}
	for _, r := range wantRequired {
		if !req[r] {
			t.Errorf("%s schema must require %q: %s", toolName, r, raw)
		}
	}
	for _, o := range wantOptional {
		if req[o] {
			t.Errorf("%s schema must not require %q: %s", toolName, o, raw)
		}
	}
}

func connectClient(t *testing.T, srv *mcp.Server) (*mcp.ClientSession, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect() error = %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect() error = %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	return clientSession, ctx
}

func listToolNames(t *testing.T, session *mcp.ClientSession, ctx context.Context) []string {
	t.Helper()
	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

func TestNewServerOverInMemoryTransport(t *testing.T) {
	srv, err := New(&fakeAPI{}, config.Config{}, "v1.2.3-test")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	session, ctx := connectClient(t, srv)

	initResult := session.InitializeResult()
	if initResult == nil || initResult.ServerInfo == nil {
		t.Fatal("InitializeResult() has no ServerInfo")
	}
	if got, want := initResult.ServerInfo.Name, ImplementationName; got != want {
		t.Errorf("ServerInfo.Name = %q, want %q", got, want)
	}
	if got, want := initResult.ServerInfo.Version, "v1.2.3-test"; got != want {
		t.Errorf("ServerInfo.Version = %q, want %q", got, want)
	}

	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	if len(res.Tools) != len(wantAllToolNames) {
		t.Fatalf("ListTools() returned %d tools, want %d", len(res.Tools), len(wantAllToolNames))
	}
	for _, tool := range res.Tools {
		if tool.Description == "" {
			t.Errorf("tool %q has empty description", tool.Name)
		}
		if tool.Annotations == nil {
			t.Errorf("tool %q has nil annotations", tool.Name)
		} else {
			switch tool.Name {
			case "adaptix_run_command", "adaptix_cancel_tasks", "adaptix_delete_tasks",
				"adaptix_listener_edit", "adaptix_listener_pause", "adaptix_listener_stop",
				"adaptix_creds_edit", "adaptix_creds_remove",
				"adaptix_target_edit", "adaptix_target_remove",
				"adaptix_tunnel_stop", "adaptix_service_call":
				if tool.Annotations.ReadOnlyHint {
					t.Errorf("%s ReadOnlyHint = true, want false", tool.Name)
				}
				if tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
					t.Errorf("%s DestructiveHint = %v, want true", tool.Name, tool.Annotations.DestructiveHint)
				}
			case "adaptix_generate_agent",
				"adaptix_listener_create", "adaptix_listener_resume",
				"adaptix_creds_add", "adaptix_creds_set_tag",
				"adaptix_target_add", "adaptix_target_set_tag",
				"adaptix_tunnel_start_socks4", "adaptix_tunnel_start_socks5",
				"adaptix_tunnel_start_lportfwd", "adaptix_tunnel_start_rportfwd",
				"adaptix_tunnel_set_info":
				if tool.Annotations.ReadOnlyHint {
					t.Errorf("%s ReadOnlyHint = true, want false", tool.Name)
				}
				if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
					t.Errorf("%s DestructiveHint = %v, want false", tool.Name, tool.Annotations.DestructiveHint)
				}
			default:
				if !tool.Annotations.ReadOnlyHint {
					t.Errorf("tool %q ReadOnlyHint = false, want true", tool.Name)
				}
			}
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %q has nil input schema", tool.Name)
			continue
		}
		b, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Errorf("tool %q input schema marshal error = %v", tool.Name, err)
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Errorf("tool %q input schema is not a JSON object: %v", tool.Name, err)
			continue
		}
		if doc["type"] != "object" {
			t.Errorf("tool %q input schema type = %v, want object", tool.Name, doc["type"])
		}
		props, _ := doc["properties"].(map[string]any)
		req := requiredFields(doc)
		switch tool.Name {
		case "adaptix_get_agent_tasks":
			if props["agent_id"] == nil {
				t.Errorf("adaptix_get_agent_tasks schema missing agent_id property: %s", b)
			}
			if !req["agent_id"] {
				t.Errorf("adaptix_get_agent_tasks schema required = %v, want agent_id required: %s", req, b)
			}
		case "adaptix_run_command":
			for _, p := range []string{"agent_id", "cmdline", "args", "wait", "timeout_sec"} {
				if props[p] == nil {
					t.Errorf("adaptix_run_command schema missing %q property: %s", p, b)
				}
			}
			for _, r := range []string{"agent_id", "cmdline"} {
				if !req[r] {
					t.Errorf("adaptix_run_command schema must require %q: %s", r, b)
				}
			}
			for _, opt := range []string{"args", "wait", "timeout_sec"} {
				if req[opt] {
					t.Errorf("adaptix_run_command schema must not require %q: %s", opt, b)
				}
			}
		case "adaptix_cancel_tasks", "adaptix_delete_tasks":
			for _, p := range []string{"agent_id", "task_ids"} {
				if props[p] == nil {
					t.Errorf("%s schema missing %q property: %s", tool.Name, p, b)
				}
				if !req[p] {
					t.Errorf("%s schema must require %q: %s", tool.Name, p, b)
				}
			}
		case "adaptix_generate_agent":
			for _, p := range []string{"agent_name", "listener_names", "config"} {
				if props[p] == nil {
					t.Errorf("adaptix_generate_agent schema missing %q property: %s", p, b)
				}
			}
			for _, r := range []string{"agent_name", "listener_names"} {
				if !req[r] {
					t.Errorf("adaptix_generate_agent schema must require %q: %s", r, b)
				}
			}
		case "adaptix_listener_create", "adaptix_listener_edit":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"name", "type", "config"}, []string{"name", "type", "config"}, nil)
		case "adaptix_listener_stop", "adaptix_listener_pause", "adaptix_listener_resume":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"name", "type"}, []string{"name", "type"}, nil)
		case "adaptix_creds_add":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"creds"}, []string{"creds"}, nil)
			credsSchema := propertySchema(t, props, "creds")
			itemProps, _ := credsSchema["items"].(map[string]any)
			entryProps, _ := itemProps["properties"].(map[string]any)
			for _, p := range []string{"username", "password", "realm", "type", "tag", "storage", "host", "agent_id"} {
				if entryProps[p] == nil {
					t.Errorf("adaptix_creds_add entry schema missing %q property: %s", p, b)
				}
			}
			if desc := schemaDescription(entryProps["password"]); !strings.Contains(desc, "never echoed") {
				t.Errorf("adaptix_creds_add password description = %q, want secret-handling description", desc)
			}
		case "adaptix_creds_edit":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"cred_id", "username", "password", "realm", "type", "tag", "storage", "host"},
				[]string{"cred_id", "username", "password", "realm", "type", "tag", "storage", "host"}, nil)
			if desc := schemaDescription(props["password"]); !strings.Contains(desc, "never echoed") {
				t.Errorf("adaptix_creds_edit password description = %q, want secret-handling description", desc)
			}
			if !strings.Contains(tool.Description, "Full-record replacement") {
				t.Errorf("adaptix_creds_edit description must document full-record replacement: %q", tool.Description)
			}
		case "adaptix_creds_remove":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"cred_id_array"}, []string{"cred_id_array"}, nil)
		case "adaptix_creds_set_tag":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"id_array", "tag"}, []string{"id_array", "tag"}, nil)
		case "adaptix_target_add":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"targets"}, []string{"targets"}, nil)
			targetsSchema := propertySchema(t, props, "targets")
			itemProps, _ := targetsSchema["items"].(map[string]any)
			entryProps, _ := itemProps["properties"].(map[string]any)
			for _, p := range []string{"computer", "domain", "address", "os", "os_desk", "tag", "info", "alive"} {
				if entryProps[p] == nil {
					t.Errorf("adaptix_target_add entry schema missing %q property: %s", p, b)
				}
			}
		case "adaptix_target_edit":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"t_target_id", "t_computer", "t_domain", "t_address", "t_os", "t_os_desk", "t_tag", "t_info", "t_alive"},
				[]string{"t_target_id", "t_computer", "t_domain", "t_address", "t_os", "t_os_desk", "t_tag", "t_info", "t_alive"}, nil)
			if !strings.Contains(tool.Description, "Full-record replacement") {
				t.Errorf("adaptix_target_edit description must document full-record replacement: %q", tool.Description)
			}
		case "adaptix_target_remove":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"target_id_array"}, []string{"target_id_array"}, nil)
		case "adaptix_target_set_tag":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"id_array", "tag"}, []string{"id_array", "tag"}, nil)
		case "adaptix_tunnel_start_socks4":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"agent_id", "listen", "desc", "l_host", "l_port"},
				[]string{"agent_id", "listen", "l_host", "l_port"}, []string{"desc"})
		case "adaptix_tunnel_start_socks5":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"agent_id", "listen", "desc", "l_host", "l_port", "use_auth", "username", "password"},
				[]string{"agent_id", "listen", "l_host", "l_port"},
				[]string{"desc", "use_auth", "username", "password"})
			if desc := schemaDescription(props["password"]); !strings.Contains(desc, "never echoed") {
				t.Errorf("adaptix_tunnel_start_socks5 password description = %q, want secret-handling description", desc)
			}
		case "adaptix_tunnel_start_lportfwd":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"agent_id", "listen", "desc", "l_host", "l_port", "t_host", "t_port"},
				[]string{"agent_id", "listen", "l_host", "l_port", "t_host", "t_port"}, []string{"desc"})
		case "adaptix_tunnel_start_rportfwd":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"agent_id", "listen", "desc", "port", "t_host", "t_port"},
				[]string{"agent_id", "listen", "port", "t_host", "t_port"}, []string{"desc"})
		case "adaptix_tunnel_stop":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"p_tunnel_id"}, []string{"p_tunnel_id"}, nil)
		case "adaptix_tunnel_set_info":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"p_tunnel_id", "p_info"}, []string{"p_tunnel_id", "p_info"}, nil)
		case "adaptix_service_call":
			assertToolSchema(t, tool.Name, b, props, req,
				[]string{"service", "command", "args"}, []string{"service", "command"}, []string{"args"})
		}
	}

	names := listToolNames(t, session, ctx)
	if strings.Join(names, ",") != strings.Join(wantAllToolNames, ",") {
		t.Errorf("tools = %v, want %v", names, wantAllToolNames)
	}
}

func TestAllowlistCanSelectRunCommand(t *testing.T) {
	for _, selected := range []string{"adaptix_run_command", "adaptix_generate_agent"} {
		t.Run(selected, func(t *testing.T) {
			cfg := config.Config{Tools: []string{selected}}
			srv, err := New(&fakeAPI{}, cfg, "test")
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}
			session, ctx := connectClient(t, srv)
			got := listToolNames(t, session, ctx)
			if len(got) != 1 || got[0] != selected {
				t.Errorf("tools = %v, want [%s]", got, selected)
			}
		})
	}
}

func TestAllowlistWithoutGenerateAgentOmitsIt(t *testing.T) {
	cfg := config.Config{Tools: []string{"adaptix_list_agents", "adaptix_cancel_tasks"}}
	srv, err := New(&fakeAPI{}, cfg, "test")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	session, ctx := connectClient(t, srv)
	got := listToolNames(t, session, ctx)
	for _, name := range got {
		if name == "adaptix_generate_agent" {
			t.Fatalf("adaptix_generate_agent present despite not being allowlisted: %v", got)
		}
	}
	if strings.Join(got, ",") != "adaptix_cancel_tasks,adaptix_list_agents" {
		t.Errorf("tools = %v, want only the two allowlisted tools", got)
	}
}

func TestNewServerDefaultsVersion(t *testing.T) {
	srv, err := New(&fakeAPI{}, config.Config{}, "")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	session, _ := connectClient(t, srv)
	if got := session.InitializeResult().ServerInfo.Version; got != "dev" {
		t.Errorf("ServerInfo.Version = %q, want %q", got, "dev")
	}
}

func TestNewServerRejectsNilAPI(t *testing.T) {
	if _, err := New(nil, config.Config{}, "test"); err == nil {
		t.Fatal("New(nil) error = nil, want error")
	}
}

func TestAllowlistFiltersTools(t *testing.T) {
	cfg := config.Config{Tools: []string{"adaptix_list_agents", "adaptix_list_listeners"}}
	srv, err := New(&fakeAPI{}, cfg, "test")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	session, ctx := connectClient(t, srv)
	got := listToolNames(t, session, ctx)
	want := []string{"adaptix_list_agents", "adaptix_list_listeners"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("tools = %v, want %v", got, want)
	}
}

func TestUnknownAllowlistToolIsStartupError(t *testing.T) {
	cfg := config.Config{Tools: []string{"adaptix_list_agents", "not_a_tool", "also_missing"}}
	srv, err := New(&fakeAPI{}, cfg, "test")
	if err == nil {
		t.Fatal("New() with unknown ADAPTIX_TOOLS entry error = nil, want error")
	}
	if srv != nil {
		t.Errorf("New() returned non-nil server alongside error")
	}
	msg := err.Error()
	for _, want := range []string{"not_a_tool", "also_missing", "adaptix_list_agents", "adaptix_listener_create", "ADAPTIX_TOOLS"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error = %q, want it to contain %q", msg, want)
		}
	}
}

func TestReadOnlyModeKeepsReadOnlyTools(t *testing.T) {
	srv, err := New(&fakeAPI{}, config.Config{ReadOnly: true}, "test")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	session, ctx := connectClient(t, srv)
	got := listToolNames(t, session, ctx)
	if strings.Join(got, ",") != strings.Join(wantReadToolNames, ",") {
		t.Errorf("read-only tools = %v, want all %d read-only tools", got, len(wantReadToolNames))
	}
}

func TestGateHidesNonReadOnlyToolsInReadOnlyMode(t *testing.T) {
	g := newGate(config.Config{ReadOnly: true})
	mutating := &mcp.Tool{
		Name:        "adaptix_mutate",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false},
	}
	if g.allows(mutating) {
		t.Error("gate allowed a non-read-only tool while ADAPTIX_READ_ONLY is set")
	}
	if !g.allows(&mcp.Tool{Name: "adaptix_read", Annotations: readOnlyAnnotations()}) {
		t.Error("gate rejected a read-only tool while ADAPTIX_READ_ONLY is set")
	}
	if g.allows(&mcp.Tool{Name: "adaptix_unannotated"}) {
		t.Error("gate allowed an unannotated tool while ADAPTIX_READ_ONLY is set")
	}
}

func TestGateReadOnlyAllowlistEntryKnownButHidden(t *testing.T) {
	// An allowlisted tool that exists but is filtered out by read-only mode
	// must not be reported as an unknown ADAPTIX_TOOLS entry.
	g := newGate(config.Config{
		ReadOnly: true,
		Tools:    []string{"adaptix_mutate"},
	})
	if g.allows(&mcp.Tool{Name: "adaptix_mutate", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false}}) {
		t.Fatal("gate allowed mutating tool in read-only mode")
	}
	if err := g.validate(); err != nil {
		t.Errorf("validate() error = %v, want nil for known-but-hidden tool", err)
	}
}
