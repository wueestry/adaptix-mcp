package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

type credentialAddEntryInput struct {
	Username string `json:"username" jsonschema:"username"`
	Password string `json:"password" jsonschema:"password or secret value; never echoed in results"`
	Realm    string `json:"realm,omitempty" jsonschema:"authentication realm or domain"`
	Type     string `json:"type,omitempty" jsonschema:"credential type label"`
	Tag      string `json:"tag,omitempty" jsonschema:"user-defined tag"`
	Storage  string `json:"storage,omitempty" jsonschema:"storage source label"`
	Host     string `json:"host,omitempty" jsonschema:"associated host"`
	AgentID  string `json:"agent_id,omitempty" jsonschema:"optional associated agent id"`
}

type credsAddInput struct {
	Creds []credentialAddEntryInput `json:"creds" jsonschema:"non-empty list of credentials to add"`
}

type credsEditInput struct {
	CredID   string `json:"cred_id" jsonschema:"credential id to edit"`
	Username string `json:"username,omitempty" jsonschema:"username (omitted fields are sent as empty strings)"`
	Password string `json:"password,omitempty" jsonschema:"password or secret value; never echoed in results"`
	Realm    string `json:"realm,omitempty" jsonschema:"authentication realm or domain"`
	Type     string `json:"type,omitempty" jsonschema:"credential type label"`
	Tag      string `json:"tag,omitempty" jsonschema:"user-defined tag"`
	Storage  string `json:"storage,omitempty" jsonschema:"storage source label"`
	Host     string `json:"host,omitempty" jsonschema:"associated host"`
}

type credsRemoveInput struct {
	CredIDArray []string `json:"cred_id_array" jsonschema:"non-empty list of credential ids to remove"`
}

type credsSetTagInput struct {
	IDArray []string `json:"id_array" jsonschema:"non-empty list of credential ids to tag"`
	Tag     string   `json:"tag" jsonschema:"tag value to apply (empty clears the tag)"`
}

type credsAddOutput struct {
	Action string `json:"action"`
	Count  int    `json:"count"`
}

type credsEditOutput struct {
	Action string `json:"action"`
	CredID string `json:"cred_id"`
}

type credsRemoveOutput struct {
	Action      string   `json:"action"`
	CredIDArray []string `json:"cred_id_array"`
}

type credsSetTagOutput struct {
	Action  string   `json:"action"`
	IDArray []string `json:"id_array"`
	Tag     string   `json:"tag"`
}

func (t *tools) credsAdd(ctx context.Context, _ *mcp.CallToolRequest, in credsAddInput) (*mcp.CallToolResult, credsAddOutput, error) {
	if len(in.Creds) == 0 {
		return nil, credsAddOutput{}, fmt.Errorf("creds must contain at least one entry")
	}
	entries := make([]adaptix.CredentialAddEntry, 0, len(in.Creds))
	for _, entry := range in.Creds {
		entries = append(entries, adaptix.CredentialAddEntry{
			Username: entry.Username,
			Password: entry.Password,
			Realm:    entry.Realm,
			Type:     entry.Type,
			Tag:      entry.Tag,
			Storage:  entry.Storage,
			Host:     entry.Host,
			AgentID:  entry.AgentID,
		})
	}
	if err := t.api.AddCredentials(ctx, adaptix.CredentialsAddRequest{Creds: entries}); err != nil {
		return nil, credsAddOutput{}, err
	}
	// Never echo credential entries or passwords back to the model.
	out := credsAddOutput{Action: "added", Count: len(entries)}
	return t.f.result(out), out, nil
}

func (t *tools) credsEdit(ctx context.Context, _ *mcp.CallToolRequest, in credsEditInput) (*mcp.CallToolResult, credsEditOutput, error) {
	credID, err := requireMutationString(in.CredID, "cred_id")
	if err != nil {
		return nil, credsEditOutput{}, err
	}
	req := adaptix.CredentialEditRequest{
		CredID:   credID,
		Username: in.Username,
		Password: in.Password,
		Realm:    in.Realm,
		Type:     in.Type,
		Tag:      in.Tag,
		Storage:  in.Storage,
		Host:     in.Host,
	}
	if err := t.api.EditCredential(ctx, req); err != nil {
		return nil, credsEditOutput{}, err
	}
	out := credsEditOutput{Action: "edited", CredID: credID}
	return t.f.result(out), out, nil
}

func (t *tools) credsRemove(ctx context.Context, _ *mcp.CallToolRequest, in credsRemoveInput) (*mcp.CallToolResult, credsRemoveOutput, error) {
	ids, err := normalizeMutationIDs(in.CredIDArray, "cred_id_array")
	if err != nil {
		return nil, credsRemoveOutput{}, err
	}
	if err := t.api.RemoveCredentials(ctx, adaptix.CredentialsRemoveRequest{CredIDs: ids}); err != nil {
		return nil, credsRemoveOutput{}, err
	}
	out := credsRemoveOutput{Action: "removed", CredIDArray: ids}
	return t.f.result(out), out, nil
}

func (t *tools) credsSetTag(ctx context.Context, _ *mcp.CallToolRequest, in credsSetTagInput) (*mcp.CallToolResult, credsSetTagOutput, error) {
	ids, err := normalizeMutationIDs(in.IDArray, "id_array")
	if err != nil {
		return nil, credsSetTagOutput{}, err
	}
	tag := strings.TrimSpace(in.Tag)
	if err := t.api.SetCredentialTags(ctx, adaptix.CredentialsSetTagRequest{IDs: ids, Tag: tag}); err != nil {
		return nil, credsSetTagOutput{}, err
	}
	out := credsSetTagOutput{Action: "tag_set", IDArray: ids, Tag: tag}
	return t.f.result(out), out, nil
}

func registerCredsMutationTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_creds_add",
		Description: "Add one or more credentials via POST /creds/add with {creds: [...]} entries containing username, " +
			"password, realm, type, tag, storage, host and optional agent_id. Returns only {action, count}; credential " +
			"values and passwords are never echoed. Not read-only; additive.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.credsAdd)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_creds_edit",
		Description: "Edit a credential record via POST /creds/edit with {cred_id, username, password, realm, type, tag, " +
			"storage, host}. The teamserver replaces the full record; omitted fields are sent as empty strings. " +
			"Passwords are never echoed. Destructive: overwrites credential data.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.credsEdit)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_creds_remove",
		Description: "Remove credential records via POST /creds/remove with {cred_id_array}. Returns the removed ids. Destructive: deletes credentials.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.credsRemove)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_creds_set_tag",
		Description: "Set the tag on credential records via POST /creds/set/tag with {id_array, tag}. Not read-only; additive metadata update.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.credsSetTag)
}
