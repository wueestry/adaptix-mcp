package mcpserver

import (
	"context"
	"errors"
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
		bad := []taskActionInput{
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

		res, out, err := tl.cancelTasks(ctx, nil, taskActionInput{AgentID: " agent-1 ", TaskIDs: []string{" t1 ", "t2"}})
		if err != nil {
			t.Fatalf("cancelTasks() error = %v", err)
		}
		if out.AgentID != "agent-1" || out.Action != taskActionCanceled || strings.Join(out.TaskIDs, ",") != "t1,t2" {
			t.Errorf("cancel output = %+v", out)
		}
		if len(fake.cancelCalls) != 1 || fake.cancelCalls[0].agentID != "agent-1" ||
			strings.Join(fake.cancelCalls[0].taskIDs, ",") != "t1,t2" {
			t.Errorf("cancel API calls = %+v", fake.cancelCalls)
		}
		if text := resultText(t, res); !strings.Contains(text, `"action":"canceled"`) || !strings.Contains(text, `"t1"`) {
			t.Errorf("cancel text = %q", text)
		}

		res, out, err = tl.deleteTasks(ctx, nil, taskActionInput{AgentID: "agent-1", TaskIDs: []string{"t3"}})
		if err != nil {
			t.Fatalf("deleteTasks() error = %v", err)
		}
		if out.Action != taskActionDeleted || strings.Join(out.TaskIDs, ",") != "t3" {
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

	t.Run("partial failures map to task ids", func(t *testing.T) {
		cancelMsg := "1. task t2 in process\n2. task t3 not found\n"
		fake := &fakeAPI{cancelErr: &adaptix.APIError{Message: cancelMsg}}
		tl := testTools(fake, config.Config{})
		res, out, err := tl.cancelTasks(context.Background(), nil, taskActionInput{AgentID: "agent-1", TaskIDs: []string{"t1", "t2", "t3"}})
		if err == nil || !errors.Is(err, adaptix.ErrAPI) {
			t.Fatalf("cancelTasks() error = %v, want ErrAPI", err)
		}
		var apiErr *adaptix.APIError
		if !errors.As(err, &apiErr) || apiErr.Message != cancelMsg {
			t.Errorf("errors.As(*APIError) = %#v, want original server message", apiErr)
		}
		if res != nil || out.AgentID != "" || out.Action != "" || len(out.TaskIDs) != 0 {
			t.Errorf("error result should be empty: res=%v out=%+v", res, out)
		}
		var actionErr *taskActionError
		if !errors.As(err, &actionErr) {
			t.Fatalf("error type = %T, want *taskActionError", err)
		}
		if got := strings.Join(actionErr.FailedTaskIDs, ","); got != "t2,t3" {
			t.Errorf("failed task ids = %q, want t2,t3", got)
		}
		if got := strings.Join(actionErr.SucceededTaskIDs, ","); got != "t1" {
			t.Errorf("succeeded task ids = %q, want t1", got)
		}
		if len(actionErr.UnresolvedTaskIDs) != 0 {
			t.Errorf("unresolved task ids = %v, want none", actionErr.UnresolvedTaskIDs)
		}
		if len(actionErr.Failures) != 2 || actionErr.Failures[0].TaskID != "t2" ||
			actionErr.Failures[0].Message != "task t2 in process" ||
			actionErr.Failures[1].TaskID != "t3" || actionErr.Failures[1].Message != "task t3 not found" {
			t.Errorf("failures = %+v", actionErr.Failures)
		}
		for _, want := range []string{"task t2 in process", "task t3 not found", `"failed_task_ids":["t2","t3"]`, `"succeeded_task_ids":["t1"]`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("cancel error %q missing %q", err.Error(), want)
			}
		}

		// Delete partial failure surfaced as an MCP tool error through a real
		// scripted client session.
		deleteMsg := "1. task t4 in process\n"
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
		for _, want := range []string{"task t4 in process", `"failed_task_ids":["t4"]`, `"succeeded_task_ids":["t3"]`} {
			if !strings.Contains(text, want) {
				t.Errorf("delete tool error %q missing %q", text, want)
			}
		}
	})

	t.Run("all failed generic errors map positionally", func(t *testing.T) {
		fake := &fakeAPI{cancelErr: &adaptix.APIError{Message: "1. agent agent-1 not found\n2. agent agent-1 not found\n"}}
		tl := testTools(fake, config.Config{})
		_, _, err := tl.cancelTasks(context.Background(), nil, taskActionInput{AgentID: "agent-1", TaskIDs: []string{"t1", "t2"}})
		var actionErr *taskActionError
		if !errors.As(err, &actionErr) {
			t.Fatalf("error = %v, want *taskActionError", err)
		}
		if got := strings.Join(actionErr.FailedTaskIDs, ","); got != "t1,t2" {
			t.Errorf("failed task ids = %q, want t1,t2", got)
		}
		if len(actionErr.SucceededTaskIDs) != 0 || len(actionErr.UnresolvedTaskIDs) != 0 {
			t.Errorf("succeeded=%v unresolved=%v, want both empty", actionErr.SucceededTaskIDs, actionErr.UnresolvedTaskIDs)
		}
	})

	t.Run("unattributed failure is reported as unresolved", func(t *testing.T) {
		fake := &fakeAPI{deleteErr: &adaptix.APIError{Message: "1. permission denied\n"}}
		tl := testTools(fake, config.Config{})
		_, _, err := tl.deleteTasks(context.Background(), nil, taskActionInput{AgentID: "agent-1", TaskIDs: []string{"t1", "t2"}})
		var actionErr *taskActionError
		if !errors.As(err, &actionErr) {
			t.Fatalf("error = %v, want *taskActionError", err)
		}
		if len(actionErr.FailedTaskIDs) != 0 || len(actionErr.SucceededTaskIDs) != 0 {
			t.Errorf("failed=%v succeeded=%v, want both empty", actionErr.FailedTaskIDs, actionErr.SucceededTaskIDs)
		}
		if got := strings.Join(actionErr.UnresolvedTaskIDs, ","); got != "t1,t2" {
			t.Errorf("unresolved task ids = %q, want t1,t2", got)
		}
		if len(actionErr.Failures) != 1 || actionErr.Failures[0].TaskID != "" || actionErr.Failures[0].Message != "permission denied" {
			t.Errorf("failures = %+v", actionErr.Failures)
		}
	})

	t.Run("task id matching respects boundaries", func(t *testing.T) {
		fake := &fakeAPI{deleteErr: &adaptix.APIError{Message: "1. task t10 in process\n"}}
		tl := testTools(fake, config.Config{})
		_, _, err := tl.deleteTasks(context.Background(), nil, taskActionInput{AgentID: "agent-1", TaskIDs: []string{"t1", "t10"}})
		var actionErr *taskActionError
		if !errors.As(err, &actionErr) {
			t.Fatalf("error = %v, want *taskActionError", err)
		}
		if got := strings.Join(actionErr.FailedTaskIDs, ","); got != "t10" {
			t.Errorf("failed task ids = %q, want t10", got)
		}
		if got := strings.Join(actionErr.SucceededTaskIDs, ","); got != "t1" {
			t.Errorf("succeeded task ids = %q, want t1", got)
		}
	})
}
