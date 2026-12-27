package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/teckdroids/ges-data-engine/internal/collector"
)

type fakeAdmins []int

func (f fakeAdmins) ListAdminUserIDs(context.Context) ([]int, error) { return f, nil }

type fakePusher struct {
	devices int // accepted per call
	bodies  []string
}

func (f *fakePusher) SendOpsPush(_ context.Context, _ int, _, body string) int {
	f.bodies = append(f.bodies, body)
	return f.devices
}

type fakeClaims struct {
	held map[string]bool
	err  error
}

func (f *fakeClaims) ClaimStaleAlert(_ context.Context, day string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.held[day] {
		return false, nil
	}
	f.held[day] = true
	return true, nil
}

func (f *fakeClaims) ReleaseStaleAlert(_ context.Context, day string) error {
	delete(f.held, day)
	return nil
}

func staleReport(day int) collector.StaleReport {
	return collector.StaleReport{
		LatestHeld:        time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC),
		TradingDaysBehind: 7,
		LastFailure:       "blocked by the site's bot protection",
	}
}

func TestNotifyStale_OncePerOutage(t *testing.T) {
	p := &fakePusher{devices: 2}
	n := &staleDataNotifier{admins: fakeAdmins{1}, pusher: p, claims: &fakeClaims{held: map[string]bool{}}}

	n.NotifyStale(context.Background(), staleReport(15))
	n.NotifyStale(context.Background(), staleReport(15))
	if len(p.bodies) != 1 {
		t.Fatalf("sent %d alerts for one outage, want 1", len(p.bodies))
	}
	for _, want := range []string{"15 Dec 2026", "7 trading days", "bot protection", "Upload the CSV"} {
		if !strings.Contains(p.bodies[0], want) {
			t.Errorf("body %q does not mention %q", p.bodies[0], want)
		}
	}

	// Data recovered, then stuck again at a later session.
	n.NotifyStale(context.Background(), staleReport(28))
	if len(p.bodies) != 2 {
		t.Errorf("a new outage was not announced")
	}
}

func TestNotifyStale_RetriesWhenNobodyWasReached(t *testing.T) {
	p := &fakePusher{devices: 0}
	n := &staleDataNotifier{admins: fakeAdmins{1}, pusher: p, claims: &fakeClaims{held: map[string]bool{}}}

	n.NotifyStale(context.Background(), staleReport(15))
	p.devices = 1
	n.NotifyStale(context.Background(), staleReport(15))
	n.NotifyStale(context.Background(), staleReport(15))
	if len(p.bodies) != 2 {
		t.Errorf("sent %d, want 2: one that reached nobody, one retry, then quiet", len(p.bodies))
	}
}

func TestNotifyStale_SendsWhenClaimStoreIsDown(t *testing.T) {
	p := &fakePusher{devices: 1}
	n := &staleDataNotifier{admins: fakeAdmins{1}, pusher: p, claims: &fakeClaims{err: errors.New("redis down")}}
	n.NotifyStale(context.Background(), staleReport(15))
	if len(p.bodies) != 1 {
		t.Error("a claim-store failure suppressed the alert")
	}
}
