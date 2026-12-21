package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/validflow/ccneed-cli/internal/api"
	"github.com/validflow/ccneed-cli/internal/cli"
	"github.com/validflow/ccneed-cli/internal/version"
)

func TestCLIPropagatesVersionHeadersAndUpgradeRequiredError(t *testing.T) {
	var seenHeader string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		seenHeader = request.Header.Get("X-CCNeed-CLI-Version")
		writer.Header().Set("X-CCNeed-CLI-Latest", "0.1.25")
		writer.Header().Set("X-CCNeed-CLI-Min", "0.1.24")
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusUpgradeRequired)
		_, _ = writer.Write([]byte(`{"detail":"CLI upgrade required","code":"upgrade_required","min_version":"0.1.24","latest_version":"0.1.25"}`))
	}))
	defer server.Close()

	var observedOrigin, observedLatest, observedMin string
	var stdout, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"--no-update-check", "--api-url", server.URL, "account", "credits"}, cli.Options{
		Version: version.Info{Version: "0.1.23", Commit: "abc"},
		Stdout:  &stdout,
		Stderr:  &stderr,
		OnRelease: func(origin, latest, minimum string) {
			observedOrigin, observedLatest, observedMin = origin, latest, minimum
		},
		Connect: func(_ context.Context, origin string) (*api.Client, error) {
			return api.New(origin, "ccn_cli_test_token", server.Client().Transport)
		},
	})
	if code != 1 {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if seenHeader != "0.1.23" {
		t.Fatalf("expected X-CCNeed-CLI-Version=0.1.23, got %q", seenHeader)
	}
	if observedOrigin != server.URL || observedLatest != "0.1.25" || observedMin != "0.1.24" {
		t.Fatalf("observed=(%q,%q,%q)", observedOrigin, observedLatest, observedMin)
	}
	assertUpgradeErrorJSON(t, stdout.Bytes(), "0.1.23", "0.1.24", "0.1.25")
}

func assertUpgradeErrorJSON(t *testing.T, raw []byte, current, minimum, latest string) {
	t.Helper()
	var payload struct {
		Error struct {
			Code   string `json:"code"`
			Status int    `json:"http_status"`
		} `json:"error"`
		Upgrade struct {
			CurrentVersion string `json:"current_version"`
			MinVersion     string `json:"min_version"`
			LatestVersion  string `json:"latest_version"`
			Command        string `json:"command"`
		} `json:"upgrade"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("invalid json: %v (%s)", err, string(raw))
	}
	if payload.Error.Code != "upgrade_required" || payload.Error.Status != 426 {
		t.Fatalf("error=%+v", payload.Error)
	}
	if payload.Upgrade.CurrentVersion != current || payload.Upgrade.MinVersion != minimum || payload.Upgrade.LatestVersion != latest || payload.Upgrade.Command != "ccneed update" {
		t.Fatalf("upgrade=%+v", payload.Upgrade)
	}
}
