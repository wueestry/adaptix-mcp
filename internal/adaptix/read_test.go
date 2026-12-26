package adaptix

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestReadMethodsHitExpectedEndpoints(t *testing.T) {
	var (
		mu   sync.Mutex
		uris []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			writeJSON(w, http.StatusUnauthorized, `{"message":"bad token","ok":false}`)
			return
		}
		mu.Lock()
		uris = append(uris, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		if r.URL.Path == testEndpoint+"/service/list" {
			// Upstream TcServiceList wraps a JSON-encoded array in a string.
			writeJSON(w, http.StatusOK, `{"message":"success","services":"[{\"marker\":\"value\"}]"}`)
			return
		}
		if r.URL.Path == testEndpoint+"/agent/task/list" {
			writeJSON(w, http.StatusOK, `[{"a_task_id":"task-1","a_task_type":1,"a_cmdline":"shell whoami","a_msg_type":2,"a_message":"ok","a_text":"output","a_start_time":1000,"a_finish_time":2000,"a_completed":true}]`)
			return
		}
		writeJSON(w, http.StatusOK, `[{"marker":"value"}]`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)
	ctx := context.Background()

	calls := []struct {
		name string
		call func() ([]map[string]any, error)
		want string
	}{
		{"ListAgents", func() ([]map[string]any, error) { return client.ListAgents(ctx) }, "GET " + testEndpoint + "/agent/list"},
		{"ListListeners", func() ([]map[string]any, error) { return client.ListListeners(ctx) }, "GET " + testEndpoint + "/listener/list"},
		{"ListCredentials", func() ([]map[string]any, error) { return client.ListCredentials(ctx) }, "GET " + testEndpoint + "/creds/list"},
		{"ListTargets", func() ([]map[string]any, error) { return client.ListTargets(ctx) }, "GET " + testEndpoint + "/targets/list"},
		{"ListTunnels", func() ([]map[string]any, error) { return client.ListTunnels(ctx) }, "GET " + testEndpoint + "/tunnel/list"},
		{"ListServices", func() ([]map[string]any, error) { return client.ListServices(ctx) }, "GET " + testEndpoint + "/service/list"},
		{"ListDownloads", func() ([]map[string]any, error) { return client.ListDownloads(ctx) }, "GET " + testEndpoint + "/download/list"},
		{"ListScreenshots", func() ([]map[string]any, error) { return client.ListScreenshots(ctx) }, "GET " + testEndpoint + "/screen/list"},
	}

	for _, tc := range calls {
		got, err := tc.call()
		if err != nil {
			t.Fatalf("%s error = %v", tc.name, err)
		}
		if len(got) != 1 || got[0]["marker"] != "value" {
			t.Errorf("%s result = %#v, want one decoded item", tc.name, got)
		}
	}

	tasks, err := client.ListCompletedTasks(ctx, "agent-1", 25, 5)
	if err != nil {
		t.Fatalf("ListCompletedTasks error = %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("ListCompletedTasks returned %d tasks, want 1", len(tasks))
	}
	if tasks[0].TaskID != "task-1" || tasks[0].TaskType != 1 || tasks[0].CmdLine != "shell whoami" ||
		tasks[0].MsgType != 2 || tasks[0].Message != "ok" || tasks[0].ClearText != "output" ||
		tasks[0].StartTime != 1000 || tasks[0].FinishTime != 2000 || !tasks[0].Completed {
		t.Errorf("TaskRecord = %+v", tasks[0])
	}

	wantURIs := make([]string, 0, len(calls)+1)
	for _, tc := range calls {
		wantURIs = append(wantURIs, tc.want)
	}
	wantURIs = append(wantURIs, "GET "+testEndpoint+"/agent/task/list?agent_id=agent-1&limit=25&offset=5")

	mu.Lock()
	defer mu.Unlock()
	if len(uris) != len(wantURIs) {
		t.Fatalf("requests = %v, want %v", uris, wantURIs)
	}
	for i, want := range wantURIs {
		if uris[i] != want {
			t.Errorf("request %d = %q, want %q", i, uris[i], want)
		}
	}
}

func TestReadMethodsPropagateAPIErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/agent/list", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"message":"database is locked","ok":false}`)
	})
	mux.HandleFunc(testEndpoint+"/creds/list", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusInternalServerError, `server error`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	_, err := client.ListAgents(context.Background())
	if !errors.Is(err, ErrAPI) {
		t.Errorf("ListAgents error = %v, want ErrAPI", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "database is locked" {
		t.Errorf("ListAgents APIError = %#v, want message %q", apiErr, "database is locked")
	}

	_, err = client.ListCredentials(context.Background())
	if err == nil || errors.Is(err, ErrAPI) {
		t.Errorf("ListCredentials error = %v, want HTTP error", err)
	}
}

func TestListCompletedTasksRejectsEmptyAgentID(t *testing.T) {
	client := &Client{}
	if _, err := client.ListCompletedTasks(context.Background(), "  ", 10, 0); err == nil {
		t.Fatal("ListCompletedTasks with blank agent_id error = nil, want error")
	}
}

func TestListServicesWrapperDecoding(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantLen   int
		wantAPI   string // expected *APIError message when ErrAPI
		wantError string // expected error substring for non-ErrAPI failures
	}{
		{
			name:    "success wrapper",
			body:    `{"message":"success","services":"[{\"Name\":\"svc1\",\"AX\":\"print(1)\"},{\"Name\":\"svc2\",\"AX\":\"print(2)\"}]"}`,
			wantLen: 2,
		},
		{
			name:    "empty array",
			body:    `{"message":"success","services":"[]"}`,
			wantLen: 0,
		},
		{
			name:    "empty services string",
			body:    `{"message":"success","services":""}`,
			wantLen: 0,
		},
		{
			name:    "error message with detail",
			body:    `{"message":"error","error":"service listing unavailable"}`,
			wantAPI: "service listing unavailable",
		},
		{
			name:    "error message without detail",
			body:    `{"message":"error"}`,
			wantAPI: "service list failed",
		},
		{
			name:      "malformed services json",
			body:      `{"message":"success","services":"[not-json"}`,
			wantError: "decode service list",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
			})
			mux.HandleFunc(testEndpoint+"/service/list", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, tt.body)
			})
			srv, cert := newTLSServer(t, mux)
			client := newTestClient(t, srv, cert)

			got, err := client.ListServices(context.Background())
			if tt.wantAPI != "" {
				if !errors.Is(err, ErrAPI) {
					t.Fatalf("ListServices error = %v, want ErrAPI", err)
				}
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Message != tt.wantAPI {
					t.Fatalf("APIError = %#v, want message %q", apiErr, tt.wantAPI)
				}
				return
			}
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("ListServices error = %v, want substring %q", err, tt.wantError)
				}
				if errors.Is(err, ErrAPI) {
					t.Errorf("ListServices error = %v, malformed services field must not be ErrAPI", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ListServices error = %v", err)
			}
			if len(got) != tt.wantLen {
				t.Errorf("len(services) = %d, want %d", len(got), tt.wantLen)
			}
			if tt.wantLen > 0 && got[0]["Name"] != "svc1" {
				t.Errorf("services[0] = %#v, want Name svc1", got[0])
			}
		})
	}
}

func TestReadMethodsHandleUnparseableJSON(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(testEndpoint+"/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"access_token":"access-1","refresh_token":"refresh-1"}`)
	})
	mux.HandleFunc(testEndpoint+"/targets/list", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	srv, cert := newTLSServer(t, mux)
	client := newTestClient(t, srv, cert)

	_, err := client.ListTargets(context.Background())
	if err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("ListTargets error = %v, want decode error", err)
	}
}
