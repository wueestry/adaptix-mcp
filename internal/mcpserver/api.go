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
}

var _ API = (*adaptix.Client)(nil)
