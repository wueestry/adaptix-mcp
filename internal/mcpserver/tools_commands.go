package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
)

const (
	// maxCommandTimeout is the absolute ceiling for run_command waiting.
	maxCommandTimeout = 600 * time.Second

	// baselineTaskLimit is how many newest completed tasks are snapshotted
	// before dispatching, to avoid matching a pre-existing task.
	baselineTaskLimit = 5

	// pollTaskLimit is the number of newest completed tasks fetched per poll.
	pollTaskLimit = 25

	// defaultPollInterval is the default delay between completed-task polls.
	defaultPollInterval = 750 * time.Millisecond
)

type runCommandInput struct {
	AgentID    string         `json:"agent_id" jsonschema:"agent identifier to run the command on"`
	CmdLine    string         `json:"cmdline" jsonschema:"agent command line to execute, for example 'shell whoami'"`
	Args       map[string]any `json:"args,omitempty" jsonschema:"optional command arguments object; JSON-marshaled into the request data field (default {})"`
	Wait       *bool          `json:"wait,omitempty" jsonschema:"wait for the task to complete and return its output (default true); false returns right after dispatch"`
	TimeoutSec int            `json:"timeout_sec,omitempty" jsonschema:"maximum seconds to wait for output; defaults to ADAPTIX_COMMAND_TIMEOUT and is capped at the lower of ADAPTIX_COMMAND_TIMEOUT or 600 seconds"`
}

type runCommandOutput struct {
	TaskID    string `json:"task_id,omitempty"`
	Completed bool   `json:"completed"`
	TimedOut  bool   `json:"timed_out"`
	Message   string `json:"message,omitempty"`
	Output    string `json:"output,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// effectiveCommandTimeout resolves timeout_sec against the configured command
// timeout and the 600 second hard cap.
func (t *tools) effectiveCommandTimeout(requestedSec int) time.Duration {
	maxWait := t.commandTimeout
	if maxWait <= 0 {
		maxWait = config.DefaultCommandTimeout
	}
	if maxWait > maxCommandTimeout {
		maxWait = maxCommandTimeout
	}
	if requestedSec <= 0 {
		return maxWait
	}
	requested := time.Duration(requestedSec) * time.Second
	if requested > maxWait {
		return maxWait
	}
	return requested
}

// fitCommandOutput trims Output (then Message if necessary) so the compact
// JSON returned by formatter.result stays within MaxOutput without cutting
// the JSON mid-way. Output gets a visible truncation marker.
func (t *tools) fitCommandOutput(out *runCommandOutput) {
	if out.Output != "" {
		raw := out.Output
		limit := len(raw)
		for {
			b, err := json.Marshal(out)
			if err != nil || len(b) <= t.f.maxOutput {
				break
			}
			over := len(b) - t.f.maxOutput
			next := limit - over - 32
			if next < 1 {
				out.Output = ""
				break
			}
			limit = next
			out.Output = capString(raw, limit)
		}
	}

	if out.Message != "" {
		raw := out.Message
		limit := len(raw)
		for {
			b, err := json.Marshal(out)
			if err != nil || len(b) <= t.f.maxOutput {
				break
			}
			over := len(b) - t.f.maxOutput
			next := limit - over - 32
			if next < 1 {
				out.Message = ""
				break
			}
			limit = next
			out.Message = capString(raw, limit)
		}
	}
}

func (t *tools) runCommand(ctx context.Context, _ *mcp.CallToolRequest, in runCommandInput) (*mcp.CallToolResult, runCommandOutput, error) {
	agentID := strings.TrimSpace(in.AgentID)
	if agentID == "" {
		return nil, runCommandOutput{}, fmt.Errorf("agent_id is required")
	}
	cmdline := strings.TrimSpace(in.CmdLine)
	if cmdline == "" {
		return nil, runCommandOutput{}, fmt.Errorf("cmdline is required")
	}

	payload, err := adaptix.NewExecuteCommandRequest(agentID, cmdline, in.Args)
	if err != nil {
		return nil, runCommandOutput{}, err
	}

	wait := true
	if in.Wait != nil {
		wait = *in.Wait
	}
	timeout := t.effectiveCommandTimeout(in.TimeoutSec)

	// Serialize calls for the same agent+cmdline. Adaptix does not return a
	// task id at dispatch, so concurrent identical commands would otherwise
	// race to claim the same completed task.
	st := t.commands.state(commandKey(agentID, cmdline))
	if err := st.lock(ctx); err != nil {
		return nil, runCommandOutput{}, err
	}
	defer st.unlock()

	// Snapshot the newest completed task ids before dispatching so a
	// pre-existing task with the same command line is never mistaken for the
	// command we are about to send.
	baselineTasks, err := t.api.ListCompletedTasks(ctx, agentID, baselineTaskLimit, 0)
	if err != nil {
		return nil, runCommandOutput{}, err
	}
	baseline := make(map[string]bool, len(baselineTasks))
	for _, task := range baselineTasks {
		if task.TaskID != "" {
			baseline[task.TaskID] = true
		}
		if task.TaskID == "" || strings.TrimSpace(task.CmdLine) != cmdline {
			continue
		}
		// If an earlier call for this key stopped waiting (timeout,
		// cancellation, wait=false), its task may have completed by now.
		// Reconcile it here so it is not mistaken for our own result.
		if !st.seen[task.TaskID] {
			st.seen[task.TaskID] = true
			if st.orphans > 0 {
				st.orphans--
			}
		}
	}

	if err := t.api.ExecuteCommand(ctx, payload); err != nil {
		return nil, runCommandOutput{}, err
	}

	if !wait {
		// The dispatch is outstanding; a later call for this key must not
		// claim its result.
		st.orphans++
		out := runCommandOutput{
			Completed: false,
			TimedOut:  false,
			Message:   "command dispatched",
			Hint:      fmt.Sprintf("wait=false; call adaptix_get_agent_tasks with agent_id %q to retrieve output", agentID),
		}
		return t.f.result(out), out, nil
	}

	return t.waitForCommand(ctx, agentID, cmdline, timeout, baseline, st)
}

func (t *tools) waitForCommand(ctx context.Context, agentID, cmdline string, timeout time.Duration, baseline map[string]bool, st *commandKeyState) (*mcp.CallToolResult, runCommandOutput, error) {
	// Any return without claiming a task (timeout, cancellation, poll error)
	// leaves this dispatch outstanding as an orphan for future calls to skip.
	claimed := false
	defer func() {
		if !claimed {
			st.orphans++
		}
	}()

	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	interval := t.pollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	knownTaskID := ""

	timeoutResult := func() (*mcp.CallToolResult, runCommandOutput, error) {
		out := runCommandOutput{
			TaskID:    knownTaskID,
			Completed: false,
			TimedOut:  true,
			Message:   fmt.Sprintf("no matching completed task within %s", timeout),
			Hint: fmt.Sprintf("call adaptix_get_agent_tasks with agent_id %q to check for output later; "+
				"commands handled locally by the teamserver may never appear in the completed-task list", agentID),
		}
		t.fitCommandOutput(&out)
		return t.f.result(out), out, nil
	}

	for {
		tasks, err := t.api.ListCompletedTasks(pollCtx, agentID, pollTaskLimit, 0)
		if err != nil {
			if ctx.Err() == context.Canceled {
				return nil, runCommandOutput{}, ctx.Err()
			}
			if pollCtx.Err() != nil {
				return timeoutResult()
			}
			return nil, runCommandOutput{}, err
		}

		for _, task := range tasks {
			if task.TaskID == "" || baseline[task.TaskID] || st.seen[task.TaskID] {
				continue
			}
			if strings.TrimSpace(task.CmdLine) != cmdline {
				continue
			}
			if !task.Completed {
				knownTaskID = task.TaskID
				continue
			}
			if st.orphans > 0 {
				// This completion belongs to an earlier call for the same
				// key that stopped waiting (timeout, cancellation or
				// wait=false). Account for it and keep waiting for our task.
				st.seen[task.TaskID] = true
				st.orphans--
				continue
			}
			st.seen[task.TaskID] = true
			claimed = true
			out := runCommandOutput{
				TaskID:    task.TaskID,
				Completed: true,
				TimedOut:  false,
				Message:   task.Message,
				Output:    task.ClearText,
			}
			t.fitCommandOutput(&out)
			return t.f.result(out), out, nil
		}

		select {
		case <-pollCtx.Done():
			if ctx.Err() == context.Canceled {
				return nil, runCommandOutput{}, ctx.Err()
			}
			return timeoutResult()
		case <-ticker.C:
		}
	}
}

func registerCommandTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_run_command",
		Description: "Run a command on an Adaptix agent and optionally wait for its output. Dispatches via " +
			"POST /agent/command/execute (ui=false, wait_answer=true) with args JSON-marshaled into data. " +
			"When wait is true (default) it snapshots existing completed tasks, polls every 0.75s until a new " +
			"completed task with the same cmdline appears, and returns task_id, completed, timed_out, message " +
			"and output capped to the configured output limit. On timeout it returns timed_out=true with a hint " +
			"to call adaptix_get_agent_tasks; commands handled locally by an extender may never appear in the " +
			"completed-task list and will time out. wait=false returns after dispatch. Calls with the same " +
			"agent_id and cmdline are serialized so each dispatch claims its own completed task. Output is not " +
			"redacted and may include credentials dumped by the command. Runs code on a target: destructive action.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  false,
		},
	}, t.runCommand)
}

func boolPtr(v bool) *bool { return &v }
