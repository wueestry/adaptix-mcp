// Package mcpserver wires the Adaptix MCP tools onto an mcp.Server.
package mcpserver

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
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

	// outputDir is where adaptix_generate_agent writes generated binaries.
	outputDir string

	// commands tracks per agent+cmdline state used to serialize identical
	// run_command calls and prevent two calls from claiming the same task.
	commands *commandTracker
}

// commandTracker holds per-key coordination state. Adaptix's dispatch
// endpoint does not return a task id, so attribution relies on serializing
// identical agent+cmdline calls and tracking completed tasks already seen or
// left orphaned by earlier calls (timeout, cancellation, wait=false).
type commandTracker struct {
	mu   sync.Mutex
	keys map[string]*commandKeyState
}

type commandKeyState struct {
	// gate is a one-slot semaphore serializing run_command calls for one
	// agent+cmdline. A channel is used so waiting calls honor ctx deadlines.
	gate chan struct{}
	// seen holds task IDs already claimed by a call or reconciled as orphans.
	seen map[string]bool
	// orphans counts dispatched commands whose results were never claimed
	// (timeout, cancellation, wait=false) and may still complete later.
	orphans int
}

func newCommandTracker() *commandTracker {
	return &commandTracker{keys: make(map[string]*commandKeyState)}
}

func (tr *commandTracker) state(key string) *commandKeyState {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	st := tr.keys[key]
	if st == nil {
		st = &commandKeyState{
			gate: make(chan struct{}, 1),
			seen: make(map[string]bool),
		}
		tr.keys[key] = st
	}
	return st
}

func (st *commandKeyState) lock(ctx context.Context) error {
	select {
	case st.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		<-st.gate
		return err
	}
	return nil
}

func (st *commandKeyState) unlock() { <-st.gate }

func commandKey(agentID, cmdline string) string {
	return agentID + "\x00" + cmdline
}

func newTools(api API, cfg config.Config) *tools {
	commandTimeout := cfg.CommandTimeout
	if commandTimeout <= 0 {
		commandTimeout = config.DefaultCommandTimeout
	}
	outputDir := cfg.OutputDir
	if strings.TrimSpace(outputDir) == "" {
		outputDir = config.DefaultOutputDir
	}
	return &tools{
		api:            api,
		f:              newFormatter(cfg),
		commandTimeout: commandTimeout,
		pollInterval:   defaultPollInterval,
		outputDir:      outputDir,
		commands:       newCommandTracker(),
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
	registerTaskControlTools(srv, g, t)
	registerGenerateAgentTool(srv, g, t)
	registerWorkspaceTools(srv, g, t)
	registerListenerMutationTools(srv, g, t)
	registerCredsMutationTools(srv, g, t)
	registerTargetsMutationTools(srv, g, t)
	registerTunnelMutationTools(srv, g, t)
	registerServiceTools(srv, g, t)

	if err := g.validate(); err != nil {
		return nil, err
	}
	return srv, nil
}
