package adaptix

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestNewExecuteCommandRequest(t *testing.T) {
	t.Run("nil args becomes empty object", func(t *testing.T) {
		req, err := NewExecuteCommandRequest("agent-1", "shell whoami", nil)
		if err != nil {
			t.Fatalf("NewExecuteCommandRequest() error = %v", err)
		}
		if req.AgentID != "agent-1" || req.CmdLine != "shell whoami" || req.Data != "{}" ||
			req.UI || !req.WaitAnswer || req.AxHookID != "" || req.AxHandlerID != "" {
			t.Errorf("request = %+v", req)
		}
	})

	t.Run("empty map becomes empty object", func(t *testing.T) {
		req, err := NewExecuteCommandRequest("agent-1", "shell whoami", map[string]any{})
		if err != nil {
			t.Fatalf("NewExecuteCommandRequest() error = %v", err)
		}
		if req.Data != "{}" {
			t.Errorf("Data = %q, want {}", req.Data)
		}
	})

	t.Run("args are JSON-marshaled into data", func(t *testing.T) {
		req, err := NewExecuteCommandRequest("agent-1", "shell whoami", map[string]any{
			"command": "whoami",
			"count":   float64(2),
			"nested":  map[string]any{"flag": true},
		})
		if err != nil {
			t.Fatalf("NewExecuteCommandRequest() error = %v", err)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(req.Data), &got); err != nil {
			t.Fatalf("Data is not valid JSON (%q): %v", req.Data, err)
		}
		if got["command"] != "whoami" || got["count"] != float64(2) {
			t.Errorf("Data decoded = %#v", got)
		}
		nested, _ := got["nested"].(map[string]any)
		if nested == nil || nested["flag"] != true {
			t.Errorf("nested = %#v, want flag true", got["nested"])
		}
	})

	t.Run("unmarshalable args rejected", func(t *testing.T) {
		_, err := NewExecuteCommandRequest("agent-1", "shell whoami", map[string]any{
			"bad": func() {},
		})
		if err == nil || !strings.Contains(err.Error(), "encode command args") {
			t.Fatalf("error = %v, want encode command args error", err)
		}
	})
}

func TestExecuteCommandRequestShape(t *testing.T) {
	var (
		mu         sync.Mutex
		hits       int
		gotMethod  string
		gotPath    string
		gotCT      string
		gotAuth    string
		gotRawBody map[string]any
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/command/execute", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotCT = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotRawBody)
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"message":"","ok":true}`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	payload, err := NewExecuteCommandRequest("agent-1", "shell whoami", map[string]any{"command": "whoami"})
	if err != nil {
		t.Fatalf("NewExecuteCommandRequest() error = %v", err)
	}
	if err := client.ExecuteCommand(context.Background(), payload); err != nil {
		t.Fatalf("ExecuteCommand() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if hits != 1 {
		t.Fatalf("execute hits = %d, want 1", hits)
	}
	if gotMethod != http.MethodPost || gotPath != testEndpoint+"/agent/command/execute" {
		t.Errorf("request = %s %s, want POST %s", gotMethod, gotPath, testEndpoint+"/agent/command/execute")
	}
	if !strings.HasPrefix(gotCT, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", gotCT)
	}
	if gotAuth != "Bearer access-1" {
		t.Errorf("Authorization = %q, want Bearer access-1", gotAuth)
	}

	want := map[string]any{
		"id":            "agent-1",
		"ui":            false,
		"cmdline":       "shell whoami",
		"data":          `{"command":"whoami"}`,
		"ax_hook_id":    "",
		"ax_handler_id": "",
		"wait_answer":   true,
	}
	if len(gotRawBody) != len(want) {
		t.Errorf("body keys = %v, want exactly %d keys: %v", gotRawBody, len(want), want)
	}
	for k, v := range want {
		if gotRawBody[k] != v {
			t.Errorf("body[%q] = %#v, want %#v", k, gotRawBody[k], v)
		}
	}
}

func TestExecuteCommandErrorEnvelope(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/command/execute", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"message":"agent 'ghost' is not active","ok":false}`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	payload, err := NewExecuteCommandRequest("ghost", "shell id", nil)
	if err != nil {
		t.Fatalf("NewExecuteCommandRequest() error = %v", err)
	}
	err = client.ExecuteCommand(context.Background(), payload)
	if !errors.Is(err, ErrAPI) {
		t.Fatalf("ExecuteCommand() error = %v, want ErrAPI", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "agent 'ghost' is not active" {
		t.Errorf("APIError = %#v, want agent not active message", apiErr)
	}
}
