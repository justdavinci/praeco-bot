package schedule

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	_ "github.com/mattn/go-sqlite3"
	"strings"
	"testing"
	"time"
)

type fakeRepo struct {
	raw     string
	writes  int
	private bool
}

func (f *fakeRepo) RequirePrivate(context.Context, string) error {
	if !f.private {
		return errors.New("public repo")
	}
	return nil
}
func (f *fakeRepo) Head(context.Context, string, string) (string, error) { return "head", nil }
func (f *fakeRepo) GetFile(context.Context, string, string, string, string) (githubapi.File, error) {
	if f.raw == "" {
		return githubapi.File{}, &githubapi.Error{Status: 404}
	}
	return githubapi.File{Content: []byte(f.raw)}, nil
}
func (f *fakeRepo) CommitFiles(_ context.Context, _, _, _, _ string, fs map[string]string) error {
	f.writes++
	f.raw = fs["AVISOS.md"]
	return nil
}

type senderFake struct {
	ids      []string
	mentions []bool
	fail     bool
	counter  int
}

func (f *senderFake) Connected() bool { return true }
func (f *senderFake) NewID() string   { f.counter++; return fmt.Sprint(f.counter) }
func (f *senderFake) SendNotice(_ context.Context, _ string, id string, all bool) error {
	f.ids = append(f.ids, id)
	f.mentions = append(f.mentions, all)
	if f.fail {
		return errors.New("network")
	}
	return nil
}
func TestSchedule(t *testing.T) {
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	f := &fakeRepo{private: true}
	store := &Store{API: f, Repo: "private", Branch: "main", Path: "AVISOS.md", Location: time.UTC}
	n := Notice{ID: "N-1", Title: "Titulo", Body: "corpo", Created: now, At: now, All: true}
	if e := store.Create(ctx, n); e != nil {
		t.Fatal(e)
	}
	if e := store.Create(ctx, n); e != nil || f.writes != 1 {
		t.Fatal("duplicate created")
	}
	ns, e := store.Read(ctx)
	if e != nil || len(ns) != 1 || !ns[0].At.Equal(now) || !ns[0].All {
		t.Fatal("round trip failed", e)
	}
	if e = store.Reschedule(ctx, n.ID, now.Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	ns, _ = store.Read(ctx)
	db, e := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	sender := &senderFake{}
	s := &Scheduler{DB: db, Notices: store, Sender: sender, Location: time.UTC, Name: "Test"}
	if e = s.Init(); e != nil {
		t.Fatal(e)
	}
	if len(s.Jobs(ns, nil, now)) != 0 {
		t.Fatal("sent early")
	}
	if e = store.Cancel(ctx, n.ID); e != nil {
		t.Fatal(e)
	}
	ns, _ = store.Read(ctx)
	if len(s.Jobs(ns, nil, now.Add(time.Hour))) != 0 {
		t.Fatal("cancelled notice delivered")
	}
	if len(s.Jobs([]Notice{n}, nil, now.Add(16*time.Minute))) != 0 {
		t.Fatal("stale notice delivered")
	}
	jobs := s.Jobs([]Notice{n}, nil, now)
	sender.fail = true
	if e = s.deliver(ctx, jobs[0], now); e == nil {
		t.Fatal("failure not detected")
	}
	sender.fail = false
	if e = s.deliver(ctx, jobs[0], now); e != nil {
		t.Fatal(e)
	}
	if sender.ids[0] != sender.ids[1] {
		t.Fatal("retry ID changed")
	}
	// Restart with the same SQLite state; no second successful send.
	s2 := &Scheduler{DB: db, Notices: store, Sender: sender, Location: time.UTC, Name: "Test"}
	if e = s2.Init(); e != nil {
		t.Fatal(e)
	}
	if e = s2.deliver(ctx, jobs[0], now); e != nil || len(sender.ids) != 2 {
		t.Fatal("duplicate delivery")
	}
	n.ID = "N-2"
	if e = s2.deliver(ctx, s2.Jobs([]Notice{n}, nil, now)[0], now); e != nil || sender.mentions[len(sender.mentions)-1] {
		t.Fatal("mention cooldown failed")
	}
	f.private = false
	if store.Create(ctx, Notice{ID: "N-3"}) == nil {
		t.Fatal("public repo write accepted")
	}
}
func TestCalendar(t *testing.T) {
	raw := "# Calendário\n\n## Leitura\n\n- ID: lecture\n- Data: 2027-01-03\n- Horário: 20:00\n- Duração: 60 minutos\n- Local: Meet\n- Lembretes: 24h, 1h, 10min\n- Mencionar todos: sim\n\nDescrição.\n"
	as, e := ParseCalendar(raw, time.UTC)
	if e != nil || len(as) != 1 || len(as[0].Reminders) != 3 {
		t.Fatal(e)
	}
	s := &Scheduler{Name: "Bot", Location: time.UTC}
	jobs := s.Jobs(nil, as, as[0].Start.Add(-time.Hour))
	if len(jobs) != 1 || !jobs[0].all || !strings.Contains(jobs[0].text, "Meet") {
		t.Fatal("wrong reminder", jobs)
	}
	if len(s.Jobs(nil, as, as[0].Start)) != 0 {
		t.Fatal("late reminder")
	}
	s.snapshot(as, true)
	if !strings.Contains(s.CalendarText(as[0].Start.Add(-time.Hour), "!$agenda"), "Leitura") {
		t.Fatal("calendar command")
	}
	if _, e = ParseCalendar(raw+"\n"+raw, time.UTC); e == nil {
		t.Fatal("duplicate activity accepted")
	}
}

func TestDailyMentionReservations(t *testing.T) {
	ctx := context.Background()
	db, e := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	loc := time.FixedZone("local", -3*3600)
	s := &Scheduler{DB: db, Notices: &Store{}, Sender: &senderFake{}, Location: loc, MentionDailyLimit: 2}
	if e = s.Init(); e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 28, 22, 0, 0, 0, loc)
	reserve := func(key string, at time.Time, want bool) {
		t.Helper()
		_, all, _, e := s.reserve(ctx, job{key: key, all: true}, at)
		if e != nil || all != want {
			t.Fatalf("%s: all=%t err=%v", key, all, e)
		}
	}
	reserve("first", now, true)
	reserve("early", now.Add(time.Minute), false)
	reserve("second", now.Add(10*time.Minute), true)
	reserve("third", now.Add(20*time.Minute), false)
	// Reservations, even for failed attempts, survive a restart.
	if e = s.Init(); e != nil {
		t.Fatal(e)
	}
	reserve("second", now.Add(30*time.Minute), true)
	reserve("fourth", now.Add(40*time.Minute), false)
	reserve("tomorrow", now.Add(3*time.Hour), true)
	reserve("first", now.Add(3*time.Hour), false)
}
