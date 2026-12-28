package safety

import (
	"context"
	"errors"
	"log"
	"time"
)

// Queue serializes sends, without any global time-based message limit.
type Queue struct {
	guard *Guard
	jobs  chan Job
	done  chan struct{}
}
type Job struct {
	Context     context.Context
	Chat, ID    string
	Control     bool
	Send        func(context.Context) error
	Restriction func(error) bool
	result      chan error
}

func NewQueue(ctx context.Context, g *Guard) *Queue {
	q := &Queue{g, make(chan Job, 128), make(chan struct{})}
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
	e = j.Send(j.Context)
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
