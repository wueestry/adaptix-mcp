// Command adaptix-mcp is an MCP server that exposes the AdaptixC2 teamserver
// REST API as MCP tools over stdio.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
	"github.com/wueestry/adaptix-mcp/internal/mcpserver"
)

// version is injected at build time with
//
//	-ldflags "-X main.version=<version>"
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stderr))
}

// run is the testable entry point. All diagnostics go to stderr; stdout is
// reserved for MCP stdio framing.
func run(args []string, getenv func(string) string, stderr io.Writer) int {
	cfg, err := config.Parse(args, getenv)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			config.Usage(stderr)
			return 0
		}
		fmt.Fprintf(stderr, "adaptix-mcp: %v (run with -h for usage)\n", err)
		return 1
	}

	client, err := adaptix.New(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "adaptix-mcp: %v\n", err)
		return 1
	}
	srv, err := mcpserver.New(client, cfg, version)
	if err != nil {
		fmt.Fprintf(stderr, "adaptix-mcp: %v\n", err)
		return 1
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)
	logger.Info("starting adaptix-mcp",
		"version", version,
		"url", cfg.URL,
		"read_only", cfg.ReadOnly,
		"tools", cfg.Tools,
	)
	if cfg.PlainHTTP() {
		logger.Warn("ADAPTIX_URL uses plain HTTP; credentials will be sent unencrypted")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil {
		// A signal-driven cancellation is a normal shutdown.
		if errors.Is(err, context.Canceled) {
			return 0
		}
		logger.Error("server stopped with error", "error", err)
		return 1
	}
	return 0
}
