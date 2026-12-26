package mcpserver

import (
	"context"
	"sync"
)

type fakeAPI struct {
	mu sync.Mutex

	calls map[string]int

	agents      []map[string]any
	tasks       []map[string]any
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

func (f *fakeAPI) ListCompletedTasks(_ context.Context, agentID string, limit, offset int) ([]map[string]any, error) {
	f.mu.Lock()
	f.taskAgentID = agentID
	f.taskLimit = limit
	f.taskOffset = offset
	f.mu.Unlock()
	if err := f.record("ListCompletedTasks"); err != nil {
		return nil, err
	}
	return f.tasks, nil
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
