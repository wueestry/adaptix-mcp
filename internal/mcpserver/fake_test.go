package mcpserver

import (
	"context"
	"sync"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
)

type fakeAPI struct {
	mu sync.Mutex

	calls map[string]int

	agents      []map[string]any
	tasks       []adaptix.TaskRecord
	listeners   []map[string]any
	credentials []map[string]any
	targets     []map[string]any
	tunnels     []map[string]any
	services    []map[string]any
	downloads   []map[string]any
	screenshots []map[string]any

	err error

	taskAgentID string
	taskLimit   int
	taskOffset  int

	// taskSequence, when non-empty, returns a different task page for each
	// ListCompletedTasks call (last entry repeats). Used by run_command tests.
	taskSequence [][]adaptix.TaskRecord
	taskCall     int
	// tasksFunc, when non-nil, overrides taskSequence/tasks and receives the
	// zero-based ListCompletedTasks call index.
	tasksFunc func(call int) []adaptix.TaskRecord

	executeRequests []adaptix.ExecuteCommandRequest
	executeErr      error

	cancelCalls []taskIDsCall
	cancelErr   error
	deleteCalls []taskIDsCall
	deleteErr   error

	generateCalls  []generateCall
	generateResult *adaptix.GeneratedAgent
	generateErr    error

	mutationCalls []mutationCall
	mutationErrs  map[string]error
	tunnelStartID string
}

type mutationCall struct {
	method string
	arg    any
}

func (f *fakeAPI) recordMutation(method string, arg any) error {
	f.mu.Lock()
	f.mutationCalls = append(f.mutationCalls, mutationCall{method: method, arg: arg})
	err := f.mutationErrs[method]
	f.mu.Unlock()
	if recErr := f.record(method); recErr != nil {
		return recErr
	}
	return err
}

func (f *fakeAPI) recordTunnelStart(method string, arg any) (string, error) {
	f.mu.Lock()
	f.mutationCalls = append(f.mutationCalls, mutationCall{method: method, arg: arg})
	err := f.mutationErrs[method]
	id := f.tunnelStartID
	if id == "" {
		id = "tunnel-1"
	}
	f.mu.Unlock()
	if recErr := f.record(method); recErr != nil {
		return "", recErr
	}
	return id, err
}

type taskIDsCall struct {
	agentID string
	taskIDs []string
}

type generateCall struct {
	agentName     string
	listenerNames []string
	config        string
}

func (f *fakeAPI) record(method string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = make(map[string]int)
	}
	f.calls[method]++
	return f.err
}

func (f *fakeAPI) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

func (f *fakeAPI) ListAgents(context.Context) ([]map[string]any, error) {
	if err := f.record("ListAgents"); err != nil {
		return nil, err
	}
	return f.agents, nil
}

func (f *fakeAPI) ListCompletedTasks(_ context.Context, agentID string, limit, offset int) ([]adaptix.TaskRecord, error) {
	f.mu.Lock()
	f.taskAgentID = agentID
	f.taskLimit = limit
	f.taskOffset = offset
	var tasks []adaptix.TaskRecord
	switch {
	case f.tasksFunc != nil:
		tasks = f.tasksFunc(f.taskCall)
	case len(f.taskSequence) > 0:
		idx := f.taskCall
		if idx >= len(f.taskSequence) {
			idx = len(f.taskSequence) - 1
		}
		tasks = f.taskSequence[idx]
	default:
		tasks = f.tasks
	}
	f.taskCall++
	f.mu.Unlock()
	if err := f.record("ListCompletedTasks"); err != nil {
		return nil, err
	}
	return tasks, nil
}

func (f *fakeAPI) ExecuteCommand(_ context.Context, payload adaptix.ExecuteCommandRequest) error {
	f.mu.Lock()
	f.executeRequests = append(f.executeRequests, payload)
	executeErr := f.executeErr
	f.mu.Unlock()
	if err := f.record("ExecuteCommand"); err != nil {
		return err
	}
	return executeErr
}

func (f *fakeAPI) CancelTasks(_ context.Context, agentID string, taskIDs []string) error {
	f.mu.Lock()
	f.cancelCalls = append(f.cancelCalls, taskIDsCall{agentID: agentID, taskIDs: append([]string(nil), taskIDs...)})
	err := f.cancelErr
	f.mu.Unlock()
	if recErr := f.record("CancelTasks"); recErr != nil {
		return recErr
	}
	return err
}

func (f *fakeAPI) DeleteTasks(_ context.Context, agentID string, taskIDs []string) error {
	f.mu.Lock()
	f.deleteCalls = append(f.deleteCalls, taskIDsCall{agentID: agentID, taskIDs: append([]string(nil), taskIDs...)})
	err := f.deleteErr
	f.mu.Unlock()
	if recErr := f.record("DeleteTasks"); recErr != nil {
		return recErr
	}
	return err
}

func (f *fakeAPI) GenerateAgent(_ context.Context, agentName string, listenerNames []string, config string) (*adaptix.GeneratedAgent, error) {
	f.mu.Lock()
	f.generateCalls = append(f.generateCalls, generateCall{
		agentName:     agentName,
		listenerNames: append([]string(nil), listenerNames...),
		config:        config,
	})
	result := f.generateResult
	err := f.generateErr
	f.mu.Unlock()
	if recErr := f.record("GenerateAgent"); recErr != nil {
		return nil, recErr
	}
	return result, err
}

func (f *fakeAPI) ListListeners(context.Context) ([]map[string]any, error) {
	if err := f.record("ListListeners"); err != nil {
		return nil, err
	}
	return f.listeners, nil
}

func (f *fakeAPI) ListCredentials(context.Context) ([]map[string]any, error) {
	if err := f.record("ListCredentials"); err != nil {
		return nil, err
	}
	return f.credentials, nil
}

func (f *fakeAPI) ListTargets(context.Context) ([]map[string]any, error) {
	if err := f.record("ListTargets"); err != nil {
		return nil, err
	}
	return f.targets, nil
}

func (f *fakeAPI) ListTunnels(context.Context) ([]map[string]any, error) {
	if err := f.record("ListTunnels"); err != nil {
		return nil, err
	}
	return f.tunnels, nil
}

func (f *fakeAPI) ListServices(context.Context) ([]map[string]any, error) {
	if err := f.record("ListServices"); err != nil {
		return nil, err
	}
	return f.services, nil
}

func (f *fakeAPI) ListDownloads(context.Context) ([]map[string]any, error) {
	if err := f.record("ListDownloads"); err != nil {
		return nil, err
	}
	return f.downloads, nil
}

func (f *fakeAPI) ListScreenshots(context.Context) ([]map[string]any, error) {
	if err := f.record("ListScreenshots"); err != nil {
		return nil, err
	}
	return f.screenshots, nil
}

func (f *fakeAPI) CreateListener(_ context.Context, req adaptix.ListenerConfig) error {
	return f.recordMutation("CreateListener", req)
}

func (f *fakeAPI) EditListener(_ context.Context, req adaptix.ListenerConfig) error {
	return f.recordMutation("EditListener", req)
}

func (f *fakeAPI) StopListener(_ context.Context, name, listenerType string) error {
	return f.recordMutation("StopListener", listenerControlCall{name: name, listenerType: listenerType})
}

func (f *fakeAPI) PauseListener(_ context.Context, name, listenerType string) error {
	return f.recordMutation("PauseListener", listenerControlCall{name: name, listenerType: listenerType})
}

func (f *fakeAPI) ResumeListener(_ context.Context, name, listenerType string) error {
	return f.recordMutation("ResumeListener", listenerControlCall{name: name, listenerType: listenerType})
}

type listenerControlCall struct {
	name         string
	listenerType string
}

func (f *fakeAPI) AddCredentials(_ context.Context, req adaptix.CredentialsAddRequest) error {
	return f.recordMutation("AddCredentials", req)
}

func (f *fakeAPI) EditCredential(_ context.Context, req adaptix.CredentialEditRequest) error {
	return f.recordMutation("EditCredential", req)
}

func (f *fakeAPI) RemoveCredentials(_ context.Context, req adaptix.CredentialsRemoveRequest) error {
	return f.recordMutation("RemoveCredentials", req)
}

func (f *fakeAPI) SetCredentialTags(_ context.Context, req adaptix.CredentialsSetTagRequest) error {
	return f.recordMutation("SetCredentialTags", req)
}

func (f *fakeAPI) AddTargets(_ context.Context, req adaptix.TargetsAddRequest) error {
	return f.recordMutation("AddTargets", req)
}

func (f *fakeAPI) EditTarget(_ context.Context, req adaptix.TargetEditRequest) error {
	return f.recordMutation("EditTarget", req)
}

func (f *fakeAPI) RemoveTargets(_ context.Context, req adaptix.TargetsRemoveRequest) error {
	return f.recordMutation("RemoveTargets", req)
}

func (f *fakeAPI) SetTargetTags(_ context.Context, req adaptix.TargetsSetTagRequest) error {
	return f.recordMutation("SetTargetTags", req)
}

func (f *fakeAPI) StartSocks4Tunnel(_ context.Context, req adaptix.Socks4TunnelRequest) (string, error) {
	return f.recordTunnelStart("StartSocks4Tunnel", req)
}

func (f *fakeAPI) StartSocks5Tunnel(_ context.Context, req adaptix.Socks5TunnelRequest) (string, error) {
	return f.recordTunnelStart("StartSocks5Tunnel", req)
}

func (f *fakeAPI) StartLocalPortForwardTunnel(_ context.Context, req adaptix.LocalPortForwardRequest) (string, error) {
	return f.recordTunnelStart("StartLocalPortForwardTunnel", req)
}

func (f *fakeAPI) StartRemotePortForwardTunnel(_ context.Context, req adaptix.RemotePortForwardRequest) (string, error) {
	return f.recordTunnelStart("StartRemotePortForwardTunnel", req)
}

func (f *fakeAPI) StopTunnel(_ context.Context, req adaptix.TunnelStopRequest) error {
	return f.recordMutation("StopTunnel", req)
}

func (f *fakeAPI) SetTunnelInfo(_ context.Context, req adaptix.TunnelSetInfoRequest) error {
	return f.recordMutation("SetTunnelInfo", req)
}

func (f *fakeAPI) CallService(_ context.Context, req adaptix.ServiceCallRequest) error {
	return f.recordMutation("CallService", req)
}
