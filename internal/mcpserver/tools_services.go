package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

type serviceCallInput struct {
	Service string `json:"service" jsonschema:"registered teamserver service name"`
	Command string `json:"command" jsonschema:"service command/function name to invoke"`
	Args    string `json:"args,omitempty" jsonschema:"free-form argument string in the service's server-defined syntax, passed through unchanged (may be empty)"`
}

type serviceCallOutput struct {
	Service string `json:"service"`
	Command string `json:"command"`
	Status  string `json:"status"`
}

func (t *tools) serviceCall(ctx context.Context, _ *mcp.CallToolRequest, in serviceCallInput) (*mcp.CallToolResult, serviceCallOutput, error) {
	service, err := requireMutationString(in.Service, "service")
	if err != nil {
		return nil, serviceCallOutput{}, err
	}
	command, err := requireMutationString(in.Command, "command")
	if err != nil {
		return nil, serviceCallOutput{}, err
	}
	req := adaptix.ServiceCallRequest{Service: service, Command: command, Args: in.Args}
	if err := t.api.CallService(ctx, req); err != nil {
		return nil, serviceCallOutput{}, err
	}
	out := serviceCallOutput{Service: service, Command: command, Status: "dispatched"}
	return t.f.result(out), out, nil
}

func registerServiceTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_service_call",
		Description: "Invoke a registered teamserver service via POST /service/call with {service, command, args}. " +
			"Args is a free-form pass-through string in the service's server-defined syntax. The teamserver " +
			"dispatches the call asynchronously; success only confirms dispatch. Destructive: executes service logic.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.serviceCall)
}
