// Package mcpserver wires the Adaptix MCP tools onto an mcp.Server.
package mcpserver

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

// ImplementationName is the MCP server implementation name reported to hosts.
const ImplementationName = "adaptix-mcp"

// New builds the Adaptix MCP server. Tools are registered here as later
// issues add them; cfg controls configuration and read-only/allowlist gating.
// When version is empty it defaults to "dev".
func New(cfg config.Config, version string) *mcp.Server {
	if version == "" {
		version = "dev"
	}
	_ = cfg // used once tools are registered
	return mcp.NewServer(&mcp.Implementation{
		Name:        ImplementationName,
		Title:       "Adaptix MCP",
		Description: "MCP server for the AdaptixC2 teamserver REST API",
		Version:     version,
	}, nil)
}
