package adaptix

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// ExecuteCommandRequest is the JSON body Adaptix's TcAgentCommandExecute
// handler expects (CommandData in connector/tc_agents.go). Data is a JSON
// string holding command-specific arguments, not a nested object.
type ExecuteCommandRequest struct {
	AgentID     string `json:"id"`
	UI          bool   `json:"ui"`
	CmdLine     string `json:"cmdline"`
	Data        string `json:"data"`
	AxHookID    string `json:"ax_hook_id"`
	AxHandlerID string `json:"ax_handler_id"`
	WaitAnswer  bool   `json:"wait_answer"`
}

// NewExecuteCommandRequest builds the dispatch payload used by
// adaptix_run_command: ui=false, wait_answer=true and empty ax hook/handler
// ids, with args marshaled into Data ("{}" when args is nil or empty).
func NewExecuteCommandRequest(agentID, cmdline string, args map[string]any) (ExecuteCommandRequest, error) {
	data := "{}"
	if len(args) > 0 {
		b, err := json.Marshal(args)
		if err != nil {
			return ExecuteCommandRequest{}, fmt.Errorf("adaptix: encode command args: %w", err)
		}
		data = string(b)
	}
	return ExecuteCommandRequest{
		AgentID:     agentID,
		UI:          false,
		CmdLine:     cmdline,
		Data:        data,
		AxHookID:    "",
		AxHandlerID: "",
		WaitAnswer:  true,
	}, nil
}

// ExecuteCommand dispatches an agent command via POST /agent/command/execute.
// Logical failures such as an unknown or inactive agent arrive as an
// *APIError (ok:false); success means the command was queued, not completed.
func (c *Client) ExecuteCommand(ctx context.Context, payload ExecuteCommandRequest) error {
	return c.do(ctx, http.MethodPost, "/agent/command/execute", payload, nil)
}
