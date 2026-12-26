package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTasksReplySendsStructuredAnswerForSameTurn(t *testing.T) {
	answer := filepath.Join(t.TempDir(), "answer.json")
	if err := os.WriteFile(answer, []byte(`{"answers":{"platform":"rednote"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/api/v1/ccneed/threads/"+taskThread+"/resume" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		checkReplyBody(t, r)
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"thread_id":%q,"status":"active","next_turn_idx":2}`, taskThread)
	}, append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer)...)
	if code != 0 || calls.Load() != 1 || !strings.Contains(output, `"status":"queued"`) || !strings.Contains(output, taskTurn) {
		t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
	}
}

// checkReplyBody 保留 HTTP 边界的身份和结构化回答断言，不终止服务端协程。
func checkReplyBody(t *testing.T, r *http.Request) {
	t.Helper()
	var body struct {
		TurnID   string                     `json:"turn_id"`
		ActionID string                     `json:"action_id"`
		Payload  map[string]json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Errorf("invalid body: %v", err)
		return
	}
	if body.TurnID != taskTurn || body.ActionID != "choice-one" || string(body.Payload["answers"]) != `{"platform":"rednote"}` {
		t.Errorf("wrong structured answer %+v", body)
	}
}

func TestTasksReplyDoesNotRetryUnknownAcceptance(t *testing.T) {
	answer := filepath.Join(t.TempDir(), "answer.json")
	if err := os.WriteFile(answer, []byte(`{"decision":"approved"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, "not-valid-json")
	}, append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer)...)
	if code == 0 || calls.Load() != 1 || !strings.Contains(output, `"code":"acceptance_unknown"`) {
		t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
	}
}

func TestTasksReplyRejectsMalformedOrOversizedAnswerLocally(t *testing.T) {
	for _, input := range []string{"plain text", `null`, `[]`, `{"reply":"x"} {}`, `{"reply":"` + strings.Repeat("x", 65536) + `"}`} {
		answer := filepath.Join(t.TempDir(), "answer.json")
		if err := os.WriteFile(answer, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }, append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer)...)
		if code == 0 || calls.Load() != 0 || !strings.Contains(output, `"code":"invalid_input"`) {
			t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
		}
	}
}

func TestTasksReplyWatchSkipsRepliedActionAndSavesSnapshot(t *testing.T) {
	dir := t.TempDir()
	answer := filepath.Join(dir, "answer.json")
	snapshot := filepath.Join(dir, "watched.json")
	if err := os.WriteFile(answer, []byte(`{"answers":{"platform":"rednote"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var postCalls, getCalls atomic.Int32
	stale := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"waiting_user","cloud_status":"paused","pending_action":{"action_id":"choice-one","action_type":"ask_user","resume_schema":{"type":"object"}},"artifacts":[]}`, taskThread, taskTurn)
	next := fmt.Sprintf(`{"thread_id":%q,"turn_id":%q,"conversation_turn_idx":1,"status":"waiting_user","cloud_status":"paused","pending_action":{"action_id":"upload-two","action_type":"tool_approval","tool_name":"RequestFileUpload","resume_schema":{"type":"object","required":["decision"]}},"artifacts":[]}`, taskThread, taskTurn)
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			postCalls.Add(1)
			checkReplyBody(t, r)
			w.WriteHeader(http.StatusAccepted)
			_, _ = fmt.Fprintf(w, `{"thread_id":%q,"status":"active","next_turn_idx":2}`, taskThread)
			return
		}
		if getCalls.Add(1) == 1 {
			_, _ = fmt.Fprint(w, stale)
			return
		}
		_, _ = fmt.Fprint(w, next)
	}, append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--watch", "--timeout", "5s", "--output", snapshot)...)
	data, err := os.ReadFile(snapshot)
	if code != 0 || err != nil || postCalls.Load() != 1 || getCalls.Load() != 2 || string(data) != output || !strings.Contains(output, `"stop_reason":"waiting_user"`) || !strings.Contains(output, `"action_id":"upload-two"`) {
		t.Fatalf("exit=%d err=%v post=%d get=%d output=%s", code, err, postCalls.Load(), getCalls.Load(), output)
	}
}

func TestTasksReplyValidatesWatchFlagsBeforeSendingWrite(t *testing.T) {
	dir := t.TempDir()
	answer := filepath.Join(dir, "answer.json")
	existing := filepath.Join(dir, "existing.json")
	if err := os.WriteFile(answer, []byte(`{"decision":"approved"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args     []string
		wantCode string
	}{
		{append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--timeout", "5s"), "invalid_input"},
		{append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--output", filepath.Join(dir, "out.json")), "invalid_input"},
		{append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--output", ""), "invalid_input"},
		{append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--watch", "--timeout", "0s"), "invalid_input"},
		{append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--watch", "--output", ""), "invalid_input"},
		{append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--watch", "--output", existing), "output_exists"},
	}
	for _, tc := range cases {
		var calls atomic.Int32
		code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
		}, tc.args...)
		if code == 0 || calls.Load() != 0 || !strings.Contains(output, `"code":"`+tc.wantCode+`"`) {
			t.Fatalf("args=%v exit=%d calls=%d output=%s", tc.args, code, calls.Load(), output)
		}
	}
}

func TestTasksReplyWatchFailureIncludesReplyRecoveryMetadata(t *testing.T) {
	answer := filepath.Join(t.TempDir(), "answer.json")
	if err := os.WriteFile(answer, []byte(`{"decision":"approved"}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			_, _ = fmt.Fprintf(w, `{"thread_id":%q,"status":"active","next_turn_idx":2}`, taskThread)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}, append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer, "--watch", "--timeout", "5s")...)
	wantNext := fmt.Sprintf("ccneed tasks watch --thread-id %s --turn-id %s --after-action-id choice-one", taskThread, taskTurn)
	if code == 0 || !strings.Contains(output, `"code":"server_error"`) || !strings.Contains(output, `"replied_action_id":"choice-one"`) || !strings.Contains(output, `"reply_status":"queued"`) || !strings.Contains(output, wantNext) {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestTasksReplySurfacesAllowlistedConflictCodes(t *testing.T) {
	answer := filepath.Join(t.TempDir(), "answer.json")
	if err := os.WriteFile(answer, []byte(`{"decision":"approved"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body     string
		wantCode string
	}{
		{`{"detail":"action_stale"}`, "action_stale"},
		{`{"detail":{"code":"upload_file_unavailable","message":"internal"}}`, "upload_file_unavailable"},
	} {
		code, output := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusConflict)
			_, _ = fmt.Fprint(w, tc.body)
		}, append(taskArgs("reply"), "--action-id", "choice-one", "--answer-file", answer)...)
		if code == 0 || !strings.Contains(output, `"code":"`+tc.wantCode+`"`) || strings.Contains(output, "internal") {
			t.Fatalf("exit=%d output=%s", code, output)
		}
	}
}
