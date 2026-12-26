// Package config parses and validates the adaptix-mcp configuration.
//
// Values come from environment variables and may be overridden by command
// line flags. Only non-secret values are ever logged by callers.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultVersion is the client version string sent to the teamserver.
	DefaultVersion = "v1.2"

	DefaultRequestTimeout = 30 * time.Second
	DefaultCommandTimeout = 120 * time.Second
	DefaultMaxOutput      = 32768
	DefaultOutputDir      = "./out"
)

// Config is the fully parsed and validated adaptix-mcp configuration.
type Config struct {
	// URL is the full Adaptix teamserver API base URL including the endpoint
	// prefix, e.g. https://127.0.0.1:4321/endpoint. Trailing slashes are
	// removed during validation.
	URL string

	// User and Pass are the teamserver operator credentials. User may be
	// empty when the teamserver runs with only_password enabled.
	User string
	Pass string

	// Version is the client version string sent in the login request body.
	Version string

	// CACert is an optional path to a PEM certificate (or bundle) used to
	// verify the teamserver's TLS certificate.
	CACert string

	// InsecureTLS disables TLS certificate verification. Lab use only.
	InsecureTLS bool

	// RequestTimeout bounds a single HTTP request.
	RequestTimeout time.Duration

	// CommandTimeout is the default maximum time run_command waits for task
	// output.
	CommandTimeout time.Duration

	// MaxOutput caps the size in bytes of tool output returned to the model.
	MaxOutput int

	// ReadOnly restricts the server to tools annotated as read-only.
	ReadOnly bool

	// Tools is an optional allowlist of exact tool names. Empty means all
	// tools allowed by ReadOnly are registered.
	Tools []string

	// OutputDir is where generated agent binaries are written.
	OutputDir string
}

// Parse reads the configuration from getenv, then applies command line flags
// (which override environment values). args normally is os.Args[1:].
//
// If getenv is nil, no environment variables are read. Passing the -h or
// -help flag returns an error wrapping flag.ErrHelp.
func Parse(args []string, getenv func(string) string) (Config, error) {
	cfg := Config{
		Version:        DefaultVersion,
		RequestTimeout: DefaultRequestTimeout,
		CommandTimeout: DefaultCommandTimeout,
		MaxOutput:      DefaultMaxOutput,
		OutputDir:      DefaultOutputDir,
	}

	// Parse flags before touching the environment so that -h always works
	// and so that an explicitly set flag overrides even a malformed env value.
	fs := newFlagSet(&cfg)
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("invalid flags: %w", err)
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	set := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	if !set["url"] {
		if v, ok := env(getenv, "ADAPTIX_URL"); ok {
			cfg.URL = v
		}
	}
	if !set["user"] {
		if v, ok := env(getenv, "ADAPTIX_USER"); ok {
			cfg.User = v
		}
	}
	if !set["pass"] {
		if v, ok := env(getenv, "ADAPTIX_PASS"); ok {
			cfg.Pass = v
		}
	}
	if !set["version"] {
		if v, ok := env(getenv, "ADAPTIX_VERSION"); ok {
			cfg.Version = v
		}
	}
	if !set["ca"] {
		if v, ok := env(getenv, "ADAPTIX_CA_CERT"); ok {
			cfg.CACert = v
		}
	}
	var err error
	if !set["insecure"] {
		if cfg.InsecureTLS, err = envBool(getenv, "ADAPTIX_INSECURE_TLS", cfg.InsecureTLS); err != nil {
			return Config{}, err
		}
	}
	if !set["read-only"] {
		if cfg.ReadOnly, err = envBool(getenv, "ADAPTIX_READ_ONLY", cfg.ReadOnly); err != nil {
			return Config{}, err
		}
	}

	// Settings without flags are environment-only.
	if cfg.RequestTimeout, err = envDuration(getenv, "ADAPTIX_REQUEST_TIMEOUT", cfg.RequestTimeout); err != nil {
		return Config{}, err
	}
	if cfg.CommandTimeout, err = envDuration(getenv, "ADAPTIX_COMMAND_TIMEOUT", cfg.CommandTimeout); err != nil {
		return Config{}, err
	}
	if v, ok := env(getenv, "ADAPTIX_MAX_OUTPUT"); ok {
		n, convErr := strconv.Atoi(strings.TrimSpace(v))
		if convErr != nil {
			return Config{}, fmt.Errorf("invalid ADAPTIX_MAX_OUTPUT %q: must be an integer", v)
		}
		cfg.MaxOutput = n
	}
	if v, ok := env(getenv, "ADAPTIX_TOOLS"); ok {
		cfg.Tools = splitList(v)
	}
	if v, ok := env(getenv, "ADAPTIX_OUTPUT_DIR"); ok {
		cfg.OutputDir = strings.TrimSpace(v)
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Usage writes command line usage, including environment variable names, to w.
func Usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: adaptix-mcp [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "MCP server for the AdaptixC2 teamserver over stdio.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Flags override environment variables:")
	fmt.Fprintln(w)
	base := Config{Version: DefaultVersion}
	fs := newFlagSet(&base)
	fs.SetOutput(w)
	fs.PrintDefaults()
}

func newFlagSet(cfg *Config) *flag.FlagSet {
	fs := flag.NewFlagSet("adaptix-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.URL, "url", cfg.URL, "teamserver API base URL including endpoint prefix (env ADAPTIX_URL)")
	fs.StringVar(&cfg.User, "user", cfg.User, "operator username, may be empty (env ADAPTIX_USER)")
	fs.StringVar(&cfg.Pass, "pass", cfg.Pass, "operator password (env ADAPTIX_PASS)")
	fs.StringVar(&cfg.Version, "version", cfg.Version, "client version sent to the teamserver (env ADAPTIX_VERSION)")
	fs.StringVar(&cfg.CACert, "ca", cfg.CACert, "PEM file used to verify the teamserver TLS certificate (env ADAPTIX_CA_CERT)")
	fs.BoolVar(&cfg.InsecureTLS, "insecure", cfg.InsecureTLS, "skip TLS certificate verification, lab use only (env ADAPTIX_INSECURE_TLS)")
	fs.BoolVar(&cfg.ReadOnly, "read-only", cfg.ReadOnly, "register only read-only tools (env ADAPTIX_READ_ONLY)")
	return fs
}

func (c *Config) validate() error {
	c.URL = strings.TrimSpace(c.URL)
	if c.URL == "" {
		return errors.New("ADAPTIX_URL is required (set ADAPTIX_URL or -url)")
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		// Never echo the raw value: a mistyped URL may embed a password.
		return errors.New("invalid ADAPTIX_URL: not a valid URL")
	}
	if u.User != nil {
		return errors.New("invalid ADAPTIX_URL: must not contain embedded credentials (userinfo); use ADAPTIX_USER and ADAPTIX_PASS")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("invalid ADAPTIX_URL: scheme must be http or https")
	}
	if u.Hostname() == "" {
		return errors.New("invalid ADAPTIX_URL: host is required")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("invalid ADAPTIX_URL: must not contain a query or fragment")
	}
	c.URL = strings.TrimRight(u.String(), "/")

	if c.Pass == "" {
		return errors.New("ADAPTIX_PASS is required (set ADAPTIX_PASS or -pass)")
	}
	c.Version = strings.TrimSpace(c.Version)
	if c.Version == "" {
		return errors.New("ADAPTIX_VERSION must not be empty")
	}
	if c.RequestTimeout <= 0 {
		return fmt.Errorf("ADAPTIX_REQUEST_TIMEOUT must be positive, got %s", c.RequestTimeout)
	}
	if c.CommandTimeout <= 0 {
		return fmt.Errorf("ADAPTIX_COMMAND_TIMEOUT must be positive, got %s", c.CommandTimeout)
	}
	if c.MaxOutput <= 0 {
		return fmt.Errorf("ADAPTIX_MAX_OUTPUT must be positive, got %d", c.MaxOutput)
	}
	if strings.TrimSpace(c.OutputDir) == "" {
		return errors.New("ADAPTIX_OUTPUT_DIR must not be empty")
	}
	return nil
}

// PlainHTTP reports whether the configured teamserver URL uses unencrypted
// http. Credentials are sent to the teamserver in that case.
func (c Config) PlainHTTP() bool {
	return strings.HasPrefix(strings.ToLower(c.URL), "http://")
}

func env(getenv func(string) string, key string) (string, bool) {
	if getenv == nil {
		return "", false
	}
	v := getenv(key)
	if v == "" {
		return "", false
	}
	return v, true
}

func envBool(getenv func(string) string, key string, def bool) (bool, error) {
	v, ok := env(getenv, key)
	if !ok {
		return def, nil
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: must be a boolean", key, v)
	}
	return b, nil
}

func envDuration(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	v, ok := env(getenv, key)
	if !ok {
		return def, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", key, v, err)
	}
	return d, nil
}

// splitList parses a comma-separated list, trimming entries, dropping empty
// ones and removing duplicates while preserving order.
func splitList(s string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, dup := seen[part]; dup {
			continue
		}
		seen[part] = struct{}{}
		out = append(out, part)
	}
	return out
}
