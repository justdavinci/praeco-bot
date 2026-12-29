package safety

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func openGuard(t *testing.T) (*Guard, *sql.DB) {
	t.Helper()
	db, e := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	g, e := New(db, 4*time.Second, 3, 15*time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	return g, db
}
func TestAdmission(t *testing.T) {
	g, db := openGuard(t)
	ctx := context.Background()
	now := time.Now()
	admit := func(chat, event string, ids []string, offset time.Duration, want bool) {
		t.Helper()
		ok, e := g.Admit(ctx, chat, event, ids, false, now.Add(offset))
		if e != nil || ok != want {
			t.Fatalf("admission %s %v %v", event, ok, e)
		}
	}
	admit("group", "1", []string{"pn", "lid"}, 0, true)
	admit("dm", "2", []string{"lid"}, time.Second, false)
	admit("group", "3", []string{"other"}, time.Second, true)
	admit("dm", "2", []string{"lid"}, 5*time.Second, false)
	g2, e := New(db, 4*time.Second, 3, 15*time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	g = g2
	admit("group", "1", []string{"pn"}, 6*time.Second, false)
	admit("dm", "4", []string{"lid"}, 6*time.Second, true)
}
func TestPauseAndRestrictions(t *testing.T) {
	g, db := openGuard(t)
	ctx := context.Background()
	if e := g.Manual(ctx, true); e != nil {
		t.Fatal(e)
	}
	if !errors.Is(g.Check(ctx, false), ErrSuspended) || g.Check(ctx, true) != nil {
		t.Fatal("manual pause")
	}
	g2, e := New(db, 4*time.Second, 3, 15*time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	if !errors.Is(g2.Check(ctx, false), ErrSuspended) {
		t.Fatal("pause not persisted")
	}
	if e = g2.Manual(ctx, false); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 3; i++ {
		if e = g2.Failure(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if !errors.Is(g2.Check(ctx, true), ErrSuspended) {
		t.Fatal("control bypassed circuit")
	}
	if e = g2.Hold(ctx, "platform restriction"); e != nil {
		t.Fatal(e)
	}
	if e = g2.Manual(ctx, false); e != nil {
		t.Fatal(e)
	}
	if e = g2.Success(ctx); e != nil {
		t.Fatal(e)
	}
	g3, e := New(db, time.Second, 3, 15*time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	st, e := g3.Status(ctx)
	if e != nil || !st.Hard || st.Reason != "platform restriction" {
		t.Fatal(st, e)
	}
}
func TestQueueSerialAndDeduplicates(t *testing.T) {
	g, db := openGuard(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := newQueue(ctx, g, func() time.Duration { return time.Millisecond })
	var active, count atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if e := q.Send(Job{Context: ctx, Chat: "group", ID: fmt.Sprint(i % 6), Send: func(context.Context) error {
				if active.Add(1) != 1 {
					t.Error("overlapping deliveries")
				}
				count.Add(1)
				time.Sleep(time.Millisecond)
				active.Add(-1)
				return nil
			}}); e != nil {
				t.Error(e)
			}
		}(i)
	}
	wg.Wait()
	if count.Load() != 6 {
		t.Fatal("unexpected sends", count.Load())
	}
	g2, e := New(db, time.Second, 3, 15*time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	q2 := newQueue(ctx, g2, func() time.Duration { return time.Millisecond })
	if e = q2.Send(Job{Context: ctx, Chat: "group", ID: "1", Send: func(context.Context) error { t.Error("duplicate after restart"); return nil }}); e != nil {
		t.Fatal(e)
	}
	// A platform denial never retries, including control replies.
	if e = q2.Send(Job{Context: ctx, Chat: "group", ID: "new", Send: func(context.Context) error { return errors.New("restricted") }, Restriction: func(error) bool { return true }}); e == nil {
		t.Fatal("expected restriction")
	}
	if e = q2.Send(Job{Context: ctx, Chat: "dm", ID: "next", Control: true, Send: func(context.Context) error { t.Error("sent while restricted"); return nil }}); !errors.Is(e, ErrSuspended) {
		t.Fatal(e)
	}
}
