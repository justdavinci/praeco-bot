package safety

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"time"
)

const (
	minSendSpacing = 4 * time.Second
	maxSendSpacing = 5 * time.Second
)

func randomSendSpacing() time.Duration {
	return minSendSpacing + time.Duration(rand.Int64N(int64(maxSendSpacing-minSendSpacing)+1))
}

// Queue serializes sends and spaces consecutive transmission attempts. There
// is still no per-hour/day quota; an idle queue does not add unnecessary delay.
type Queue struct {
	guard    *Guard
	jobs     chan Job
	done     chan struct{}
	nextSend time.Time // owned exclusively by the worker
	spacing  func() time.Duration
}
type Job struct {
	Context  context.Context
	Chat, ID string
	Control  bool
	// Prepare may start composing and return its earliest send time plus cleanup.
	Prepare     func(context.Context) (time.Time, func())
	Send        func(context.Context) error
	Restriction func(error) bool
	result      chan error
}

func NewQueue(ctx context.Context, g *Guard) *Queue {
	return newQueue(ctx, g, randomSendSpacing)
}

func newQueue(ctx context.Context, g *Guard, spacing func() time.Duration) *Queue {
	q := &Queue{guard: g, jobs: make(chan Job, 128), done: make(chan struct{}), spacing: spacing}
	go q.run(ctx)
	return q
}
func (q *Queue) Send(j Job) error {
	if j.Context.Err() != nil {
		return j.Context.Err()
	}
	if e := q.guard.Check(j.Context, j.Control); e != nil {
		return e
	}
	j.result = make(chan error, 1)
	select {
	case q.jobs <- j:
	case <-j.Context.Done():
		return j.Context.Err()
	case <-q.done:
		return context.Canceled
	}
	select {
	case e := <-j.result:
		return e
	case <-j.Context.Done():
		return j.Context.Err()
	case <-q.done:
		return context.Canceled
	}
}
func (q *Queue) run(ctx context.Context) {
	defer close(q.done)
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-q.jobs:
			j.result <- q.deliver(ctx, j)
		}
	}
}

// Both clocks run concurrently: the typing indicator and the spacing between
// messages. Only the later deadline is used, never the sum of both delays.
func readyAt(spacing, composing time.Time) time.Time {
	if composing.After(spacing) {
		return composing
	}
	return spacing
}

func waitUntil(run, job context.Context, deadline time.Time) error {
	if e := run.Err(); e != nil {
		return e
	}
	if e := job.Err(); e != nil {
		return e
	}
	if d := time.Until(deadline); d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-run.Done():
			return run.Err()
		case <-job.Done():
			return job.Err()
		case <-timer.C:
		}
	}
	if e := run.Err(); e != nil {
		return e
	}
	return job.Err()
}

func (q *Queue) deliver(run context.Context, j Job) error {
	if e := run.Err(); e != nil {
		return e
	}
	if e := j.Context.Err(); e != nil {
		return e
	}
	if e := q.guard.Check(j.Context, j.Control); e != nil {
		return e
	}
	sent, e := q.guard.Sent(j.Context, j.Chat, j.ID)
	if e != nil || sent {
		return e
	}
	var composing time.Time
	if j.Prepare != nil {
		var cleanup func()
		composing, cleanup = j.Prepare(j.Context)
		if cleanup != nil {
			defer cleanup()
		}
	}
	if e = waitUntil(run, j.Context, readyAt(q.nextSend, composing)); e != nil {
		return e
	}
	// A pause or restriction imposed while waiting must stop the transmission.
	if e = q.guard.Check(j.Context, j.Control); e != nil {
		return e
	}
	e = j.Send(j.Context)
	// An uncertain or failed attempt also observes the spacing before retry.
	q.nextSend = time.Now().Add(q.spacing())
	// Persist outcome even if the originating request expired during transmission.
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if e == nil {
		if err := q.guard.MarkSent(c, j.Chat, j.ID); err != nil {
			return err
		}
		return q.guard.Success(c)
	}
	var err error
	if j.Restriction != nil && j.Restriction(e) {
		err = q.guard.Hold(c, "WhatsApp rejected or restricted delivery")
	} else if !errors.Is(e, ErrSuspended) && !errors.Is(e, context.Canceled) {
		err = q.guard.Failure(c)
	}
	if err != nil {
		log.Printf("cannot persist delivery safety state: %v", err)
	}
	return e
}
