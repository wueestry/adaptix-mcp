package config

import (
	"errors"
	"flag"
	"strings"
	"testing"
	"time"
)

func mapEnv(m map[string]string) func(string) string {
	return func(key string) string { return m[key] }
}

func TestDefaults(t *testing.T) {
	cfg, err := Parse(nil, mapEnv(map[string]string{
		"ADAPTIX_URL":  "https://127.0.0.1:4321/endpoint/",
		"ADAPTIX_PASS": "secret",
	}))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if cfg.URL != "https://127.0.0.1:4321/endpoint" {
		t.Errorf("URL = %q, want trailing slash removed", cfg.URL)
	}
	if cfg.User != "" {
		t.Errorf("User = %q, want empty", cfg.User)
	}
	if cfg.Pass != "secret" {
		t.Errorf("Pass = %q, want %q", cfg.Pass, "secret")
	}
	if cfg.Version != DefaultVersion {
		t.Errorf("Version = %q, want %q", cfg.Version, DefaultVersion)
	}
	if cfg.CACert != "" {
		t.Errorf("CACert = %q, want empty", cfg.CACert)
	}
	if cfg.InsecureTLS {
		t.Errorf("InsecureTLS = true, want false")
	}
	if cfg.RequestTimeout != DefaultRequestTimeout {
		t.Errorf("RequestTimeout = %s, want %s", cfg.RequestTimeout, DefaultRequestTimeout)
	}
	if cfg.CommandTimeout != DefaultCommandTimeout {
		t.Errorf("CommandTimeout = %s, want %s", cfg.CommandTimeout, DefaultCommandTimeout)
	}
	if cfg.MaxOutput != DefaultMaxOutput {
		t.Errorf("MaxOutput = %d, want %d", cfg.MaxOutput, DefaultMaxOutput)
	}
	if cfg.ReadOnly {
		t.Errorf("ReadOnly = true, want false")
	}
	if len(cfg.Tools) != 0 {
		t.Errorf("Tools = %v, want empty", cfg.Tools)
	}
	if cfg.OutputDir != DefaultOutputDir {
		t.Errorf("OutputDir = %q, want %q", cfg.OutputDir, DefaultOutputDir)
	}
}

func TestEnvParsing(t *testing.T) {
	cfg, err := Parse(nil, mapEnv(map[string]string{
		"ADAPTIX_URL":             "  https://team.example:4321/endpoint  ",
		"ADAPTIX_USER":            "operator1",
		"ADAPTIX_PASS":            " secret with spaces ",
		"ADAPTIX_VERSION":         "v1.3",
		"ADAPTIX_CA_CERT":         "/etc/adaptix/server.rsa.crt",
		"ADAPTIX_INSECURE_TLS":    "true",
		"ADAPTIX_REQUEST_TIMEOUT": "45s",
		"ADAPTIX_COMMAND_TIMEOUT": "5m",
		"ADAPTIX_MAX_OUTPUT":      "65536",
		"ADAPTIX_READ_ONLY":       "1",
		"ADAPTIX_TOOLS":           " adaptix_list_agents, adaptix_run_command ,, adaptix_list_agents ",
		"ADAPTIX_OUTPUT_DIR":      "/var/tmp/agents",
	}))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if cfg.URL != "https://team.example:4321/endpoint" {
		t.Errorf("URL = %q", cfg.URL)
	}
	if cfg.User != "operator1" {
		t.Errorf("User = %q", cfg.User)
	}
	if cfg.Pass != " secret with spaces " {
		t.Errorf("Pass = %q, want exact value preserved", cfg.Pass)
	}
	if cfg.Version != "v1.3" {
		t.Errorf("Version = %q", cfg.Version)
	}
	if cfg.CACert != "/etc/adaptix/server.rsa.crt" {
		t.Errorf("CACert = %q", cfg.CACert)
	}
	if !cfg.InsecureTLS {
		t.Errorf("InsecureTLS = false, want true")
	}
	if cfg.RequestTimeout != 45*time.Second {
		t.Errorf("RequestTimeout = %s", cfg.RequestTimeout)
	}
	if cfg.CommandTimeout != 5*time.Minute {
		t.Errorf("CommandTimeout = %s", cfg.CommandTimeout)
	}
	if cfg.MaxOutput != 65536 {
		t.Errorf("MaxOutput = %d", cfg.MaxOutput)
	}
	if !cfg.ReadOnly {
		t.Errorf("ReadOnly = false, want true")
	}
	wantTools := []string{"adaptix_list_agents", "adaptix_run_command"}
	if len(cfg.Tools) != len(wantTools) {
		t.Fatalf("Tools = %v, want %v", cfg.Tools, wantTools)
	}
	for i := range wantTools {
		if cfg.Tools[i] != wantTools[i] {
			t.Errorf("Tools[%d] = %q, want %q", i, cfg.Tools[i], wantTools[i])
		}
	}
	if cfg.OutputDir != "/var/tmp/agents" {
		t.Errorf("OutputDir = %q", cfg.OutputDir)
	}
}

func TestFlagsOverrideEnv(t *testing.T) {
	cfg, err := Parse([]string{
		"-url", "https://flag.example:4321/other/",
		"-user", "flaguser",
		"-pass", "flagpass",
		"-version", "v9.9",
		"-ca", "/flag/ca.pem",
		"-insecure=true",
		"-read-only=true",
	}, mapEnv(map[string]string{
		"ADAPTIX_URL":          "https://env.example:4321/endpoint",
		"ADAPTIX_USER":         "envuser",
		"ADAPTIX_PASS":         "envpass",
		"ADAPTIX_VERSION":      "v1.2",
		"ADAPTIX_CA_CERT":      "/env/ca.pem",
		"ADAPTIX_INSECURE_TLS": "false",
		"ADAPTIX_READ_ONLY":    "false",
	}))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if cfg.URL != "https://flag.example:4321/other" {
		t.Errorf("URL = %q", cfg.URL)
	}
	if cfg.User != "flaguser" {
		t.Errorf("User = %q", cfg.User)
	}
	if cfg.Pass != "flagpass" {
		t.Errorf("Pass = %q", cfg.Pass)
	}
	if cfg.Version != "v9.9" {
		t.Errorf("Version = %q", cfg.Version)
	}
	if cfg.CACert != "/flag/ca.pem" {
		t.Errorf("CACert = %q", cfg.CACert)
	}
	if !cfg.InsecureTLS {
		t.Errorf("InsecureTLS = false, want true")
	}
	if !cfg.ReadOnly {
		t.Errorf("ReadOnly = false, want true")
	}
}

func TestFlagsCanDisableEnvBools(t *testing.T) {
	cfg, err := Parse([]string{"-insecure=false", "-read-only=false"}, mapEnv(map[string]string{
		"ADAPTIX_URL":          "https://example:4321/endpoint",
		"ADAPTIX_PASS":         "p",
		"ADAPTIX_INSECURE_TLS": "true",
		"ADAPTIX_READ_ONLY":    "true",
	}))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.InsecureTLS || cfg.ReadOnly {
		t.Errorf("InsecureTLS=%v ReadOnly=%v, both want false", cfg.InsecureTLS, cfg.ReadOnly)
	}
}

func TestInvalidConfig(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		wantSub string
	}{
		{
			name:    "missing url",
			env:     map[string]string{"ADAPTIX_PASS": "p"},
			wantSub: "ADAPTIX_URL is required",
		},
		{
			name:    "missing pass",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint"},
			wantSub: "ADAPTIX_PASS is required",
		},
		{
			name:    "missing url and pass",
			env:     map[string]string{},
			wantSub: "ADAPTIX_URL is required",
		},
		{
			name:    "relative url",
			env:     map[string]string{"ADAPTIX_URL": "/endpoint", "ADAPTIX_PASS": "p"},
			wantSub: "scheme must be http or https",
		},
		{
			name:    "unsupported scheme",
			env:     map[string]string{"ADAPTIX_URL": "ftp://example:4321/endpoint", "ADAPTIX_PASS": "p"},
			wantSub: "scheme must be http or https",
		},
		{
			name:    "missing host",
			env:     map[string]string{"ADAPTIX_URL": "https:///endpoint", "ADAPTIX_PASS": "p"},
			wantSub: "host is required",
		},
		{
			name:    "query not allowed",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint?x=1", "ADAPTIX_PASS": "p"},
			wantSub: "must not contain a query or fragment",
		},
		{
			name:    "fragment not allowed",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint#frag", "ADAPTIX_PASS": "p"},
			wantSub: "must not contain a query or fragment",
		},
		{
			name:    "unparseable url",
			env:     map[string]string{"ADAPTIX_URL": "https://exa mple:4321/endpoint", "ADAPTIX_PASS": "p"},
			wantSub: "invalid ADAPTIX_URL",
		},
		{
			name:    "bad request timeout env",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_REQUEST_TIMEOUT": "abc"},
			wantSub: "invalid ADAPTIX_REQUEST_TIMEOUT",
		},
		{
			name:    "non positive request timeout",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_REQUEST_TIMEOUT": "0s"},
			wantSub: "ADAPTIX_REQUEST_TIMEOUT must be positive",
		},
		{
			name:    "non positive command timeout",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_COMMAND_TIMEOUT": "-1m"},
			wantSub: "ADAPTIX_COMMAND_TIMEOUT must be positive",
		},
		{
			name:    "bad bool env",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_INSECURE_TLS": "maybe"},
			wantSub: "invalid ADAPTIX_INSECURE_TLS",
		},
		{
			name:    "bad max output env",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_MAX_OUTPUT": "many"},
			wantSub: "invalid ADAPTIX_MAX_OUTPUT",
		},
		{
			name:    "non positive max output",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_MAX_OUTPUT": "0"},
			wantSub: "ADAPTIX_MAX_OUTPUT must be positive",
		},
		{
			name:    "empty output dir",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_OUTPUT_DIR": "   "},
			wantSub: "ADAPTIX_OUTPUT_DIR must not be empty",
		},
		{
			name:    "empty version env",
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p", "ADAPTIX_VERSION": "  "},
			wantSub: "ADAPTIX_VERSION must not be empty",
		},
		{
			name:    "unknown flag",
			args:    []string{"-bogus"},
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p"},
			wantSub: "invalid flags",
		},
		{
			name:    "empty version flag",
			args:    []string{"-version", " "},
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p"},
			wantSub: "ADAPTIX_VERSION must not be empty",
		},
		{
			name:    "positional argument",
			args:    []string{"extra"},
			env:     map[string]string{"ADAPTIX_URL": "https://example:4321/endpoint", "ADAPTIX_PASS": "p"},
			wantSub: "unexpected positional arguments",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.args, mapEnv(tt.env))
			if err == nil {
				t.Fatalf("Parse() error = nil, want error containing %q", tt.wantSub)
			}
			if !strings.Contains(err.Error(), tt.wantSub) {
				t.Errorf("Parse() error = %q, want substring %q", err.Error(), tt.wantSub)
			}
		})
	}
}

func TestHelpFlag(t *testing.T) {
	for _, arg := range []string{"-h", "-help", "--help"} {
		t.Run(arg, func(t *testing.T) {
			_, err := Parse([]string{arg}, mapEnv(nil))
			if !errors.Is(err, flag.ErrHelp) {
				t.Fatalf("Parse(%q) error = %v, want flag.ErrHelp", arg, err)
			}
		})
	}
}

func TestUsageMentionsEnvAndFlags(t *testing.T) {
	var sb strings.Builder
	Usage(&sb)
	out := sb.String()
	for _, want := range []string{"Usage: adaptix-mcp", "-url", "-pass", "-insecure", "-read-only", "ADAPTIX_URL", "ADAPTIX_PASS"} {
		if !strings.Contains(out, want) {
			t.Errorf("Usage() output missing %q:\n%s", want, out)
		}
	}
}

func TestNilGetenv(t *testing.T) {
	if _, err := Parse(nil, nil); err == nil {
		t.Fatal("Parse() with nil getenv should fail validation")
	}
}
