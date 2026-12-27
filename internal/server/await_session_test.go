package server

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAwaitSession(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	const timeout, interval = 100 * time.Millisecond, time.Millisecond

	// QuestDB still reports the previous session on the first reads. Taking
	// that at face value would find its briefing and skip the new one.
	t.Run("waits for a late commit", func(t *testing.T) {
		calls := 0
		latest := func(context.Context) (time.Time, error) {
			calls++
			if calls < 3 {
				return day(15), nil
			}
			return day(24), nil
		}
		got, err := awaitSession(context.Background(), latest, day(24), timeout, interval)
		if err != nil || !got.Equal(day(24)) || calls != 3 {
			t.Errorf("got %v, %v after %d calls; want the 24th after 3", got, err, calls)
		}
	})

	t.Run("backfill of older dates keeps the newest session", func(t *testing.T) {
		latest := func(context.Context) (time.Time, error) { return day(24), nil }
		got, err := awaitSession(context.Background(), latest, day(10), timeout, interval)
		if err != nil || !got.Equal(day(24)) {
			t.Errorf("got %v, %v; want the 24th", got, err)
		}
	})

	t.Run("gives up but still names the uploaded session", func(t *testing.T) {
		latest := func(context.Context) (time.Time, error) { return day(15), nil }
		got, err := awaitSession(context.Background(), latest, day(24), 10*time.Millisecond, interval)
		if !errors.Is(err, context.DeadlineExceeded) || !got.Equal(day(24)) {
			t.Errorf("got %v, %v; want the 24th with a deadline error", got, err)
		}
	})
}
