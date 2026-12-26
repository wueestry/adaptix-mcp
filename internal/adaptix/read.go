package adaptix

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// The read methods below decode responses into []map[string]any instead of
// fixed structs. Adaptix's list payloads contain data produced by extenders
// and database rows whose field sets may vary between versions; key-based
// summary helpers in the MCP layer tolerate missing or extra keys without
// breaking JSON decoding here.

// ListAgents returns the teamserver's current agents (GET /agent/list).
func (c *Client) ListAgents(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/agent/list")
}

// ListListeners returns configured listeners (GET /listener/list).
func (c *Client) ListListeners(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/listener/list")
}

// ListCredentials returns stored credentials (GET /creds/list).
func (c *Client) ListCredentials(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/creds/list")
}

// ListTargets returns stored targets (GET /targets/list).
func (c *Client) ListTargets(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/targets/list")
}

// ListTunnels returns active tunnels (GET /tunnel/list).
func (c *Client) ListTunnels(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/tunnel/list")
}

// ListServices returns registered services (GET /service/list).
func (c *Client) ListServices(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/service/list")
}

// ListDownloads returns download metadata (GET /download/list).
func (c *Client) ListDownloads(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/download/list")
}

// ListScreenshots returns screenshot metadata (GET /screen/list).
func (c *Client) ListScreenshots(ctx context.Context) ([]map[string]any, error) {
	return c.list(ctx, "/screen/list")
}

// ListCompletedTasks returns completed task records for an agent, newest
// first (GET /agent/task/list?agent_id=&limit=&offset=). Each record includes
// the task command line, message, output text and timestamps.
func (c *Client) ListCompletedTasks(ctx context.Context, agentID string, limit, offset int) ([]map[string]any, error) {
	if strings.TrimSpace(agentID) == "" {
		return nil, fmt.Errorf("adaptix: agent_id is required")
	}
	query := url.Values{}
	query.Set("agent_id", agentID)
	query.Set("limit", strconv.Itoa(limit))
	query.Set("offset", strconv.Itoa(offset))
	return c.list(ctx, "/agent/task/list?"+query.Encode())
}

func (c *Client) list(ctx context.Context, path string) ([]map[string]any, error) {
	var out []map[string]any
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
