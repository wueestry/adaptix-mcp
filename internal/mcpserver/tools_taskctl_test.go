package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
)

func TestCancelDeleteTasksTools(t *testing.T) {
	t.Run("validation", func(t *testing.T) {
		fake := &fakeAPI{}
		tl := testTools(fake, config.Config{})
		ctx := context.Background()
		bad := []taskIDsInput{
			{AgentID: "  ", TaskIDs: []string{"t1"}},
			{AgentID: "agent-1", TaskIDs: nil},
			{AgentID: "agent-1", TaskIDs: []string{}},
			{AgentID: "agent-1", TaskIDs: []string{"t1", "  "}},
		}
		for _, in := range bad {
			if _, _, err := tl.cancelTasks(ctx, nil, in); err == nil {
				t.Errorf("cancelTasks(%+v) error = nil, want validation error", in)
			}
			if _, _, err := tl.deleteTasks(ctx, nil, in); err == nil {
				t.Errorf("deleteTasks(%+v) error = nil, want validation error", in)
			}
		}
		if len(fake.cancelCalls) != 0 || len(fake.deleteCalls) != 0 {
			t.Errorf("API called despite invalid input: cancel=%d delete=%d", len(fake.cancelCalls), len(fake.deleteCalls))
		}
	})

	t.Run("cancel and delete success", func(t *testing.T) {
		fake := &fakeAPI{}
		tl := testTools(fake, config.Config{})
		ctx := context.Background()

		res, out, err := tl.cancelTasks(ctx, nil, taskIDsInput{AgentID: " agent-1 ", TaskIDs: []string{" t1 ", "t2"}})
		if err != nil {
			t.Fatalf("cancelTasks() error = %v", err)
		}
		if out.AgentID != "agent-1" || out.Action != "canceled" || strings.Join(out.TaskIDs, ",") != "t1,t2" {
			t.Errorf("cancel output = %+v", out)
		}
		if len(fake.cancelCalls) != 1 || fake.cancelCalls[0].agentID != "agent-1" ||
			strings.Join(fake.cancelCalls[0].taskIDs, ",") != "t1,t2" {
			t.Errorf("cancel API calls = %+v", fake.cancelCalls)
		}
		if text := resultText(t, res); !strings.Contains(text, `"action":"canceled"`) || !strings.Contains(text, `"t1"`) {
			t.Errorf("cancel text = %q", text)
		}

		res, out, err = tl.deleteTasks(ctx, nil, taskIDsInput{AgentID: "agent-1", TaskIDs: []string{"t3"}})
		if err != nil {
			t.Fatalf("deleteTasks() error = %v", err)
		}
		if out.Action != "deleted" || strings.Join(out.TaskIDs, ",") != "t3" {
			t.Errorf("delete output = %+v", out)
		}
		if len(fake.deleteCalls) != 1 || fake.deleteCalls[0].agentID != "agent-1" ||
			strings.Join(fake.deleteCalls[0].taskIDs, ",") != "t3" {
			t.Errorf("delete API calls = %+v", fake.deleteCalls)
		}
		if text := resultText(t, res); !strings.Contains(text, `"action":"deleted"`) {
			t.Errorf("delete text = %q", text)
		}
	})

	t.Run("partial failures returned as errors", func(t *testing.T) {
		cancelMsg := "1. task t1 in process\n2. task t2 not found\n"
		fake := &fakeAPI{cancelErr: &adaptix.APIError{Message: cancelMsg}}
		tl := testTools(fake, config.Config{})
		res, out, err := tl.cancelTasks(context.Background(), nil, taskIDsInput{AgentID: "agent-1", TaskIDs: []string{"t1", "t2"}})
		if err == nil || !errors.Is(err, adaptix.ErrAPI) {
			t.Fatalf("cancelTasks() error = %v, want ErrAPI", err)
		}
		if res != nil || out.AgentID != "" || out.Action != "" || len(out.TaskIDs) != 0 {
			t.Errorf("error result should be empty: res=%v out=%+v", res, out)
		}
		for _, want := range []string{"task t1 in process", "task t2 not found"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("cancel error %q missing %q", err.Error(), want)
			}
		}

		// Delete partial failure surfaced as an MCP tool error through a real
		// scripted client session.
		deleteMsg := "1. task t3 in process\n2. task t4 not found\n"
		fakeDelete := &fakeAPI{deleteErr: &adaptix.APIError{Message: deleteMsg}}
		srv, err := New(fakeDelete, config.Config{}, "test")
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		session, ctx := connectClient(t, srv)
		callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "adaptix_delete_tasks",
			Arguments: map[string]any{
				"agent_id": "agent-1",
				"task_ids": []any{"t3", "t4"},
			},
		})
		if err != nil {
			t.Fatalf("CallTool() protocol error = %v, want tool error result", err)
		}
		if !callRes.IsError {
			t.Fatalf("CallTool() IsError = false, want true")
		}
		text := resultText(t, callRes)
		for _, want := range []string{"task t3 in process", "task t4 not found"} {
			if !strings.Contains(text, want) {
				t.Errorf("delete tool error %q missing %q", text, want)
			}
		}
	})
}

func TestGenerateAgentWritesFile(t *testing.T) {
	content := []byte{0x7f, 'E', 'L', 'F', 0x00, 0x02, 0x03, 0xff, 'S', 'E', 'C', 'R', 'E', 'T'}
	fake := &fakeAPI{generateResult: &adaptix.GeneratedAgent{Filename: "beacon_linux.bin", Content: content}}
	base := t.TempDir()
	outDir := filepath.Join(base, "out")
	tl := testTools(fake, config.Config{OutputDir: outDir})

	res, out, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
		AgentName:     " beacon ",
		ListenerNames: []string{" http1 ", "tcp1"},
		Config:        `{"some":"config"}`,
	})
	if err != nil {
		t.Fatalf("generateAgent() error = %v", err)
	}

	if len(fake.generateCalls) != 1 {
		t.Fatalf("generate API calls = %d, want 1", len(fake.generateCalls))
	}
	call := fake.generateCalls[0]
	if call.agentName != "beacon" || strings.Join(call.listenerNames, ",") != "http1,tcp1" || call.config != `{"some":"config"}` {
		t.Errorf("GenerateAgent call = %+v", call)
	}

	sum := sha256.Sum256(content)
	wantHash := hex.EncodeToString(sum[:])
	wantPath := filepath.Join(outDir, "beacon_linux.bin")
	if out.Filename != "beacon_linux.bin" || out.Size != len(content) || out.SHA256 != wantHash || out.Path != wantPath {
		t.Errorf("output = %+v, want path=%q size=%d sha256=%s", out, wantPath, len(content), wantHash)
	}

	gotBytes, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}
	if string(gotBytes) != string(content) {
		t.Errorf("file bytes = %v, want %v", gotBytes, content)
	}

	fileInfo, err := os.Stat(wantPath)
	if err != nil {
		t.Fatalf("stat generated file: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Errorf("file mode = %o, want 600", perm)
	}
	dirInfo, err := os.Stat(outDir)
	if err != nil {
		t.Fatalf("stat output dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("output dir mode = %o, want 700", perm)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("read output dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "beacon_linux.bin" {
		t.Errorf("output dir entries = %v, want only beacon_linux.bin (no leftover temp files)", entries)
	}

	text := resultText(t, res)
	for _, want := range []string{wantPath, wantHash, `"filename":"beacon_linux.bin"`} {
		if !strings.Contains(text, want) {
			t.Errorf("result text %q missing %q", text, want)
		}
	}
	b64 := base64.StdEncoding.EncodeToString(content)
	for _, leak := range []string{b64, string(content), "SECRET"} {
		if strings.Contains(text, leak) {
			t.Errorf("result text leaks binary payload %q: %s", leak, text)
		}
	}

	// Generating again replaces the existing file atomically with 0600 perms
	// even when the old file had looser permissions.
	if err := os.Chmod(wantPath, 0o644); err != nil {
		t.Fatal(err)
	}
	newContent := []byte("NEW-BINARY-CONTENT")
	fake.generateResult = &adaptix.GeneratedAgent{Filename: "beacon_linux.bin", Content: newContent}
	_, out2, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
		AgentName:     "beacon",
		ListenerNames: []string{"http1"},
	})
	if err != nil {
		t.Fatalf("second generateAgent() error = %v", err)
	}
	newSum := sha256.Sum256(newContent)
	if out2.SHA256 != hex.EncodeToString(newSum[:]) || out2.Size != len(newContent) {
		t.Errorf("second output = %+v", out2)
	}
	gotBytes, err = os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(newContent) {
		t.Errorf("file bytes after overwrite = %q, want %q", gotBytes, newContent)
	}
	fileInfo, err = os.Stat(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Errorf("file mode after overwrite = %o, want 600", perm)
	}
}

func TestGenerateAgentRejectsUnsafeFilenames(t *testing.T) {
	names := []string{
		"",
		"   ",
		".",
		"..",
		"../../evil",
		"/etc/passwd",
		`..\evil`,
		`sub\dir\agent.bin`,
		"sub/dir/agent.bin",
		"bad\x00name",
		"bad\nname",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			outDir := filepath.Join(base, "out")
			fake := &fakeAPI{generateResult: &adaptix.GeneratedAgent{Filename: name, Content: []byte("binary")}}
			tl := testTools(fake, config.Config{OutputDir: outDir})

			res, out, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
				AgentName:     "beacon",
				ListenerNames: []string{"http1"},
			})
			if err == nil || !strings.Contains(err.Error(), "unsafe generated agent filename") {
				t.Fatalf("generateAgent(%q) error = %v, want unsafe filename error", name, err)
			}
			if res != nil || out != (generateAgentOutput{}) {
				t.Errorf("unsafe filename returned result: res=%v out=%+v", res, out)
			}
			if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
				t.Errorf("output dir was created for unsafe filename %q (stat err=%v)", name, statErr)
			}
			if _, statErr := os.Stat(filepath.Join(base, "evil")); !os.IsNotExist(statErr) {
				t.Errorf("file escaped output dir for filename %q", name)
			}
		})
	}
}

func TestGenerateAgentErrors(t *testing.T) {
	t.Run("empty or missing agent content", func(t *testing.T) {
		for _, result := range []*adaptix.GeneratedAgent{
			nil,
			{Filename: "agent.bin", Content: nil},
			{Filename: "agent.bin", Content: []byte{}},
		} {
			outDir := filepath.Join(t.TempDir(), "out")
			fake := &fakeAPI{generateResult: result}
			tl := testTools(fake, config.Config{OutputDir: outDir})
			_, _, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
				AgentName:     "beacon",
				ListenerNames: []string{"http1"},
			})
			if err == nil || !strings.Contains(err.Error(), "empty agent binary") {
				t.Errorf("generateAgent(%+v) error = %v, want empty agent binary error", result, err)
			}
			if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
				t.Errorf("output dir created despite empty binary")
			}
		}
	})

	t.Run("API error propagates", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "out")
		fake := &fakeAPI{generateErr: &adaptix.APIError{Message: "agent builder not found"}}
		tl := testTools(fake, config.Config{OutputDir: outDir})
		_, _, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
			AgentName:     "beacon",
			ListenerNames: []string{"http1"},
		})
		if !errors.Is(err, adaptix.ErrAPI) || !strings.Contains(err.Error(), "agent builder not found") {
			t.Fatalf("error = %v, want ErrAPI with server message", err)
		}
		if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
			t.Errorf("output dir created on API error")
		}
	})

	t.Run("input validation before API call", func(t *testing.T) {
		bad := []generateAgentInput{
			{AgentName: "  ", ListenerNames: []string{"http1"}},
			{AgentName: "beacon"},
			{AgentName: "beacon", ListenerNames: []string{}},
			{AgentName: "beacon", ListenerNames: []string{"http1", "  "}},
		}
		for _, in := range bad {
			fake := &fakeAPI{}
			tl := testTools(fake, config.Config{OutputDir: filepath.Join(t.TempDir(), "out")})
			if _, _, err := tl.generateAgent(context.Background(), nil, in); err == nil {
				t.Errorf("generateAgent(%+v) error = nil, want validation error", in)
			}
			if len(fake.generateCalls) != 0 {
				t.Errorf("GenerateAgent API called for invalid input %+v", in)
			}
		}
	})
}

func TestNewToolsDefaultOutputDir(t *testing.T) {
	tl := newTools(&fakeAPI{}, config.Config{})
	if tl.outputDir != config.DefaultOutputDir {
		t.Errorf("default outputDir = %q, want %q", tl.outputDir, config.DefaultOutputDir)
	}
}
