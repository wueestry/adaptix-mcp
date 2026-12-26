package adaptix

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
)

// AgentTaskRequest is the body for POST /agent/task/cancel and
// POST /agent/task/delete (AgentTaskDelete in connector/tc_tasks.go).
type AgentTaskRequest struct {
	AgentID string   `json:"agent_id"`
	TaskIDs []string `json:"tasks_array"`
}

// GeneratedAgent is the decoded result of POST /agent/generate. Adaptix
// returns base64(filename):base64(content) in the envelope message; Content
// is the raw agent binary and must be written to disk rather than inlined in
// tool output.
type GeneratedAgent struct {
	Filename string
	Content  []byte
}

type generateAgentRequest struct {
	AgentName     string   `json:"agent"`
	ListenerNames []string `json:"listener_name"`
	Config        string   `json:"config"`
}

// CancelTasks asks the teamserver to cancel the given hosted tasks for an
// agent (POST /agent/task/cancel). Partial failures are reported by the
// server as an {"ok":false,"message":"1. ...\n2. ..."} envelope, which is
// returned as an *APIError preserving the numbered per-task messages.
func (c *Client) CancelTasks(ctx context.Context, agentID string, taskIDs []string) error {
	return c.taskAction(ctx, "/agent/task/cancel", agentID, taskIDs)
}

// DeleteTasks asks the teamserver to delete the given task records for an
// agent (POST /agent/task/delete). Partial failures surface like CancelTasks.
func (c *Client) DeleteTasks(ctx context.Context, agentID string, taskIDs []string) error {
	return c.taskAction(ctx, "/agent/task/delete", agentID, taskIDs)
}

func (c *Client) taskAction(ctx context.Context, path, agentID string, taskIDs []string) error {
	if strings.TrimSpace(agentID) == "" {
		return fmt.Errorf("adaptix: agent_id is required")
	}
	if len(taskIDs) == 0 {
		return fmt.Errorf("adaptix: at least one task id is required")
	}
	for _, id := range taskIDs {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("adaptix: task ids must not be empty")
		}
	}
	return c.do(ctx, http.MethodPost, path, AgentTaskRequest{AgentID: agentID, TaskIDs: taskIDs}, nil)
}

// GenerateAgent builds an agent binary via POST /agent/generate and decodes
// the {ok:true,message:"<base64 filename>:<base64 content>"} response. It
// rejects missing separators, invalid base64, empty filenames and empty
// binaries without echoing response data in errors.
func (c *Client) GenerateAgent(ctx context.Context, agentName string, listenerNames []string, config string) (*GeneratedAgent, error) {
	if strings.TrimSpace(agentName) == "" {
		return nil, fmt.Errorf("adaptix: agent name is required")
	}
	if len(listenerNames) == 0 {
		return nil, fmt.Errorf("adaptix: at least one listener name is required")
	}

	req := generateAgentRequest{
		AgentName:     agentName,
		ListenerNames: listenerNames,
		Config:        config,
	}
	var env Envelope
	if err := c.do(ctx, http.MethodPost, "/agent/generate", req, &env); err != nil {
		return nil, err
	}

	parts := strings.Split(env.Message, ":")
	if len(parts) != 2 {
		return nil, fmt.Errorf("adaptix: malformed agent generate response: expected <base64 filename>:<base64 content>")
	}
	filenameBytes, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("adaptix: malformed agent generate response: invalid base64 filename")
	}
	filename := string(filenameBytes)
	if strings.TrimSpace(filename) == "" {
		return nil, fmt.Errorf("adaptix: malformed agent generate response: empty filename")
	}
	content, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("adaptix: malformed agent generate response: invalid base64 content")
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("adaptix: malformed agent generate response: empty agent binary")
	}

	return &GeneratedAgent{Filename: filename, Content: content}, nil
}
