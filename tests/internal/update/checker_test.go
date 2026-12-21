package update_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/validflow/ccneed-cli/internal/update"
)

// memoryCache 是真实行为的非敏感缓存替身，不模拟检查器本身。
type memoryCache struct {
	record           update.Record
	loadErr, saveErr error
}

func (c *memoryCache) Load() (update.Record, error) { return c.record, c.loadErr }
func (c *memoryCache) Save(r update.Record) error   { c.record = r; return c.saveErr }

type recordingSource struct {
	version string
	err     error
	calls   int
	bounded bool
}

func (s *recordingSource) Latest(ctx context.Context) (string, error) {
	s.calls++
	_, s.bounded = ctx.Deadline()
	return s.version, s.err
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCheckerRefreshesAndCaches(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	cache := &memoryCache{}
	source := &recordingSource{version: "v0.2.0"}
	checker := update.New(source, cache, func() time.Time { return now })
	for range 2 {
		if got := checker.Check(context.Background(), "0.1.0"); got != "v0.2.0" {
			t.Fatalf("reminder=%q", got)
		}
	}
	if source.calls != 1 || !source.bounded || !cache.record.CheckedAt.Equal(now) {
		t.Fatalf("calls=%d bounded=%v cached=%+v", source.calls, source.bounded, cache.record)
	}
}

func TestCheckerFailuresUseShortBackoffAndKeepKnownVersion(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	cache := &memoryCache{record: update.Record{CheckedAt: now.Add(-5 * time.Hour), Version: "0.2.0"}}
	source := &recordingSource{err: errors.New("offline")}
	clock := func() time.Time { return now }
	checker := update.New(source, cache, clock)

	if got := checker.Check(context.Background(), "0.1.0"); got != "0.2.0" {
		t.Fatalf("failure should preserve known latest, got=%q", got)
	}
	if source.calls != 1 || !cache.record.FailedAt.Equal(now) || !cache.record.CheckedAt.Equal(now.Add(-5*time.Hour)) {
		t.Fatalf("unexpected failure state: calls=%d record=%+v", source.calls, cache.record)
	}

	// Within 15m backoff, do not hammer the source.
	now = now.Add(10 * time.Minute)
	if got := checker.Check(context.Background(), "0.1.0"); got != "0.2.0" || source.calls != 1 {
		t.Fatalf("expected backoff hit: got=%q calls=%d", got, source.calls)
	}

	// After 15m backoff expires, retry succeeds and clears FailedAt.
	now = now.Add(10 * time.Minute)
	source.err = nil
	source.version = "0.2.1"
	if got := checker.Check(context.Background(), "0.1.0"); got != "0.2.1" || source.calls != 2 || !cache.record.FailedAt.IsZero() {
		t.Fatalf("expected retry success: got=%q calls=%d record=%+v", got, source.calls, cache.record)
	}
}

func TestCheckerCacheEdgeCases(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		name    string
		at      time.Time
		refresh bool
	}{
		{"fresh", now.Add(-time.Hour), false},
		{"expired", now.Add(-4 * time.Hour), true},
		{"future", now.Add(time.Hour), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cache := &memoryCache{record: update.Record{CheckedAt: tt.at, Version: "v0.2.0"}}
			source := &recordingSource{version: "v0.3.0"}
			got := update.New(source, cache, func() time.Time { return now }).Check(context.Background(), "0.1.0")
			want := "v0.2.0"
			if tt.refresh {
				want = "v0.3.0"
			}
			if got != want || (source.calls > 0) != tt.refresh {
				t.Fatalf("version=%s calls=%d", got, source.calls)
			}
		})
	}
}

func TestCheckerSkipAndMinVersionOverride(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	cache := &memoryCache{record: update.Record{
		CheckedAt:      now.Add(-time.Hour),
		Version:        "0.1.25",
		SkippedVersion: "0.1.25",
	}}
	checker := update.New(&recordingSource{version: "0.1.25"}, cache, func() time.Time { return now })
	if got := checker.Check(context.Background(), "0.1.23"); got != "" {
		t.Fatalf("skipped version should be quiet, got=%q", got)
	}

	// Required min_version overrides skipped_version.
	cache.record.MinVersion = "0.1.24"
	if got := checker.Check(context.Background(), "0.1.23"); got != "0.1.25" {
		t.Fatalf("required min_version must override skip, got=%q", got)
	}
}

func TestRecordReleasePreservesUserPreferences(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	cache := &memoryCache{record: update.Record{
		SkippedVersion: "0.1.24",
		AutoUpdate:     true,
		FailedAt:       now.Add(-5 * time.Minute),
	}}
	checker := update.New(&recordingSource{}, cache, func() time.Time { return now })
	checker.RecordRelease("0.1.23", "v0.1.25", "0.1.24")
	if cache.record.Version != "0.1.25" || cache.record.MinVersion != "0.1.24" || cache.record.CLIVersion != "0.1.23" {
		t.Fatalf("release not recorded: %+v", cache.record)
	}
	if cache.record.SkippedVersion != "0.1.24" || !cache.record.AutoUpdate || !cache.record.FailedAt.IsZero() {
		t.Fatalf("preferences not preserved: %+v", cache.record)
	}
}

func TestClubAndFallbackSource(t *testing.T) {
	clubOK := update.NewClubSource(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "" || req.URL.String() != "https://ccneed.ai/api/v1/client/cli-release" {
			t.Fatalf("unexpected club request: %s auth=%q", req.URL, req.Header.Get("Authorization"))
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"latest_version":"0.1.25","min_version":"0.1.22"}`)),
			Header:     make(http.Header),
		}, nil
	}))
	got, err := clubOK.Latest(context.Background())
	if err != nil || got != "0.1.25" {
		t.Fatalf("club source got=%q err=%v", got, err)
	}

	clubFail := update.NewClubSource(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("timeout")
	}))
	fallback := &recordingSource{version: "0.1.25"}
	combined := update.NewFallbackSource(clubFail, fallback)
	got, err = combined.Latest(context.Background())
	if err != nil || got != "0.1.25" || fallback.calls != 1 {
		t.Fatalf("fallback got=%q err=%v calls=%d", got, err, fallback.calls)
	}
}

func TestCheckerIgnoresDevAndPrerelease(t *testing.T) {
	for _, current := range []string{"dev", "0.1.0-rc.1", ""} {
		source := &recordingSource{version: "v9.0.0"}
		if got := update.New(source, &memoryCache{}, time.Now).Check(context.Background(), current); got != "" || source.calls != 0 {
			t.Fatalf("dev reminder=%s calls=%d", got, source.calls)
		}
	}
}
