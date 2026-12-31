package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/validflow/ccneed-cli/internal/api"
	"github.com/validflow/ccneed-cli/internal/cli"
)

const taskThread = "00000000-0000-0000-0000-000000000111"
const taskTurn = "00000000-0000-0000-0000-000000000222"

func TestTasksSaveExactPublicSnapshotWithoutOverwriting(t *testing.T) {
	for _, command := range []string{"get", "watch"} {
		t.Run(command, func(t *testing.T) {
			filename := filepath.Join(t.TempDir(), "snapshot.json")
			var calls atomic.Int32
			handler := func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_, _ = fmt.Fprint(w, taskFixture("completed"))
			}
			args := append(taskArgs(command), "--output", filename)
			code, output := runTaskCommand(t, handler, args...)
			data, err := os.ReadFile(filename)
			if code != 0 || err != nil || string(data) != output || strings.Contains(string(data), "private-") {
				t.Fatalf("exit=%d err=%v file=%s stdout=%s", code, err, data, output)
			}
			code, output = runTaskCommand(t, handler, args...)
			preserved, err := os.ReadFile(filename)
			if code == 0 || calls.Load() != 1 || !strings.Contains(output, "output_exists") || err != nil || string(preserved) != string(data) {
				t.Fatalf("overwrite exit=%d calls=%d err=%v output=%s", code, calls.Load(), err, output)
			}
		})
	}
}

func TestTasksSnapshotFailuresDoNotPublishAFile(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "snapshot.json")
	code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}, append(taskArgs("get"), "--output", filename)...)
	if _, err := os.Lstat(filename); code == 0 || !os.IsNotExist(err) || !strings.Contains(output, "not_found") {
		t.Fatalf("exit=%d file err=%v output=%s", code, err, output)
	}
}

func taskFixture(status string) string {
	return fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":%q,"cloud_status":%q,"answer":"公开结论","artifacts":[],"execution_id":"private-execution","reasoning":"private-reasoning"}`, taskThread, taskTurn, status, status)
}

func runTaskCommand(t *testing.T, handler http.HandlerFunc, args ...string) (int, string) {
	t.Helper()
	server := httptest.NewServer(handler)
	defer server.Close()
	var stdout, stderr bytes.Buffer
	options := cli.Options{Stdout: &stdout, Stderr: &stderr, Connect: func(_ context.Context, origin string) (*api.Client, error) {
		return api.New(origin, "test-only-value", nil)
	}}
	code := cli.Run(context.Background(), append([]string{"--api-url", server.URL}, args...), options)
	return code, stdout.String()
}

func taskArgs(command string) []string {
	return []string{"tasks", command, "--thread-id", taskThread, "--turn-id", taskTurn}
}

func TestTasksGetUsesOwnedPublicSnapshot(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		want := "/api/v1/threads/" + taskThread + "/turns/" + taskTurn
		if r.Method != "GET" || r.URL.Path != want || r.Header.Get("Authorization") != "Bearer test-only-value" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprint(w, taskFixture("completed"))
	}, taskArgs("get")...)
	if code != 0 || !strings.Contains(output, `"answer":"公开结论"`) || !json.Valid([]byte(output)) || strings.Contains(output, "private-") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestTasksGetPaginatesOnlyRequestedTurn(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "2" || r.URL.Query().Get("after_seq") != "7" {
			t.Errorf("unexpected progress query: %s", r.URL.RawQuery)
		}
		_, _ = fmt.Fprintf(w, `{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"running","cloud_status":"running","artifacts":[],"progress":{"events":[{"seq":8,"at":"2026-10-16T00:00:00Z","stage":"analysis","state":"started","summary":"Analyzing data"}],"has_more":false,"next_after_seq":8}}`, taskThread, taskTurn)
	}, append(taskArgs("get"), "--limit", "2", "--after-seq", "7")...)
	if code != 0 || !strings.Contains(output, `"next_after_seq":8`) || strings.Contains(output, "/insightflow/") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
	var payload struct {
		WebURL string `json:"web_url"`
	}
	if err := json.Unmarshal([]byte(output), &payload); err != nil || !strings.HasSuffix(payload.WebURL, "/app/threads/"+taskThread) {
		t.Fatalf("expected web_url ending with /app/threads/%s, got %q (err=%v)", taskThread, payload.WebURL, err)
	}
}

func TestTasksGetZeroAfterCursorRequestsInitialChronologicalPage(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after_seq") != "0" {
			t.Errorf("expected explicit initial cursor, got %s", r.URL.RawQuery)
		}
		_, _ = fmt.Fprintf(w, `{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"running","cloud_status":"running","artifacts":[],"progress":{"events":[{"seq":1,"stage":"work","state":"started","summary":"Research started"}],"has_more":false,"next_after_seq":1}}`, taskThread, taskTurn)
	}, append(taskArgs("get"), "--after-seq", "0")...)
	if code != 0 || !strings.Contains(output, `"next_after_seq":1`) {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestTasksWatchReturnsWaitingUserWithoutPollingAgain(t *testing.T) {
	var calls atomic.Int32
	body := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"waiting_user","cloud_status":"paused","pending_action":{"action_id":"choice-one","action_type":"ask_user","reason":"选择平台","resume_schema":{"type":"object","required":["platform"]},"suggested":{"options":["rednote","douyin"]}},"artifacts":[],"progress":{"events":[{"seq":12,"stage":"work","state":"waiting_user","summary":"Work step waiting user."}],"has_more":false,"next_after_seq":12}}`, taskThread, taskTurn)
	code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, body)
	}, append(taskArgs("watch"), "--timeout", "1s")...)
	if code != 0 || calls.Load() != 1 || !strings.Contains(output, `"stop_reason":"waiting_user"`) || !strings.Contains(output, `"action_id":"choice-one"`) || !strings.Contains(output, `"next_after_seq":12`) {
		t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
	}
}

func TestTasksWatchTimeoutPreservesLastCloudStateWithoutWrites(t *testing.T) {
	var calls atomic.Int32
	body := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"running","cloud_status":"running","artifacts":[]}`, taskThread, taskTurn)
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" {
			t.Error("watch wrote to cloud")
		}
		_, _ = fmt.Fprint(w, body)
	}, append(taskArgs("watch"), "--timeout", "1s")...)
	if code != 0 || calls.Load() != 1 || !strings.Contains(output, `"stop_reason":"timeout"`) || !strings.Contains(output, `"status":"running"`) || !strings.Contains(output, taskTurn) {
		t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
	}
	var payload struct {
		WebURL string `json:"web_url"`
	}
	if err := json.Unmarshal([]byte(output), &payload); err != nil || !strings.HasSuffix(payload.WebURL, "/app/threads/"+taskThread) {
		t.Fatalf("expected watch web_url ending with /app/threads/%s, got %q (err=%v)", taskThread, payload.WebURL, err)
	}
}

func TestTasksWatchInitialTimeoutFallbackUsesCanonicalThreadWebURL(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}, append(taskArgs("watch"), "--timeout", "1s")...)
	if code != 0 || !strings.Contains(output, `"stop_reason":"timeout"`) || strings.Contains(output, "/insightflow/") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
	var payload struct {
		Status string `json:"status"`
		WebURL string `json:"web_url"`
	}
	if err := json.Unmarshal([]byte(output), &payload); err != nil || payload.Status != "unknown" || !strings.HasSuffix(payload.WebURL, "/app/threads/"+taskThread) {
		t.Fatalf("expected fallback web_url ending with /app/threads/%s, got status=%q web_url=%q (err=%v)", taskThread, payload.Status, payload.WebURL, err)
	}
}

func TestTasksRejectWrongIdentityAndMalformedState(t *testing.T) {
	for _, body := range []string{
		strings.ReplaceAll(taskFixture("completed"), taskTurn, taskThread),
		taskFixture("not-a-status"),
		strings.ReplaceAll(taskFixture("completed"), `"completed"`, `"waiting_user"`),
	} {
		code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, body) }, taskArgs("get")...)
		if code == 0 || !strings.Contains(output, `"code":"invalid_response"`) {
			t.Fatalf("exit=%d output=%s", code, output)
		}
	}
}

func TestTasksGetDoesNotExposeDeniedTurnResponse(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"private-turn-secret"}`)
	}, taskArgs("get")...)
	if code == 0 || !strings.Contains(output, `"code":"not_found"`) || strings.Contains(output, "private-turn-secret") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestTasksValidateArgumentsBeforeConnection(t *testing.T) {
	for _, args := range [][]string{
		{"tasks", "get", "--thread-id", "../bad", "--turn-id", taskTurn},
		append(taskArgs("watch"), "--timeout", "0s"),
		append(taskArgs("watch"), "--timeout", "11m"),
		append(taskArgs("watch"), "--after-action-id", ""),
		append(taskArgs("watch"), "--after-action-id", "bad action id"),
		append(taskArgs("get"), "--limit", "0"),
		append(taskArgs("get"), "--before-seq", "7", "--after-seq", "8"),
		append(taskArgs("get"), "--after-seq", "-1"),
	} {
		var calls atomic.Int32
		var stdout, stderr bytes.Buffer
		code := cli.Run(context.Background(), args, cli.Options{Stdout: &stdout, Stderr: &stderr, Connect: func(context.Context, string) (*api.Client, error) {
			calls.Add(1)
			return nil, &api.Error{Code: "unexpected"}
		}})
		if code == 0 || calls.Load() != 0 || !strings.Contains(stdout.String(), `"code":"invalid_input"`) {
			t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), stdout.String())
		}
	}
}

func TestTasksGetAcceptsToolNamePlanningExternalProgressAndTodos(t *testing.T) {
	body := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"waiting_user","cloud_status":"paused","pending_action":{"action_id":"upload-1","action_type":"tool_approval","tool_name":"RequestFileUpload","reason":"请上传竞品截图","resume_schema":{"type":"object","required":["decision"]}},"artifacts":[],"progress":{"events":[{"seq":9,"stage":"planning","state":"completed","summary":"Planning completed."},{"seq":10,"stage":"data_collection","state":"waiting_external","summary":"Data collection waiting external."},{"seq":11,"stage":"data_collection","state":"waiting_for_external_task","summary":"Waiting for external collection."}],"has_more":false,"next_after_seq":11},"todos":[{"title":"收集资料","status":"done"},{"title":"等待用户上传文件","status":"in_progress"},{"title":"跳过旧步骤","status":"skipped"},{"title":"生成最终报告","status":"pending"}]}`, taskThread, taskTurn)
	code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, body)
	}, taskArgs("get")...)
	if code != 0 || !strings.Contains(output, `"tool_name":"RequestFileUpload"`) || !strings.Contains(output, `"stage":"planning"`) || !strings.Contains(output, `"state":"waiting_external"`) || !strings.Contains(output, `"title":"等待用户上传文件"`) || !strings.Contains(output, `"status":"done"`) || !strings.Contains(output, `"status":"skipped"`) {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestTasksGetRejectsMalformedTodos(t *testing.T) {
	overlong := strings.Repeat("a", 201)
	for _, todos := range []string{
		`[{"title":"","status":"pending"}]`,
		fmt.Sprintf(`[{"title":%q,"status":"pending"}]`, overlong),
		`[{"title":"step","status":"invalid_status"}]`,
		`[{"content":"legacy-wrong-key","status":"pending"}]`,
	} {
		body := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"running","cloud_status":"running","artifacts":[],"todos":%s}`, taskThread, taskTurn, todos)
		code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, body)
		}, taskArgs("get")...)
		if code == 0 || !strings.Contains(output, `"code":"invalid_response"`) {
			t.Fatalf("todos=%s exit=%d output=%s", todos, code, output)
		}
	}
}

func TestTasksWatchAfterActionIDSkipsStaleActionAndReturnsNextHITL(t *testing.T) {
	var calls atomic.Int32
	stale := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"waiting_user","cloud_status":"paused","pending_action":{"action_id":"act-1","action_type":"ask_user","tool_name":"AskUser","resume_schema":{"type":"object"}},"artifacts":[]}`, taskThread, taskTurn)
	next := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"waiting_user","cloud_status":"paused","pending_action":{"action_id":"act-2","action_type":"tool_approval","tool_name":"RequestFileUpload","resume_schema":{"type":"object","required":["decision"]}},"artifacts":[]}`, taskThread, taskTurn)
	code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = fmt.Fprint(w, stale)
			return
		}
		_, _ = fmt.Fprint(w, next)
	}, append(taskArgs("watch"), "--after-action-id", "act-1", "--timeout", "5s")...)
	if code != 0 || calls.Load() != 2 || !strings.Contains(output, `"stop_reason":"waiting_user"`) || !strings.Contains(output, `"action_id":"act-2"`) || !strings.Contains(output, `"tool_name":"RequestFileUpload"`) {
		t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
	}
}

func TestTasksWatchAfterActionIDTimesOutIfStalePersists(t *testing.T) {
	var calls atomic.Int32
	stale := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"waiting_user","cloud_status":"paused","pending_action":{"action_id":"act-1","action_type":"ask_user","resume_schema":{"type":"object"}},"artifacts":[]}`, taskThread, taskTurn)
	code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, stale)
	}, append(taskArgs("watch"), "--after-action-id", "act-1", "--timeout", "1s")...)
	if code != 0 || calls.Load() != 1 || !strings.Contains(output, `"stop_reason":"timeout"`) || !strings.Contains(output, `"action_id":"act-1"`) {
		t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
	}
}
