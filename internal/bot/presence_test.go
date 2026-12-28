package bot

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRemainingTypingDelay(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		name    string
		start   time.Time
		minimum time.Duration
		want    time.Duration
	}{
		{"presence unavailable", time.Time{}, 4 * time.Second, 0},
		{"new presence", now, 4 * time.Second, 4 * time.Second},
		{"processing counts", now.Add(-3 * time.Second), 4 * time.Second, time.Second},
		{"processing exceeded minimum", now.Add(-5 * time.Second), 4 * time.Second, 0},
		{"disabled delay", now, 0, 0},
		{"shorter configured interval", now.Add(-time.Second), 2 * time.Second, time.Second},
		{"bounded wait", now, 8 * time.Second, 4 * time.Second},
		{"future timestamp", now.Add(time.Second), 4 * time.Second, 4 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := remainingTypingDelay(tt.start, now, tt.minimum); got != tt.want {
				t.Fatalf("remaining wait = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestWaitTypingMinimum(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitTypingMinimum(ctx, time.Now(), 4*time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := waitTypingMinimum(ctx, time.Now(), 4*time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	const minimum = 30 * time.Millisecond
	start := time.Now()
	if err := waitTypingMinimum(context.Background(), start, minimum); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < minimum {
		t.Fatalf("elapsed %s, wanted at least %s", elapsed, minimum)
	}
}
