package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

type listenerConfigInput struct {
	Name   string `json:"name" jsonschema:"listener name"`
	Type   string `json:"type" jsonschema:"registered listener type/module name"`
	Config string `json:"config" jsonschema:"pass-through listener configuration string in the listener's server-defined syntax; not echoed in the result"`
}

type listenerControlInput struct {
	Name string `json:"name" jsonschema:"listener name"`
	Type string `json:"type" jsonschema:"registered listener type/module name"`
}

type listenerMutationOutput struct {
	Action string `json:"action"`
	Name   string `json:"name"`
	Type   string `json:"type"`
}

func normalizeListenerConfigInput(in listenerConfigInput) (adaptix.ListenerConfig, error) {
	name, err := requireMutationString(in.Name, "name")
	if err != nil {
		return adaptix.ListenerConfig{}, err
	}
	listenerType, err := requireMutationString(in.Type, "type")
	if err != nil {
		return adaptix.ListenerConfig{}, err
	}
	if strings.TrimSpace(in.Config) == "" {
		return adaptix.ListenerConfig{}, fmt.Errorf("config is required")
	}
	return adaptix.ListenerConfig{ListenerName: name, ConfigType: listenerType, Config: in.Config}, nil
}

func (t *tools) listenerCreate(ctx context.Context, _ *mcp.CallToolRequest, in listenerConfigInput) (*mcp.CallToolResult, listenerMutationOutput, error) {
	req, err := normalizeListenerConfigInput(in)
	if err != nil {
		return nil, listenerMutationOutput{}, err
	}
	if err := t.api.CreateListener(ctx, req); err != nil {
		return nil, listenerMutationOutput{}, err
	}
	out := listenerMutationOutput{Action: "created", Name: req.ListenerName, Type: req.ConfigType}
	return t.f.result(out), out, nil
}

func (t *tools) listenerEdit(ctx context.Context, _ *mcp.CallToolRequest, in listenerConfigInput) (*mcp.CallToolResult, listenerMutationOutput, error) {
	req, err := normalizeListenerConfigInput(in)
	if err != nil {
		return nil, listenerMutationOutput{}, err
	}
	if err := t.api.EditListener(ctx, req); err != nil {
		return nil, listenerMutationOutput{}, err
	}
	out := listenerMutationOutput{Action: "edited", Name: req.ListenerName, Type: req.ConfigType}
	return t.f.result(out), out, nil
}

func (t *tools) listenerControl(ctx context.Context, in listenerControlInput, action string, call func(context.Context, adaptix.ListenerControlRequest) error) (*mcp.CallToolResult, listenerMutationOutput, error) {
	name, err := requireMutationString(in.Name, "name")
	if err != nil {
		return nil, listenerMutationOutput{}, err
	}
	listenerType, err := requireMutationString(in.Type, "type")
	if err != nil {
		return nil, listenerMutationOutput{}, err
	}
	if err := call(ctx, adaptix.ListenerControlRequest{Name: name, Type: listenerType}); err != nil {
		return nil, listenerMutationOutput{}, err
	}
	out := listenerMutationOutput{Action: action, Name: name, Type: listenerType}
	return t.f.result(out), out, nil
}

func (t *tools) listenerStop(ctx context.Context, _ *mcp.CallToolRequest, in listenerControlInput) (*mcp.CallToolResult, listenerMutationOutput, error) {
	return t.listenerControl(ctx, in, "stopped", t.api.StopListener)
}

func (t *tools) listenerPause(ctx context.Context, _ *mcp.CallToolRequest, in listenerControlInput) (*mcp.CallToolResult, listenerMutationOutput, error) {
	return t.listenerControl(ctx, in, "paused", t.api.PauseListener)
}

func (t *tools) listenerResume(ctx context.Context, _ *mcp.CallToolRequest, in listenerControlInput) (*mcp.CallToolResult, listenerMutationOutput, error) {
	return t.listenerControl(ctx, in, "resumed", t.api.ResumeListener)
}

func registerListenerMutationTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_listener_create",
		Description: "Create and start a listener via POST /listener/create with {name, type, config}. Config is a " +
			"pass-through string in the listener's server-defined syntax and is not echoed in the result. Not read-only; additive.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.listenerCreate)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_listener_edit",
		Description: "Edit a listener's configuration via POST /listener/edit with {name, type, config}. Config is a " +
			"pass-through string in the listener's server-defined syntax and is not echoed in the result. Destructive: changes listener state.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.listenerEdit)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_listener_stop",
		Description: "Stop a listener via POST /listener/stop. Requires name and type. Destructive: stops the listener.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.listenerStop)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_listener_pause",
		Description: "Pause a listener via POST /listener/pause. Requires name and type. Destructive: interrupts the listener.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.listenerPause)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_listener_resume",
		Description: "Resume a paused listener via POST /listener/resume. Requires name and type. Not read-only; additive restart.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.listenerResume)
}
