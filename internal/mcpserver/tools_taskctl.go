package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

type taskActionInput struct {
	AgentID string   `json:"agent_id" jsonschema:"agent identifier owning the tasks"`
	TaskIDs []string `json:"task_ids" jsonschema:"non-empty list of task identifiers to act on"`
}

type taskActionName string

const (
	taskActionCanceled taskActionName = "canceled"
	taskActionDeleted  taskActionName = "deleted"
)

type taskActionOutput struct {
	AgentID string         `json:"agent_id"`
	Action  taskActionName `json:"action"`
	TaskIDs []string       `json:"task_ids"`
}

// taskFailure is one per-task failure reported by the teamserver. TaskID is
// empty when the server's numbered error line could not be attributed to a
// requested task id.
type taskFailure struct {
	TaskID  string `json:"task_id,omitempty"`
	Message string `json:"message"`
}

// taskActionError is returned when the teamserver reports ok:false for a
// task action. It preserves the raw server message and adds the requested
// task ids, the failures attributed to task ids, and which requested tasks
// succeeded (or could not be attributed). It unwraps to the original
// *adaptix.APIError so errors.Is(err, adaptix.ErrAPI) and errors.As keep
// working.
type taskActionError struct {
	AgentID           string         `json:"agent_id"`
	Action            taskActionName `json:"action"`
	TaskIDs           []string       `json:"task_ids"`
	FailedTaskIDs     []string       `json:"failed_task_ids"`
	SucceededTaskIDs  []string       `json:"succeeded_task_ids"`
	UnresolvedTaskIDs []string       `json:"unresolved_task_ids"`
	Failures          []taskFailure  `json:"failures"`
	ServerMessage     string         `json:"server_message,omitempty"`
	Err               error          `json:"-"`
}

func (e *taskActionError) Error() string {
	b, err := json.Marshal(e)
	if err != nil {
		return e.Err.Error()
	}
	return string(b)
}

func (e *taskActionError) Unwrap() error { return e.Err }

var numberedFailurePattern = regexp.MustCompile(`(?m)^[ \t]*[0-9]+\.[ \t]*(.*)$`)

// parseTaskFailures splits the teamserver's numbered "1. ...\n2. ..." lines
// into individual failures while preserving unnumbered messages as a single
// failure.
func parseTaskFailures(message string) []taskFailure {
	matches := numberedFailurePattern.FindAllStringSubmatch(message, -1)
	if len(matches) == 0 {
		trimmed := strings.TrimSpace(message)
		if trimmed == "" {
			return []taskFailure{}
		}
		return []taskFailure{{Message: trimmed}}
	}
	failures := make([]taskFailure, 0, len(matches))
	for _, m := range matches {
		failures = append(failures, taskFailure{Message: strings.TrimSpace(m[1])})
	}
	return failures
}

// attributeTaskFailures maps server failure lines to requested task ids.
// Adaptix numbers failed entries sequentially rather than by tasks_array
// index, so mapping first uses task ids named in the error text. When every
// requested task failed (failure count == task count), the server preserves
// request order and remaining lines map positionally.
func attributeTaskFailures(failures []taskFailure, taskIDs []string) []taskFailure {
	used := make([]bool, len(taskIDs))
	assigned := make([]bool, len(failures))

	for i := range failures {
		candidate := -1
		for j, id := range taskIDs {
			if used[j] || !messageReferencesTaskID(failures[i].Message, id) {
				continue
			}
			if candidate == -1 {
				candidate = j
			} else {
				candidate = -2 // ambiguous
			}
		}
		if candidate >= 0 {
			failures[i].TaskID = taskIDs[candidate]
			used[candidate] = true
			assigned[i] = true
		}
	}

	if len(taskIDs) == 1 && len(failures) == 1 && !assigned[0] {
		failures[0].TaskID = taskIDs[0]
		used[0] = true
		assigned[0] = true
	}

	if len(failures) == len(taskIDs) {
		next := 0
		for i := range failures {
			if assigned[i] {
				continue
			}
			for next < len(taskIDs) && used[next] {
				next++
			}
			if next >= len(taskIDs) {
				break
			}
			failures[i].TaskID = taskIDs[next]
			used[next] = true
			assigned[i] = true
			next++
		}
	}

	return failures
}

func messageReferencesTaskID(message, id string) bool {
	if id == "" || len(id) > len(message) {
		return false
	}
	for offset := 0; offset <= len(message)-len(id); {
		j := strings.Index(message[offset:], id)
		if j < 0 {
			return false
		}
		start := offset + j
		end := start + len(id)
		beforeOK := start == 0 || !isTaskIDChar(message[start-1])
		afterOK := end == len(message) || !isTaskIDChar(message[end])
		if beforeOK && afterOK {
			return true
		}
		offset = start + 1
	}
	return false
}

func isTaskIDChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func newTaskActionError(agentID string, action taskActionName, taskIDs []string, err error) error {
	var apiErr *adaptix.APIError
	if !errors.As(err, &apiErr) || strings.TrimSpace(apiErr.Message) == "" {
		return err
	}

	failures := attributeTaskFailures(parseTaskFailures(apiErr.Message), taskIDs)
	failedSet := make(map[string]bool, len(failures))
	allAttributed := true
	for _, f := range failures {
		if f.TaskID == "" {
			allAttributed = false
			continue
		}
		failedSet[f.TaskID] = true
	}

	failedIDs := make([]string, 0, len(failures))
	succeededIDs := make([]string, 0, len(taskIDs))
	unresolvedIDs := make([]string, 0)
	seenFailed := make(map[string]bool, len(failures))
	seenUnresolved := make(map[string]bool)
	for _, id := range taskIDs {
		if failedSet[id] {
			if !seenFailed[id] {
				failedIDs = append(failedIDs, id)
				seenFailed[id] = true
			}
			continue
		}
		if allAttributed {
			succeededIDs = appendUnique(succeededIDs, id)
		} else if !seenUnresolved[id] {
			unresolvedIDs = append(unresolvedIDs, id)
			seenUnresolved[id] = true
		}
	}

	return &taskActionError{
		AgentID:           agentID,
		Action:            action,
		TaskIDs:           taskIDs,
		FailedTaskIDs:     failedIDs,
		SucceededTaskIDs:  succeededIDs,
		UnresolvedTaskIDs: unresolvedIDs,
		Failures:          failures,
		ServerMessage:     apiErr.Message,
		Err:               err,
	}
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

func normalizeTaskActionInput(in taskActionInput) (string, []string, error) {
	agentID := strings.TrimSpace(in.AgentID)
	if agentID == "" {
		return "", nil, fmt.Errorf("agent_id is required")
	}
	if len(in.TaskIDs) == 0 {
		return "", nil, fmt.Errorf("task_ids must contain at least one task id")
	}
	ids := make([]string, 0, len(in.TaskIDs))
	for i, id := range in.TaskIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return "", nil, fmt.Errorf("task_ids[%d] must not be empty", i)
		}
		ids = append(ids, id)
	}
	return agentID, ids, nil
}

func (t *tools) cancelTasks(ctx context.Context, _ *mcp.CallToolRequest, in taskActionInput) (*mcp.CallToolResult, taskActionOutput, error) {
	return t.performTaskAction(ctx, in, taskActionCanceled, t.api.CancelTasks)
}

func (t *tools) deleteTasks(ctx context.Context, _ *mcp.CallToolRequest, in taskActionInput) (*mcp.CallToolResult, taskActionOutput, error) {
	return t.performTaskAction(ctx, in, taskActionDeleted, t.api.DeleteTasks)
}

func (t *tools) performTaskAction(ctx context.Context, in taskActionInput, action taskActionName, call func(context.Context, string, []string) error) (*mcp.CallToolResult, taskActionOutput, error) {
	agentID, ids, err := normalizeTaskActionInput(in)
	if err != nil {
		return nil, taskActionOutput{}, err
	}
	// Partial per-task failures arrive as an *APIError with numbered
	// "1. ...\n2. ..." lines. Return a structured error that keeps each
	// failure and maps failures/successes to the requested task ids.
	if err := call(ctx, agentID, ids); err != nil {
		return nil, taskActionOutput{}, newTaskActionError(agentID, action, ids, err)
	}
	out := taskActionOutput{AgentID: agentID, Action: action, TaskIDs: ids}
	return t.f.result(out), out, nil
}

func registerTaskControlTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_cancel_tasks",
		Description: "Cancel one or more hosted tasks for an agent (POST /agent/task/cancel). Requires agent_id and " +
			"a non-empty task_ids array. Partial failures reported by the teamserver return as a tool error with " +
			"per-task failures and failed/succeeded/unresolved task ids. Destructive action: stops pending tasks on the target.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  false,
		},
	}, t.cancelTasks)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_delete_tasks",
		Description: "Delete one or more task records for an agent (POST /agent/task/delete). Requires agent_id " +
			"and a non-empty task_ids array. Running tasks are refused by the teamserver; partial failures " +
			"return as a tool error with per-task failures and failed/succeeded/unresolved task ids. Destructive action: removes task history.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  false,
		},
	}, t.deleteTasks)
}
