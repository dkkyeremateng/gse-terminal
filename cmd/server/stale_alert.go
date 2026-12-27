package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/teckdroids/ges-data-engine/internal/collector"
)

// staleDataNotifier pushes a notification to every admin when market data
// stops advancing. The collector calls it on each hourly check; the claim
// store cuts that to one notification a day per outage.
type staleDataNotifier struct {
	admins interface {
		ListAdminUserIDs(ctx context.Context) ([]int, error)
	}
	pusher interface {
		SendOpsPush(ctx context.Context, userID int, title, body string) int
	}
	claims interface {
		ClaimStaleAlert(ctx context.Context, latestHeld string) (bool, error)
		ReleaseStaleAlert(ctx context.Context, latestHeld string) error
	}
}

func (n *staleDataNotifier) NotifyStale(ctx context.Context, report collector.StaleReport) {
	logger := slog.With("component", "stale-alert")
	held := report.LatestHeld.Format("2006-01-02")

	claimed, err := n.claims.ClaimStaleAlert(ctx, held)
	if err != nil {
		// Send anyway: a repeated alert beats a silent outage.
		logger.Warn("Could not check whether this alert was already sent", "error", err)
	} else if !claimed {
		return
	}

	delivered := 0
	ids, err := n.admins.ListAdminUserIDs(ctx)
	if err != nil {
		logger.Error("Could not list admins to notify", "error", err)
	}
	title, body := staleAlertText(report)
	for _, id := range ids {
		delivered += n.pusher.SendOpsPush(ctx, id, title, body)
	}

	if delivered == 0 {
		logger.Warn("Stale-data alert reached no device; will retry on the next check", "admins", len(ids))
		if err := n.claims.ReleaseStaleAlert(ctx, held); err != nil {
			logger.Warn("Could not release the alert claim", "error", err)
		}
		return
	}
	logger.Info("Stale-data alert sent", "admins", len(ids), "devices", delivered)
}

func staleAlertText(r collector.StaleReport) (title, body string) {
	title = "Market data is out of date"
	body = fmt.Sprintf("Latest session is %s, %d trading days behind.",
		r.LatestHeld.Format("2 Jan 2006"), r.TradingDaysBehind)
	if r.LastFailure != "" {
		body += fmt.Sprintf(" Last scrape: %s.", r.LastFailure)
	}
	return title, body + " Upload the CSV from the admin panel to catch up."
}
