package adaptix

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// ListenerConfig mirrors connector.ListenerConfig for the listener create and
// edit endpoints. Config is a free-form JSON string interpreted by the
// listener extender and is passed through unchanged.
type ListenerConfig struct {
	ListenerName string `json:"name"`
	ConfigType   string `json:"type"`
	Config       string `json:"config"`
}

// ListenerControlRequest is the request body for listener stop/pause/resume.
// Adaptix binds those routes into ListenerConfig but only reads name and type,
// so a separate struct avoids sending a misleading empty config field.
type ListenerControlRequest struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

func (c *Client) CreateListener(ctx context.Context, req ListenerConfig) error {
	return c.do(ctx, http.MethodPost, "/listener/create", req, nil)
}

func (c *Client) EditListener(ctx context.Context, req ListenerConfig) error {
	return c.do(ctx, http.MethodPost, "/listener/edit", req, nil)
}

func (c *Client) StopListener(ctx context.Context, req ListenerControlRequest) error {
	return c.do(ctx, http.MethodPost, "/listener/stop", req, nil)
}

func (c *Client) PauseListener(ctx context.Context, req ListenerControlRequest) error {
	return c.do(ctx, http.MethodPost, "/listener/pause", req, nil)
}

func (c *Client) ResumeListener(ctx context.Context, req ListenerControlRequest) error {
	return c.do(ctx, http.MethodPost, "/listener/resume", req, nil)
}

// CredentialAddEntry is one entry of the credentials add request. Adaptix
// accepts free-form maps with these keys (server/ts_creds.go). Secrets are
// never echoed in tool results; the client sends them untouched.
type CredentialAddEntry struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Realm    string `json:"realm"`
	Type     string `json:"type"`
	Tag      string `json:"tag"`
	Storage  string `json:"storage"`
	Host     string `json:"host"`
	AgentID  string `json:"agent_id,omitempty"`
}

type CredentialsAddRequest struct {
	Creds []CredentialAddEntry `json:"creds"`
}

// CredentialEditRequest mirrors connector.CredsEdit (tc_creds.go).
type CredentialEditRequest struct {
	CredID   string `json:"cred_id"`
	Username string `json:"username"`
	Password string `json:"password"`
	Realm    string `json:"realm"`
	Type     string `json:"type"`
	Tag      string `json:"tag"`
	Storage  string `json:"storage"`
	Host     string `json:"host"`
}

type CredentialsRemoveRequest struct {
	CredIDs []string `json:"cred_id_array"`
}

type CredentialsSetTagRequest struct {
	IDs []string `json:"id_array"`
	Tag string   `json:"tag"`
}

func (c *Client) AddCredentials(ctx context.Context, req CredentialsAddRequest) error {
	return c.do(ctx, http.MethodPost, "/creds/add", req, nil)
}

func (c *Client) EditCredential(ctx context.Context, req CredentialEditRequest) error {
	return c.do(ctx, http.MethodPost, "/creds/edit", req, nil)
}

func (c *Client) RemoveCredentials(ctx context.Context, req CredentialsRemoveRequest) error {
	return c.do(ctx, http.MethodPost, "/creds/remove", req, nil)
}

func (c *Client) SetCredentialTags(ctx context.Context, req CredentialsSetTagRequest) error {
	return c.do(ctx, http.MethodPost, "/creds/set/tag", req, nil)
}

// TargetAddEntry mirrors the map keys read by TsTargetsAdd
// (server/ts_targets.go), sent inside {"targets": [...]}.
type TargetAddEntry struct {
	Computer string `json:"computer"`
	Domain   string `json:"domain"`
	Address  string `json:"address"`
	OS       int    `json:"os"`
	OSDesk   string `json:"os_desk"`
	Tag      string `json:"tag"`
	Info     string `json:"info"`
	Alive    bool   `json:"alive"`
}

type TargetsAddRequest struct {
	Targets []TargetAddEntry `json:"targets"`
}

// TargetEditRequest mirrors connector.TargetEdit (tc_targets.go).
type TargetEditRequest struct {
	TargetID string `json:"t_target_id"`
	Computer string `json:"t_computer"`
	Domain   string `json:"t_domain"`
	Address  string `json:"t_address"`
	OS       int    `json:"t_os"`
	OSDesk   string `json:"t_os_desk"`
	Tag      string `json:"t_tag"`
	Info     string `json:"t_info"`
	Alive    bool   `json:"t_alive"`
}

type TargetsRemoveRequest struct {
	TargetIDs []string `json:"target_id_array"`
}

type TargetsSetTagRequest struct {
	TargetIDs []string `json:"id_array"`
	Tag       string   `json:"tag"`
}

func (c *Client) AddTargets(ctx context.Context, req TargetsAddRequest) error {
	return c.do(ctx, http.MethodPost, "/targets/add", req, nil)
}

func (c *Client) EditTarget(ctx context.Context, req TargetEditRequest) error {
	return c.do(ctx, http.MethodPost, "/targets/edit", req, nil)
}

func (c *Client) RemoveTargets(ctx context.Context, req TargetsRemoveRequest) error {
	return c.do(ctx, http.MethodPost, "/targets/remove", req, nil)
}

func (c *Client) SetTargetTags(ctx context.Context, req TargetsSetTagRequest) error {
	return c.do(ctx, http.MethodPost, "/targets/set/tag", req, nil)
}

// Tunnel request structs mirror connector/tc_tunnels.go exactly.
type Socks5TunnelRequest struct {
	AgentID     string `json:"agent_id"`
	Listen      bool   `json:"listen"`
	Description string `json:"desc"`
	LHost       string `json:"l_host"`
	LPort       int    `json:"l_port"`
	UseAuth     bool   `json:"use_auth"`
	Username    string `json:"username"`
	Password    string `json:"password"`
}

type Socks4TunnelRequest struct {
	AgentID     string `json:"agent_id"`
	Listen      bool   `json:"listen"`
	Description string `json:"desc"`
	LHost       string `json:"l_host"`
	LPort       int    `json:"l_port"`
}

type LocalPortForwardRequest struct {
	AgentID     string `json:"agent_id"`
	Listen      bool   `json:"listen"`
	Description string `json:"desc"`
	LHost       string `json:"l_host"`
	LPort       int    `json:"l_port"`
	THost       string `json:"t_host"`
	TPort       int    `json:"t_port"`
}

type RemotePortForwardRequest struct {
	AgentID     string `json:"agent_id"`
	Listen      bool   `json:"listen"`
	Description string `json:"desc"`
	Port        int    `json:"port"`
	THost       string `json:"t_host"`
	TPort       int    `json:"t_port"`
}

type TunnelStopRequest struct {
	TunnelID string `json:"p_tunnel_id"`
}

type TunnelSetInfoRequest struct {
	TunnelID string `json:"p_tunnel_id"`
	Info     string `json:"p_info"`
}

func (c *Client) StartSocks5Tunnel(ctx context.Context, req Socks5TunnelRequest) (string, error) {
	return c.startTunnel(ctx, "/tunnel/start/socks5", req)
}

func (c *Client) StartSocks4Tunnel(ctx context.Context, req Socks4TunnelRequest) (string, error) {
	return c.startTunnel(ctx, "/tunnel/start/socks4", req)
}

func (c *Client) StartLocalPortForwardTunnel(ctx context.Context, req LocalPortForwardRequest) (string, error) {
	return c.startTunnel(ctx, "/tunnel/start/lportfwd", req)
}

func (c *Client) StartRemotePortForwardTunnel(ctx context.Context, req RemotePortForwardRequest) (string, error) {
	return c.startTunnel(ctx, "/tunnel/start/rportfwd", req)
}

func (c *Client) StopTunnel(ctx context.Context, req TunnelStopRequest) error {
	return c.do(ctx, http.MethodPost, "/tunnel/stop", req, nil)
}

func (c *Client) SetTunnelInfo(ctx context.Context, req TunnelSetInfoRequest) error {
	return c.do(ctx, http.MethodPost, "/tunnel/set/info", req, nil)
}

func (c *Client) startTunnel(ctx context.Context, path string, req any) (string, error) {
	var env Envelope
	if err := c.do(ctx, http.MethodPost, path, req, &env); err != nil {
		return "", err
	}
	if !env.OK {
		return "", fmt.Errorf("adaptix: malformed tunnel start response: missing ok=true")
	}
	if strings.TrimSpace(env.Message) == "" {
		return "", fmt.Errorf("adaptix: tunnel start response missing tunnel id")
	}
	return env.Message, nil
}

// ServiceCallRequest mirrors the JSON body accepted by TcServiceCall
// (tc_services.go). Args is a free-form string interpreted by the service.
type ServiceCallRequest struct {
	Service string `json:"service"`
	Command string `json:"command"`
	Args    string `json:"args"`
}

// CallService invokes POST /service/call. The service handler responds
// {"message":"success","result":"ok"} on success and
// {"message":"error","error":"..."} (without an ok field) on failure.
func (c *Client) CallService(ctx context.Context, req ServiceCallRequest) error {
	var wrapper struct {
		Message string `json:"message"`
		Result  string `json:"result"`
		Error   string `json:"error"`
	}
	if err := c.do(ctx, http.MethodPost, "/service/call", req, &wrapper); err != nil {
		return err
	}
	if strings.EqualFold(wrapper.Message, "error") || wrapper.Error != "" {
		msg := strings.TrimSpace(wrapper.Error)
		if msg == "" {
			msg = "service call failed"
		}
		return &APIError{Message: msg}
	}
	if !strings.EqualFold(wrapper.Message, "success") || !strings.EqualFold(wrapper.Result, "ok") {
		return &APIError{Message: "unexpected service call response"}
	}
	return nil
}
