package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

type taskIDsInput struct {
	AgentID string   `json:"agent_id" jsonschema:"agent identifier owning the tasks"`
	TaskIDs []string `json:"task_ids" jsonschema:"non-empty list of task identifiers to act on"`
}

type taskActionOutput struct {
	AgentID string   `json:"agent_id"`
	Action  string   `json:"action"`
	TaskIDs []string `json:"task_ids"`
}

type generateAgentInput struct {
	AgentName     string   `json:"agent_name" jsonschema:"registered agent/builder name to generate"`
	ListenerNames []string `json:"listener_names" jsonschema:"non-empty list of listener names whose profiles are embedded in the agent"`
	Config        string   `json:"config,omitempty" jsonschema:"server-defined agent configuration string passed through unchanged (may be empty)"`
}

type generateAgentOutput struct {
	Path     string `json:"path"`
	Size     int    `json:"size"`
	SHA256   string `json:"sha256"`
	Filename string `json:"filename"`
}

func normalizeTaskIDs(agentID string, taskIDs []string) (string, []string, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return "", nil, fmt.Errorf("agent_id is required")
	}
	if len(taskIDs) == 0 {
		return "", nil, fmt.Errorf("task_ids must contain at least one task id")
	}
	ids := make([]string, 0, len(taskIDs))
	for i, id := range taskIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return "", nil, fmt.Errorf("task_ids[%d] must not be empty", i)
		}
		ids = append(ids, id)
	}
	return agentID, ids, nil
}

func (t *tools) cancelTasks(ctx context.Context, _ *mcp.CallToolRequest, in taskIDsInput) (*mcp.CallToolResult, taskActionOutput, error) {
	agentID, ids, err := normalizeTaskIDs(in.AgentID, in.TaskIDs)
	if err != nil {
		return nil, taskActionOutput{}, err
	}
	// Partial per-task failures arrive as an *APIError whose Message keeps
	// the teamserver's numbered "1. ...\n2. ..." lines; propagate unchanged.
	if err := t.api.CancelTasks(ctx, agentID, ids); err != nil {
		return nil, taskActionOutput{}, err
	}
	out := taskActionOutput{AgentID: agentID, Action: "canceled", TaskIDs: ids}
	return t.f.result(out), out, nil
}

func (t *tools) deleteTasks(ctx context.Context, _ *mcp.CallToolRequest, in taskIDsInput) (*mcp.CallToolResult, taskActionOutput, error) {
	agentID, ids, err := normalizeTaskIDs(in.AgentID, in.TaskIDs)
	if err != nil {
		return nil, taskActionOutput{}, err
	}
	if err := t.api.DeleteTasks(ctx, agentID, ids); err != nil {
		return nil, taskActionOutput{}, err
	}
	out := taskActionOutput{AgentID: agentID, Action: "deleted", TaskIDs: ids}
	return t.f.result(out), out, nil
}

// validateAgentFilename rejects anything that is not a plain base filename:
// empty names, "." / "..", path separators (Unix or Windows), NUL and other
// control characters.
func validateAgentFilename(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("unsafe generated agent filename: must not be empty")
	}
	if name == "." || name == ".." {
		return fmt.Errorf("unsafe generated agent filename %q", name)
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("unsafe generated agent filename %q: path separators are not allowed", name)
	}
	if strings.ContainsRune(name, 0) {
		return fmt.Errorf("unsafe generated agent filename: NUL byte is not allowed")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("unsafe generated agent filename: control characters are not allowed")
		}
	}
	if filepath.Base(name) != name {
		return fmt.Errorf("unsafe generated agent filename %q", name)
	}
	return nil
}

func (t *tools) generateAgent(ctx context.Context, _ *mcp.CallToolRequest, in generateAgentInput) (*mcp.CallToolResult, generateAgentOutput, error) {
	agentName := strings.TrimSpace(in.AgentName)
	if agentName == "" {
		return nil, generateAgentOutput{}, fmt.Errorf("agent_name is required")
	}
	if len(in.ListenerNames) == 0 {
		return nil, generateAgentOutput{}, fmt.Errorf("listener_names must contain at least one listener name")
	}
	listeners := make([]string, 0, len(in.ListenerNames))
	for i, name := range in.ListenerNames {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, generateAgentOutput{}, fmt.Errorf("listener_names[%d] must not be empty", i)
		}
		listeners = append(listeners, name)
	}

	agent, err := t.api.GenerateAgent(ctx, agentName, listeners, in.Config)
	if err != nil {
		return nil, generateAgentOutput{}, err
	}
	if agent == nil || len(agent.Content) == 0 {
		return nil, generateAgentOutput{}, fmt.Errorf("teamserver returned an empty agent binary")
	}
	if err := validateAgentFilename(agent.Filename); err != nil {
		return nil, generateAgentOutput{}, err
	}

	outDir := t.outputDir
	if strings.TrimSpace(outDir) == "" {
		outDir = config.DefaultOutputDir
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, generateAgentOutput{}, fmt.Errorf("create output directory: %w", err)
	}
	finalPath := filepath.Join(outDir, agent.Filename)

	// Write to a same-directory temp file (0600) and rename into place so a
	// partial write never leaves a corrupt agent binary and existing files are
	// replaced atomically with restrictive permissions.
	tmp, err := os.CreateTemp(outDir, ".adaptix-agent-*")
	if err != nil {
		return nil, generateAgentOutput{}, fmt.Errorf("create temporary agent file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return nil, generateAgentOutput{}, fmt.Errorf("set agent file permissions: %w", err)
	}
	if _, err := tmp.Write(agent.Content); err != nil {
		_ = tmp.Close()
		return nil, generateAgentOutput{}, fmt.Errorf("write agent file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, generateAgentOutput{}, fmt.Errorf("close agent file: %w", err)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return nil, generateAgentOutput{}, fmt.Errorf("save agent file: %w", err)
	}
	cleanup = false

	sum := sha256.Sum256(agent.Content)
	out := generateAgentOutput{
		Path:     finalPath,
		Size:     len(agent.Content),
		SHA256:   hex.EncodeToString(sum[:]),
		Filename: agent.Filename,
	}
	return t.f.result(out), out, nil
}

func registerTaskControlTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_cancel_tasks",
		Description: "Cancel one or more hosted tasks for an agent (POST /agent/task/cancel). Requires agent_id and " +
			"a non-empty task_ids array. Partial failures reported by the teamserver return as a tool error " +
			"with the numbered per-task messages. Destructive action: stops pending tasks on the target.",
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
			"return as a tool error with the numbered per-task messages. Destructive action: removes task history.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  false,
		},
	}, t.deleteTasks)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_generate_agent",
		Description: "Generate an agent binary via POST /agent/generate. Writes the decoded binary to " +
			"ADAPTIX_OUTPUT_DIR (created 0700 if missing) as a 0600 file named with the validated server filename " +
			"and returns {path, size, sha256, filename}; binary bytes are never included in the result. Requires " +
			"agent_name and a non-empty listener_names array; config is passed through unchanged. Not read-only; " +
			"additive (does not modify existing Adaptix server state).",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  false,
		},
	}, t.generateAgent)
}
