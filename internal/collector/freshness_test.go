package collector

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type recordingNotifier struct{ reports []StaleReport }

func (r *recordingNotifier) NotifyStale(_ context.Context, report StaleReport) {
	r.reports = append(r.reports, report)
}

func TestCheckFreshness_NotifiesOnlyWhenStale(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	latest := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	status := &scrapeStatus{}
	status.set("blocked")

	n := &recordingNotifier{}
	// One session behind is an ordinary late publication.
	checkFreshness(context.Background(), latest.AddDate(0, 0, 1), latest, logger, nil, n, status)
	if len(n.reports) != 0 {
		t.Fatalf("notified when one session behind: %+v", n.reports)
	}

	// The December 2026 outage as it stood on Sunday the 27th.
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	checkFreshness(context.Background(), now, latest, logger, nil, n, status)
	if len(n.reports) != 1 {
		t.Fatalf("got %d notifications, want 1", len(n.reports))
	}
	if r := n.reports[0]; r.TradingDaysBehind != 7 || r.LastFailure != "blocked" || !r.LatestHeld.Equal(latest) {
		t.Errorf("unexpected report: %+v", r)
	}

	// Nil notifier (push not configured) must not panic.
	checkFreshness(context.Background(), now, latest, logger, nil, nil, status)
}

// The exit status is the whole contract between the script and the daemon.
func TestDownloadDailyShares_RecognisesBlockedExit(t *testing.T) {
	run := func(script string) error {
		t.Helper()
		path := filepath.Join(t.TempDir(), "fake.sh")
		if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg := ScraperConfig{PythonBin: "sh", ScriptPath: path}.withDefaults()
		_, err := downloadDailyShares(context.Background(), cfg, time.Now())
		return err
	}

	err := run("echo '[stop] stopped' >&2; echo '[blocked] bot challenge' >&2; exit 3")
	if !errors.Is(err, errSiteBlocked) || !strings.Contains(err.Error(), "[blocked] bot challenge") {
		t.Errorf("exit 3 = %v, want errSiteBlocked with the script's message", err)
	}
	if err := run("echo 'RuntimeError: boom' >&2; exit 1"); err == nil || errors.Is(err, errSiteBlocked) {
		t.Errorf("exit 1 = %v, want an ordinary failure", err)
	}
}

// Both sides hard-code the exit status; fail if only one of them moves.
func TestExitBlockedMatchesScript(t *testing.T) {
	src, err := os.ReadFile("../../scripts/gse_download.py")
	if err != nil {
		t.Fatal(err)
	}
	if exitBlocked != 3 || !strings.Contains(string(src), "\nEXIT_BLOCKED = 3\n") {
		t.Error("exitBlocked and gse_download.py's EXIT_BLOCKED have diverged")
	}
}
