package mcpserver

import (
	"context"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

// API is the subset of the Adaptix client used by the read-only MCP tools.
// Handlers depend on this interface so they can be tested without HTTP.
// *adaptix.Client is the production implementation.
type API interface {
	ListAgents(ctx context.Context) ([]map[string]any, error)
	ListCompletedTasks(ctx context.Context, agentID string, limit, offset int) ([]adaptix.TaskRecord, error)
	ExecuteCommand(ctx context.Context, payload adaptix.ExecuteCommandRequest) error
	CancelTasks(ctx context.Context, agentID string, taskIDs []string) error
	DeleteTasks(ctx context.Context, agentID string, taskIDs []string) error
	GenerateAgent(ctx context.Context, agentName string, listenerNames []string, config string) (*adaptix.GeneratedAgent, error)
	ListListeners(ctx context.Context) ([]map[string]any, error)
	ListCredentials(ctx context.Context) ([]map[string]any, error)
	ListTargets(ctx context.Context) ([]map[string]any, error)
	ListTunnels(ctx context.Context) ([]map[string]any, error)
	ListServices(ctx context.Context) ([]map[string]any, error)
	ListDownloads(ctx context.Context) ([]map[string]any, error)
	ListScreenshots(ctx context.Context) ([]map[string]any, error)

	CreateListener(ctx context.Context, req adaptix.ListenerConfig) error
	EditListener(ctx context.Context, req adaptix.ListenerConfig) error
	StopListener(ctx context.Context, req adaptix.ListenerControlRequest) error
	PauseListener(ctx context.Context, req adaptix.ListenerControlRequest) error
	ResumeListener(ctx context.Context, req adaptix.ListenerControlRequest) error

	AddCredentials(ctx context.Context, req adaptix.CredentialsAddRequest) error
	EditCredential(ctx context.Context, req adaptix.CredentialEditRequest) error
	RemoveCredentials(ctx context.Context, req adaptix.CredentialsRemoveRequest) error
	SetCredentialTags(ctx context.Context, req adaptix.CredentialsSetTagRequest) error

	AddTargets(ctx context.Context, req adaptix.TargetsAddRequest) error
	EditTarget(ctx context.Context, req adaptix.TargetEditRequest) error
	RemoveTargets(ctx context.Context, req adaptix.TargetsRemoveRequest) error
	SetTargetTags(ctx context.Context, req adaptix.TargetsSetTagRequest) error

	StartSocks4Tunnel(ctx context.Context, req adaptix.Socks4TunnelRequest) (string, error)
	StartSocks5Tunnel(ctx context.Context, req adaptix.Socks5TunnelRequest) (string, error)
	StartLocalPortForwardTunnel(ctx context.Context, req adaptix.LocalPortForwardRequest) (string, error)
	StartRemotePortForwardTunnel(ctx context.Context, req adaptix.RemotePortForwardRequest) (string, error)
	StopTunnel(ctx context.Context, req adaptix.TunnelStopRequest) error
	SetTunnelInfo(ctx context.Context, req adaptix.TunnelSetInfoRequest) error

	CallService(ctx context.Context, req adaptix.ServiceCallRequest) error
}

var _ API = (*adaptix.Client)(nil)
