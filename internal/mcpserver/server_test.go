package mcpserver

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

func TestNewServerOverInMemoryTransport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv := New(config.Config{}, "v1.2.3-test")

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect() error = %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect() error = %v", err)
	}
	defer clientSession.Close()

	initResult := clientSession.InitializeResult()
	if initResult == nil || initResult.ServerInfo == nil {
		t.Fatal("InitializeResult() has no ServerInfo")
	}
	if got, want := initResult.ServerInfo.Name, ImplementationName; got != want {
		t.Errorf("ServerInfo.Name = %q, want %q", got, want)
	}
	if got, want := initResult.ServerInfo.Version, "v1.2.3-test"; got != want {
		t.Errorf("ServerInfo.Version = %q, want %q", got, want)
	}

	tools, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	if len(tools.Tools) != 0 {
		t.Errorf("ListTools() returned %d tools, want 0 (issue #1 registers no tools)", len(tools.Tools))
	}
}

func TestNewServerDefaultsVersion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv := New(config.Config{}, "")

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect() error = %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect() error = %v", err)
	}
	defer clientSession.Close()

	if got := clientSession.InitializeResult().ServerInfo.Version; got != "dev" {
		t.Errorf("ServerInfo.Version = %q, want %q", got, "dev")
	}
}
