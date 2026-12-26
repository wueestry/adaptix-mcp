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
