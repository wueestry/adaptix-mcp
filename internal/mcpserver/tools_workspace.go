package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listInput struct {
	Offset int `json:"offset,omitempty" jsonschema:"number of items to skip before returning results (default 0); when a response is trimmed, its note reports the next offset"`
}

type listListenersOutput struct {
	Listeners []listenerSummary `json:"listeners"`
	ListMeta
}

type listenerSummary struct {
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
	Host      string `json:"host,omitempty"`
	Port      string `json:"port,omitempty"`
	AgentAddr string `json:"agent_addr,omitempty"`
	Status    string `json:"status,omitempty"`
	Created   int64  `json:"created,omitempty"`
}

type listCredentialsInput struct {
	IncludeSecrets bool `json:"include_secrets,omitempty" jsonschema:"include password values in plain text; default false masks secret values as [redacted]"`
	Offset         int  `json:"offset,omitempty" jsonschema:"number of credentials to skip before returning results (default 0)"`
}

type listCredentialsOutput struct {
	Credentials []credentialSummary `json:"credentials"`
	ListMeta
}

type credentialSummary struct {
	ID       string `json:"id"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Realm    string `json:"realm,omitempty"`
	Type     string `json:"type,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Storage  string `json:"storage,omitempty"`
	AgentID  string `json:"agent_id,omitempty"`
	Host     string `json:"host,omitempty"`
	Date     int64  `json:"date,omitempty"`
}

type listTargetsOutput struct {
	Targets []targetSummary `json:"targets"`
	ListMeta
}

type targetSummary struct {
	ID       string   `json:"id"`
	Computer string   `json:"computer,omitempty"`
	Domain   string   `json:"domain,omitempty"`
	Address  string   `json:"address,omitempty"`
	OS       string   `json:"os,omitempty"`
	Tag      string   `json:"tag,omitempty"`
	Alive    bool     `json:"alive"`
	Info     string   `json:"info,omitempty"`
	Date     int64    `json:"date,omitempty"`
	Agents   []string `json:"agents,omitempty"`
}

type listTunnelsOutput struct {
	Tunnels []tunnelSummary `json:"tunnels"`
	ListMeta
}

type tunnelSummary struct {
	ID        string `json:"id"`
	AgentID   string `json:"agent_id,omitempty"`
	Computer  string `json:"computer,omitempty"`
	Username  string `json:"username,omitempty"`
	Type      string `json:"type,omitempty"`
	Info      string `json:"info,omitempty"`
	Status    string `json:"status,omitempty"`
	Interface string `json:"interface,omitempty"`
	Port      string `json:"port,omitempty"`
	Client    string `json:"client,omitempty"`
	FHost     string `json:"fhost,omitempty"`
	FPort     string `json:"fport,omitempty"`
	AuthUser  string `json:"auth_user,omitempty"`
}

type listServicesOutput struct {
	Services []serviceSummary `json:"services"`
	ListMeta
}

type serviceSummary struct {
	Name string `json:"name"`
}

type listDownloadsOutput struct {
	Downloads []downloadSummary `json:"downloads"`
	ListMeta
}

type downloadSummary struct {
	FileID     string `json:"file_id"`
	AgentID    string `json:"agent_id,omitempty"`
	AgentName  string `json:"agent_name,omitempty"`
	User       string `json:"user,omitempty"`
	Computer   string `json:"computer,omitempty"`
	RemotePath string `json:"remote_path,omitempty"`
	TotalSize  int64  `json:"total_size"`
	RecvSize   int64  `json:"recv_size"`
	Date       int64  `json:"date,omitempty"`
	State      int    `json:"state"`
}

type listScreenshotsOutput struct {
	Screenshots []screenshotSummary `json:"screenshots"`
	ListMeta
}

type screenshotSummary struct {
	ID       string `json:"id"`
	User     string `json:"user,omitempty"`
	Computer string `json:"computer,omitempty"`
	Note     string `json:"note,omitempty"`
	Date     int64  `json:"date,omitempty"`
}

func (t *tools) listListeners(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, listListenersOutput, error) {
	raw, err := t.api.ListListeners(ctx)
	if err != nil {
		return nil, listListenersOutput{}, err
	}
	summaries := make([]listenerSummary, 0, len(raw))
	for _, item := range raw {
		summaries = append(summaries, listenerSummary{
			Name:      mapString(item, "l_name", "name"),
			Type:      mapString(item, "l_type", "type"),
			Protocol:  mapString(item, "l_protocol", "protocol"),
			Host:      mapString(item, "l_bind_host", "bind_host", "host"),
			Port:      mapString(item, "l_bind_port", "bind_port", "port"),
			AgentAddr: mapString(item, "l_agent_addr", "agent_addr"),
			Status:    mapString(item, "l_status", "status"),
			Created:   mapInt64(item, "a_create_time", "create_time"),
		})
	}
	kept, meta := t.f.fitPaged(summaries, 0, in.Offset)
	out := listListenersOutput{Listeners: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func (t *tools) listCredentials(ctx context.Context, _ *mcp.CallToolRequest, in listCredentialsInput) (*mcp.CallToolResult, listCredentialsOutput, error) {
	raw, err := t.api.ListCredentials(ctx)
	if err != nil {
		return nil, listCredentialsOutput{}, err
	}
	summaries := make([]credentialSummary, 0, len(raw))
	for _, item := range raw {
		// Mask secret-bearing fields before building the summary. Fields not
		// mapped into the summary (extra hashes, tokens) are never returned.
		masked := maskSecrets(item, in.IncludeSecrets)
		summaries = append(summaries, credentialSummary{
			ID:       mapString(masked, "c_creds_id", "cred_id", "id"),
			Username: mapString(masked, "c_username", "username"),
			Password: mapString(masked, "c_password", "password"),
			Realm:    mapString(masked, "c_realm", "realm"),
			Type:     mapString(masked, "c_type", "type"),
			Tag:      mapString(masked, "c_tag", "tag"),
			Storage:  mapString(masked, "c_storage", "storage"),
			AgentID:  mapString(masked, "c_agent_id", "agent_id"),
			Host:     mapString(masked, "c_host", "host"),
			Date:     mapInt64(masked, "c_date", "date"),
		})
	}
	kept, meta := t.f.fitPaged(summaries, 0, in.Offset)
	out := listCredentialsOutput{Credentials: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func (t *tools) listTargets(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, listTargetsOutput, error) {
	raw, err := t.api.ListTargets(ctx)
	if err != nil {
		return nil, listTargetsOutput{}, err
	}
	summaries := make([]targetSummary, 0, len(raw))
	for _, item := range raw {
		summaries = append(summaries, targetSummary{
			ID:       mapString(item, "t_target_id", "target_id", "id"),
			Computer: mapString(item, "t_computer", "computer"),
			Domain:   mapString(item, "t_domain", "domain"),
			Address:  mapString(item, "t_address", "address"),
			OS:       mapString(item, "t_os_desk", "t_os", "os"),
			Tag:      mapString(item, "t_tag", "tag"),
			Alive:    mapBool(item, "t_alive", "alive"),
			Info:     t.f.text(mapString(item, "t_info", "info")),
			Date:     mapInt64(item, "t_date", "date"),
			Agents:   mapStrings(item, "t_agents", "agents"),
		})
	}
	kept, meta := t.f.fitPaged(summaries, 0, in.Offset)
	out := listTargetsOutput{Targets: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func (t *tools) listTunnels(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, listTunnelsOutput, error) {
	raw, err := t.api.ListTunnels(ctx)
	if err != nil {
		return nil, listTunnelsOutput{}, err
	}
	summaries := make([]tunnelSummary, 0, len(raw))
	for _, item := range raw {
		// /tunnel/list returns currently managed tunnels; expose an explicit
		// status field (falling back to "active") without ever returning
		// p_auth_pass.
		status := mapString(item, "p_status", "status")
		if status == "" {
			status = "active"
		}
		summaries = append(summaries, tunnelSummary{
			ID:        mapString(item, "p_tunnel_id", "tunnel_id", "id"),
			AgentID:   mapString(item, "p_agent_id", "agent_id"),
			Computer:  mapString(item, "p_computer", "computer"),
			Username:  mapString(item, "p_username", "username"),
			Type:      mapString(item, "p_type", "type"),
			Info:      t.f.text(mapString(item, "p_info", "info")),
			Status:    status,
			Interface: mapString(item, "p_interface", "interface"),
			Port:      mapString(item, "p_port", "port"),
			Client:    mapString(item, "p_client", "client"),
			FHost:     mapString(item, "p_fhost", "fhost"),
			FPort:     mapString(item, "p_fport", "fport"),
			AuthUser:  mapString(item, "p_auth_user", "auth_user"),
		})
	}
	kept, meta := t.f.fitPaged(summaries, 0, in.Offset)
	out := listTunnelsOutput{Tunnels: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func (t *tools) listServices(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, listServicesOutput, error) {
	raw, err := t.api.ListServices(ctx)
	if err != nil {
		return nil, listServicesOutput{}, err
	}
	summaries := make([]serviceSummary, 0, len(raw))
	for _, item := range raw {
		// ServiceInfo.AX contains the whole AX script contents, not a path,
		// so only the service name is exposed.
		summaries = append(summaries, serviceSummary{
			Name: mapString(item, "Name", "name", "service", "s_name"),
		})
	}
	kept, meta := t.f.fitPaged(summaries, 0, in.Offset)
	out := listServicesOutput{Services: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func (t *tools) listDownloads(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, listDownloadsOutput, error) {
	raw, err := t.api.ListDownloads(ctx)
	if err != nil {
		return nil, listDownloadsOutput{}, err
	}
	summaries := make([]downloadSummary, 0, len(raw))
	for _, item := range raw {
		summaries = append(summaries, downloadSummary{
			FileID:     mapString(item, "d_file_id", "file_id", "id"),
			AgentID:    mapString(item, "d_agent_id", "agent_id"),
			AgentName:  mapString(item, "d_agent_name", "agent_name"),
			User:       mapString(item, "d_user", "user"),
			Computer:   mapString(item, "d_computer", "computer"),
			RemotePath: t.f.text(mapString(item, "d_remote_path", "remote_path")),
			TotalSize:  mapInt64(item, "d_total_size", "total_size"),
			RecvSize:   mapInt64(item, "d_recv_size", "recv_size"),
			Date:       mapInt64(item, "d_date", "date"),
			State:      mapInt(item, "d_state", "state"),
		})
	}
	kept, meta := t.f.fitPaged(summaries, 0, in.Offset)
	out := listDownloadsOutput{Downloads: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func (t *tools) listScreenshots(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, listScreenshotsOutput, error) {
	raw, err := t.api.ListScreenshots(ctx)
	if err != nil {
		return nil, listScreenshotsOutput{}, err
	}
	summaries := make([]screenshotSummary, 0, len(raw))
	for _, item := range raw {
		summaries = append(summaries, screenshotSummary{
			ID:       mapString(item, "s_screen_id", "screen_id", "id"),
			User:     mapString(item, "s_user", "user"),
			Computer: mapString(item, "s_computer", "computer"),
			Note:     t.f.text(mapString(item, "s_note", "note")),
			Date:     mapInt64(item, "s_date", "date"),
		})
	}
	kept, meta := t.f.fitPaged(summaries, 0, in.Offset)
	out := listScreenshotsOutput{Screenshots: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func registerWorkspaceTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_list_listeners",
		Description: "List configured Adaptix listeners with name, type, protocol, bind host/port, agent callback " +
			"address, status and creation time. Supports offset pagination. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listListeners)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_list_credentials",
		Description: "List stored credentials as summaries (id, username, realm, type, tag, storage, agent, host, " +
			"date). By default password values are masked as [redacted]; pass include_secrets=true to include " +
			"them. Hash/secret/token-bearing fields are never returned. Supports offset pagination. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listCredentials)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_list_targets",
		Description: "List stored targets with id, computer, domain, address, OS, tag, alive flag, info, date and " +
			"linked agent ids. Supports offset pagination. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listTargets)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_list_tunnels",
		Description: "List active tunnels with id, agent, computer, username, type, info, status, listen/client " +
			"addresses and ports, and SOCKS auth username. Tunnel auth passwords are never included. Supports " +
			"offset pagination. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listTunnels)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_list_services",
		Description: "List registered teamserver services by name. Supports offset pagination. AX script contents " +
			"are deliberately not returned. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listServices)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_list_downloads",
		Description: "List download metadata (file id, agent id/name, user, computer, remote path, total/received " +
			"size, date, state). File contents and local paths are not returned. Supports offset pagination. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listDownloads)

	addTool(srv, g, &mcp.Tool{
		Name:        "adaptix_list_screenshots",
		Description: "List screenshot metadata (id, user, computer, note, date). Image content is not returned. Supports offset pagination. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listScreenshots)
}
