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
		if r.URL.Path != "/api/v1/usight-agent/kbs/7/stats" {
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
		if r.URL.Path != "/api/v1/usight-agent/kbs/7/export" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="ccneed-kb-7-mixed-20261215T100000Z.zip"`)
		w.Header().Set("X-CCNeed-KB-Name", "mixed")
		w.Header().Set("X-CCNeed-Exported-At", "2026-12-15T10:00:00Z")
		_, _ = w.Write([]byte("PK\x03\x04dummy-zip-bytes"))
	}, "kb", "export", "--kb-id", "7", "--format", "csv", "--output", outZip)
	if code != 0 || !strings.Contains(output, "mixed.zip") {
		t.Fatalf("expected mixed zip export to succeed, exit=%d output=%s", code, output)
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
