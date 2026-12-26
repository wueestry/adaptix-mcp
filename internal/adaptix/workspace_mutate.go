package adaptix

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// ListenerConfig mirrors connector.ListenerConfig for the listener mutation
// endpoints. Config is a free-form JSON string interpreted by the listener
// extender and is passed through unchanged.
type ListenerConfig struct {
	ListenerName string `json:"name"`
	ConfigType   string `json:"type"`
	Config       string `json:"config"`
}

func (c *Client) CreateListener(ctx context.Context, req ListenerConfig) error {
	req, err := normalizeListenerConfig(req, true)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/listener/create", req, nil)
}

func (c *Client) EditListener(ctx context.Context, req ListenerConfig) error {
	req, err := normalizeListenerConfig(req, true)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/listener/edit", req, nil)
}

func (c *Client) StopListener(ctx context.Context, name, listenerType string) error {
	req, err := normalizeListenerControl(name, listenerType)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/listener/stop", req, nil)
}

func (c *Client) PauseListener(ctx context.Context, name, listenerType string) error {
	req, err := normalizeListenerControl(name, listenerType)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/listener/pause", req, nil)
}

func (c *Client) ResumeListener(ctx context.Context, name, listenerType string) error {
	req, err := normalizeListenerControl(name, listenerType)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/listener/resume", req, nil)
}

func normalizeListenerConfig(req ListenerConfig, requireConfig bool) (ListenerConfig, error) {
	name, err := requireTrimmed(req.ListenerName, "listener name")
	if err != nil {
		return ListenerConfig{}, err
	}
	listenerType, err := requireTrimmed(req.ConfigType, "listener type")
	if err != nil {
		return ListenerConfig{}, err
	}
	if requireConfig && strings.TrimSpace(req.Config) == "" {
		return ListenerConfig{}, fmt.Errorf("adaptix: listener config is required")
	}
	req.ListenerName = name
	req.ConfigType = listenerType
	return req, nil
}

func normalizeListenerControl(name, listenerType string) (ListenerConfig, error) {
	name, err := requireTrimmed(name, "listener name")
	if err != nil {
		return ListenerConfig{}, err
	}
	listenerType, err = requireTrimmed(listenerType, "listener type")
	if err != nil {
		return ListenerConfig{}, err
	}
	return ListenerConfig{ListenerName: name, ConfigType: listenerType}, nil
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
	if len(req.Creds) == 0 {
		return fmt.Errorf("adaptix: creds must contain at least one entry")
	}
	return c.do(ctx, http.MethodPost, "/creds/add", req, nil)
}

func (c *Client) EditCredential(ctx context.Context, req CredentialEditRequest) error {
	credID, err := requireTrimmed(req.CredID, "cred_id")
	if err != nil {
		return err
	}
	req.CredID = credID
	return c.do(ctx, http.MethodPost, "/creds/edit", req, nil)
}

func (c *Client) RemoveCredentials(ctx context.Context, req CredentialsRemoveRequest) error {
	ids, err := normalizeIDs(req.CredIDs, "cred_id_array")
	if err != nil {
		return err
	}
	req.CredIDs = ids
	return c.do(ctx, http.MethodPost, "/creds/remove", req, nil)
}

func (c *Client) SetCredentialTags(ctx context.Context, req CredentialsSetTagRequest) error {
	ids, err := normalizeIDs(req.IDs, "id_array")
	if err != nil {
		return err
	}
	req.IDs = ids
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
	if len(req.Targets) == 0 {
		return fmt.Errorf("adaptix: targets must contain at least one entry")
	}
	return c.do(ctx, http.MethodPost, "/targets/add", req, nil)
}

func (c *Client) EditTarget(ctx context.Context, req TargetEditRequest) error {
	targetID, err := requireTrimmed(req.TargetID, "t_target_id")
	if err != nil {
		return err
	}
	req.TargetID = targetID
	return c.do(ctx, http.MethodPost, "/targets/edit", req, nil)
}

func (c *Client) RemoveTargets(ctx context.Context, req TargetsRemoveRequest) error {
	ids, err := normalizeIDs(req.TargetIDs, "target_id_array")
	if err != nil {
		return err
	}
	req.TargetIDs = ids
	return c.do(ctx, http.MethodPost, "/targets/remove", req, nil)
}

func (c *Client) SetTargetTags(ctx context.Context, req TargetsSetTagRequest) error {
	ids, err := normalizeIDs(req.TargetIDs, "id_array")
	if err != nil {
		return err
	}
	req.TargetIDs = ids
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
	req, err := normalizeSocks5Tunnel(req)
	if err != nil {
		return "", err
	}
	return c.startTunnel(ctx, "/tunnel/start/socks5", req)
}

func (c *Client) StartSocks4Tunnel(ctx context.Context, req Socks4TunnelRequest) (string, error) {
	req, err := normalizeSocks4Tunnel(req)
	if err != nil {
		return "", err
	}
	return c.startTunnel(ctx, "/tunnel/start/socks4", req)
}

func (c *Client) StartLocalPortForwardTunnel(ctx context.Context, req LocalPortForwardRequest) (string, error) {
	req, err := normalizeLocalPortForward(req)
	if err != nil {
		return "", err
	}
	return c.startTunnel(ctx, "/tunnel/start/lportfwd", req)
}

func (c *Client) StartRemotePortForwardTunnel(ctx context.Context, req RemotePortForwardRequest) (string, error) {
	req, err := normalizeRemotePortForward(req)
	if err != nil {
		return "", err
	}
	return c.startTunnel(ctx, "/tunnel/start/rportfwd", req)
}

func (c *Client) StopTunnel(ctx context.Context, req TunnelStopRequest) error {
	tunnelID, err := requireTrimmed(req.TunnelID, "p_tunnel_id")
	if err != nil {
		return err
	}
	req.TunnelID = tunnelID
	return c.do(ctx, http.MethodPost, "/tunnel/stop", req, nil)
}

func (c *Client) SetTunnelInfo(ctx context.Context, req TunnelSetInfoRequest) error {
	tunnelID, err := requireTrimmed(req.TunnelID, "p_tunnel_id")
	if err != nil {
		return err
	}
	req.TunnelID = tunnelID
	return c.do(ctx, http.MethodPost, "/tunnel/set/info", req, nil)
}

func normalizeSocks5Tunnel(req Socks5TunnelRequest) (Socks5TunnelRequest, error) {
	base, err := normalizeTunnelBase(req.AgentID, req.LHost, req.LPort)
	if err != nil {
		return Socks5TunnelRequest{}, err
	}
	req.AgentID = base.AgentID
	req.LHost = base.LHost
	req.LPort = base.LPort
	if req.UseAuth {
		if strings.TrimSpace(req.Username) == "" {
			return Socks5TunnelRequest{}, fmt.Errorf("adaptix: username is required when use_auth is true")
		}
		if strings.TrimSpace(req.Password) == "" {
			return Socks5TunnelRequest{}, fmt.Errorf("adaptix: password is required when use_auth is true")
		}
	}
	return req, nil
}

func normalizeSocks4Tunnel(req Socks4TunnelRequest) (Socks4TunnelRequest, error) {
	base, err := normalizeTunnelBase(req.AgentID, req.LHost, req.LPort)
	if err != nil {
		return Socks4TunnelRequest{}, err
	}
	req.AgentID = base.AgentID
	req.LHost = base.LHost
	req.LPort = base.LPort
	return req, nil
}

func normalizeLocalPortForward(req LocalPortForwardRequest) (LocalPortForwardRequest, error) {
	base, err := normalizeTunnelBase(req.AgentID, req.LHost, req.LPort)
	if err != nil {
		return LocalPortForwardRequest{}, err
	}
	tHost, err := requireTrimmed(req.THost, "t_host")
	if err != nil {
		return LocalPortForwardRequest{}, err
	}
	if err := validatePort(req.TPort, "t_port"); err != nil {
		return LocalPortForwardRequest{}, err
	}
	req.AgentID = base.AgentID
	req.LHost = base.LHost
	req.LPort = base.LPort
	req.THost = tHost
	return req, nil
}

func normalizeRemotePortForward(req RemotePortForwardRequest) (RemotePortForwardRequest, error) {
	agentID, err := requireTrimmed(req.AgentID, "agent_id")
	if err != nil {
		return RemotePortForwardRequest{}, err
	}
	if err := validatePort(req.Port, "port"); err != nil {
		return RemotePortForwardRequest{}, err
	}
	tHost, err := requireTrimmed(req.THost, "t_host")
	if err != nil {
		return RemotePortForwardRequest{}, err
	}
	if err := validatePort(req.TPort, "t_port"); err != nil {
		return RemotePortForwardRequest{}, err
	}
	req.AgentID = agentID
	req.THost = tHost
	return req, nil
}

func normalizeTunnelBase(agentID, lHost string, lPort int) (Socks4TunnelRequest, error) {
	agentID, err := requireTrimmed(agentID, "agent_id")
	if err != nil {
		return Socks4TunnelRequest{}, err
	}
	lHost, err = requireTrimmed(lHost, "l_host")
	if err != nil {
		return Socks4TunnelRequest{}, err
	}
	if err := validatePort(lPort, "l_port"); err != nil {
		return Socks4TunnelRequest{}, err
	}
	return Socks4TunnelRequest{AgentID: agentID, LHost: lHost, LPort: lPort}, nil
}

func validatePort(port int, field string) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("adaptix: %s must be from 1 to 65535", field)
	}
	return nil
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
	service, err := requireTrimmed(req.Service, "service")
	if err != nil {
		return err
	}
	command, err := requireTrimmed(req.Command, "command")
	if err != nil {
		return err
	}
	req.Service = service
	req.Command = command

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
	if !strings.EqualFold(wrapper.Message, "success") && !strings.EqualFold(wrapper.Result, "ok") {
		return &APIError{Message: "unexpected service call response"}
	}
	return nil
}

func requireTrimmed(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("adaptix: %s is required", field)
	}
	return trimmed, nil
}

func normalizeIDs(ids []string, field string) ([]string, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("adaptix: %s must contain at least one id", field)
	}
	out := make([]string, 0, len(ids))
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, fmt.Errorf("adaptix: %s[%d] must not be empty", field, i)
		}
		out = append(out, id)
	}
	return out, nil
}
