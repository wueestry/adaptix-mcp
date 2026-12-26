package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func mapEnv(m map[string]string) func(string) string {
	return func(key string) string { return m[key] }
}

func TestRunMissingConfig(t *testing.T) {
	for _, env := range []map[string]string{
		{"ADAPTIX_PASS": "p"},
		{"ADAPTIX_URL": "https://127.0.0.1:4321/endpoint"},
	} {
		var stderr bytes.Buffer
		if code := run(nil, mapEnv(env), &stderr); code == 0 {
			t.Errorf("run(%v) exit code = 0, want non-zero", env)
		}
		if got := stderr.String(); !strings.Contains(got, "is required") {
			t.Errorf("run(%v) stderr = %q, want missing-required message", env, got)
		}
	}
}

func TestRunHelp(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"-h"}, mapEnv(nil), &stderr); code != 0 {
		t.Errorf("run(-h) exit code = %d, want 0", code)
	}
	if got := stderr.String(); !strings.Contains(got, "Usage: adaptix-mcp") {
		t.Errorf("run(-h) stderr missing usage:\n%s", got)
	}
}

func TestRunInvalidFlag(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"-bogus"}, mapEnv(map[string]string{
		"ADAPTIX_URL":  "https://127.0.0.1:4321/endpoint",
		"ADAPTIX_PASS": "p",
	}), &stderr)
	if code == 0 {
		t.Fatal("run(-bogus) exit code = 0, want non-zero")
	}
	if got := stderr.String(); !strings.Contains(got, "invalid flags") {
		t.Errorf("stderr = %q, want invalid flags message", got)
	}
}

// TestStdioServerEndToEnd builds the binary with an injected version and
// connects to it over stdio exactly as an MCP host would.
func TestStdioServerEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in -short mode")
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "adaptix-mcp")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=v9.8.7-test", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}

	tests := []struct {
		name        string
		url         string
		wantWarning bool
	}{
		{
			name: "https",
			url:  "https://127.0.0.1:4321/endpoint",
		},
		{
			name:        "http warns about unencrypted credentials",
			url:         "http://127.0.0.1:4321/endpoint",
			wantWarning: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stderr := runStdioSession(t, bin, tt.url)
			hasWarning := strings.Contains(stderr, "plain HTTP")
			if tt.wantWarning && !hasWarning {
				t.Errorf("stderr missing plain HTTP warning:\n%s", stderr)
			}
			if !tt.wantWarning && hasWarning {
				t.Errorf("stderr unexpectedly contains plain HTTP warning:\n%s", stderr)
			}
		})
	}
}

// runStdioSession starts bin as an MCP stdio server, verifies the handshake
// and read-only tool list, closes the session, and returns the captured stderr.
func runStdioSession(t *testing.T, bin, rawURL string) string {
	t.Helper()

	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"ADAPTIX_URL="+rawURL,
		"ADAPTIX_PASS=test-password",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "e2e-test-client", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("client.Connect() over stdio failed: %v\nstderr:\n%s", err, stderr.String())
	}

	initResult := session.InitializeResult()
	if initResult == nil || initResult.ServerInfo == nil {
		t.Fatal("InitializeResult() has no ServerInfo")
	}
	if got, want := initResult.ServerInfo.Name, "adaptix-mcp"; got != want {
		t.Errorf("ServerInfo.Name = %q, want %q", got, want)
	}
	if got, want := initResult.ServerInfo.Version, "v9.8.7-test"; got != want {
		t.Errorf("ServerInfo.Version = %q, want %q (ldflags injection)", got, want)
	}

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	if len(tools.Tools) != 33 {
		t.Errorf("ListTools() returned %d tools, want 9 read-only + 24 action/workspace mutation tools", len(tools.Tools))
	}
	foundAgents, foundRun, foundGenerate := false, false, false
	foundListenerCreate, foundListenerStop := false, false
	for _, tool := range tools.Tools {
		switch tool.Name {
		case "adaptix_list_agents":
			foundAgents = true
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("adaptix_list_agents ReadOnlyHint = false, want true")
			}
		case "adaptix_run_command":
			foundRun = true
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
				t.Errorf("adaptix_run_command annotations = %+v, want readOnly=false destructive=true", tool.Annotations)
			}
		case "adaptix_generate_agent":
			foundGenerate = true
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
				t.Errorf("adaptix_generate_agent annotations = %+v, want readOnly=false destructive=false", tool.Annotations)
			}
		case "adaptix_listener_create":
			foundListenerCreate = true
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
				t.Errorf("adaptix_listener_create annotations = %+v, want readOnly=false destructive=false", tool.Annotations)
			}
		case "adaptix_listener_stop":
			foundListenerStop = true
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
				t.Errorf("adaptix_listener_stop annotations = %+v, want readOnly=false destructive=true", tool.Annotations)
			}
		}
	}
	if !foundAgents {
		t.Errorf("ListTools() did not include adaptix_list_agents")
	}
	if !foundRun {
		t.Errorf("ListTools() did not include adaptix_run_command")
	}
	if !foundGenerate {
		t.Errorf("ListTools() did not include adaptix_generate_agent")
	}
	if !foundListenerCreate {
		t.Errorf("ListTools() did not include adaptix_listener_create")
	}
	if !foundListenerStop {
		t.Errorf("ListTools() did not include adaptix_listener_stop")
	}

	if err := session.Close(); err != nil && !errors.Is(err, context.Canceled) {
		t.Logf("session.Close() = %v", err)
	}
	return stderr.String()
}

func TestRunUnknownToolAllowlistFailsStartup(t *testing.T) {
	var stderr bytes.Buffer
	code := run(nil, mapEnv(map[string]string{
		"ADAPTIX_URL":   "https://127.0.0.1:4321/endpoint",
		"ADAPTIX_PASS":  "p",
		"ADAPTIX_TOOLS": "adaptix_list_agents,does_not_exist",
	}), &stderr)
	if code == 0 {
		t.Fatal("run() exit code = 0, want non-zero for unknown ADAPTIX_TOOLS entry")
	}
	got := stderr.String()
	for _, want := range []string{"does_not_exist", "ADAPTIX_TOOLS"} {
		if !strings.Contains(got, want) {
			t.Errorf("stderr = %q, want it to contain %q", got, want)
		}
	}
}

func TestRunInvalidCACertFailsStartup(t *testing.T) {
	var stderr bytes.Buffer
	code := run(nil, mapEnv(map[string]string{
		"ADAPTIX_URL":     "https://127.0.0.1:4321/endpoint",
		"ADAPTIX_PASS":    "p",
		"ADAPTIX_CA_CERT": filepath.Join(t.TempDir(), "missing-ca.pem"),
	}), &stderr)
	if code == 0 {
		t.Fatal("run() exit code = 0, want non-zero for unreadable CA file")
	}
	if got := stderr.String(); !strings.Contains(got, "read CA certificate") {
		t.Errorf("stderr = %q, want CA certificate error", got)
	}
}
