package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

type tunnelSocks5Input struct {
	AgentID  string `json:"agent_id" jsonschema:"agent id on which to start the tunnel"`
	Listen   bool   `json:"listen" jsonschema:"true to bind/accept locally, false to connect"`
	Desc     string `json:"desc,omitempty" jsonschema:"tunnel description/info"`
	LHost    string `json:"l_host" jsonschema:"local bind or listen host"`
	LPort    int    `json:"l_port" jsonschema:"local port (1-65535)"`
	UseAuth  bool   `json:"use_auth,omitempty" jsonschema:"require SOCKS5 username/password authentication"`
	Username string `json:"username,omitempty" jsonschema:"SOCKS5 auth username (required when use_auth is true; never echoed)"`
	Password string `json:"password,omitempty" jsonschema:"SOCKS5 auth password (required when use_auth is true; never echoed)"`
}

type tunnelSocks4Input struct {
	AgentID string `json:"agent_id" jsonschema:"agent id on which to start the tunnel"`
	Listen  bool   `json:"listen" jsonschema:"true to bind/accept locally, false to connect"`
	Desc    string `json:"desc,omitempty" jsonschema:"tunnel description/info"`
	LHost   string `json:"l_host" jsonschema:"local bind or listen host"`
	LPort   int    `json:"l_port" jsonschema:"local port (1-65535)"`
}

type tunnelLocalPortForwardInput struct {
	AgentID string `json:"agent_id" jsonschema:"agent id on which to start the tunnel"`
	Listen  bool   `json:"listen" jsonschema:"true to bind/accept locally, false to connect"`
	Desc    string `json:"desc,omitempty" jsonschema:"tunnel description/info"`
	LHost   string `json:"l_host" jsonschema:"local bind or listen host"`
	LPort   int    `json:"l_port" jsonschema:"local port (1-65535)"`
	THost   string `json:"t_host" jsonschema:"target host"`
	TPort   int    `json:"t_port" jsonschema:"target port (1-65535)"`
}

type tunnelRemotePortForwardInput struct {
	AgentID string `json:"agent_id" jsonschema:"agent id on which to start the tunnel"`
	Listen  bool   `json:"listen" jsonschema:"true to bind/accept locally, false to connect"`
	Desc    string `json:"desc,omitempty" jsonschema:"tunnel description/info"`
	Port    int    `json:"port" jsonschema:"remote listen port (1-65535)"`
	THost   string `json:"t_host" jsonschema:"target host"`
	TPort   int    `json:"t_port" jsonschema:"target port (1-65535)"`
}

type tunnelStopInput struct {
	TunnelID string `json:"p_tunnel_id" jsonschema:"tunnel id to stop"`
}

type tunnelSetInfoInput struct {
	TunnelID string `json:"p_tunnel_id" jsonschema:"tunnel id whose info to update"`
	Info     string `json:"p_info" jsonschema:"new tunnel info/description string"`
}

type tunnelStartOutput struct {
	Action   string `json:"action"`
	TunnelID string `json:"tunnel_id"`
}

type tunnelStopOutput struct {
	Action   string `json:"action"`
	TunnelID string `json:"tunnel_id"`
}

type tunnelSetInfoOutput struct {
	Action   string `json:"action"`
	TunnelID string `json:"tunnel_id"`
}

func (t *tools) tunnelStartSocks5(ctx context.Context, _ *mcp.CallToolRequest, in tunnelSocks5Input) (*mcp.CallToolResult, tunnelStartOutput, error) {
	agentID, err := requireMutationString(in.AgentID, "agent_id")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	lHost, err := requireMutationString(in.LHost, "l_host")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	if err := validateMutationPort(in.LPort, "l_port"); err != nil {
		return nil, tunnelStartOutput{}, err
	}
	if in.UseAuth {
		if strings.TrimSpace(in.Username) == "" {
			return nil, tunnelStartOutput{}, fmt.Errorf("username is required when use_auth is true")
		}
		if strings.TrimSpace(in.Password) == "" {
			return nil, tunnelStartOutput{}, fmt.Errorf("password is required when use_auth is true")
		}
	}
	req := adaptix.Socks5TunnelRequest{
		AgentID:     agentID,
		Listen:      in.Listen,
		Description: in.Desc,
		LHost:       lHost,
		LPort:       in.LPort,
		UseAuth:     in.UseAuth,
		Username:    in.Username,
		Password:    in.Password,
	}
	id, err := t.api.StartSocks5Tunnel(ctx, req)
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	out := tunnelStartOutput{Action: "started", TunnelID: id}
	return t.f.result(out), out, nil
}

func (t *tools) tunnelStartSocks4(ctx context.Context, _ *mcp.CallToolRequest, in tunnelSocks4Input) (*mcp.CallToolResult, tunnelStartOutput, error) {
	agentID, err := requireMutationString(in.AgentID, "agent_id")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	lHost, err := requireMutationString(in.LHost, "l_host")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	if err := validateMutationPort(in.LPort, "l_port"); err != nil {
		return nil, tunnelStartOutput{}, err
	}
	req := adaptix.Socks4TunnelRequest{
		AgentID:     agentID,
		Listen:      in.Listen,
		Description: in.Desc,
		LHost:       lHost,
		LPort:       in.LPort,
	}
	id, err := t.api.StartSocks4Tunnel(ctx, req)
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	out := tunnelStartOutput{Action: "started", TunnelID: id}
	return t.f.result(out), out, nil
}

func (t *tools) tunnelStartLocalPortForward(ctx context.Context, _ *mcp.CallToolRequest, in tunnelLocalPortForwardInput) (*mcp.CallToolResult, tunnelStartOutput, error) {
	agentID, err := requireMutationString(in.AgentID, "agent_id")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	lHost, err := requireMutationString(in.LHost, "l_host")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	if err := validateMutationPort(in.LPort, "l_port"); err != nil {
		return nil, tunnelStartOutput{}, err
	}
	tHost, err := requireMutationString(in.THost, "t_host")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	if err := validateMutationPort(in.TPort, "t_port"); err != nil {
		return nil, tunnelStartOutput{}, err
	}
	req := adaptix.LocalPortForwardRequest{
		AgentID:     agentID,
		Listen:      in.Listen,
		Description: in.Desc,
		LHost:       lHost,
		LPort:       in.LPort,
		THost:       tHost,
		TPort:       in.TPort,
	}
	id, err := t.api.StartLocalPortForwardTunnel(ctx, req)
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	out := tunnelStartOutput{Action: "started", TunnelID: id}
	return t.f.result(out), out, nil
}

func (t *tools) tunnelStartRemotePortForward(ctx context.Context, _ *mcp.CallToolRequest, in tunnelRemotePortForwardInput) (*mcp.CallToolResult, tunnelStartOutput, error) {
	agentID, err := requireMutationString(in.AgentID, "agent_id")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	if err := validateMutationPort(in.Port, "port"); err != nil {
		return nil, tunnelStartOutput{}, err
	}
	tHost, err := requireMutationString(in.THost, "t_host")
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	if err := validateMutationPort(in.TPort, "t_port"); err != nil {
		return nil, tunnelStartOutput{}, err
	}
	req := adaptix.RemotePortForwardRequest{
		AgentID:     agentID,
		Listen:      in.Listen,
		Description: in.Desc,
		Port:        in.Port,
		THost:       tHost,
		TPort:       in.TPort,
	}
	id, err := t.api.StartRemotePortForwardTunnel(ctx, req)
	if err != nil {
		return nil, tunnelStartOutput{}, err
	}
	out := tunnelStartOutput{Action: "started", TunnelID: id}
	return t.f.result(out), out, nil
}

func (t *tools) tunnelStop(ctx context.Context, _ *mcp.CallToolRequest, in tunnelStopInput) (*mcp.CallToolResult, tunnelStopOutput, error) {
	tunnelID, err := requireMutationString(in.TunnelID, "p_tunnel_id")
	if err != nil {
		return nil, tunnelStopOutput{}, err
	}
	if err := t.api.StopTunnel(ctx, adaptix.TunnelStopRequest{TunnelID: tunnelID}); err != nil {
		return nil, tunnelStopOutput{}, err
	}
	out := tunnelStopOutput{Action: "stopped", TunnelID: tunnelID}
	return t.f.result(out), out, nil
}

func (t *tools) tunnelSetInfo(ctx context.Context, _ *mcp.CallToolRequest, in tunnelSetInfoInput) (*mcp.CallToolResult, tunnelSetInfoOutput, error) {
	tunnelID, err := requireMutationString(in.TunnelID, "p_tunnel_id")
	if err != nil {
		return nil, tunnelSetInfoOutput{}, err
	}
	if err := t.api.SetTunnelInfo(ctx, adaptix.TunnelSetInfoRequest{TunnelID: tunnelID, Info: in.Info}); err != nil {
		return nil, tunnelSetInfoOutput{}, err
	}
	out := tunnelSetInfoOutput{Action: "info_updated", TunnelID: tunnelID}
	return t.f.result(out), out, nil
}

func registerTunnelMutationTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_tunnel_start_socks4",
		Description: "Start a SOCKS4 tunnel via POST /tunnel/start/socks4 with {agent_id, listen, desc, l_host, l_port}. " +
			"Returns the server-issued tunnel_id. Not read-only; additive.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.tunnelStartSocks4)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_tunnel_start_socks5",
		Description: "Start a SOCKS5 tunnel via POST /tunnel/start/socks5 with {agent_id, listen, desc, l_host, l_port, " +
			"use_auth, username, password}. When use_auth is true username and password are required; auth secrets " +
			"are never echoed. Returns the server-issued tunnel_id. Not read-only; additive.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.tunnelStartSocks5)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_tunnel_start_lportfwd",
		Description: "Start a local port forward via POST /tunnel/start/lportfwd with {agent_id, listen, desc, l_host, " +
			"l_port, t_host, t_port}. Returns the server-issued tunnel_id. Not read-only; additive.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.tunnelStartLocalPortForward)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_tunnel_start_rportfwd",
		Description: "Start a remote port forward via POST /tunnel/start/rportfwd with {agent_id, listen, desc, port, " +
			"t_host, t_port}. Returns the server-issued tunnel_id. Not read-only; additive.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.tunnelStartRemotePortForward)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_tunnel_stop",
		Description: "Stop a tunnel via POST /tunnel/stop with {p_tunnel_id}. Destructive: tears down the tunnel.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: false},
	}, t.tunnelStop)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_tunnel_set_info",
		Description: "Update tunnel info via POST /tunnel/set/info with {p_tunnel_id, p_info}. Not read-only; additive metadata update.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false},
	}, t.tunnelSetInfo)
}
