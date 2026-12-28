package bot

import (
	"context"
	"time"
)

// remainingTypingDelay is a bounded minimum display time, not a rate quota.
// If composing could not be started or enough processing time has passed,
// the message is ready to send immediately.
func remainingTypingDelay(started, now time.Time, minimum time.Duration) time.Duration {
	if started.IsZero() || minimum <= 0 {
		return 0
	}
	if minimum > 4*time.Second {
		minimum = 4 * time.Second
	}
	elapsed := now.Sub(started)
	if elapsed < 0 {
		elapsed = 0
	}
	return max(0, minimum-elapsed)
}
func waitTypingMinimum(ctx context.Context, started time.Time, minimum time.Duration) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	d := remainingTypingDelay(started, time.Now(), minimum)
	if d == 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
