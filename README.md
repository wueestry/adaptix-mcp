# adaptix-mcp

An [MCP](https://modelcontextprotocol.io) server for the [AdaptixC2](https://github.com/Adaptix-Framework/AdaptixC2) teamserver. It runs as a standalone Go binary and talks to the teamserver's existing HTTPS REST API over stdio, so nothing in AdaptixC2 needs to change.

> **Authorized testing only.** This project is intended for authorized security testing and red team operations. Use it only against systems you are permitted to test.

## Overview

`adaptix-mcp` bridges an MCP host to a running AdaptixC2 v1.2 teamserver. The host launches the binary and speaks MCP JSON-RPC over stdio; the binary authenticates to the teamserver with the operator credentials, refreshes its access token as needed, and translates each MCP tool call into a typed REST request. No additional server component or Adaptix plugin is required.

```text
MCP host (Claude Desktop, OpenCode, MCP Inspector, ...)
        │  stdio: MCP JSON-RPC
        ▼
  adaptix-mcp binary
        │  HTTPS: JWT login/refresh + REST calls to /endpoint/...
        ▼
AdaptixC2 v1.2 teamserver
```

The server exposes 33 tools: 9 read-only, 4 action tools, and 20 workspace mutation tools. With `ADAPTIX_READ_ONLY=1` only the 9 read-only tools are registered; `ADAPTIX_TOOLS` can restrict registration to an exact list of tool names.

## Requirements

- Go 1.27.4 or newer to build (prebuilt binaries need no Go toolchain)
- A running AdaptixC2 v1.2 teamserver reachable over HTTPS
- An MCP host with stdio MCP support, or MCP Inspector for testing

## Build and install

### Build from a checkout

```sh
make build            # produces bin/adaptix-mcp with a git-derived version
```

For a quick local run without installing:

```sh
make run
```

### Install with Go

```sh
go install github.com/wueestry/adaptix-mcp/cmd/adaptix-mcp@latest
```

This installs `adaptix-mcp` into `$(go env GOPATH)/bin`; add that directory to `PATH` if needed.

### Run from a checkout

```sh
cp .env.example .env  # edit with your teamserver URL and credentials
set -a; . ./.env; set +a
./bin/adaptix-mcp
```

Running the binary directly starts the MCP server on **stdio**. Logs go to stderr, stdout carries only MCP protocol traffic. The binary does not read `.env` itself; it reads process environment variables (the shell snippet above exports them).

## MCP host configuration

The snippets below use placeholders only. Replace paths, hostnames, usernames, and secrets before use. Keep the binary path absolute when configuring GUI hosts.

### Claude Desktop

Add this to `claude_desktop_config.json` (under `~/Library/Application Support/Claude/` on macOS or `%APPDATA%\Claude\` on Windows):

```json
{
  "mcpServers": {
    "adaptix": {
      "command": "/ABSOLUTE/PATH/TO/bin/adaptix-mcp",
      "env": {
        "ADAPTIX_URL": "https://TEAMSERVER_HOST:4321/endpoint",
        "ADAPTIX_USER": "operator",
        "ADAPTIX_PASS": "REPLACE_WITH_OPERATOR_PASSWORD",
        "ADAPTIX_CA_CERT": "/ABSOLUTE/PATH/TO/server.rsa.crt",
        "ADAPTIX_OUTPUT_DIR": "/ABSOLUTE/PATH/TO/adaptix-out"
      }
    }
  }
}
```

### OpenCode

Add the server to `opencode.json` (project or `~/.config/opencode/opencode.json`). OpenCode v2 stores local MCP servers under `mcp.servers` and can pull the password from the environment via `{env:...}`:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "adaptix": {
        "type": "local",
        "command": ["/ABSOLUTE/PATH/TO/bin/adaptix-mcp"],
        "environment": {
          "ADAPTIX_URL": "https://TEAMSERVER_HOST:4321/endpoint",
          "ADAPTIX_USER": "operator",
          "ADAPTIX_PASS": "{env:ADAPTIX_PASS}",
          "ADAPTIX_CA_CERT": "/ABSOLUTE/PATH/TO/server.rsa.crt",
          "ADAPTIX_OUTPUT_DIR": "/ABSOLUTE/PATH/TO/adaptix-out"
        }
      }
    }
  }
}
```

Export `ADAPTIX_PASS` in the environment that launches OpenCode, or replace `{env:ADAPTIX_PASS}` with a local placeholder/secret value you do not commit.

## Configuration

Environment variables can be overridden by command-line flags (`url`, `user`, `pass`, `version`, `ca`, `insecure`, `read-only`). Run `./bin/adaptix-mcp -h` for the flag reference.

| Variable | Flag | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `ADAPTIX_URL` | `-url` | — | yes | Full teamserver API base URL including endpoint prefix, e.g. `https://127.0.0.1:4321/endpoint`. Must be an absolute `http`/`https` URL with a host, without query, fragment, or embedded credentials. |
| `ADAPTIX_USER` | `-user` | empty | no | Operator username. May be empty when the teamserver runs with `only_password`. |
| `ADAPTIX_PASS` | `-pass` | — | yes | Operator password. Secret: prefer `ADAPTIX_PASS` over `-pass` because command-line flags are visible in process listings. Never logged by the server. |
| `ADAPTIX_VERSION` | `-version` | `v1.2` | no | Client version string sent in the login body. |
| `ADAPTIX_CA_CERT` | `-ca` | empty | no | Path to a PEM certificate or bundle used to verify the teamserver TLS certificate. Recommended for Adaptix's self-signed `server.rsa.crt`. |
| `ADAPTIX_INSECURE_TLS` | `-insecure` | `false` | no | Skip TLS certificate verification. Lab use only; leaves traffic open to interception. |
| `ADAPTIX_REQUEST_TIMEOUT` | — | `30s` | no | Per-request HTTP timeout (Go duration). |
| `ADAPTIX_COMMAND_TIMEOUT` | — | `120s` | no | Default and maximum wait for `adaptix_run_command` output, also capped at 600s. |
| `ADAPTIX_MAX_OUTPUT` | — | `32768` | no | Maximum bytes of tool output returned to the model. |
| `ADAPTIX_READ_ONLY` | `-read-only` | `false` | no | Register only tools annotated as read-only. |
| `ADAPTIX_TOOLS` | — | empty | no | Optional comma-separated allowlist of exact tool names. Empty means all tools allowed by `ADAPTIX_READ_ONLY`. |
| `ADAPTIX_OUTPUT_DIR` | — | `./out` | no | Directory where `adaptix_generate_agent` writes generated agent binaries. |

Flags take precedence over environment variables. Invalid values fail startup with a non-zero exit code and a message on stderr. Only non-secret configuration (`version`, `url`, `read_only`, `tools`) is logged at startup.

### Security notes

- **Prefer `ADAPTIX_PASS` over `-pass`.** Command-line flags are visible to other local users in process listings (e.g. `ps`, `/proc/<pid>/cmdline`). Environment variables avoid that exposure; launchers that can pass a secret another way are even better.
- **Use `https://` for `ADAPTIX_URL`.** Plain `http://` is accepted for lab setups but logs a startup warning because the operator password is sent unencrypted. Provide `ADAPTIX_CA_CERT` instead of disabling verification with `ADAPTIX_INSECURE_TLS`.
- Credentials embedded in the URL (`https://user:pass@host/...`) are rejected so they cannot end up in logs or error messages.
- **Generated agent binaries are sensitive.** `adaptix_generate_agent` writes them to `ADAPTIX_OUTPUT_DIR` (created with mode `0700` if missing) as `0600` files named with the validated server filename; path separators, empty or whitespace-padded names, `.`/`..`, control characters and Windows reserved device names are rejected. The default `./out` directory is gitignored, but treat generated payloads like credentials.
- **Command and task output is not redacted.** Output returned by `adaptix_get_agent_tasks` and `adaptix_run_command` — including command lines, dumps and credential-harvesting module output — can contain passwords, hashes or tokens. Only `adaptix_list_credentials` masks secret values by default; treat command output as sensitive and avoid sharing transcripts carelessly.
- **Mutation tool results never echo secrets.** `adaptix_creds_add`, `adaptix_creds_edit` and `adaptix_tunnel_start_socks5` send passwords to the teamserver as required but return only counts, identifiers or tunnel ids. Listener `config` and `service_call` `args` are free-form pass-through strings interpreted by the teamserver-side listener/service; they are not logged by the MCP server, but avoid putting reusable secrets in transcripts or issue reports.
- **Edit tools replace full records.** `adaptix_creds_edit` and `adaptix_target_edit` require every field because the teamserver replaces the whole record. Call the corresponding list tool first and pass all current values explicitly; omitted/empty values clear data.

## Tool reference

Tool annotations use MCP hints. In the tables below, **Annotations** is `readOnly` / `destructive` / `idempotent`; `—` means the hint is omitted from `tools/list` and defaults to false per MCP.

### Read-only tools (9)

These tools are safe to expose with `ADAPTIX_READ_ONLY=1`.

| Tool | Inputs | Annotations | Safety notes |
| --- | --- | --- | --- |
| `adaptix_list_agents` | Optional `limit` (default 50, max 500), `offset`, `active_only` | `true / — / true` | Returns agent summaries only; metadata can still be operationally sensitive. |
| `adaptix_get_agent_tasks` | Required `agent_id`; optional `limit` (default 25, max 200), `offset` | `true / — / true` | Output text is not redacted and may contain secrets from command output. |
| `adaptix_list_listeners` | Optional `offset` | `true / — / true` | Lists configured listeners with bind/callback details; listener config is not returned. |
| `adaptix_list_credentials` | Optional `include_secrets` (default `false`), `offset` | `true / — / true` | Passwords are masked as `[redacted]` unless `include_secrets=true`; hash/secret/token fields are never returned. |
| `adaptix_list_targets` | Optional `offset` | `true / — / true` | Returns target metadata; treat target/graph data as sensitive. |
| `adaptix_list_tunnels` | Optional `offset` | `true / — / true` | Shows auth username and status; tunnel auth passwords are never included. |
| `adaptix_list_services` | Optional `offset` | `true / — / true` | Lists registered service names; AX script contents are deliberately not returned. |
| `adaptix_list_downloads` | Optional `offset` | `true / — / true` | Lists download metadata; file contents and local paths are not returned. |
| `adaptix_list_screenshots` | Optional `offset` | `true / — / true` | Lists screenshot metadata; image content is not returned. |

List tools support offset pagination and report `total`, `truncated`, `note`, and `next_offset` when results are limited by `ADAPTIX_MAX_OUTPUT`.

### Action tools (4)

These tools modify the target or teamserver state and are hidden by `ADAPTIX_READ_ONLY=1`.

| Tool | Inputs | Annotations | Safety notes |
| --- | --- | --- | --- |
| `adaptix_run_command` | Required `agent_id`, `cmdline`; optional `args` object, `wait` (default `true`), `timeout_sec` | `false / true / false` | Executes a command on an agent. Output is not redacted. See `adaptix_run_command` caveats below. |
| `adaptix_cancel_tasks` | Required `agent_id`, `task_ids` | `false / true / false` | Stops pending tasks; partial failures return structured per-task errors. |
| `adaptix_delete_tasks` | Required `agent_id`, `task_ids` | `false / true / false` | Deletes task history; the teamserver refuses running tasks. |
| `adaptix_generate_agent` | Required `agent_name`, `listener_names`; optional `config` pass-through string | `false / false / false` | Writes the generated binary to `ADAPTIX_OUTPUT_DIR` as a `0600` file and returns `path`, `size`, `sha256`, `filename`; binary bytes are not returned. Treat payloads as secrets. |

#### `adaptix_run_command` caveats

- Calls with the same `agent_id` and `cmdline` are serialized, and completed tasks already claimed by or orphaned from earlier calls are skipped, so concurrent or retried identical commands do not receive the same task's output.
- `timeout_sec` defaults to `ADAPTIX_COMMAND_TIMEOUT` (120 s by default) and cannot exceed the lower of that value and 600 seconds. On expiry the tool returns `timed_out: true` with a hint to use `adaptix_get_agent_tasks`.
- Commands that the teamserver/extender handles locally (`TASK_TYPE_LOCAL`) are reported to the console and never inserted into the completed-task list, so `adaptix_run_command` cannot observe their completion and will report a timeout even though the command ran.
- `wait=false` returns right after dispatch; use `adaptix_get_agent_tasks` to fetch the output once the agent completes the task.
- `args` is sent directly as the pre-parsed command data to `/agent/command/execute`; the teamserver does not parse `cmdline` into command arguments on this endpoint. Some extenders require the parsed fields in `args` (for example gopher's `shell` command expects `{"command":"shell","cmd":"id","message":"Task: command execute"}`); with empty `args`, extenders may return an error such as `'command' must be set`.
- Output is not redacted and may include credentials dumped by the command. Runs code on a target: destructive action.

### Workspace mutation tools (20)

All workspace mutation tools have `readOnly=false` and `idempotent=false`. Free-form listener `config` and service `args` values are pass-through strings in the server-side listener/service syntax; they are not echoed in results.

#### Listeners

| Tool | Inputs | Annotations | Safety notes |
| --- | --- | --- | --- |
| `adaptix_listener_create` | Required `name`, `type`, `config` (pass-through string) | `false / false / false` | Creates and starts a listener. `config` is not echoed. |
| `adaptix_listener_edit` | Required `name`, `type`, `config` (pass-through string) | `false / true / false` | Changes listener configuration/state. `config` is not echoed. |
| `adaptix_listener_stop` | Required `name`, `type` | `false / true / false` | Stops the listener. |
| `adaptix_listener_pause` | Required `name`, `type` | `false / true / false` | Pauses/interrupts the listener. |
| `adaptix_listener_resume` | Required `name`, `type` | `false / false / false` | Resumes a paused listener. |

#### Credentials

| Tool | Inputs | Annotations | Safety notes |
| --- | --- | --- | --- |
| `adaptix_creds_add` | Required `creds` array with `username`, `password`; optional `realm`, `type`, `tag`, `storage`, `host`, `agent_id` | `false / false / false` | Returns only `{action, count}`; credential values and passwords are never echoed. |
| `adaptix_creds_edit` | Required `cred_id`, `username`, `password`, `realm`, `type`, `tag`, `storage`, `host` | `false / true / false` | Full-record replacement: call `adaptix_list_credentials` first and pass every field; empty strings clear fields. Passwords are never echoed. |
| `adaptix_creds_remove` | Required `cred_id_array` | `false / true / false` | Deletes credential records; returns removed ids. |
| `adaptix_creds_set_tag` | Required `id_array`, `tag` | `false / false / false` | Sets metadata tag; empty `tag` clears it. |

#### Targets

| Tool | Inputs | Annotations | Safety notes |
| --- | --- | --- | --- |
| `adaptix_target_add` | Required `targets` array with `computer`, `address`; optional `domain`, `os`, `os_desk`, `tag`, `info`, `alive` | `false / false / false` | Adds target records; returns `{action, count}`. |
| `adaptix_target_edit` | Required `t_target_id`, `t_computer`, `t_domain`, `t_address`, `t_os`, `t_os_desk`, `t_tag`, `t_info`, `t_alive` | `false / true / false` | Full-record replacement: call `adaptix_list_targets` first and pass every field; empty/zero values clear fields. |
| `adaptix_target_remove` | Required `target_id_array` | `false / true / false` | Deletes target records; returns removed ids. |
| `adaptix_target_set_tag` | Required `id_array`, `tag` | `false / false / false` | Sets metadata tag; empty `tag` clears it. |

#### Tunnels

| Tool | Inputs | Annotations | Safety notes |
| --- | --- | --- | --- |
| `adaptix_tunnel_start_socks4` | Required `agent_id`, `listen`, `l_host`, `l_port`; optional `desc` | `false / false / false` | Starts a SOCKS4 tunnel; returns server-issued `tunnel_id`. |
| `adaptix_tunnel_start_socks5` | Required `agent_id`, `listen`, `l_host`, `l_port`; optional `desc`, `use_auth`, `username`, `password` | `false / false / false` | When `use_auth=true`, `username` and `password` are required; auth secrets are never echoed. Returns `tunnel_id`. |
| `adaptix_tunnel_start_lportfwd` | Required `agent_id`, `listen`, `l_host`, `l_port`, `t_host`, `t_port`; optional `desc` | `false / false / false` | Starts a local port forward; returns `tunnel_id`. |
| `adaptix_tunnel_start_rportfwd` | Required `agent_id`, `listen`, `port`, `t_host`, `t_port`; optional `desc` | `false / false / false` | Starts a remote port forward; returns `tunnel_id`. |
| `adaptix_tunnel_stop` | Required `p_tunnel_id` | `false / true / false` | Tears down the tunnel. |
| `adaptix_tunnel_set_info` | Required `p_tunnel_id`, `p_info` | `false / false / false` | Updates tunnel metadata/info. |

#### Services

| Tool | Inputs | Annotations | Safety notes |
| --- | --- | --- | --- |
| `adaptix_service_call` | Required `service`, `command`; optional `args` pass-through string | `false / true / false` | Dispatches service logic asynchronously; success only confirms dispatch, not execution result. |

## Read-only mode and allowlists

- **`ADAPTIX_READ_ONLY=1`** (or `-read-only`): registers only tools whose MCP annotation has `ReadOnlyHint: true`. That is exactly the 9 read-only tools above. Action and mutation tools are omitted from `tools/list`; allowlisted non-read-only names are known but hidden.
- **`ADAPTIX_TOOLS`**: optional comma-separated allowlist of exact tool names. Entries are trimmed, duplicates are ignored, and only matching tools are registered (combined with `ADAPTIX_READ_ONLY` if both are set). If any entry does not match a known tool, startup fails with a non-zero exit code and an error listing the unknown and valid tool names.

Examples:

```sh
# Only the 9 read-only tools
ADAPTIX_READ_ONLY=1 ./bin/adaptix-mcp

# Exactly these two tools
ADAPTIX_TOOLS=adaptix_list_agents,adaptix_run_command ./bin/adaptix-mcp

# Allowlist a subset of read-only tools only
ADAPTIX_READ_ONLY=1 ADAPTIX_TOOLS=adaptix_list_agents,adaptix_list_listeners ./bin/adaptix-mcp
```

## Troubleshooting

- **Self-signed TLS / `x509: certificate signed by unknown authority`**: copy the teamserver's PEM certificate (for Adaptix's default setup, `server.rsa.crt`) to the local machine and set `ADAPTIX_CA_CERT=/absolute/path/to/server.rsa.crt` (or `-ca`). Make sure the URL hostname matches the certificate. Modern Go TLS rejects legacy CN-only certificates without a Subject Alternative Name (`x509: certificate relies on legacy Common Name field, use SANs instead`); regenerate a lab certificate with a SAN for localhost/127.0.0.1 if needed:

  ```sh
  openssl req -x509 -nodes -newkey rsa:2048 \
    -keyout server.rsa.key -out server.rsa.crt -days 3650 \
    -subj "/CN=localhost" \
    -addext "subjectAltName=DNS:localhost,IP:127.0.0.1"
  ```

  For development only, `ADAPTIX_INSECURE_TLS=true` skips verification, but that disables MITM protection and should be used only against a disposable lab teamserver. Plain `http://` URLs also log a warning because credentials are sent unencrypted.
- **Authentication failures**: errors such as `authentication failed` or `login rejected by server (HTTP ...)` do not include the password or tokens. Check `ADAPTIX_USER`, `ADAPTIX_PASS`, and `ADAPTIX_VERSION`; an empty username is only valid when the teamserver runs with `only_password`. Access tokens refresh automatically, and a rejected refresh triggers a fresh login using the configured credentials.
- **Command timeouts / task polling**: `adaptix_run_command` waits up to `timeout_sec` (bounded by `ADAPTIX_COMMAND_TIMEOUT`, max 600s). On timeout it returns `timed_out: true`; the task may still complete later, so call `adaptix_get_agent_tasks` with the same `agent_id`. `TASK_TYPE_LOCAL` commands handled by an extender never appear in the completed-task list and will always report a timeout; use `wait=false` and verify through the teamserver console. Per-request HTTP timeouts are controlled separately by `ADAPTIX_REQUEST_TIMEOUT`.
- **No tools listed**: confirm the host is launching the right binary path and passing the environment variables. By default `tools/list` returns 33 tools; `ADAPTIX_READ_ONLY=1` returns 9; `ADAPTIX_TOOLS` returns only the named tools. Run `./bin/adaptix-mcp` or MCP Inspector manually to see startup errors on stderr. An unknown `ADAPTIX_TOOLS` entry exits immediately with the valid tool list; a missing `ADAPTIX_URL` or `ADAPTIX_PASS` also fails startup.
- **Agent generation errors**: ensure `ADAPTIX_OUTPUT_DIR` is writable; the directory is created with mode `0700` if missing. Server-provided filenames with path separators, control characters, `..`, or Windows reserved device names are rejected. General API responses are capped at 8 MiB, while `/agent/generate` allows up to 64 MiB because payloads are base64-encoded inside a JSON message; if an agent response exceeds that cap, generation fails with `response too large`.

## Development

```sh
make build   # build bin/adaptix-mcp with ldflags version injection
make run     # run from source with version injection
make test    # go test ./... -race
make vet     # go vet ./...
```

### MCP Inspector

With your environment loaded (`set -a; . ./.env; set +a`):

```sh
# Interactive web UI
npx @modelcontextprotocol/inspector ./bin/adaptix-mcp

# CLI list (prints tool count/names without opening the UI)
npx @modelcontextprotocol/inspector --cli --method tools/list \
  -e ADAPTIX_URL=https://TEAMSERVER_HOST:4321/endpoint \
  -e ADAPTIX_PASS=REPLACE_WITH_OPERATOR_PASSWORD \
  -- ./bin/adaptix-mcp
```

The Inspector should report server name `adaptix-mcp` and list the 33 tools by default, 9 with `ADAPTIX_READ_ONLY=1`, and exactly the requested set with `ADAPTIX_TOOLS`.

### Test layout

- `cmd/adaptix-mcp/`: process entry point, flags/env startup behavior, and stdio end-to-end MCP test.
- `internal/config/`: environment/flag parsing and validation tests.
- `internal/adaptix/`: HTTPS client, JWT login/refresh, TLS trust, typed endpoint methods, and `httptest` request-shape/error tests.
- `internal/mcpserver/`: tool handlers, schemas/annotations, formatting/pagination, read-only/allowlist gate, fake API, in-memory MCP tests, and HTTP end-to-end mutation tests.

CI runs `go build ./...`, `go vet ./...`, and `go test ./... -race` on pushes and pull requests via `.github/workflows/ci.yml`, using the Go version from `go.mod` and Go module caching.

### Manual cross-build / release

If you need standalone binaries for other platforms:

```sh
VERSION="$(git describe --tags --always --dirty)"
mkdir -p dist
GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o dist/adaptix-mcp_linux_amd64 ./cmd/adaptix-mcp
GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o dist/adaptix-mcp_darwin_arm64 ./cmd/adaptix-mcp
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o dist/adaptix-mcp_windows_amd64.exe ./cmd/adaptix-mcp
```

Adjust `GOOS`/`GOARCH` as needed; `main.version` is the ldflag read by `cmd/adaptix-mcp`.
