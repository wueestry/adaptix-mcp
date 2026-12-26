package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
)

func TestRunCommandImmediateCompletion(t *testing.T) {
	oldTask := adaptix.TaskRecord{TaskID: "old-task", CmdLine: "shell whoami", Message: "old", Completed: true}
	newTask := adaptix.TaskRecord{
		TaskID:    "new-task",
		CmdLine:   "shell whoami",
		Message:   "ok",
		ClearText: `nt authority\system`,
		Completed: true,
	}
	fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{
		{oldTask},          // baseline snapshot before dispatch
		{oldTask, newTask}, // first poll: old task skipped, new task matched
	}}
	tl := testTools(fake, config.Config{CommandTimeout: time.Second})
	tl.pollInterval = time.Millisecond

	res, out, err := tl.runCommand(context.Background(), nil, runCommandInput{
		AgentID: " agent-1 ",
		CmdLine: " shell whoami ",
		Args:    map[string]any{"command": "whoami"},
	})
	if err != nil {
		t.Fatalf("runCommand() error = %v", err)
	}
	if out.TaskID != "new-task" || !out.Completed || out.TimedOut || out.Message != "ok" || out.Output != `nt authority\system` {
		t.Errorf("output = %+v", out)
	}

	if len(fake.executeRequests) != 1 {
		t.Fatalf("execute requests = %d, want 1", len(fake.executeRequests))
	}
	payload := fake.executeRequests[0]
	if payload.AgentID != "agent-1" || payload.CmdLine != "shell whoami" || payload.UI || !payload.WaitAnswer ||
		payload.AxHookID != "" || payload.AxHandlerID != "" {
		t.Errorf("payload = %+v", payload)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(payload.Data), &args); err != nil || args["command"] != "whoami" {
		t.Errorf("payload.Data = %q (err=%v), want command=whoami object", payload.Data, err)
	}

	fake.mu.Lock()
	taskCalls := fake.taskCall
	fake.mu.Unlock()
	if taskCalls != 2 {
		t.Errorf("task list calls = %d, want 2 (baseline + immediate poll)", taskCalls)
	}

	text := resultText(t, res)
	if !json.Valid([]byte(text)) {
		t.Errorf("result text is not valid JSON: %q", text)
	}
	if !strings.Contains(text, `"task_id":"new-task"`) || !strings.Contains(text, "nt authority") {
		t.Errorf("result text = %q, want task id and output", text)
	}
	if strings.Contains(text, "a_task_id") || strings.Contains(text, "a_cmdline") {
		t.Errorf("result text leaks raw task JSON keys: %q", text)
	}
}

func TestRunCommandDelayedCompletion(t *testing.T) {
	newTask := adaptix.TaskRecord{
		TaskID:    "new-task",
		CmdLine:   "shell id",
		Message:   "done",
		ClearText: "uid=0(root)",
		Completed: true,
	}
	fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{
		{}, // baseline
		{}, // poll 1
		{}, // poll 2
		{newTask},
	}}
	tl := testTools(fake, config.Config{CommandTimeout: 2 * time.Second})
	tl.pollInterval = time.Millisecond

	res, out, err := tl.runCommand(context.Background(), nil, runCommandInput{
		AgentID: "agent-1",
		CmdLine: "shell id",
	})
	if err != nil {
		t.Fatalf("runCommand() error = %v", err)
	}
	if out.TaskID != "new-task" || !out.Completed || out.TimedOut || out.Output != "uid=0(root)" {
		t.Errorf("output = %+v", out)
	}

	fake.mu.Lock()
	taskCalls := fake.taskCall
	fake.mu.Unlock()
	if taskCalls != 4 {
		t.Errorf("task list calls = %d, want 4 (baseline + 3 polls)", taskCalls)
	}
	if text := resultText(t, res); !strings.Contains(text, `"completed":true`) {
		t.Errorf("result text = %q, want completed true", text)
	}
}

func TestRunCommandTimeout(t *testing.T) {
	// Pre-existing task with the same cmdline must not satisfy the run.
	oldTask := adaptix.TaskRecord{TaskID: "old-task", CmdLine: "shell id", Message: "old", Completed: true}
	fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{
		{oldTask},
		{oldTask},
	}}
	tl := testTools(fake, config.Config{CommandTimeout: 25 * time.Millisecond})
	tl.pollInterval = 2 * time.Millisecond

	start := time.Now()
	res, out, err := tl.runCommand(context.Background(), nil, runCommandInput{
		AgentID: "agent-1",
		CmdLine: "shell id",
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("runCommand() error = %v", err)
	}
	if !out.TimedOut || out.Completed || out.TaskID != "" {
		t.Errorf("output = %+v, want timed_out with no matched task", out)
	}
	if !strings.Contains(out.Hint, "adaptix_get_agent_tasks") || !strings.Contains(out.Hint, "agent-1") {
		t.Errorf("Hint = %q, want adaptix_get_agent_tasks hint with agent id", out.Hint)
	}
	if len(fake.executeRequests) != 1 {
		t.Errorf("execute requests = %d, want 1", len(fake.executeRequests))
	}
	fake.mu.Lock()
	taskCalls := fake.taskCall
	fake.mu.Unlock()
	if taskCalls <= 2 {
		t.Errorf("task list calls = %d, want baseline plus repeated polling", taskCalls)
	}
	if elapsed < 20*time.Millisecond {
		t.Errorf("returned after %s, want to wait roughly the configured 25ms timeout", elapsed)
	}
	if elapsed > 2*time.Second {
		t.Errorf("timeout took %s, want prompt return after deadline", elapsed)
	}

	text := resultText(t, res)
	if !strings.Contains(text, `"timed_out":true`) || !strings.Contains(text, "adaptix_get_agent_tasks") {
		t.Errorf("result text = %q, want timed_out true and hint", text)
	}
}

func TestEffectiveCommandTimeout(t *testing.T) {
	tests := []struct {
		name       string
		configured time.Duration
		requested  int
		want       time.Duration
	}{
		{"default config, no request", 120 * time.Second, 0, 120 * time.Second},
		{"default config, shorter request", 120 * time.Second, 30, 30 * time.Second},
		{"request capped at config value", 120 * time.Second, 600, 120 * time.Second},
		{"negative request uses default", 120 * time.Second, -5, 120 * time.Second},
		{"zero config falls back to default", 0, 0, 120 * time.Second},
		{"config above hard cap is capped at 600", time.Hour, 0, 600 * time.Second},
		{"request above hard cap is capped", time.Hour, 900, 600 * time.Second},
		{"request below hard cap with large config", time.Hour, 300, 300 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tl := &tools{commandTimeout: tt.configured}
			if got := tl.effectiveCommandTimeout(tt.requested); got != tt.want {
				t.Errorf("effectiveCommandTimeout(%d) with config %s = %s, want %s",
					tt.requested, tt.configured, got, tt.want)
			}
		})
	}
}

func TestRunCommandDispatchError(t *testing.T) {
	fake := &fakeAPI{
		taskSequence: [][]adaptix.TaskRecord{{}}, // baseline succeeds
		executeErr:   &adaptix.APIError{Message: "agent 'agent-1' is not active"},
	}
	tl := testTools(fake, config.Config{CommandTimeout: time.Second})

	res, out, err := tl.runCommand(context.Background(), nil, runCommandInput{
		AgentID: "agent-1",
		CmdLine: "shell whoami",
	})
	if err == nil {
		t.Fatal("runCommand() error = nil, want dispatch error")
	}
	if !errors.Is(err, adaptix.ErrAPI) {
		t.Errorf("error = %v, want ErrAPI", err)
	}
	var apiErr *adaptix.APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "agent 'agent-1' is not active" {
		t.Errorf("APIError = %#v, want server message", apiErr)
	}
	if res != nil || out != (runCommandOutput{}) {
		t.Errorf("error result should be empty: res=%v out=%+v", res, out)
	}
	fake.mu.Lock()
	taskCalls := fake.taskCall
	fake.mu.Unlock()
	if taskCalls != 1 {
		t.Errorf("task list calls = %d, want 1 (baseline only, no polling after failed dispatch)", taskCalls)
	}
}

func TestRunCommandBaselineError(t *testing.T) {
	fake := &fakeAPI{err: errors.New("teamserver unavailable")}
	tl := testTools(fake, config.Config{CommandTimeout: time.Second})

	_, _, err := tl.runCommand(context.Background(), nil, runCommandInput{
		AgentID: "agent-1",
		CmdLine: "shell whoami",
	})
	if err == nil || !strings.Contains(err.Error(), "teamserver unavailable") {
		t.Fatalf("runCommand() error = %v, want baseline error", err)
	}
	if len(fake.executeRequests) != 0 {
		t.Errorf("ExecuteCommand called %d times after baseline failure, want 0", len(fake.executeRequests))
	}
}

func TestRunCommandWaitFalse(t *testing.T) {
	fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}}}
	tl := testTools(fake, config.Config{CommandTimeout: time.Second})
	wait := false

	res, out, err := tl.runCommand(context.Background(), nil, runCommandInput{
		AgentID: "agent-1",
		CmdLine: "shell whoami",
		Wait:    &wait,
	})
	if err != nil {
		t.Fatalf("runCommand(wait=false) error = %v", err)
	}
	if out.Completed || out.TimedOut || out.TaskID != "" || out.Output != "" {
		t.Errorf("wait=false output = %+v, want dispatched without completion", out)
	}
	if !strings.Contains(out.Hint, "adaptix_get_agent_tasks") {
		t.Errorf("wait=false Hint = %q, want adaptix_get_agent_tasks guidance", out.Hint)
	}
	if len(fake.executeRequests) != 1 {
		t.Errorf("execute requests = %d, want 1", len(fake.executeRequests))
	}
	fake.mu.Lock()
	taskCalls := fake.taskCall
	fake.mu.Unlock()
	if taskCalls != 1 {
		t.Errorf("task list calls = %d, want 1 (baseline only, no polling)", taskCalls)
	}
	text := resultText(t, res)
	if !strings.Contains(text, `"completed":false`) || !strings.Contains(text, "adaptix_get_agent_tasks") {
		t.Errorf("result text = %q, want completed false and hint", text)
	}
}

func TestRunCommandArgsSerialization(t *testing.T) {
	completed := adaptix.TaskRecord{TaskID: "task-1", CmdLine: "shell id", ClearText: "ok", Completed: true}

	t.Run("omitted args send empty object", func(t *testing.T) {
		fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}, {completed}}}
		tl := testTools(fake, config.Config{CommandTimeout: time.Second})
		tl.pollInterval = time.Millisecond
		_, _, err := tl.runCommand(context.Background(), nil, runCommandInput{AgentID: "agent-1", CmdLine: "shell id"})
		if err != nil {
			t.Fatalf("runCommand() error = %v", err)
		}
		if len(fake.executeRequests) != 1 || fake.executeRequests[0].Data != "{}" {
			t.Errorf("payloads = %+v, want one with Data={}", fake.executeRequests)
		}
	})

	t.Run("args object is marshaled into data", func(t *testing.T) {
		fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}, {completed}}}
		tl := testTools(fake, config.Config{CommandTimeout: time.Second})
		tl.pollInterval = time.Millisecond
		_, _, err := tl.runCommand(context.Background(), nil, runCommandInput{
			AgentID: "agent-1",
			CmdLine: "shell id",
			Args:    map[string]any{"command": "whoami", "args": "/all"},
		})
		if err != nil {
			t.Fatalf("runCommand() error = %v", err)
		}
		if len(fake.executeRequests) != 1 {
			t.Fatalf("payloads = %+v, want one", fake.executeRequests)
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(fake.executeRequests[0].Data), &decoded); err != nil {
			t.Fatalf("Data is not JSON (%q): %v", fake.executeRequests[0].Data, err)
		}
		if decoded["command"] != "whoami" || decoded["args"] != "/all" {
			t.Errorf("decoded args = %#v", decoded)
		}
	})

	t.Run("unmarshalable args rejected before API calls", func(t *testing.T) {
		fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}}}
		tl := testTools(fake, config.Config{CommandTimeout: time.Second})
		res, _, err := tl.runCommand(context.Background(), nil, runCommandInput{
			AgentID: "agent-1",
			CmdLine: "shell id",
			Args:    map[string]any{"bad": make(chan int)},
		})
		if err == nil || !strings.Contains(err.Error(), "encode command args") {
			t.Fatalf("error = %v, want command args encoding error", err)
		}
		if res != nil {
			t.Errorf("res = %v, want nil on error", res)
		}
		if len(fake.executeRequests) != 0 || fake.count("ListCompletedTasks") != 0 {
			t.Errorf("API called despite invalid args: execute=%d list=%d",
				len(fake.executeRequests), fake.count("ListCompletedTasks"))
		}
	})

	t.Run("non-object args rejected via MCP schema", func(t *testing.T) {
		fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}}}
		srv, err := New(fake, config.Config{CommandTimeout: time.Second}, "test")
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		session, ctx := connectClient(t, srv)
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "adaptix_run_command",
			Arguments: map[string]any{
				"agent_id": "agent-1",
				"cmdline":  "shell id",
				"args":     "not-an-object",
			},
		})
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("CallTool() = %+v, want schema/tool error for non-object args", res)
		}
		if len(fake.executeRequests) != 0 {
			t.Errorf("ExecuteCommand called despite invalid args")
		}
	})
}

func TestRunCommandOutputTruncation(t *testing.T) {
	raw := "BEGIN-" + strings.Repeat("A", 5000) + "-END"
	task := adaptix.TaskRecord{
		TaskID:    "task-1",
		CmdLine:   "shell cat",
		Message:   "done",
		ClearText: raw,
		Completed: true,
	}
	fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}, {task}}}
	const maxOutput = 512
	tl := testTools(fake, config.Config{MaxOutput: maxOutput, CommandTimeout: time.Second})
	tl.pollInterval = time.Millisecond

	res, out, err := tl.runCommand(context.Background(), nil, runCommandInput{AgentID: "agent-1", CmdLine: "shell cat"})
	if err != nil {
		t.Fatalf("runCommand() error = %v", err)
	}
	if !out.Completed || out.TaskID != "task-1" {
		t.Fatalf("output = %+v, want completed task-1", out)
	}
	if out.Output == raw {
		t.Error("output was not truncated")
	}
	if len(out.Output) >= len(raw) {
		t.Errorf("len(out.Output) = %d, want < %d", len(out.Output), len(raw))
	}
	if !strings.Contains(out.Output, "… [truncated") {
		t.Errorf("out.Output = %q, want truncation marker", out.Output)
	}
	if strings.Contains(out.Output, "-END") {
		t.Errorf("out.Output still contains the tail of the raw output")
	}

	text := resultText(t, res)
	if len(text) > maxOutput {
		t.Errorf("text length = %d, want <= %d", len(text), maxOutput)
	}
	if !json.Valid([]byte(text)) {
		t.Errorf("capped result text is not valid JSON: %q", text)
	}
	if !strings.Contains(text, "… [truncated") || strings.Contains(text, "-END") {
		t.Errorf("result text truncation wrong: %q", text)
	}
}

func TestRunCommandContextCancellation(t *testing.T) {
	fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}}} // baseline, then empty polls
	tl := testTools(fake, config.Config{CommandTimeout: 10 * time.Second})
	tl.pollInterval = 2 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)

	start := time.Now()
	res, out, err := tl.runCommand(ctx, nil, runCommandInput{AgentID: "agent-1", CmdLine: "shell id"})
	elapsed := time.Since(start)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("runCommand() error = %v, want context.Canceled", err)
	}
	if res != nil || out != (runCommandOutput{}) {
		t.Errorf("cancelled run returned content: res=%v out=%+v", res, out)
	}
	if elapsed > 2*time.Second {
		t.Errorf("cancelled run took %s, want prompt return", elapsed)
	}
	if len(fake.executeRequests) != 1 {
		t.Errorf("execute requests = %d, want 1", len(fake.executeRequests))
	}
}

func TestRunCommandConcurrentSameCommandGetDistinctTasks(t *testing.T) {
	api := &liveCommandAPI{fakeAPI: &fakeAPI{}}
	tl := testTools(api, config.Config{CommandTimeout: time.Second})
	tl.pollInterval = time.Millisecond

	type callResult struct {
		out runCommandOutput
		err error
	}
	start := make(chan struct{})
	results := make(chan callResult, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, out, err := tl.runCommand(context.Background(), nil, runCommandInput{
				AgentID: "agent-1",
				CmdLine: "shell whoami",
			})
			results <- callResult{out: out, err: err}
		}()
	}
	close(start)

	seen := make(map[string]bool)
	for i := 0; i < 2; i++ {
		r := <-results
		if r.err != nil {
			t.Fatalf("concurrent runCommand error = %v", r.err)
		}
		if !r.out.Completed || r.out.TimedOut {
			t.Fatalf("concurrent output = %+v, want completed", r.out)
		}
		if r.out.TaskID == "" || seen[r.out.TaskID] {
			t.Fatalf("task %q was attributed to more than one call (outputs: %+v)", r.out.TaskID, r.out)
		}
		seen[r.out.TaskID] = true
		wantOutput := "output-" + strings.TrimPrefix(r.out.TaskID, "task-")
		if r.out.Output != wantOutput {
			t.Errorf("task %q returned output %q, want %q", r.out.TaskID, r.out.Output, wantOutput)
		}
	}
	if len(seen) != 2 {
		t.Errorf("distinct task ids = %d, want 2", len(seen))
	}
	if api.dispatchCount() != 2 {
		t.Errorf("dispatches = %d, want 2", api.dispatchCount())
	}
}

func TestRunCommandSkipsOrphanFromTimedOutCall(t *testing.T) {
	oldOrphan := adaptix.TaskRecord{
		TaskID:    "task-old-orphan",
		CmdLine:   "shell id",
		Message:   "old",
		ClearText: "old output",
		Completed: true,
	}
	newTask := adaptix.TaskRecord{
		TaskID:    "task-new",
		CmdLine:   "shell id",
		Message:   "new",
		ClearText: "new output",
		Completed: true,
	}

	var (
		mu    sync.Mutex
		phase int
		calls int
	)
	fake := &fakeAPI{}
	fake.tasksFunc = func(call int) []adaptix.TaskRecord {
		mu.Lock()
		defer mu.Unlock()
		if phase == 0 {
			return nil // timing-out call never sees a task
		}
		calls++
		switch calls {
		case 1: // retry baseline snapshot: orphan has not completed yet
			return nil
		case 2: // retry poll 1: the timed-out call's task completes first
			return []adaptix.TaskRecord{oldOrphan}
		default: // retry poll 2+: own task appears
			return []adaptix.TaskRecord{newTask, oldOrphan}
		}
	}

	tl := testTools(fake, config.Config{CommandTimeout: 20 * time.Millisecond})
	tl.pollInterval = time.Millisecond

	_, first, err := tl.runCommand(context.Background(), nil, runCommandInput{AgentID: "agent-1", CmdLine: "shell id"})
	if err != nil {
		t.Fatalf("first runCommand() error = %v", err)
	}
	if !first.TimedOut || first.TaskID != "" {
		t.Fatalf("first runCommand() = %+v, want timeout with no task", first)
	}

	mu.Lock()
	phase = 1
	calls = 0
	mu.Unlock()
	tl.commandTimeout = time.Second

	_, second, err := tl.runCommand(context.Background(), nil, runCommandInput{AgentID: "agent-1", CmdLine: "shell id"})
	if err != nil {
		t.Fatalf("retry runCommand() error = %v", err)
	}
	if !second.Completed || second.TaskID != "task-new" || second.Output != "new output" {
		t.Errorf("retry output = %+v, want task-new/new output (not the orphaned task-old-orphan)", second)
	}
}

// liveCommandAPI simulates an agent that completes each dispatched command
// immediately, making completed tasks visible newest-first.
type liveCommandAPI struct {
	*fakeAPI
	mu        sync.Mutex
	seq       int
	completed []adaptix.TaskRecord
}

func (a *liveCommandAPI) ExecuteCommand(_ context.Context, payload adaptix.ExecuteCommandRequest) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seq++
	task := adaptix.TaskRecord{
		TaskID:    fmt.Sprintf("task-%d", a.seq),
		CmdLine:   payload.CmdLine,
		Message:   "ok",
		ClearText: fmt.Sprintf("output-%d", a.seq),
		Completed: true,
	}
	a.completed = append([]adaptix.TaskRecord{task}, a.completed...)
	return nil
}

func (a *liveCommandAPI) ListCompletedTasks(_ context.Context, _ string, limit, offset int) ([]adaptix.TaskRecord, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if offset >= len(a.completed) {
		return nil, nil
	}
	end := offset + limit
	if end > len(a.completed) {
		end = len(a.completed)
	}
	return append([]adaptix.TaskRecord(nil), a.completed[offset:end]...), nil
}

func (a *liveCommandAPI) dispatchCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seq
}

func TestRunCommandThroughMCPSessionAndReadOnlyGate(t *testing.T) {
	newTask := adaptix.TaskRecord{TaskID: "new-task", CmdLine: "shell whoami", ClearText: "ok", Completed: true}

	t.Run("MCP call returns structured output", func(t *testing.T) {
		fake := &fakeAPI{taskSequence: [][]adaptix.TaskRecord{{}, {newTask}}}
		srv, err := New(fake, config.Config{CommandTimeout: time.Second}, "test")
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		session, ctx := connectClient(t, srv)

		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "adaptix_run_command",
			Arguments: map[string]any{
				"agent_id":    "agent-1",
				"cmdline":     "shell whoami",
				"timeout_sec": 5,
			},
		})
		if err != nil {
			t.Fatalf("CallTool() error = %v", err)
		}
		if res.IsError {
			t.Fatalf("CallTool() returned tool error: %s", resultText(t, res))
		}
		text := resultText(t, res)
		if !strings.Contains(text, `"task_id":"new-task"`) || !strings.Contains(text, `"completed":true`) {
			t.Errorf("result text = %q, want completed task output", text)
		}
		if res.StructuredContent == nil {
			t.Error("StructuredContent is nil, want structured run_command output")
		}
	})

	t.Run("ADAPTIX_READ_ONLY hides run_command", func(t *testing.T) {
		srv, err := New(&fakeAPI{}, config.Config{ReadOnly: true}, "test")
		if err != nil {
			t.Fatalf("New(read-only) error = %v", err)
		}
		session, ctx := connectClient(t, srv)
		got := listToolNames(t, session, ctx)
		for _, name := range got {
			if name == "adaptix_run_command" {
				t.Fatalf("read-only server exposes adaptix_run_command: %v", got)
			}
		}
		if strings.Join(got, ",") != strings.Join(wantReadToolNames, ",") {
			t.Errorf("read-only tools = %v, want %v", got, wantReadToolNames)
		}
	})
}
