package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/validflow/ccneed-cli/internal/api"
	"github.com/validflow/ccneed-cli/internal/cli"
)

func TestPaymentCommandPrintsPricingGuideWithoutConnecting(t *testing.T) {
	for _, command := range []string{"payment", "pay"} {
		t.Run(command, func(t *testing.T) { assertPaymentGuideCommand(t, command) })
	}
}

func assertPaymentGuideCommand(t *testing.T, command string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	var calls atomic.Int32
	var updates atomic.Int32
	code := cli.Run(context.Background(), []string{command}, cli.Options{
		Stdout: &stdout,
		Stderr: &stderr,
		CheckUpdate: func(context.Context, string) string {
			updates.Add(1)
			return "0.1.27"
		},
		Connect: func(context.Context, string) (*api.Client, error) {
			calls.Add(1)
			return nil, nil
		},
	})
	if code != 0 || calls.Load() != 0 || updates.Load() != 0 {
		t.Fatalf("exit=%d connections=%d updates=%d stdout=%s stderr=%s", code, calls.Load(), updates.Load(), stdout.String(), stderr.String())
	}
	var result struct {
		Status      string `json:"status"`
		PricingURL  string `json:"pricing_url"`
		Instruction string `json:"instruction"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, stdout.String())
	}
	if result.Status != "payment_guide" || result.PricingURL != "https://ccneed.ai/pricing" || strings.TrimSpace(result.Instruction) == "" {
		t.Fatalf("unexpected payment guide: %+v", result)
	}
	if strings.Contains(stdout.String(), "qr") || strings.Contains(stdout.String(), "checkout") || strings.Contains(stdout.String(), "payment_url") {
		t.Fatalf("payment output contains an unsupported payment artifact: %s", stdout.String())
	}
}

func TestPaymentCommandRejectsArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"payment", "--help"}, cli.Options{Stdout: &stdout, Stderr: &stderr})
	if code != 0 || !strings.Contains(stdout.String(), "payment") {
		t.Fatalf("help should be available: exit=%d stdout=%s", code, stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = cli.Run(context.Background(), []string{"payment", "unexpected"}, cli.Options{Stdout: &stdout, Stderr: &stderr})
	if code == 0 || !strings.Contains(stdout.String(), `"code":"command_failed"`) {
		t.Fatalf("unexpected argument should fail: exit=%d stdout=%s", code, stdout.String())
	}
}
