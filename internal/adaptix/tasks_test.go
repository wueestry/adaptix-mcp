package adaptix

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestCancelDeleteTasksRequestShape(t *testing.T) {
	var (
		mu       sync.Mutex
		requests = make(map[string][]map[string]any)
		methods  []string
		auths    []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/task/", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		requests[r.URL.Path] = append(requests[r.URL.Path], body)
		methods = append(methods, r.Method)
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"message":"","ok":true}`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)
	ctx := context.Background()

	if err := client.CancelTasks(ctx, " agent-1 ", []string{" t1 ", "t2"}); err != nil {
		t.Fatalf("CancelTasks() error = %v", err)
	}
	if err := client.DeleteTasks(ctx, "agent-1", []string{"t3"}); err != nil {
		t.Fatalf("DeleteTasks() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/agent/task/cancel", "/agent/task/delete"} {
		got := requests[testEndpoint+path]
		if len(got) != 1 {
			t.Fatalf("%s requests = %d, want 1", path, len(got))
		}
		body := got[0]
		if len(body) != 2 {
			t.Errorf("%s body = %#v, want exactly agent_id and tasks_array", path, body)
		}
		if body["agent_id"] != "agent-1" {
			t.Errorf("%s agent_id = %v, want agent-1", path, body["agent_id"])
		}
	}
	cancelIDs, _ := json.Marshal(requests[testEndpoint+"/agent/task/cancel"][0]["tasks_array"])
	if string(cancelIDs) != `["t1","t2"]` {
		t.Errorf("cancel tasks_array = %s, want [\"t1\",\"t2\"]", cancelIDs)
	}
	deleteIDs, _ := json.Marshal(requests[testEndpoint+"/agent/task/delete"][0]["tasks_array"])
	if string(deleteIDs) != `["t3"]` {
		t.Errorf("delete tasks_array = %s, want [\"t3\"]", deleteIDs)
	}
	for i, method := range methods {
		if method != http.MethodPost {
			t.Errorf("request %d method = %q, want POST", i, method)
		}
		if auths[i] != "Bearer access-1" {
			t.Errorf("request %d Authorization = %q", i, auths[i])
		}
	}
}

func TestTaskActionValidationAndPartialErrors(t *testing.T) {
	t.Run("client validation", func(t *testing.T) {
		client := &Client{}
		ctx := context.Background()
		cases := []struct {
			name    string
			agentID string
			ids     []string
		}{
			{"blank agent", "  ", []string{"t1"}},
			{"no tasks", "agent-1", nil},
			{"blank task id", "agent-1", []string{"t1", " "}},
		}
		for _, tc := range cases {
			if err := client.CancelTasks(ctx, tc.agentID, tc.ids); err == nil {
				t.Errorf("CancelTasks(%s) error = nil, want validation error", tc.name)
			}
			if err := client.DeleteTasks(ctx, tc.agentID, tc.ids); err == nil {
				t.Errorf("DeleteTasks(%s) error = nil, want validation error", tc.name)
			}
		}
	})

	t.Run("partial failure messages preserved", func(t *testing.T) {
		const partial = "1. task t1 in process\n2. task t2 not found\n"
		mux := http.NewServeMux()
		mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
		})
		mux.HandleFunc(testEndpoint+"/agent/task/cancel", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, `{"message":"1. task t1 in process\n2. task t2 not found\n","ok":false}`)
		})
		mux.HandleFunc(testEndpoint+"/agent/task/delete", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, `{"message":"1. task t3 in process\n","ok":false}`)
		})
		srv, cert := newTLSServer(t, mux)
		client := newTestClient(t, srv, cert)
		ctx := context.Background()

		err := client.CancelTasks(ctx, "agent-1", []string{"t1", "t2"})
		if !errors.Is(err, ErrAPI) {
			t.Fatalf("CancelTasks error = %v, want ErrAPI", err)
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Message != partial {
			t.Errorf("CancelTasks APIError = %#v, want exact partial message %q", apiErr, partial)
		}
		if text := err.Error(); !strings.Contains(text, "task t1 in process") || !strings.Contains(text, "task t2 not found") {
			t.Errorf("CancelTasks error lost per-task failures: %q", text)
		}

		err = client.DeleteTasks(ctx, "agent-1", []string{"t3"})
		if !errors.Is(err, ErrAPI) {
			t.Fatalf("DeleteTasks error = %v, want ErrAPI", err)
		}
		if text := err.Error(); !strings.Contains(text, "task t3 in process") {
			t.Errorf("DeleteTasks error lost per-task failure: %q", text)
		}
	})
}

func TestGenerateAgentRequestAndDecode(t *testing.T) {
	filename := "beacon_linux_x64.bin"
	content := []byte{0x7f, 'E', 'L', 'F', 0x00, 0x01, 0x02, 0xff}
	encoded := base64.StdEncoding.EncodeToString([]byte(filename)) + ":" + base64.StdEncoding.EncodeToString(content)

	var (
		mu        sync.Mutex
		gotMethod string
		gotPath   string
		gotAuth   string
		gotBody   map[string]any
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/generate", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		mu.Unlock()
		writeJSON(w, http.StatusOK, `{"message":`+mustJSONString(encoded)+`,"ok":true}`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	agent, err := client.GenerateAgent(context.Background(), " beacon ", []string{" http1 ", "tcp1"}, `{"some":"config"}`)
	if err != nil {
		t.Fatalf("GenerateAgent() error = %v", err)
	}
	if agent.Filename != filename {
		t.Errorf("Filename = %q, want %q", agent.Filename, filename)
	}
	if string(agent.Content) != string(content) {
		t.Errorf("Content = %v, want %v", agent.Content, content)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotMethod != http.MethodPost || gotPath != testEndpoint+"/agent/generate" {
		t.Errorf("request = %s %s, want POST %s", gotMethod, gotPath, testEndpoint+"/agent/generate")
	}
	if gotAuth != "Bearer access-1" {
		t.Errorf("Authorization = %q, want Bearer access-1", gotAuth)
	}
	if len(gotBody) != 3 {
		t.Errorf("body = %#v, want exactly agent, listener_name and config", gotBody)
	}
	if gotBody["agent"] != "beacon" {
		t.Errorf("body.agent = %v, want beacon", gotBody["agent"])
	}
	if gotBody["config"] != `{"some":"config"}` {
		t.Errorf("body.config = %v, want unchanged config string", gotBody["config"])
	}
	listenersRaw, _ := json.Marshal(gotBody["listener_name"])
	if string(listenersRaw) != `["http1","tcp1"]` {
		t.Errorf("body.listener_name = %s, want [\"http1\",\"tcp1\"]", listenersRaw)
	}
}

func mustJSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestGenerateAgentAcceptsLargeResponse(t *testing.T) {
	filename := "large_agent.bin"
	// 6.5 MB decoded becomes ~8.67 MB of base64 text, exceeding the default
	// 8 MiB response cap for ordinary endpoints.
	content := bytes.Repeat([]byte{0xab, 0xcd, 0xef, 0x01}, 1_625_000)
	encoded := base64.StdEncoding.EncodeToString([]byte(filename)) + ":" + base64.StdEncoding.EncodeToString(content)
	response := `{"message":` + mustJSONString(encoded) + `,"ok":true}`
	if int64(len(response)) <= maxResponseBytes {
		t.Fatalf("test response length = %d, want > default maxResponseBytes=%d", len(response), maxResponseBytes)
	}
	if int64(len(response)) > maxAgentGenerateResponseBytes {
		t.Fatalf("test response length = %d, want <= maxAgentGenerateResponseBytes=%d", len(response), maxAgentGenerateResponseBytes)
	}

	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/generate", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, response)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	agent, err := client.GenerateAgent(context.Background(), "gopher", []string{"http1"}, `{"os":"linux"}`)
	if err != nil {
		t.Fatalf("GenerateAgent() error = %v", err)
	}
	if agent.Filename != filename {
		t.Errorf("Filename = %q, want %q", agent.Filename, filename)
	}
	if len(agent.Content) != len(content) {
		t.Fatalf("Content length = %d, want %d", len(agent.Content), len(content))
	}
	if !bytes.Equal(agent.Content, content) {
		t.Error("decoded agent content differs from original")
	}
}

func TestGenerateAgentResponseLimitEnforced(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/generate", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"ok":true,"message":"`+strings.Repeat("A", 128)+`"}`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	var env Envelope
	err := client.doWithLimit(context.Background(), http.MethodPost, "/agent/generate", map[string]any{}, &env, 64)
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("doWithLimit() error = %v, want ErrResponseTooLarge", err)
	}
	if !strings.Contains(err.Error(), "exceeded 64 bytes") {
		t.Errorf("error = %q, want enforced custom limit in message", err)
	}
}

func TestGenerateAgentRejectsMalformedResponses(t *testing.T) {
	filenameB64 := base64.StdEncoding.EncodeToString([]byte("agent.bin"))
	content := []byte{0x01, 0x02, 0x03}
	contentB64 := base64.StdEncoding.EncodeToString(content)

	cases := []struct {
		name       string
		response   string
		wantErr    string
		wantErrAPI string
	}{
		{
			name:     "missing separator",
			response: `{"ok":true,"message":"` + filenameB64 + contentB64 + `"}`,
			wantErr:  "expected <base64 filename>:<base64 content>",
		},
		{
			name:     "empty message",
			response: `{"ok":true,"message":""}`,
			wantErr:  "expected <base64 filename>:<base64 content>",
		},
		{
			name:     "too many separators",
			response: `{"ok":true,"message":"` + filenameB64 + `:` + contentB64 + `:extra"}`,
			wantErr:  "expected <base64 filename>:<base64 content>",
		},
		{
			name:     "invalid filename base64",
			response: `{"ok":true,"message":"!!!:` + contentB64 + `"}`,
			wantErr:  "invalid base64 filename",
		},
		{
			name:     "invalid content base64",
			response: `{"ok":true,"message":"` + filenameB64 + `:!!!"}`,
			wantErr:  "invalid base64 content",
		},
		{
			name:     "empty filename",
			response: `{"ok":true,"message":":` + contentB64 + `"}`,
			wantErr:  "empty filename",
		},
		{
			name:     "whitespace filename",
			response: `{"ok":true,"message":"` + base64.StdEncoding.EncodeToString([]byte("   ")) + `:` + contentB64 + `"}`,
			wantErr:  "empty filename",
		},
		{
			name:     "empty content",
			response: `{"ok":true,"message":"` + filenameB64 + `:"}`,
			wantErr:  "empty agent binary",
		},
		{
			name:       "api error envelope",
			response:   `{"ok":false,"message":"agent builder not found"}`,
			wantErrAPI: "agent builder not found",
		},
		{
			name:     "missing ok field",
			response: `{"message":"` + filenameB64 + `:` + contentB64 + `"}`,
			wantErr:  "missing ok=true",
		},
		{
			name:     "empty response body",
			response: ``,
			wantErr:  "missing ok=true",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
			})
			mux.HandleFunc(testEndpoint+"/agent/generate", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, tc.response)
			})
			srv, cert := newTLSServer(t, mux)
			client := newTestClient(t, srv, cert)

			agent, err := client.GenerateAgent(context.Background(), "beacon", []string{"http1"}, "")
			if err == nil {
				t.Fatalf("GenerateAgent() = %+v, want error", agent)
			}
			if agent != nil {
				t.Errorf("GenerateAgent() returned agent %+v alongside error", agent)
			}
			if tc.wantErrAPI != "" {
				if !errors.Is(err, ErrAPI) {
					t.Fatalf("error = %v, want ErrAPI", err)
				}
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Message != tc.wantErrAPI {
					t.Errorf("APIError = %#v, want %q", apiErr, tc.wantErrAPI)
				}
				return
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
			// Errors must not echo encoded response payloads.
			for _, echo := range []string{filenameB64, contentB64} {
				if echo != "" && strings.Contains(err.Error(), echo) {
					t.Errorf("error leaks response payload %q: %s", echo, err.Error())
				}
			}
		})
	}
}

func TestGenerateAgentValidation(t *testing.T) {
	client := &Client{}
	ctx := context.Background()
	if _, err := client.GenerateAgent(ctx, "  ", []string{"http1"}, ""); err == nil {
		t.Error("blank agent name error = nil, want error")
	}
	if _, err := client.GenerateAgent(ctx, "beacon", nil, ""); err == nil {
		t.Error("empty listener names error = nil, want error")
	}
	if _, err := client.GenerateAgent(ctx, "beacon", []string{"http1", "  "}, ""); err == nil {
		t.Error("blank listener name error = nil, want error")
	}
}
