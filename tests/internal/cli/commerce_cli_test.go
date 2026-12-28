package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKBPlatformsAcceptsCommerceCapabilitiesWithoutSocialMediaOrSorts(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{
			"platforms": ["reddit", "amazon", "temu"],
			"collection_capabilities": {
				"reddit": {"name": "Reddit", "domain": "social", "allowed_media": ["all"], "allowed_content_scopes": ["post", "comment", "all"], "allowed_sorts": ["hotest", "newest"]},
				"amazon": {"name": "Amazon", "domain": "commerce", "allowed_media": [], "allowed_content_scopes": ["all", "product", "review"], "allowed_sorts": []},
				"temu": {"name": "Temu", "domain": "commerce", "allowed_media": [], "allowed_content_scopes": ["product"], "allowed_sorts": []}
			}
		}`)
	}, "kb", "platforms")
	if code != 0 || !strings.Contains(output, `"amazon"`) || !strings.Contains(output, `"commerce"`) {
		t.Fatalf("expected commerce capabilities to be accepted, exit=%d output=%s", code, output)
	}
}

func TestKBStatsPreservesDualDomainCommerceFields(t *testing.T) {
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ccneed/kbs/7/stats" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{
			"kb_id": 7,
			"available_post_count": 40,
			"available_commerce_count": 50,
			"product_count": 20,
			"review_count": 30,
			"platforms": [{"label": "amazon", "count": 50}, {"label": "reddit", "count": 40}],
			"sentiments": [{"label": "NEGATIVE", "count": 20}],
			"top_topics": [{"label": "QUALITY", "count": 12}],
			"top_categories": [{"label": "便携咖啡机", "count": 50}],
			"top_aspects": [{"label": "BATTERY", "count": 14}],
			"severities": [{"label": "SEVERE", "count": 5}]
		}`)
	}, "kb", "stats", "--kb-id", "7")
	var parsed map[string]any
	if code != 0 || json.Unmarshal([]byte(output), &parsed) != nil {
		t.Fatalf("exit=%d output=%s", code, output)
	}
	if parsed["available_commerce_count"] != float64(50) || parsed["product_count"] != float64(20) || parsed["review_count"] != float64(30) {
		t.Fatalf("missing commerce stats fields: %s", output)
	}
}

func TestKBExportSupportsDatasetFlagAndMixedZipCSV(t *testing.T) {
	tmp := t.TempDir()
	outZip := filepath.Join(tmp, "mixed.zip")
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ccneed/kbs/7/export" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="ccneed-kb-7-mixed-20261215T100000Z.zip"`)
		w.Header().Set("X-CCNeed-KB-Name", "mixed")
		w.Header().Set("X-CCNeed-Exported-At", "2026-12-15T10:00:00Z")
		_, _ = w.Write([]byte("PK\x03\x04dummy-zip-bytes"))
	}, "kb", "export", "--kb-id", "7", "--format", "csv", "--output", outZip)
	if code != 0 || !strings.Contains(output, "mixed.zip") || !strings.Contains(output, `"content_type":"application/zip"`) || !strings.Contains(output, `"size_bytes":19`) {
		t.Fatalf("expected mixed zip export with content_type and size_bytes, exit=%d output=%s", code, output)
	}
	if _, err := os.Stat(outZip); err != nil {
		t.Fatalf("expected exported zip file to exist: %v", err)
	}

	outCommerce := filepath.Join(tmp, "commerce.csv")
	var gotDataset string
	code2, output2 := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		gotDataset = r.URL.Query().Get("dataset")
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="ccneed-kb-7-mixed-20261215T100000Z.csv"`)
		w.Header().Set("X-CCNeed-KB-Name", "mixed")
		w.Header().Set("X-CCNeed-Exported-At", "2026-12-15T10:00:00Z")
		_, _ = fmt.Fprint(w, "id,platform\r\n1,amazon\r\n")
	}, "kb", "export", "--kb-id", "7", "--format", "csv", "--dataset", "commerce", "--output", outCommerce)
	if code2 != 0 || gotDataset != "commerce" {
		t.Fatalf("expected dataset=commerce query, exit=%d dataset=%q output=%s", code2, gotDataset, output2)
	}

	codeBad, outBad := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid dataset should fail locally before connecting")
	}, "kb", "export", "--kb-id", "7", "--format", "csv", "--dataset", "invalid")
	if codeBad == 0 || !strings.Contains(outBad, "invalid_input") {
		t.Fatalf("expected invalid_input for bad dataset, exit=%d output=%s", codeBad, outBad)
	}
}

func TestKBPlanNormalizesStringKeywordsArray(t *testing.T) {
	tmp := t.TempDir()
	planPath := filepath.Join(tmp, "plan.json")
	raw := `{
		"kb_name": "Smart Ring",
		"research_requirement": "Compare Oura and RingConn",
		"content_scope": "all",
		"collection_media": "all",
		"commerce_settings": {"content_scope": "all"},
		"platforms": [
			{"platform": "amazon", "quota": 20, "keywords": ["Oura Ring", {"keyword": "RingConn"}]}
		]
	}`
	if err := os.WriteFile(planPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotBody map[string]any
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ccneed/kbs/plan" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = fmt.Fprint(w, `{"status":"ready","total_quota":20,"estimated_credits":40}`)
	}, "kb", "plan", "--plan-file", planPath)
	if code != 0 || !strings.Contains(output, `"status":"ready"`) {
		t.Fatalf("expected plan to succeed, exit=%d output=%s", code, output)
	}
	platforms := gotBody["platforms"].([]any)
	first := platforms[0].(map[string]any)
	keywords := first["keywords"].([]any)
	if len(keywords) != 2 {
		t.Fatalf("expected 2 keywords, got %v", keywords)
	}
	if kw0 := keywords[0].(map[string]any)["keyword"]; kw0 != "Oura Ring" {
		t.Fatalf("expected string keyword normalized to object, got %v", keywords[0])
	}
	if kw1 := keywords[1].(map[string]any)["keyword"]; kw1 != "RingConn" {
		t.Fatalf("expected object keyword preserved, got %v", keywords[1])
	}
}

func TestKBWatchStopsOnReadyFailedAndInvalidTimeout(t *testing.T) {
	codeReady, outReady := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ccneed/kbs" || r.URL.Query().Get("include_deleted") != "true" {
			t.Errorf("unexpected path %s", r.URL.String())
		}
		_, _ = fmt.Fprint(w, `[{"id":42,"name":"Ring KB","platforms":["amazon"],"post_count":100,"published_post_count":100,"active_run_status":null,"active_run_collected_count":0,"can_select":true}]`)
	}, "kb", "watch", "--kb-id", "42", "--timeout", "5s")
	if codeReady != 0 || !strings.Contains(outReady, `"stop_reason":"ready"`) {
		t.Fatalf("expected ready stop_reason, exit=%d output=%s", codeReady, outReady)
	}

	codeFail, outFail := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ccneed/kbs" || r.URL.Query().Get("include_deleted") != "true" {
			t.Errorf("unexpected path %s", r.URL.String())
		}
		_, _ = fmt.Fprint(w, `[{"id":42,"name":"Ring KB","platforms":["amazon"],"post_count":0,"published_post_count":0,"active_run_status":"failed","active_run_collected_count":0,"can_select":false,"failure_reason":"upstream timeout"}]`)
	}, "kb", "watch", "--kb-id", "42", "--timeout", "5s")
	if codeFail != 0 || !strings.Contains(outFail, `"stop_reason":"failed"`) {
		t.Fatalf("expected failed stop_reason, exit=%d output=%s", codeFail, outFail)
	}

	codeBad, outBad := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid timeout should fail locally before connecting")
	}, "kb", "watch", "--kb-id", "42", "--timeout", "20m")
	if codeBad == 0 || !strings.Contains(outBad, "invalid_input") {
		t.Fatalf("expected invalid_input for >10m timeout, exit=%d output=%s", codeBad, outBad)
	}
}

func TestKBStartAutoGeneratesRequestIDWhenOmitted(t *testing.T) {
	filename, token := preparedPlanFile(t)
	var sentReqID string
	code, output := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["plan_token"] != token {
			t.Errorf("unexpected token %v", body["plan_token"])
		}
		sentReqID, _ = body["request_id"].(string)
		_, _ = fmt.Fprint(w, `{"kb_id":7,"task_run_id":9,"status":"queued"}`)
	}, "kb", "start", "--plan-file", filename)
	if code != 0 || sentReqID == "" || !strings.Contains(output, `"client_request_id":"`+sentReqID+`"`) {
		t.Fatalf("expected auto-generated request_id, exit=%d sent=%q output=%s", code, sentReqID, output)
	}
}
