package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listAgentsInput struct {
	Limit      int  `json:"limit,omitempty" jsonschema:"maximum number of agents to return (default 50, maximum 500)"`
	Offset     int  `json:"offset,omitempty" jsonschema:"number of matching agents to skip before applying limit (default 0)"`
	ActiveOnly bool `json:"active_only,omitempty" jsonschema:"only include active agents (mark is not Terminated, Inactive, Disconnect or Unlink)"`
}

type agentSummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Listener   string `json:"listener,omitempty"`
	Computer   string `json:"computer,omitempty"`
	User       string `json:"user,omitempty"`
	Domain     string `json:"domain,omitempty"`
	OS         string `json:"os,omitempty"`
	Process    string `json:"process,omitempty"`
	PID        string `json:"pid,omitempty"`
	IP         string `json:"ip,omitempty"`
	InternalIP string `json:"internal_ip,omitempty"`
	Last       int64  `json:"last"`
	Active     bool   `json:"active"`
	Mark       string `json:"mark,omitempty"`
	Tags       string `json:"tags,omitempty"`
}

type listAgentsOutput struct {
	Agents []agentSummary `json:"agents"`
	ListMeta
}

type getAgentTasksInput struct {
	AgentID string `json:"agent_id" jsonschema:"agent identifier whose completed tasks to list"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum number of completed tasks to return (default 25, maximum 200)"`
	Offset  int    `json:"offset,omitempty" jsonschema:"number of newest completed tasks to skip for pagination (default 0)"`
}

type taskSummary struct {
	TaskID    string `json:"task_id"`
	Type      int    `json:"type"`
	CmdLine   string `json:"cmdline"`
	MsgType   int    `json:"msg_type"`
	Message   string `json:"message,omitempty"`
	Text      string `json:"text,omitempty"`
	Start     int64  `json:"start,omitempty"`
	Finish    int64  `json:"finish,omitempty"`
	Completed bool   `json:"completed"`
}

type getAgentTasksOutput struct {
	AgentID string        `json:"agent_id"`
	Tasks   []taskSummary `json:"tasks"`
	ListMeta
}

// inactiveAgentMarks mirrors the Adaptix GUI's rule for inactive agents.
var inactiveAgentMarks = map[string]bool{
	"Terminated": true,
	"Inactive":   true,
	"Disconnect": true,
	"Unlink":     true,
}

func agentIsActive(item map[string]any) bool {
	return !inactiveAgentMarks[mapString(item, "a_mark", "mark")]
}

func (t *tools) listAgents(ctx context.Context, _ *mcp.CallToolRequest, in listAgentsInput) (*mcp.CallToolResult, listAgentsOutput, error) {
	raw, err := t.api.ListAgents(ctx)
	if err != nil {
		return nil, listAgentsOutput{}, err
	}
	limit := clampLimit(in.Limit, 50, 500)

	summaries := make([]agentSummary, 0, len(raw))
	for _, item := range raw {
		active := agentIsActive(item)
		if in.ActiveOnly && !active {
			continue
		}
		externalIP := mapString(item, "a_external_ip", "external_ip")
		internalIP := mapString(item, "a_internal_ip", "internal_ip")
		ip := externalIP
		if ip == "" {
			ip = internalIP
		}
		summaries = append(summaries, agentSummary{
			ID:         mapString(item, "a_id", "id"),
			Name:       mapString(item, "a_name", "name"),
			Listener:   mapString(item, "a_listener", "listener"),
			Computer:   mapString(item, "a_computer", "computer"),
			User:       mapString(item, "a_username", "a_user", "user"),
			Domain:     mapString(item, "a_domain", "domain"),
			OS:         mapString(item, "a_os_desc", "a_os", "os"),
			Process:    mapString(item, "a_process", "process"),
			PID:        mapString(item, "a_pid", "pid"),
			IP:         ip,
			InternalIP: internalIP,
			Last:       mapInt64(item, "a_last_tick", "last_tick"),
			Active:     active,
			Mark:       mapString(item, "a_mark", "mark"),
			Tags:       mapString(item, "a_tags", "tags"),
		})
	}

	kept, meta := t.f.fitPaged(summaries, limit, in.Offset)
	out := listAgentsOutput{Agents: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func (t *tools) getAgentTasks(ctx context.Context, _ *mcp.CallToolRequest, in getAgentTasksInput) (*mcp.CallToolResult, getAgentTasksOutput, error) {
	agentID := strings.TrimSpace(in.AgentID)
	if agentID == "" {
		return nil, getAgentTasksOutput{}, fmt.Errorf("agent_id is required")
	}
	limit := clampLimit(in.Limit, 25, 200)
	offset := in.Offset
	if offset < 0 {
		offset = 0
	}

	raw, err := t.api.ListCompletedTasks(ctx, agentID, limit, offset)
	if err != nil {
		return nil, getAgentTasksOutput{}, err
	}

	summaries := make([]taskSummary, 0, len(raw))
	for _, item := range raw {
		summaries = append(summaries, taskSummary{
			TaskID:    mapString(item, "a_task_id", "t_task_id", "task_id"),
			Type:      mapInt(item, "a_task_type", "t_type"),
			CmdLine:   t.f.text(mapString(item, "a_cmdline", "t_command_line", "cmdline")),
			MsgType:   mapInt(item, "a_msg_type", "t_message_type"),
			Message:   t.f.text(mapString(item, "a_message", "t_message", "message")),
			Text:      t.f.text(mapString(item, "a_text", "t_clear_text", "text")),
			Start:     mapInt64(item, "a_start_time", "t_start_date"),
			Finish:    mapInt64(item, "a_finish_time", "t_finish_date"),
			Completed: mapBool(item, "a_completed", "t_completed"),
		})
	}
	kept, meta := t.f.fitList(summaries, len(summaries), limit, offset)
	out := getAgentTasksOutput{AgentID: agentID, Tasks: kept, ListMeta: meta}
	return t.f.result(out), out, nil
}

func registerAgentTools(srv *mcp.Server, g *gate, t *tools) {
	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_list_agents",
		Description: "List Adaptix agents with compact summaries: id, name, listener, computer, user, domain, " +
			"OS, process, PID, IP, internal_ip, last tick, active flag, mark and tags. Optional limit defaults to 50 " +
			"(maximum 500); offset skips matching agents for pagination; active_only filters out Terminated, " +
			"Inactive, Disconnect and Unlink agents. When items are omitted by limit or output size, total, " +
			"truncated, note and next_offset are reported. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.listAgents)

	addTool(srv, g, &mcp.Tool{
		Name: "adaptix_get_agent_tasks",
		Description: "List completed tasks for an agent, newest first, as summaries with task_id, type, cmdline, " +
			"msg_type, message, output text (truncated), start/finish timestamps and completed flag. " +
			"Requires agent_id; limit defaults to 25 (maximum 200) and offset paginates. Text fields are " +
			"truncated and the whole result respects the configured output limit; when output is size-trimmed, " +
			"next_offset reports offset + returned count for the next call. Output is not redacted and may " +
			"contain secrets from command output. Read-only.",
		Annotations: readOnlyAnnotations(),
	}, t.getAgentTasks)
}
