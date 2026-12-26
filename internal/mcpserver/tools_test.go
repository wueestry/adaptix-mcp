package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
)

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res == nil {
		t.Fatal("tool result is nil")
	}
	if len(res.Content) == 0 {
		t.Fatal("tool result has no content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("first content is %T, want *mcp.TextContent", res.Content[0])
	}
	return tc.Text
}

func testTools(api API, cfg config.Config) *tools {
	return &tools{api: api, f: newFormatter(cfg)}
}

func TestListAgentsSummary(t *testing.T) {
	fake := &fakeAPI{agents: []map[string]any{
		{
			"a_id":          "a1",
			"a_name":        "beacon",
			"a_listener":    "http1",
			"a_computer":    "host1",
			"a_username":    "alice",
			"a_domain":      "CORP",
			"a_os_desc":     "Windows 10",
			"a_os":          float64(1),
			"a_process":     "explorer.exe",
			"a_pid":         "1234",
			"a_external_ip": "10.0.0.5",
			"a_internal_ip": "192.168.1.5",
			"a_last_tick":   float64(1700000000),
			"a_mark":        "",
			"a_tags":        "t1,t2",
			"unexpected":    "should-be-ignored",
		},
		{
			"a_id":        "a2",
			"a_name":      "beacon2",
			"a_mark":      "Terminated",
			"a_last_tick": float64(1700000001),
		},
		{
			"a_id":          "a3",
			"a_name":        "beacon3",
			"a_internal_ip": "192.168.1.9",
			"a_mark":        "Inactive",
		},
	}}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listAgents(context.Background(), nil, listAgentsInput{})
	if err != nil {
		t.Fatalf("listAgents() error = %v", err)
	}
	if fake.count("ListAgents") != 1 {
		t.Errorf("ListAgents calls = %d, want 1", fake.count("ListAgents"))
	}
	if out.Count != 3 || len(out.Agents) != 3 {
		t.Fatalf("out.Count=%d len(Agents)=%d, want 3", out.Count, len(out.Agents))
	}

	a := out.Agents[0]
	if a.ID != "a1" || a.Name != "beacon" || a.Listener != "http1" || a.Computer != "host1" ||
		a.User != "alice" || a.Domain != "CORP" || a.OS != "Windows 10" || a.Process != "explorer.exe" ||
		a.PID != "1234" || a.IP != "10.0.0.5" || a.InternalIP != "192.168.1.5" || a.Last != 1700000000 ||
		!a.Active || a.Mark != "" || a.Tags != "t1,t2" {
		t.Errorf("agent summary = %+v", a)
	}
	if out.Total != 3 {
		t.Errorf("out.Total = %d, want 3", out.Total)
	}
	if out.Truncated || out.Note != "" || out.NextOffset != 0 {
		t.Errorf("unexpected truncation metadata: %+v", out.ListMeta)
	}
	if out.Agents[1].Active {
		t.Errorf("Terminated agent %+v reported active", out.Agents[1])
	}
	if out.Agents[2].Active {
		t.Errorf("Inactive agent %+v reported active", out.Agents[2])
	}
	if out.Agents[2].IP != "192.168.1.9" || out.Agents[2].InternalIP != "192.168.1.9" {
		t.Errorf("fallback internal IP = ip:%q internal_ip:%q, want both 192.168.1.9", out.Agents[2].IP, out.Agents[2].InternalIP)
	}

	text := resultText(t, res)
	if !strings.Contains(text, `"agents"`) {
		t.Errorf("text = %q, want agents summary JSON", text)
	}
	if strings.Contains(text, "unexpected") || strings.Contains(text, "a_id") {
		t.Errorf("text leaks raw/unknown fields: %q", text)
	}

	_, filtered, err := tl.listAgents(context.Background(), nil, listAgentsInput{ActiveOnly: true})
	if err != nil {
		t.Fatalf("listAgents(active_only) error = %v", err)
	}
	if filtered.Count != 1 || len(filtered.Agents) != 1 || filtered.Agents[0].ID != "a1" {
		t.Errorf("active_only result = %+v, want only a1", filtered)
	}
}

func TestListAgentsLimitClamping(t *testing.T) {
	raw := make([]map[string]any, 600)
	for i := range raw {
		raw[i] = map[string]any{"a_id": fmt.Sprintf("a%03d", i), "a_name": "beacon"}
	}
	fake := &fakeAPI{agents: raw}
	tl := testTools(fake, config.Config{MaxOutput: 1 << 20})
	ctx := context.Background()

	tests := []struct {
		name  string
		limit int
		want  int
	}{
		{"over max clamped", 9999, 500},
		{"zero uses default", 0, 50},
		{"negative uses default", -7, 50},
		{"within bounds", 3, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, out, err := tl.listAgents(ctx, nil, listAgentsInput{Limit: tt.limit})
			if err != nil {
				t.Fatalf("listAgents() error = %v", err)
			}
			if out.Count != tt.want || len(out.Agents) != tt.want {
				t.Errorf("limit %d returned count=%d len=%d, want %d", tt.limit, out.Count, len(out.Agents), tt.want)
			}
			if out.Total != 600 {
				t.Errorf("Total = %d, want 600 (matching agents before limit)", out.Total)
			}
			if !out.Truncated {
				t.Error("Truncated = false, want true when limit drops agents")
			}
			if out.NextOffset != tt.want {
				t.Errorf("NextOffset = %d, want %d", out.NextOffset, tt.want)
			}
			if !strings.Contains(out.Note, "… [truncated") ||
				!strings.Contains(out.Note, fmt.Sprintf("next offset: %d", tt.want)) {
				t.Errorf("Note = %q, want truncation marker and next offset %d", out.Note, tt.want)
			}
		})
	}

	t.Run("offset paginates without dropping silently", func(t *testing.T) {
		_, page1, err := tl.listAgents(ctx, nil, listAgentsInput{Limit: 3})
		if err != nil {
			t.Fatalf("listAgents(page1) error = %v", err)
		}
		_, page2, err := tl.listAgents(ctx, nil, listAgentsInput{Limit: 3, Offset: page1.NextOffset})
		if err != nil {
			t.Fatalf("listAgents(page2) error = %v", err)
		}
		if page1.Count != 3 || page2.Count != 3 || page2.Total != 600 {
			t.Fatalf("page1 count=%d page2 count=%d total=%d, want 3, 3, 600", page1.Count, page2.Count, page2.Total)
		}
		if got := []string{page1.Agents[0].ID, page1.Agents[2].ID, page2.Agents[0].ID, page2.Agents[2].ID}; strings.Join(got, ",") != "a000,a002,a003,a005" {
			t.Errorf("paged IDs = %v, want [a000 a002 a003 a005]", got)
		}
		if page2.NextOffset != 6 {
			t.Errorf("page2.NextOffset = %d, want 6", page2.NextOffset)
		}
	})
}

func TestGetAgentTasksSummaryAndLimits(t *testing.T) {
	longText := "BEGIN-" + strings.Repeat("A", 5000) + "-END"
	fake := &fakeAPI{tasks: []map[string]any{
		{
			"a_task_id":     "task-1",
			"a_task_type":   float64(1),
			"a_cmdline":     "shell whoami",
			"a_msg_type":    float64(2),
			"a_message":     "done",
			"a_text":        longText,
			"a_start_time":  float64(1000),
			"a_finish_time": float64(2000),
			"a_completed":   true,
		},
	}}
	tl := testTools(fake, config.Config{})
	ctx := context.Background()

	res, out, err := tl.getAgentTasks(ctx, nil, getAgentTasksInput{
		AgentID: " agent-1 ",
		Limit:   9999,
		Offset:  -5,
	})
	if err != nil {
		t.Fatalf("getAgentTasks() error = %v", err)
	}
	if fake.taskAgentID != "agent-1" {
		t.Errorf("API agent_id = %q, want trimmed agent-1", fake.taskAgentID)
	}
	if fake.taskLimit != 200 {
		t.Errorf("API limit = %d, want clamped 200", fake.taskLimit)
	}
	if fake.taskOffset != 0 {
		t.Errorf("API offset = %d, want normalized 0", fake.taskOffset)
	}
	if out.AgentID != "agent-1" || out.Count != 1 || len(out.Tasks) != 1 {
		t.Fatalf("out = %+v, want one task for agent-1", out)
	}
	task := out.Tasks[0]
	if task.TaskID != "task-1" || task.Type != 1 || task.CmdLine != "shell whoami" || task.MsgType != 2 ||
		task.Message != "done" || task.Start != 1000 || task.Finish != 2000 || !task.Completed {
		t.Errorf("task summary = %+v", task)
	}
	if task.Text == longText {
		t.Error("task text was not truncated")
	}
	if len(task.Text) > defaultTextLimit {
		t.Errorf("task text length = %d, want <= %d", len(task.Text), defaultTextLimit)
	}
	if !strings.Contains(task.Text, "… [truncated") || !strings.HasSuffix(task.Text, " bytes]") {
		t.Errorf("task text = %q, want visible truncation marker", task.Text)
	}
	if !strings.HasPrefix(task.Text, "BEGIN-") || strings.Contains(task.Text, "-END") {
		t.Errorf("task text prefix/suffix wrong: %q", task.Text)
	}
	text := resultText(t, res)
	if !strings.Contains(text, `"tasks"`) || !strings.Contains(text, "… [truncated") {
		t.Errorf("result text missing tasks or truncation marker: %q", text)
	}

	// Zero limit/offset fall back to defaults.
	if _, _, err := tl.getAgentTasks(ctx, nil, getAgentTasksInput{AgentID: "agent-1"}); err != nil {
		t.Fatalf("getAgentTasks(defaults) error = %v", err)
	}
	if fake.taskLimit != 25 || fake.taskOffset != 0 {
		t.Errorf("default limit=%d offset=%d, want 25 and 0", fake.taskLimit, fake.taskOffset)
	}

	callsBefore := fake.count("ListCompletedTasks")
	if _, _, err := tl.getAgentTasks(ctx, nil, getAgentTasksInput{AgentID: "   "}); err == nil || !strings.Contains(err.Error(), "agent_id") {
		t.Errorf("getAgentTasks(blank agent_id) error = %v, want agent_id error", err)
	}
	if fake.count("ListCompletedTasks") != callsBefore {
		t.Error("blank agent_id still called the API")
	}
}

func TestListListenersSummary(t *testing.T) {
	fake := &fakeAPI{listeners: []map[string]any{
		{
			"l_name":        "http1",
			"l_type":        "beacon_listener_http",
			"l_protocol":    "https",
			"l_bind_host":   "0.0.0.0",
			"l_bind_port":   "443",
			"l_agent_addr":  "https://c2.example",
			"l_status":      "Listen",
			"a_create_time": float64(1700000100),
			"l_data":        "ignored-config-blob",
		},
		{"l_name": "minimal"},
	}}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listListeners(context.Background(), nil, listInput{})
	if err != nil {
		t.Fatalf("listListeners() error = %v", err)
	}
	if fake.count("ListListeners") != 1 {
		t.Errorf("ListListeners calls = %d, want 1", fake.count("ListListeners"))
	}
	if out.Count != 2 || len(out.Listeners) != 2 {
		t.Fatalf("out = %+v, want two listeners", out)
	}
	l := out.Listeners[0]
	if l.Name != "http1" || l.Type != "beacon_listener_http" || l.Protocol != "https" ||
		l.Host != "0.0.0.0" || l.Port != "443" || l.AgentAddr != "https://c2.example" ||
		l.Status != "Listen" || l.Created != 1700000100 {
		t.Errorf("listener summary = %+v", l)
	}
	if out.Listeners[1].Name != "minimal" {
		t.Errorf("minimal listener = %+v", out.Listeners[1])
	}
	if out.Total != 2 || out.Truncated {
		t.Errorf("listener meta = %+v, want Total 2 and no truncation", out.ListMeta)
	}
	text := resultText(t, res)
	if strings.Contains(text, "ignored-config-blob") || strings.Contains(text, "l_name") {
		t.Errorf("text leaks raw listener fields: %q", text)
	}

	// offset skips leading items for every read-only list tool.
	_, page, err := tl.listListeners(context.Background(), nil, listInput{Offset: 1})
	if err != nil {
		t.Fatalf("listListeners(offset) error = %v", err)
	}
	if page.Count != 1 || len(page.Listeners) != 1 || page.Listeners[0].Name != "minimal" || page.Total != 2 {
		t.Errorf("offset page = %+v, want only minimal with Total 2", page)
	}
}

func TestListCredentialsMasking(t *testing.T) {
	const (
		password = "hunter2-secret"
		hashVal  = "deadbeefhash"
		tokenVal = "tok-123-secret"
	)
	fake := &fakeAPI{credentials: []map[string]any{
		{
			"c_creds_id":   "c1",
			"c_username":   "alice",
			"c_password":   password,
			"c_hash":       hashVal,
			"c_secret":     tokenVal,
			"c_realm":      "CORP",
			"c_type":       "plain",
			"c_tag":        "important",
			"c_storage":    "db",
			"c_agent_id":   "a1",
			"c_host":       "host1",
			"c_date":       float64(1234),
			"c_auth_token": tokenVal,
		},
		{"c_creds_id": "c2", "c_username": "bob", "c_password": ""},
	}}
	tl := testTools(fake, config.Config{})
	ctx := context.Background()

	res, out, err := tl.listCredentials(ctx, nil, listCredentialsInput{})
	if err != nil {
		t.Fatalf("listCredentials() error = %v", err)
	}
	if fake.count("ListCredentials") != 1 {
		t.Errorf("ListCredentials calls = %d, want 1", fake.count("ListCredentials"))
	}
	if out.Count != 2 || len(out.Credentials) != 2 {
		t.Fatalf("out = %+v, want two credentials", out)
	}
	c := out.Credentials[0]
	if c.ID != "c1" || c.Username != "alice" || c.Password != maskedValue || c.Realm != "CORP" ||
		c.Type != "plain" || c.Tag != "important" || c.Storage != "db" || c.AgentID != "a1" ||
		c.Host != "host1" || c.Date != 1234 {
		t.Errorf("credential summary = %+v", c)
	}
	if out.Credentials[1].Password != "" {
		t.Errorf("empty password = %q, want empty", out.Credentials[1].Password)
	}
	text := resultText(t, res)
	for _, secret := range []string{password, hashVal, tokenVal} {
		if strings.Contains(text, secret) {
			t.Errorf("default output leaks secret %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, maskedValue) {
		t.Errorf("default output missing mask marker: %s", text)
	}
	if fake.credentials[0]["c_password"] != password {
		t.Error("maskSecrets mutated the underlying API map")
	}

	res, out, err = tl.listCredentials(ctx, nil, listCredentialsInput{IncludeSecrets: true})
	if err != nil {
		t.Fatalf("listCredentials(include_secrets) error = %v", err)
	}
	if out.Credentials[0].Password != password {
		t.Errorf("include_secrets password = %q, want %q", out.Credentials[0].Password, password)
	}
	text = resultText(t, res)
	if !strings.Contains(text, password) {
		t.Error("include_secrets output missing password")
	}
	for _, secret := range []string{hashVal, tokenVal} {
		if strings.Contains(text, secret) {
			t.Errorf("include_secrets output leaks unmapped secret-bearing field %q", secret)
		}
	}
}

func TestListTargetsSummary(t *testing.T) {
	fake := &fakeAPI{targets: []map[string]any{
		{
			"t_target_id": "t1",
			"t_computer":  "host1",
			"t_domain":    "CORP",
			"t_address":   "10.0.0.10",
			"t_os":        float64(1),
			"t_os_desk":   "Windows 10",
			"t_tag":       "dc",
			"t_info":      "domain controller",
			"t_date":      float64(555),
			"t_alive":     true,
			"t_agents":    []any{"a1", "a2"},
		},
	}}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listTargets(context.Background(), nil, listInput{})
	if err != nil {
		t.Fatalf("listTargets() error = %v", err)
	}
	if fake.count("ListTargets") != 1 {
		t.Errorf("ListTargets calls = %d, want 1", fake.count("ListTargets"))
	}
	if out.Count != 1 || len(out.Targets) != 1 {
		t.Fatalf("out = %+v, want one target", out)
	}
	target := out.Targets[0]
	if target.ID != "t1" || target.Computer != "host1" || target.Domain != "CORP" ||
		target.Address != "10.0.0.10" || target.OS != "Windows 10" || target.Tag != "dc" ||
		!target.Alive || target.Info != "domain controller" || target.Date != 555 ||
		len(target.Agents) != 2 || target.Agents[0] != "a1" || target.Agents[1] != "a2" {
		t.Errorf("target summary = %+v", target)
	}
	if strings.Contains(resultText(t, res), "t_target_id") {
		t.Error("text leaks raw target key")
	}
}

func TestListTunnelsSummary(t *testing.T) {
	const authPass = "sockpass-secret"
	fake := &fakeAPI{tunnels: []map[string]any{
		{
			"p_tunnel_id": "p1",
			"p_agent_id":  "a1",
			"p_computer":  "host1",
			"p_username":  "alice",
			"p_type":      "socks5",
			"p_info":      "SOCKS5 127.0.0.1:1080",
			"p_interface": "127.0.0.1",
			"p_port":      "1080",
			"p_client":    "operator1",
			"p_fhost":     "10.0.0.2",
			"p_fport":     "445",
			"p_auth_user": "sockuser",
			"p_auth_pass": authPass,
		},
		{"p_tunnel_id": "p2", "p_status": "paused"},
	}}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listTunnels(context.Background(), nil, listInput{})
	if err != nil {
		t.Fatalf("listTunnels() error = %v", err)
	}
	if fake.count("ListTunnels") != 1 {
		t.Errorf("ListTunnels calls = %d, want 1", fake.count("ListTunnels"))
	}
	if out.Count != 2 || len(out.Tunnels) != 2 {
		t.Fatalf("out = %+v, want two tunnels", out)
	}
	tun := out.Tunnels[0]
	if tun.ID != "p1" || tun.AgentID != "a1" || tun.Computer != "host1" || tun.Username != "alice" ||
		tun.Type != "socks5" || tun.Info != "SOCKS5 127.0.0.1:1080" || tun.Status != "active" ||
		tun.Interface != "127.0.0.1" || tun.Port != "1080" || tun.Client != "operator1" ||
		tun.FHost != "10.0.0.2" || tun.FPort != "445" || tun.AuthUser != "sockuser" {
		t.Errorf("tunnel summary = %+v", tun)
	}
	if out.Tunnels[1].Status != "paused" {
		t.Errorf("explicit tunnel status = %q, want paused", out.Tunnels[1].Status)
	}
	if text := resultText(t, res); strings.Contains(text, authPass) {
		t.Errorf("tunnel output leaks auth password: %s", text)
	}
}

func TestListServicesSummary(t *testing.T) {
	const script = "print('very-secret-ax-script-content')"
	fake := &fakeAPI{services: []map[string]any{
		// Upstream ServiceInfo.AX holds the AX file contents, not a path.
		{"Name": "svc1", "AX": script},
		{"name": "svc2", "ax": "another-whole-script"},
	}}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listServices(context.Background(), nil, listInput{})
	if err != nil {
		t.Fatalf("listServices() error = %v", err)
	}
	if fake.count("ListServices") != 1 {
		t.Errorf("ListServices calls = %d, want 1", fake.count("ListServices"))
	}
	if out.Count != 2 || len(out.Services) != 2 || out.Total != 2 {
		t.Fatalf("out = %+v, want two services", out)
	}
	if out.Services[0].Name != "svc1" || out.Services[1].Name != "svc2" {
		t.Errorf("services = %+v", out.Services)
	}
	text := resultText(t, res)
	for _, secret := range []string{script, "very-secret-ax-script-content", "another-whole-script", `"AX"`, `"ax"`} {
		if strings.Contains(text, secret) {
			t.Errorf("services output leaks AX script content %q: %s", secret, text)
		}
	}
}

func TestListDownloadsSummary(t *testing.T) {
	fake := &fakeAPI{downloads: []map[string]any{
		{
			"d_file_id":     "f1",
			"d_agent_id":    "a1",
			"d_agent_name":  "beacon",
			"d_user":        "alice",
			"d_computer":    "host1",
			"d_remote_path": `C:\Users\alice\secret.txt`,
			"d_local_path":  "******",
			"d_total_size":  float64(1000),
			"d_recv_size":   float64(500),
			"d_date":        float64(999),
			"d_state":       float64(2),
			"d_content":     "aGVsbG8=",
		},
	}}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listDownloads(context.Background(), nil, listInput{})
	if err != nil {
		t.Fatalf("listDownloads() error = %v", err)
	}
	if fake.count("ListDownloads") != 1 {
		t.Errorf("ListDownloads calls = %d, want 1", fake.count("ListDownloads"))
	}
	if out.Count != 1 || len(out.Downloads) != 1 {
		t.Fatalf("out = %+v, want one download", out)
	}
	d := out.Downloads[0]
	if d.FileID != "f1" || d.AgentID != "a1" || d.AgentName != "beacon" || d.User != "alice" ||
		d.Computer != "host1" || d.RemotePath != `C:\Users\alice\secret.txt` ||
		d.TotalSize != 1000 || d.RecvSize != 500 || d.Date != 999 || d.State != 2 {
		t.Errorf("download summary = %+v", d)
	}
	text := resultText(t, res)
	if strings.Contains(text, "******") || strings.Contains(text, "aGVsbG8=") {
		t.Errorf("download output leaks local path or content: %s", text)
	}
}

func TestListScreenshotsSummary(t *testing.T) {
	fake := &fakeAPI{screenshots: []map[string]any{
		{
			"s_screen_id":  "s1",
			"s_user":       "alice",
			"s_computer":   "host1",
			"s_local_path": "******",
			"s_note":       "desktop",
			"s_date":       float64(777),
			"s_content":    "aGVsbG8=",
		},
	}}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listScreenshots(context.Background(), nil, listInput{})
	if err != nil {
		t.Fatalf("listScreenshots() error = %v", err)
	}
	if fake.count("ListScreenshots") != 1 {
		t.Errorf("ListScreenshots calls = %d, want 1", fake.count("ListScreenshots"))
	}
	if out.Count != 1 || len(out.Screenshots) != 1 {
		t.Fatalf("out = %+v, want one screenshot", out)
	}
	s := out.Screenshots[0]
	if s.ID != "s1" || s.User != "alice" || s.Computer != "host1" || s.Note != "desktop" || s.Date != 777 {
		t.Errorf("screenshot summary = %+v", s)
	}
	text := resultText(t, res)
	if strings.Contains(text, "aGVsbG8=") || strings.Contains(text, "******") {
		t.Errorf("screenshot output leaks content or local path: %s", text)
	}
}

func TestOutputCapTrimsItemsWithMarker(t *testing.T) {
	raw := make([]map[string]any, 30)
	for i := range raw {
		raw[i] = map[string]any{
			"a_id":          fmt.Sprintf("agent-%02d", i),
			"a_name":        fmt.Sprintf("beacon-%02d", i),
			"a_listener":    "http1",
			"a_computer":    fmt.Sprintf("host-%02d", i),
			"a_username":    "alice",
			"a_domain":      "CORP",
			"a_os_desc":     "Windows 10",
			"a_process":     "explorer.exe",
			"a_pid":         "1234",
			"a_external_ip": "10.0.0.5",
			"a_last_tick":   float64(1700000000),
			"a_mark":        "",
			"a_tags":        "t1,t2",
		}
	}
	fake := &fakeAPI{agents: raw}
	const maxOutput = 1024
	tl := testTools(fake, config.Config{MaxOutput: maxOutput})

	res, out, err := tl.listAgents(context.Background(), nil, listAgentsInput{Limit: 500})
	if err != nil {
		t.Fatalf("listAgents() error = %v", err)
	}
	if !out.Truncated {
		t.Fatal("out.Truncated = false, want true for oversized list")
	}
	if out.Total != 30 {
		t.Errorf("Total = %d, want 30", out.Total)
	}
	if out.Count >= 30 || len(out.Agents) == 0 {
		t.Fatalf("trimmed to %d items, want partial non-empty list", len(out.Agents))
	}
	if out.Count != len(out.Agents) {
		t.Errorf("Count=%d len(Agents)=%d, want equal", out.Count, len(out.Agents))
	}
	if out.NextOffset != out.Count {
		t.Errorf("NextOffset = %d, want %d (offset + count)", out.NextOffset, out.Count)
	}
	if !strings.Contains(out.Note, "… [truncated") || !strings.Contains(out.Note, "more items omitted") ||
		!strings.Contains(out.Note, fmt.Sprintf("next offset: %d", out.NextOffset)) {
		t.Errorf("out.Note = %q, want truncation marker, omission count and next offset", out.Note)
	}

	text := resultText(t, res)
	if len(text) > maxOutput {
		t.Errorf("text length = %d, want <= MaxOutput %d", len(text), maxOutput)
	}
	if !strings.Contains(text, "… [truncated") {
		t.Errorf("text missing truncation marker: %q", text)
	}
	if !json.Valid([]byte(text)) {
		t.Errorf("capped text is not valid JSON: %q", text)
	}

	// Items cut for size must remain retrievable by following next_offset.
	seen := make(map[string]bool)
	for _, a := range out.Agents {
		seen[a.ID] = true
	}
	offset := out.NextOffset
	pages := 1
	for offset != 0 {
		if pages > 100 {
			t.Fatalf("pagination did not converge after %d pages", pages)
		}
		_, page, err := tl.listAgents(context.Background(), nil, listAgentsInput{Limit: 500, Offset: offset})
		if err != nil {
			t.Fatalf("listAgents(offset=%d) error = %v", offset, err)
		}
		if page.Total != 30 {
			t.Errorf("page Total = %d, want 30", page.Total)
		}
		if len(page.Agents) == 0 {
			t.Fatal("reached an empty page before pagination completed")
		}
		for _, a := range page.Agents {
			if seen[a.ID] {
				t.Errorf("agent %s returned on multiple pages", a.ID)
			}
			seen[a.ID] = true
		}
		if page.NextOffset != 0 && page.NextOffset <= offset {
			t.Fatalf("NextOffset did not advance: %d -> %d", offset, page.NextOffset)
		}
		offset = page.NextOffset
		pages++
	}
	if len(seen) != 30 {
		t.Errorf("pagination retrieved %d unique agents, want 30", len(seen))
	}
	if !seen["agent-29"] {
		t.Error("last agent not retrievable via next_offset pagination")
	}
}

func TestGetAgentTasksPaginationHintWhenTrimmed(t *testing.T) {
	tasks := make([]map[string]any, 5)
	for i := range tasks {
		tasks[i] = map[string]any{
			"a_task_id":   fmt.Sprintf("task-%d", i),
			"a_text":      strings.Repeat("A", 400),
			"a_completed": true,
		}
	}
	fake := &fakeAPI{tasks: tasks}
	tl := testTools(fake, config.Config{MaxOutput: 1200})

	res, out, err := tl.getAgentTasks(context.Background(), nil, getAgentTasksInput{
		AgentID: "agent-1",
		Limit:   25,
		Offset:  10,
	})
	if err != nil {
		t.Fatalf("getAgentTasks() error = %v", err)
	}
	if fake.taskOffset != 10 {
		t.Errorf("API offset = %d, want 10", fake.taskOffset)
	}
	if !out.Truncated {
		t.Fatal("out.Truncated = false, want true for size-trimmed task output")
	}
	if out.Count == 0 || out.Count >= len(tasks) {
		t.Fatalf("returned %d tasks, want partial page", out.Count)
	}
	wantNext := 10 + out.Count
	if out.NextOffset != wantNext {
		t.Errorf("NextOffset = %d, want offset + count = %d (not offset + limit)", out.NextOffset, wantNext)
	}
	if !strings.Contains(out.Note, fmt.Sprintf("next offset: %d", wantNext)) {
		t.Errorf("Note = %q, want next offset %d", out.Note, wantNext)
	}
	text := resultText(t, res)
	if len(text) > 1200 {
		t.Errorf("text length = %d, want <= 1200", len(text))
	}
	if !strings.Contains(text, `"next_offset"`) || !strings.Contains(text, fmt.Sprintf(`"next_offset":%d`, wantNext)) {
		t.Errorf("task result text missing next_offset %d: %q", wantNext, text)
	}
}

func TestCapStringAndPerTextTruncation(t *testing.T) {
	t.Run("short string unchanged", func(t *testing.T) {
		if got := capString("short", 80); got != "short" {
			t.Errorf("capString(short) = %q", got)
		}
	})

	t.Run("long UTF-8 string keeps marker within limit", func(t *testing.T) {
		in := strings.Repeat("é", 100) // 200 bytes
		got := capString(in, 80)
		if len(got) > 80 {
			t.Errorf("len(capString) = %d, want <= 80", len(got))
		}
		if !utf8.ValidString(got) {
			t.Errorf("capString split a UTF-8 rune: %q", got)
		}
		if !strings.Contains(got, "… [truncated") || !strings.HasSuffix(got, " bytes]") {
			t.Errorf("capString = %q, want truncation marker", got)
		}
	})

	t.Run("per-text limit", func(t *testing.T) {
		f := newFormatter(config.Config{})
		got := f.text(strings.Repeat("x", 5000))
		if len(got) > defaultTextLimit {
			t.Errorf("len(text) = %d, want <= %d", len(got), defaultTextLimit)
		}
		if !strings.Contains(got, "… [truncated") {
			t.Errorf("text = %q, want truncation marker", got)
		}
	})
}

func TestReadToolErrorPropagation(t *testing.T) {
	t.Run("ErrAuth handler error", func(t *testing.T) {
		fake := &fakeAPI{err: fmt.Errorf("%w: invalid credentials", adaptix.ErrAuth)}
		tl := testTools(fake, config.Config{})
		res, out, err := tl.listAgents(context.Background(), nil, listAgentsInput{})
		if err == nil {
			t.Fatal("listAgents() error = nil, want ErrAuth")
		}
		if !errors.Is(err, adaptix.ErrAuth) {
			t.Errorf("error = %v, want ErrAuth", err)
		}
		if res != nil || out.Count != 0 {
			t.Errorf("error result should not include content: res=%v out=%+v", res, out)
		}
	})

	t.Run("ErrAPI handler error", func(t *testing.T) {
		fake := &fakeAPI{err: &adaptix.APIError{Message: "database is locked"}}
		tl := testTools(fake, config.Config{})
		_, _, err := tl.listCredentials(context.Background(), nil, listCredentialsInput{})
		if !errors.Is(err, adaptix.ErrAPI) {
			t.Fatalf("error = %v, want ErrAPI", err)
		}
		var apiErr *adaptix.APIError
		if !errors.As(err, &apiErr) || apiErr.Message != "database is locked" {
			t.Errorf("APIError = %#v, want message database is locked", apiErr)
		}
	})
}

func TestReadToolsThroughMCPSession(t *testing.T) {
	t.Run("successful call returns text and structured content", func(t *testing.T) {
		fake := &fakeAPI{agents: []map[string]any{
			{"a_id": "a1", "a_name": "beacon", "a_mark": ""},
		}}
		srv, err := New(fake, config.Config{}, "test")
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		session, ctx := connectClient(t, srv)

		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "adaptix_list_agents",
			Arguments: map[string]any{"limit": float64(10)},
		})
		if err != nil {
			t.Fatalf("CallTool() error = %v", err)
		}
		if res.IsError {
			t.Fatalf("CallTool() returned tool error: %s", resultText(t, res))
		}
		text := resultText(t, res)
		if !strings.Contains(text, `"a1"`) || !strings.Contains(text, `"agents"`) {
			t.Errorf("text = %q, want agent summary", text)
		}
		if res.StructuredContent == nil {
			t.Error("StructuredContent is nil, want structured output")
		}
	})

	t.Run("API error becomes MCP tool error", func(t *testing.T) {
		fake := &fakeAPI{err: fmt.Errorf("%w: token expired", adaptix.ErrAuth)}
		srv, err := New(fake, config.Config{}, "test")
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		session, ctx := connectClient(t, srv)

		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "adaptix_list_agents"})
		if err != nil {
			t.Fatalf("CallTool() protocol error = %v, want tool error result", err)
		}
		if !res.IsError {
			t.Fatalf("CallTool() IsError = false, want true; content: %s", resultText(t, res))
		}
		if text := resultText(t, res); !strings.Contains(text, "token expired") {
			t.Errorf("tool error text = %q, want underlying message", text)
		}
	})

	t.Run("missing required agent_id becomes MCP tool error", func(t *testing.T) {
		srv, err := New(&fakeAPI{}, config.Config{}, "test")
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		session, ctx := connectClient(t, srv)

		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "adaptix_get_agent_tasks"})
		if err != nil {
			if !strings.Contains(err.Error(), "agent_id") {
				t.Errorf("CallTool() error = %v, want mention of agent_id", err)
			}
			return
		}
		if !res.IsError {
			t.Fatalf("CallTool() IsError = false, want true; content: %s", resultText(t, res))
		}
		if text := resultText(t, res); !strings.Contains(text, "agent_id") {
			t.Errorf("tool error text = %q, want mention of agent_id", text)
		}
	})
}
