# adaptix-mcp

An [MCP](https://modelcontextprotocol.io) server for the [AdaptixC2](https://github.com/Adaptix-Framework/AdaptixC2) teamserver. It runs as a standalone Go binary and talks to the teamserver's existing HTTPS REST API over stdio, so nothing in AdaptixC2 needs to change.

> **Authorized testing only.** This project is intended for authorized security testing and red team operations. Use it only against systems you are permitted to test.

## Status

The server runs over stdio and exposes read-only tools for listing agents, completed tasks, listeners, credentials (masked by default), targets, tunnels, services, downloads and screenshots; action tools `adaptix_run_command`, `adaptix_cancel_tasks`, `adaptix_delete_tasks` and `adaptix_generate_agent`; and workspace mutation tools for listeners (`adaptix_listener_create`, `adaptix_listener_edit`, `adaptix_listener_stop`, `adaptix_listener_pause`, `adaptix_listener_resume`), credentials (`adaptix_creds_add`, `adaptix_creds_edit`, `adaptix_creds_remove`, `adaptix_creds_set_tag`), targets (`adaptix_target_add`, `adaptix_target_edit`, `adaptix_target_remove`, `adaptix_target_set_tag`), tunnels (`adaptix_tunnel_start_socks4`, `adaptix_tunnel_start_socks5`, `adaptix_tunnel_start_lportfwd`, `adaptix_tunnel_start_rportfwd`, `adaptix_tunnel_stop`, `adaptix_tunnel_set_info`) and services (`adaptix_service_call`).

## Requirements

- Go 1.27.4 or newer to build
- A running AdaptixC2 v1.2 teamserver reachable over HTTPS

## Build and run

```sh
make build            # produces bin/adaptix-mcp with a version stamped from git
cp .env.example .env  # edit with your teamserver URL and credentials
set -a; . ./.env; set +a
./bin/adaptix-mcp
```

Running the binary directly starts the MCP server on **stdio**. Logs go to stderr, stdout carries only MCP protocol traffic.

### Try it with MCP Inspector

```sh
set -a; . ./.env; set +a
npx @modelcontextprotocol/inspector ./bin/adaptix-mcp
```

The Inspector should connect, report the server name `adaptix-mcp` and its version, and list the 33 tools: the 9 read-only tools (`adaptix_list_agents`, `adaptix_get_agent_tasks`, `adaptix_list_listeners`, `adaptix_list_credentials`, `adaptix_list_targets`, `adaptix_list_tunnels`, `adaptix_list_services`, `adaptix_list_downloads`, `adaptix_list_screenshots`), the action tools (`adaptix_run_command`, `adaptix_cancel_tasks`, `adaptix_delete_tasks`, `adaptix_generate_agent`) and the 20 workspace mutation tools listed under Status. With `ADAPTIX_READ_ONLY=1` only the 9 read-only tools are listed; `ADAPTIX_TOOLS` accepts exact tool names and rejects unknown names at startup with the valid tool list.

## Configuration

Environment variables can be overridden by flags on the command line (`url`, `user`, `pass`, `version`, `ca`, `insecure`, `read-only`).

| Variable | Flag | Default | Description |
| --- | --- | --- | --- |
| `ADAPTIX_URL` | `-url` | required | Full teamserver API base URL including endpoint prefix, e.g. `https://127.0.0.1:4321/endpoint`. Must be an absolute `http`/`https` URL with a host, without query or fragment. |
| `ADAPTIX_USER` | `-user` | empty | Operator username. May be empty when the teamserver runs with `only_password`. |
| `ADAPTIX_PASS` | `-pass` | required | Operator password. |
| `ADAPTIX_VERSION` | `-version` | `v1.2` | Client version string sent in the login body. |
| `ADAPTIX_CA_CERT` | `-ca` | empty | Path to a PEM certificate or bundle used to verify the teamserver TLS certificate. Recommended for Adaptix's self-signed `server.rsa.crt`. |
| `ADAPTIX_INSECURE_TLS` | `-insecure` | `false` | Skip TLS certificate verification. Lab use only. |
| `ADAPTIX_REQUEST_TIMEOUT` | — | `30s` | Per-request HTTP timeout. |
| `ADAPTIX_COMMAND_TIMEOUT` | — | `120s` | Default maximum time `run_command` waits for task output. |
| `ADAPTIX_MAX_OUTPUT` | — | `32768` | Maximum bytes of tool output returned to the model. |
| `ADAPTIX_READ_ONLY` | `-read-only` | `false` | Register only tools annotated as read-only. |
| `ADAPTIX_TOOLS` | — | empty | Optional comma-separated allowlist of exact tool names. Empty means all tools allowed by `ADAPTIX_READ_ONLY`. |
| `ADAPTIX_OUTPUT_DIR` | — | `./out` | Directory where generated agent binaries are written. |

Flags take precedence over environment variables. Run `./bin/adaptix-mcp -h` for the flag reference.

### Security notes

- **Prefer `ADAPTIX_PASS` over `-pass`.** Command line flags are visible to other local users in process listings (e.g. `ps`, `/proc/<pid>/cmdline`). Environment variables avoid that exposure; launchers that can pass a secret another way are even better.
- **Use `https://` for `ADAPTIX_URL`.** Plain `http://` is accepted for lab setups but logs a startup warning because the operator password is sent unencrypted. Provide `ADAPTIX_CA_CERT` instead of disabling verification with `ADAPTIX_INSECURE_TLS`.
- Credentials embedded in the URL (`https://user:pass@host/...`) are rejected so they cannot end up in logs or error messages.
- **Generated agent binaries are sensitive.** `adaptix_generate_agent` writes them to `ADAPTIX_OUTPUT_DIR` (created with mode `0700` if missing) as `0600` files named with the validated server filename; path separators, empty or whitespace-padded names, `.`/`..`, control characters and Windows reserved device names are rejected. The default `./out` directory is gitignored, but treat generated payloads like credentials.
- **Command and task output is not redacted.** Output returned by `adaptix_get_agent_tasks` and `adaptix_run_command` — including command lines, dumps and credential-harvesting module output — can contain passwords, hashes or tokens. Only `adaptix_list_credentials` masks secret values by default; treat command output as sensitive and avoid sharing transcripts carelessly.
- **Mutation tool results never echo secrets.** `adaptix_creds_add`, `adaptix_creds_edit` and `adaptix_tunnel_start_socks5` send passwords to the teamserver as required but return only counts, identifiers or tunnel ids. Listener `config` and `service_call` `args` are free-form pass-through strings interpreted by the teamserver-side listener/service; they are not logged by the MCP server, but avoid putting reusable secrets in transcripts or issue reports.

### `adaptix_run_command` caveats

- Calls with the same `agent_id` and `cmdline` are serialized, and completed tasks already claimed by or orphaned from earlier calls are skipped, so concurrent or retried identical commands do not receive the same task's output.
- `timeout_sec` defaults to `ADAPTIX_COMMAND_TIMEOUT` (120 s by default) and cannot exceed the lower of that value and 600 seconds. On expiry the tool returns `timed_out: true` with a hint to use `adaptix_get_agent_tasks`.
- Commands that the teamserver/extender handles locally (`TASK_TYPE_LOCAL`) are reported to the console and never inserted into the completed-task list, so `adaptix_run_command` cannot observe their completion and will report a timeout even though the command ran.
- `wait=false` returns right after dispatch; use `adaptix_get_agent_tasks` to fetch the output once the agent completes the task.

## Development

```sh
make test   # go test ./... -race
make vet    # go vet ./...
```

`go test` includes an end-to-end test that builds the binary and connects to it over stdio as an MCP client.
