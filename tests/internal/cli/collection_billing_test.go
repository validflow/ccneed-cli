package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestAccountAndRunReadOnlyFacts(t *testing.T) {
	for _, tc := range []struct {
		path, result, want string
		args               []string
	}{
		{"/api/v1/payment/credits", `{"left_credits":-3}`, `"left_credits":-3`, []string{"account", "credits"}},
		{"/api/v1/usight-agent/account", `{"credits":{"left_credits":-3,"subscription_credits":0,"subscription_credit_status":"available","asset_id":"private"},"subscriptions":[{"plan_name":"Plus","id":"private"}]}`, `"subscription_credits":0`, []string{"account", "overview"}},
		{"/api/v1/insightflow/available-platforms", `{"platforms":["youtube"],"collection_capabilities":{"youtube":{"name":"YouTube","min_quota":60,"allowed_media":["image_text","video","all"],"allowed_content_scopes":["post"],"allowed_sorts":["newest"]}}}`, `"min_quota":60`, []string{"kb", "platforms"}},
		{"/api/v1/usight-agent/kbs/7/runs/9", `{"kb_id":7,"task_run":{"id":9,"status":"success","actual_count":113,"target_count":100,"settlement":{"status":"settled","actual_total":113,"deducted_credits":100,"refund_amount":0,"final_payment":113,"supplement_amount":13,"raw":"private"}}}`, `"supplement_amount":13`, []string{"kb", "status", "--kb-id", "7", "--task-run-id", "9"}},
		{"/api/v1/usight-agent/kbs/7/runs/9", `{"kb_id":7,"task_run":{"id":9,"status":"collecting","settlement":{"status":"pending","deducted_credits":30}}}`, `"status":"pending"`, []string{"kb", "status", "--kb-id", "7", "--task-run-id", "9"}},
	} {
		t.Run(tc.want, func(t *testing.T) {
			code, out := runTaskCommand(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				_, _ = fmt.Fprint(w, tc.result)
			}, tc.args...)
			if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(strings.ReplaceAll(out, " ", ""), tc.want) || strings.Contains(out, "private") || (strings.Contains(tc.result, "pending") && strings.Contains(out, "final_payment")) {
				t.Fatalf("result: %d %s", code, out)
			}
		})
	}
}

func TestRunRejectsMismatchedOrIncompleteResults(t *testing.T) {
	for _, body := range []string{
		`{"kb_id":7,"task_run":{"id":8,"status":"success","settlement":{"status":"unavailable"}}}`,
		`{"kb_id":8,"task_run":{"id":9,"status":"success","settlement":{"status":"unavailable"}}}`,
		`{"kb_id":7,"task_run":{"id":9,"status":"success","settlement":{"status":"settled","final_payment":0}}}`,
		`{"kb_id":7,"task_run":{"id":9,"status":"success","settlement":{"status":"pending","final_payment":0}}}`,
	} {
		code, out := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, body) }, "kb", "status", "--kb-id", "7", "--task-run-id", "9")
		if code == 0 || !strings.Contains(out, "invalid_response") {
			t.Fatalf("unexpected output: %d %s", code, out)
		}
	}
}

func TestStartClassifiesPublicErrorsWithoutLeakingDetails(t *testing.T) {
	for _, tc := range []struct {
		status       int
		reason, want string
	}{
		{400, "insufficient_credits", "insufficient_credits"},
		{409, "quote_changed", "quote_changed"},
		{409, "invalid_prepared_plan", "invalid_prepared_plan"},
		{409, "idempotency_plan_conflict", "idempotency_plan_conflict"},
		{409, "private", "conflict"},
		{500, "quote_changed", "acceptance_unknown"},
	} {
		file, _ := preparedPlanFile(t)
		code, out := runTaskCommand(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprintf(w, `{"detail":{"reason_code":%q,"user_message":"private"}}`, tc.reason)
		}, "kb", "start", "--plan-file", file, "--request-id", taskTurn)
		if code == 0 || !strings.Contains(out, tc.want) || strings.Contains(out, "private") {
			t.Fatalf("status=%d: %s", tc.status, out)
		}
	}
}
