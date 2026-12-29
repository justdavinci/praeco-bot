package liturgy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type deliveryFake struct {
	connected, fail bool
	ids             []string
	serial          int
}

func (f *deliveryFake) Connected() bool { return f.connected }
func (f *deliveryFake) NewID() string   { f.serial++; return fmt.Sprint("id", f.serial) }
func (f *deliveryFake) Send(_ context.Context, _ string, id string) error {
	f.ids = append(f.ids, id)
	if f.fail {
		return errors.New("failed send")
	}
	return nil
}

type messageFake struct {
	dates []string
	fail  bool
}

func (f *messageFake) Message(_ context.Context, date time.Time) (string, error) {
	f.dates = append(f.dates, dayKey(date))
	if f.fail {
		return "", ErrUnavailable
	}
	return "Test liturgy", nil
}
func TestDailySchedulingPersistenceRetryAndNoBackfill(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/state.sqlite"
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 6, 0, 0, 0, loc)
	f := &deliveryFake{connected: true}
	src := &messageFake{}
	d := &Daily{DB: db, Group: "main", Location: loc, Source: src, Sender: f, Now: func() time.Time { return now }}
	if err = d.Init(); err != nil {
		t.Fatal(err)
	}
	tick := func() {
		t.Helper()
		if err := d.tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	if len(f.ids) != 0 {
		t.Fatal("sent before opt-in")
	}
	for _, bad := range []string{"7:00", "25:00", "12:60", "10:00 now", ""} {
		if _, e := d.Configure(ctx, bad); e == nil {
			t.Fatal("invalid clock accepted", bad)
		}
	}
	st, err := d.Configure(ctx, "07:00")
	if err != nil || dayKey(st.Next) != "2026-12-29" || st.Next.Hour() != 7 {
		t.Fatal(st, err)
	}
	tick()
	if len(f.ids) != 0 {
		t.Fatal("early send")
	}
	now = now.Add(time.Hour)
	f.fail = true
	if err := d.tick(ctx); err == nil || len(f.ids) != 1 {
		t.Fatal("expected delivery failure", err)
	}
	tick()
	if len(f.ids) != 1 {
		t.Fatal("retry hammered API or transport")
	}
	now = now.Add(time.Minute)
	f.fail = false
	tick()
	if len(f.ids) != 2 || f.ids[0] != f.ids[1] {
		t.Fatal("retry changed message id", f.ids)
	}
	tick()
	if len(f.ids) != 2 {
		t.Fatal("duplicate send")
	}
	st, err = d.Configure(ctx, "08:00")
	if err != nil || dayKey(st.Next) != "2026-12-30" || st.Next.Hour() != 8 {
		t.Fatal("same-day reconfiguration caused duplicate", st, err)
	}
	// Restore configuration and delivery state across a real database reopen.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	d.DB = db
	if err = d.Init(); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2026, 12, 29, 8, 0, 0, 0, loc)
	tick()
	if len(f.ids) != 2 {
		t.Fatal("duplicate after restart")
	}
	now = time.Date(2026, 12, 30, 8, 16, 0, 0, loc)
	tick()
	if len(f.ids) != 2 {
		t.Fatal("stale day backfilled")
	}
	now = time.Date(2026, 12, 31, 8, 0, 0, 0, loc)
	f.connected = false
	tick()
	if len(f.ids) != 2 {
		t.Fatal("sent while suspended")
	}
	f.connected = true
	src.fail = true
	if err = d.tick(ctx); err == nil || len(f.ids) != 2 {
		t.Fatal("failed source sent message", err)
	}
	now = now.Add(time.Minute)
	src.fail = false
	tick()
	if len(f.ids) != 3 || src.dates[len(src.dates)-1] != "2026-12-31" {
		t.Fatal("late valid retry not sent correctly")
	}
	if err = d.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(0, 0, 1)
	tick()
	if len(f.ids) != 3 {
		t.Fatal("disabled job dispatched")
	}
	if st, err = d.Status(ctx); err != nil || st.Clock != "" {
		t.Fatal(st, err)
	}
	// Setting a past time takes effect tomorrow, not immediately.
	now = time.Date(2027, 1, 1, 9, 2, 0, 0, loc)
	st, err = d.Configure(ctx, "09:00")
	if err != nil || dayKey(st.Next) != "2027-01-02" {
		t.Fatal(st, err)
	}
	tick()
	if len(f.ids) != 3 {
		t.Fatal("new setting backfilled")
	}
	now = time.Date(2027, 1, 2, 9, 0, 0, 0, loc)
	tick()
	if len(f.ids) != 4 {
		t.Fatal("daily schedule failed")
	}
}
func TestNoMidnightBackfill(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", t.TempDir()+"/daily.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 29, 23, 50, 0, 0, time.UTC)
	f := &deliveryFake{connected: true}
	src := &messageFake{}
	d := &Daily{DB: db, Group: "main", Source: src, Sender: f, Now: func() time.Time { return now }}
	if err = d.Init(); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Configure(ctx, "23:55"); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2026, 12, 30, 0, 1, 0, 0, time.UTC)
	if err = d.tick(ctx); err != nil || len(f.ids) != 0 {
		t.Fatal("previous day dispatch crossed midnight", err)
	}
}
