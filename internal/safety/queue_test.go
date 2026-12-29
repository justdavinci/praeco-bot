package safety

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRandomSendSpacing(t *testing.T) {
	values := map[time.Duration]bool{}
	for i := 0; i < 100; i++ {
		d := randomSendSpacing()
		if d < 4*time.Second || d > 5*time.Second {
			t.Fatalf("spacing outside 4–5s: %v", d)
		}
		values[d] = true
	}
	if len(values) < 2 {
		t.Fatal("spacing does not vary")
	}
}

func TestReadyAtUsesLaterDeadline(t *testing.T) {
	now := time.Now()
	spacing := now.Add(5 * time.Second)
	composing := now.Add(4 * time.Second)
	if got := readyAt(spacing, composing); !got.Equal(spacing) {
		t.Fatalf("spacing must not be added to composing: %v", got)
	}
	if got := readyAt(composing, spacing); !got.Equal(spacing) {
		t.Fatalf("longer composing deadline ignored: %v", got)
	}
	if got := readyAt(time.Time{}, composing); !got.Equal(composing) {
		t.Fatal("first message lost composing delay")
	}
}

func TestQueuePacesAcrossChatsAndAfterFailure(t *testing.T) {
	g, _ := openGuard(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const gap = 30 * time.Millisecond
	q := newQueue(ctx, g, func() time.Duration { return gap })
	var previous time.Time
	send := func(chat, id string, failure bool) error {
		return q.Send(Job{Context: ctx, Chat: chat, ID: id, Send: func(context.Context) error {
			if !previous.IsZero() && time.Since(previous) < gap {
				t.Error("subsequent send attempted too soon")
			}
			previous = time.Now()
			if failure {
				return errors.New("temporary send failure")
			}
			return nil
		}})
	}
	if err := send("main", "1", false); err != nil {
		t.Fatal(err)
	}
	if err := send("certamen", "2", true); err == nil {
		t.Fatal("expected failure")
	}
	if err := send("private", "3", false); err != nil {
		t.Fatal(err)
	}
}

func TestQueueCancellationAndSuspensionDuringWait(t *testing.T) {
	g, _ := openGuard(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := newQueue(ctx, g, func() time.Duration { return 10 * time.Millisecond })
	// Canceled jobs never reach the transport, even after preparing presence.
	jobCtx, cancelJob := context.WithCancel(ctx)
	defer cancelJob()
	cleaned := make(chan struct{})
	err := q.Send(Job{Context: jobCtx, Chat: "main", ID: "cancel", Prepare: func(context.Context) (time.Time, func()) {
		cancelJob()
		return time.Now().Add(time.Second), func() { close(cleaned) }
	}, Send: func(context.Context) error {
		t.Error("canceled job sent")
		return nil
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-cleaned:
	case <-time.After(time.Second):
		t.Fatal("preparation not cleaned up")
	}
	err = q.Send(Job{Context: ctx, Chat: "certamen", ID: "pause", Prepare: func(c context.Context) (time.Time, func()) {
		if e := g.Manual(c, true); e != nil {
			t.Error(e)
		}
		return time.Now().Add(10 * time.Millisecond), nil
	}, Send: func(context.Context) error {
		t.Error("paused job sent")
		return nil
	}})
	if !errors.Is(err, ErrSuspended) {
		t.Fatal(err)
	}
}
