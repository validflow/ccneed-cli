package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestKBListDisplaysSelectionAndCollectionStatus(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/kbs/summary" || r.Method != "GET" || r.URL.Query().Get("include_deleted") != "" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprint(w, `[{"id":7,"name":"社媒","can_select":false,"active_run_status":"running","post_count":10,"disabled_reason":"collecting","internal":"private-value"}]`)
	}, "kb", "list")
	if code != 0 || !strings.Contains(output, `"id":7`) || !strings.Contains(output, `"can_select":false`) || !strings.Contains(output, `"active_run_status":"running"`) || strings.Contains(output, "private-") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestKBGetQueriesIncludeDeletedAndReturnsSoftDeletedKB(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/kbs/summary" || r.Method != "GET" || r.URL.Query().Get("include_deleted") != "true" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprint(w, `[{"id":7,"name":"Deleted KB","can_select":false,"post_count":10,"deleted_at":"2026-12-25T10:00:00Z"}]`)
	}, "kb", "get", "--kb-id", "7")
	if code != 0 || !strings.Contains(output, `"id":7`) || !strings.Contains(output, `"deleted_at":"2026-12-25T10:00:00Z"`) {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestKBWatchQueriesIncludeDeletedAndStopsOnDeleted(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/kbs/summary" || r.Method != "GET" || r.URL.Query().Get("include_deleted") != "true" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprint(w, `[{"id":42,"name":"Deleted KB","platforms":["amazon"],"post_count":0,"published_post_count":0,"active_run_status":null,"active_run_collected_count":0,"can_select":false,"deleted_at":"2026-12-25T10:00:00Z"}]`)
	}, "kb", "watch", "--kb-id", "42", "--timeout", "5s")
	if code != 0 || !strings.Contains(output, `"stop_reason":"deleted"`) || !strings.Contains(output, `"deleted_at":"2026-12-25T10:00:00Z"`) {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestKBStatsDisplaysOnlyAggregatesAndWebsiteEntry(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/kbs/7/stats" || r.Method != "GET" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprint(w, `{"kb_id":7,"available_post_count":4,"platforms":[{"label":"xhs","count":3}],"sentiments":[{"label":"POSITIVE","count":2}],"top_topics":[{"label":"PRODUCT_FUNCTION","count":2}],"private_post_body":"never expose"}`)
	}, "kb", "stats", "--kb-id", "7")
	if code != 0 || !strings.Contains(output, `"available_post_count":4`) || !strings.Contains(output, `"label":"xhs"`) || strings.Contains(output, "/insightflow/") || strings.Contains(output, "private_post_body") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
	var statsPayload struct {
		WebURL string `json:"web_url"`
	}
	if err := json.Unmarshal([]byte(output), &statsPayload); err != nil || !strings.HasSuffix(statsPayload.WebURL, "/app/kb") {
		t.Fatalf("expected web_url ending with /app/kb, got %q (err=%v)", statsPayload.WebURL, err)
	}
}

func TestKBCreateIsNotACommand(t *testing.T) {
	var calls atomic.Int32
	code, output := runTaskCommand(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) }, "kb", "create")
	if code == 0 || calls.Load() != 0 || !strings.Contains(output, "command_failed") {
		t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
	}
}

func TestKBHelpShowsCollectionCommands(t *testing.T) {
	code, output := runTaskCommand(t, func(http.ResponseWriter, *http.Request) {
		t.Error("help must not contact the server")
	}, "kb", "--help")
	if code != 0 || !strings.Contains(output, "plan") || !strings.Contains(output, "start") || strings.Contains(output, "create") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestFilesListReturnsExistingFileIDsForBinding(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/library/files" || r.Method != "GET" || r.URL.Query().Get("limit") != "20" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprintf(w, `[{"library_file_id":%q,"display_name":"posts.csv","size_bytes":12,"status":"ready","object_key":"private-object"}]`, taskTurn)
	}, "files", "list", "--limit", "20")
	if code != 0 || !strings.Contains(output, taskTurn) || !strings.Contains(output, "posts.csv") || strings.Contains(output, "private-") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestThreadsResourcesReadsServerWindowAndRevision(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/threads/"+taskThread+"/resources" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprintf(w, `{"thread_id":%q,"kb_ids":[7],"library_file_ids":[],"metadata_version":"3","resource_window_state":"report_window"}`, taskThread)
	}, "threads", "resources", "--thread-id", taskThread)
	if code != 0 || !strings.Contains(output, `"metadata_version":"3"`) || !strings.Contains(output, "report_window") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestThreadsAppendUsesExactRevisionAndOnlyAdds(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/threads/"+taskThread+"/resources/append" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		checkAppendBody(t, r)
		_, _ = fmt.Fprintf(w, `{"kb_ids":[7],"library_file_ids":[%q],"added_kb_ids":[],"added_library_file_ids":[%q],"metadata_version":"4","resource_window_state":"report_window","kb_content_scope":"all"}`, taskTurn, taskTurn)
	}, "threads", "append", "--thread-id", taskThread, "--file-id", taskTurn, "--expected-version", "3")
	if code != 0 || !strings.Contains(output, `"metadata_version":"4"`) {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

// checkAppendBody 保持资料增加与 CAS 输入的完整 HTTP 契约断言。
func checkAppendBody(t *testing.T, r *http.Request) {
	t.Helper()
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error(err)
		return
	}
	if string(body["expected_metadata_version"]) != `"3"` || string(body["add_library_file_ids"]) != fmt.Sprintf("[%q]", taskTurn) {
		t.Errorf("wrong append %+v", body)
	}
	if _, exists := body["remove"]; exists {
		t.Error("append must not remove resources")
	}
}

func TestArtifactsListContainsOnlyPublicFindingsAndReports(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/threads/"+taskThread+"/artifacts" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = fmt.Fprintf(w, `{"thread_id":%q,"artifacts":[{"artifact_id":%q,"name":"报告.pdf","artifact_type":"report","size_bytes":12,"content_type":"application/pdf","locator":"private-locator"}],"has_more":false}`, taskThread, taskTurn)
	}, "artifacts", "list", "--thread-id", taskThread)
	if code != 0 || !strings.Contains(output, taskTurn) || !strings.Contains(output, "报告.pdf") || strings.Contains(output, "private-") {
		t.Fatalf("exit=%d output=%s", code, output)
	}
}

func TestResourcesInvalidParametersNeverWrite(t *testing.T) {
	for _, args := range [][]string{
		{"threads", "append", "--thread-id", taskThread, "--file-id", taskTurn},
		{"threads", "append", "--thread-id", taskThread, "--expected-version", "3"},
		{"threads", "resources", "--thread-id", "bad"},
		{"kb", "stats", "--kb-id", "0"},
		{"files", "list", "--limit", "501"},
		{"artifacts", "list", "--thread-id", "../bad"},
	} {
		var calls atomic.Int32
		code, output := runTaskCommand(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) }, args...)
		if code == 0 || calls.Load() != 0 || !strings.Contains(output, "invalid_input") {
			t.Fatalf("exit=%d calls=%d output=%s", code, calls.Load(), output)
		}
	}
}
