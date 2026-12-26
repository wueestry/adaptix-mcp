// Package mcpserver wires the Adaptix MCP tools onto an mcp.Server.
package mcpserver

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

// ImplementationName is the MCP server implementation name reported to hosts.
const ImplementationName = "adaptix-mcp"

// tools holds the shared dependencies used by tool handlers.
type tools struct {
	api API
	f   *formatter

	// commandTimeout is the default and maximum wait for run_command output
	// (ADAPTIX_COMMAND_TIMEOUT, hard-capped at 600s).
	commandTimeout time.Duration
	// pollInterval is how often run_command polls the completed-task list.
	// Injectable so tests can run fast.
	pollInterval time.Duration
}

func newTools(api API, cfg config.Config) *tools {
	commandTimeout := cfg.CommandTimeout
	if commandTimeout <= 0 {
		commandTimeout = config.DefaultCommandTimeout
	}
	return &tools{
		api:            api,
		f:              newFormatter(cfg),
		commandTimeout: commandTimeout,
		pollInterval:   defaultPollInterval,
	}
}

// gate applies ADAPTIX_TOOLS (exact-name allowlist) and ADAPTIX_READ_ONLY
// (only tools annotated ReadOnlyHint) to every registered tool.
type gate struct {
	readOnly bool
	allowed  map[string]bool // nil means all tools are allowed
	seen     map[string]bool // every known tool name offered for registration
}

func newGate(cfg config.Config) *gate {
	g := &gate{readOnly: cfg.ReadOnly, seen: make(map[string]bool)}
	if len(cfg.Tools) > 0 {
		g.allowed = make(map[string]bool, len(cfg.Tools))
		for _, name := range cfg.Tools {
			g.allowed[name] = true
		}
	}
	return g
}

// allows records the tool as known and reports whether it should be
// registered under the current allowlist and read-only mode.
func (g *gate) allows(tool *mcp.Tool) bool {
	g.seen[tool.Name] = true
	if g.allowed != nil && !g.allowed[tool.Name] {
		return false
	}
	if g.readOnly && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
		return false
	}
	return true
}

// validate reports allowlist entries that do not match any known tool.
func (g *gate) validate() error {
	if g.allowed == nil {
		return nil
	}
	var unknown []string
	for name := range g.allowed {
		if !g.seen[name] {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	valid := make([]string, 0, len(g.seen))
	for name := range g.seen {
		valid = append(valid, name)
	}
	sort.Strings(valid)
	return fmt.Errorf("unknown tool name(s) in ADAPTIX_TOOLS: %s (valid tools: %s)",
		strings.Join(unknown, ", "), strings.Join(valid, ", "))
}

// addTool registers a tool if the gate allows it.
func addTool[In, Out any](srv *mcp.Server, g *gate, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	if !g.allows(tool) {
		return
	}
	mcp.AddTool(srv, tool, handler)
}

func readOnlyAnnotations() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:   true,
		IdempotentHint: true,
	}
}

// New builds the Adaptix MCP server and registers every tool allowed by cfg.
// It returns an error when ADAPTIX_TOOLS names a tool that does not exist.
// When version is empty it defaults to "dev".
func New(api API, cfg config.Config, version string) (*mcp.Server, error) {
	if api == nil {
		return nil, fmt.Errorf("mcpserver: nil API")
	}
	if version == "" {
		version = "dev"
	}

	srv := mcp.NewServer(&mcp.Implementation{
		Name:        ImplementationName,
		Title:       "Adaptix MCP",
		Description: "MCP server for the AdaptixC2 teamserver REST API",
		Version:     version,
	}, nil)

	g := newGate(cfg)
	t := newTools(api, cfg)

	registerAgentTools(srv, g, t)
	registerCommandTools(srv, g, t)
	registerWorkspaceTools(srv, g, t)

	if err := g.validate(); err != nil {
		return nil, err
	}
	return srv, nil
}
