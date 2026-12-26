package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

type targetAddEntryInput struct {
	Computer string `json:"computer" jsonschema:"target computer name"`
	Domain   string `json:"domain,omitempty" jsonschema:"target domain or workgroup"`
	Address  string `json:"address" jsonschema:"target IP address or hostname"`
	OS       int    `json:"os,omitempty" jsonschema:"numeric OS code (Adaptix: 1 Windows, 2 Linux, 3 MacOS)"`
	OSDesk   string `json:"os_desk,omitempty" jsonschema:"OS display name, e.g. Windows, Linux, MacOS"`
	Tag      string `json:"tag,omitempty" jsonschema:"user-defined tag"`
	Info     string `json:"info,omitempty" jsonschema:"free-form target information"`
	Alive    bool   `json:"alive,omitempty" jsonschema:"whether the target is currently reachable/alive"`
}

type targetAddInput struct {
	Targets []targetAddEntryInput `json:"targets" jsonschema:"non-empty list of targets to add"`
}

type targetEditInput struct {
	TargetID string `json:"t_target_id" jsonschema:"target id to edit"`
	Computer string `json:"t_computer,omitempty" jsonschema:"target computer name (omitted fields are sent as empty/zero values)"`
	Domain   string `json:"t_domain,omitempty" jsonschema:"target domain or workgroup"`
	Address  string `json:"t_address,omitempty" jsonschema:"target IP address or hostname"`
	OS       int    `json:"t_os,omitempty" jsonschema:"numeric OS code"`
	OSDesk   string `json:"t_os_desk,omitempty" jsonschema:"OS display name"`
	Tag      string `json:"t_tag,omitempty" jsonschema:"user-defined tag"`
	Info     string `json:"t_info,omitempty" jsonschema:"free-form target information"`
	Alive    bool   `json:"t_alive,omitempty" jsonschema:"whether the target is alive"`
}

type targetRemoveInput struct {
	TargetIDArray []string `json:"target_id_array" jsonschema:"non-empty list of target ids to remove"`
}

type targetSetTagInput struct {
	IDArray []string `json:"id_array" jsonschema:"non-empty list of target ids to tag"`
	Tag     string   `json:"tag" jsonschema:"tag value to apply (empty clears the tag)"`
}

type targetAddOutput struct {
	Action string `json:"action"`
	Count  int    `json:"count"`
}

type targetEditOutput struct {
	Action   string `json:"action"`
	TargetID string `json:"target_id"`
}

type targetRemoveOutput struct {
	Action        string   `json:"action"`
	TargetIDArray []string `json:"target_id_array"`
}

type targetSetTagOutput struct {
	Action  string   `json:"action"`
	IDArray []string `json:"id_array"`
	Tag     string   `json:"tag"`
}

func (t *tools) targetAdd(ctx context.Context, _ *mcp.CallToolRequest, in targetAddInput) (*mcp.CallToolResult, targetAddOutput, error) {
	if len(in.Targets) == 0 {
		return nil, targetAddOutput{}, fmt.Errorf("targets must contain at least one entry")
	}
	entries := make([]adaptix.TargetAddEntry, 0, len(in.Targets))
	for i, target := range in.Targets {
		if strings.TrimSpace(target.Computer) == "" && strings.TrimSpace(target.Address) == "" {
			return nil, targetAddOutput{}, fmt.Errorf("targets[%d] must include computer or address", i)
		}
		entries = append(entries, adaptix.TargetAddEntry{
			Computer: target.Computer,
			Domain:   target.Domain,
			Address:  target.Address,
			OS:       target.OS,
			OSDesk:   target.OSDesk,
			Tag:      target.Tag,
			Info:     target.Info,
			Alive:    target.Alive,
		})
	}
	if err := t.api.AddTargets(ctx, adaptix.TargetsAddRequest{Targets: entries}); err != nil {
		return nil, targetAddOutput{}, err
	}
	out := targetAddOutput{Action: "added", Count: len(entries)}
	return t.f.result(out), out, nil
}

func (t *tools) targetEdit(ctx context.Context, _ *mcp.CallToolRequest, in targetEditInput) (*mcp.CallToolResult, targetEditOutput, error) {
	targetID, err := requireMutationString(in.TargetID, "t_target_id")
	if err != nil {
		return nil, targetEditOutput{}, err
	}
	req := adaptix.TargetEditRequest{
		TargetID: targetID,
		Computer: in.Computer,
		Domain:   in.Domain,
		Address:  in.Address,
		OS:       in.OS,
		OSDesk:   in.OSDesk,
		Tag:      in.Tag,
		Info:     in.Info,
		Alive:    in.Alive,
	}
	if err := t.api.EditTarget(ctx, req); err != nil {
		return nil, targetEditOutput{}, err
	}
	out := targetEditOutput{Action: "edited", TargetID: targetID}
	return t.f.result(out), out, nil
}

func (t *tools) targetRemove(ctx context.Context, _ *mcp.CallToolRequest, in targetRemoveInput) (*mcp.CallToolResult, targetRemoveOutput, error) {
	ids, err := normalizeMutationIDs(in.TargetIDArray, "target_id_array")
	if err != nil {
		return nil, targetRemoveOutput{}, err
	}
	if err := t.api.RemoveTargets(ctx, adaptix.TargetsRemoveRequest{TargetIDs: ids}); err != nil {
		return nil, targetRemoveOutput{}, err
	}
	out := targetRemoveOutput{Action: "removed", TargetIDArray: ids}
	return t.f.result(out), out, nil
}

func (t *tools) targetSetTag(ctx context.Context, _ *mcp.CallToolRequest, in targetSetTagInput) (*mcp.CallToolResult, targetSetTagOutput, error) {
	ids, err := normalizeMutationIDs(in.IDArray, "id_array")
	if err != nil {
		return nil, targetSetTagOutput{}, err
	}
	tag := strings.TrimSpace(in.Tag)
	if err := t.api.SetTargetTags(ctx, adaptix.TargetsSetTagRequest{TargetIDs: ids, Tag: tag}); err != nil {
		return nil, targetSetTagOutput{}, err
	}
	out := targetSetTagOutput{Action: "tag_set", IDArray: ids, Tag: tag}
	return t.f.result(out), out, nil
}

func registerTargetsMutationTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_target_add",
		Description: "Add one or more targets via POST /targets/add with {targets: [...]} entries containing computer, " +
			"domain, address, os, os_desk, tag, info and alive. Returns {action, count}. Not read-only; additive.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.targetAdd)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_target_edit",
		Description: "Edit a target via POST /targets/edit with {t_target_id, t_computer, t_domain, t_address, t_os, " +
			"t_os_desk, t_tag, t_info, t_alive}. The teamserver replaces the full record; omitted fields are sent as " +
			"empty/zero values. Destructive: overwrites target data.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.targetEdit)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_target_remove",
		Description: "Remove target records via POST /targets/remove with {target_id_array}. Returns the removed ids. Destructive: deletes targets.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.targetRemove)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_target_set_tag",
		Description: "Set the tag on target records via POST /targets/set/tag with {id_array, tag}. Not read-only; additive metadata update.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.targetSetTag)
}
