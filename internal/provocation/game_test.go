package provocation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type bankFake []Question

func (b bankFake) Load(context.Context) ([]Question, error) { return b, nil }

type transportFake struct {
	connected bool
	fail      bool
	sent      []string
	ids       []string
	count     int
}

func (f *transportFake) Connected() bool { return f.connected }
func (f *transportFake) NewID() string   { f.count++; return fmt.Sprint(f.count) }
func (f *transportFake) Send(_ context.Context, msg, id string) error {
	f.ids = append(f.ids, id)
	if f.fail {
		return errors.New("send failed")
	}
	f.sent = append(f.sent, msg)
	return nil
}
func fixture(t *testing.T) (*Game, *transportFake, *time.Time) {
	t.Helper()
	db, e := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	now := time.Date(2026, 12, 28, 20, 0, 0, 0, time.UTC)
	f := &transportFake{connected: true}
	b := bankFake{{ID: "LAT-A", Discipline: "grammatica", Difficulty: "elementaris", Prompt: "Latin question", Answer: "Latin answer", Source: "Book, p. 40"}, {ID: "LAT-B", Discipline: "grammatica", Difficulty: "elementaris", Prompt: "Latin question B", Answer: "Latin answer B", Source: "Book, p. 51"}, {ID: "LOG-A", Discipline: "logica", Difficulty: "provectus", Prompt: "Logic question", Answer: "Logic answer"}}
	g := &Game{DB: db, Source: b, Sender: f, Group: "test@g.us", Now: func() time.Time { return now }}
	if e = g.Init(); e != nil {
		t.Fatal(e)
	}
	return g, f, &now
}
func TestParseFilter(t *testing.T) {
	for _, tt := range []struct{ args, d, f string }{{"", "", ""}, {"GRAMÁTICA Fácil", "grammatica", "elementaris"}, {"difícil LÓGICA", "logica", "provectus"}, {"latinitas", "grammatica", ""}, {"MÉDIO", "", "intermedius"}} {
		f, e := ParseFilter(tt.args)
		if e != nil || f.Discipline != tt.d || f.Difficulty != tt.f {
			t.Fatal(tt, f, e)
		}
	}
	for _, s := range []string{"logica mathematica", "facil dificil", "unknown"} {
		if _, e := ParseFilter(s); e == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}
func TestChallengeLifecycle(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	if reply := g.Start(ctx, "dificil logica", []string{"pn", "lid"}, "Owner"); reply != "" {
		t.Fatal(reply)
	}
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "Logic question") || strings.Contains(f.sent[0], "Logic answer") {
		t.Fatal(f.sent)
	}
	if reply := g.Start(ctx, "grammatica", []string{"other"}, "Other"); !strings.Contains(reply, "IN CURSU") {
		t.Fatal(reply)
	}
	if reply := g.Solve(ctx, []string{"other"}, false); !strings.Contains(reply, "Somente") {
		t.Fatal(reply)
	}
	if len(f.sent) != 1 {
		t.Fatal("unauthorized solution")
	}
	*now = now.Add(4*time.Minute + 59*time.Second)
	g.Tick(ctx)
	if len(f.sent) != 1 {
		t.Fatal("expired early")
	}
	// Reopen the same state after a restart.
	restarted := &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if e := restarted.Init(); e != nil {
		t.Fatal(e)
	}
	*now = now.Add(time.Second)
	restarted.Tick(ctx)
	if len(f.sent) != 2 || !strings.Contains(f.sent[1], "Logic answer") {
		t.Fatal(f.sent)
	}
	restarted.Tick(ctx)
	if len(f.sent) != 2 {
		t.Fatal("duplicate solution")
	}
	if !strings.Contains(restarted.Status(ctx), "Não há") {
		t.Fatal("challenge not freed")
	}
	restarted.Start(ctx, "latim fácil", []string{"owner", "lid"}, "Owner")
	if reply := restarted.Solve(ctx, []string{"lid"}, false); reply != "" {
		t.Fatal(reply)
	}
	if len(f.sent) != 4 || !strings.Contains(f.sent[3], "Fonte do exercício") {
		t.Fatal(f.sent)
	}
}
func TestNoRepeatAndAdmin(t *testing.T) {
	g, f, _ := fixture(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if s := g.Start(ctx, "grammatica elementaris", []string{"owner"}, "Owner"); s != "" {
			t.Fatal(s)
		}
		if s := g.Solve(ctx, []string{"admin"}, true); s != "" {
			t.Fatal(s)
		}
	}
	if f.sent[0] == f.sent[2] {
		t.Fatal("same question reused before exhausting matching bank")
	}
	if s := g.Start(ctx, "logica facil", []string{"owner"}, "Owner"); !strings.Contains(s, "Não há questões") {
		t.Fatal(s)
	}
}
func TestPendingDeliveryPersists(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	f.fail = true
	g.Start(ctx, "logica provectus", []string{"owner"}, "Owner")
	if len(f.ids) != 1 || len(f.sent) != 0 {
		t.Fatal(f.ids, f.sent)
	}
	*now = now.Add(time.Minute)
	f.fail = false
	g.Tick(ctx)
	if len(f.sent) != 1 || f.ids[0] != f.ids[1] {
		t.Fatal("retry changed id")
	}
	*now = now.Add(4 * time.Minute)
	g.Tick(ctx)
	if len(f.sent) != 1 {
		t.Fatal("timer began before confirmed delivery")
	}
	*now = now.Add(time.Minute)
	f.fail = true
	g.Tick(ctx)
	if len(f.sent) != 1 {
		t.Fatal("failed answer marked delivered")
	}
	f.fail = false
	g.Tick(ctx)
	if len(f.sent) != 2 || f.ids[len(f.ids)-1] != f.ids[len(f.ids)-2] {
		t.Fatal("solution retry not stable")
	}
}
func TestConcurrentStart(t *testing.T) {
	g, f, _ := fixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); g.Start(context.Background(), "grammatica", []string{"owner"}, "Owner") }()
	}
	wg.Wait()
	if len(f.sent) != 1 {
		t.Fatal("overlapping challenges")
	}
}
func TestBank(t *testing.T) {
	good := `{"version":1,"questoes":[{"id":"X","disciplina":"logica","dificuldade":"elementaris","enunciado":"Q","resolucao":"A"}]}`
	q, e := Parse([]byte(good))
	if e != nil || len(q) != 1 {
		t.Fatal(q, e)
	}
	for _, bad := range []string{strings.Replace(good, "logica", "bad", 1), good + "{}", strings.Replace(good, "elementaris", "bad", 1), strings.Replace(good, "\"Q\"", "\"\"", 1)} {
		if _, e := Parse([]byte(bad)); e == nil {
			t.Fatal("invalid question accepted")
		}
	}
	if p := os.Getenv("PRAECO_TEST_BANK"); p != "" {
		raw, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		qs, e := Parse(raw)
		if e != nil {
			t.Fatal(e)
		}
		if len(qs) == 0 {
			t.Fatal("empty deployment bank")
		}
		t.Logf("validated deployment bank: %d questions", len(qs))
	}
}

func TestDurationAndCuriosityFilters(t *testing.T) {
	for _, tt := range []struct {
		args, disc, level string
		minutes           int
	}{
		{"", "", "", 5},
		{"curiosidades", "curiositates", "", 5},
		{"curiosidades 20min", "curiositates", "", 20},
		{"10 minutos curiositates fácil", "curiositates", "elementaris", 10},
		{"20m logica provectus", "logica", "provectus", 20},
		{"1", "", "", 1},
		{"1 minuto", "", "", 1},
		{"grammatica 15 intermedius", "grammatica", "intermedius", 15},
	} {
		f, e := ParseFilter(tt.args)
		if e != nil || f.Discipline != tt.disc || f.Difficulty != tt.level || f.Minutes != tt.minutes {
			t.Fatalf("%q: %+v %v", tt.args, f, e)
		}
	}
	for _, args := range []string{"0", "21", "101min", "10min 15min", "0min", "21 minutos", "-3min", "2.5min", "minutos"} {
		if _, e := ParseFilter(args); e == nil {
			t.Fatalf("invalid duration accepted: %q", args)
		}
	}
}

func TestCustomDurationPersistsFromDelivery(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{{ID: "CUR-A", Discipline: "curiositates", Difficulty: "elementaris", Prompt: "Curiosity question", Answer: "Curiosity answer"}}
	if s := g.Start(ctx, "curiosidades 21min", []string{"owner"}, "Owner"); !strings.Contains(s, "1 a 20") {
		t.Fatal("invalid duration message", s)
	}
	if len(f.sent) != 0 {
		t.Fatal("invalid challenge was sent")
	}
	f.fail = true
	if s := g.Start(ctx, "curiosidades 20 minutos", []string{"owner"}, "Owner"); s != "" {
		t.Fatal(s)
	}
	*now = now.Add(2 * time.Minute)
	f.fail = false
	restarted := &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if e := restarted.Init(); e != nil {
		t.Fatal(e)
	}
	restarted.Tick(ctx)
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "Prazo: 20 minutos.") {
		t.Fatal(f.sent)
	}
	if s := restarted.Status(ctx); !strings.Contains(s, "20m 00s") {
		t.Fatal(s)
	}
	*now = now.Add(19*time.Minute + 59*time.Second)
	restarted.Tick(ctx)
	if len(f.sent) != 1 {
		t.Fatal("expired too soon")
	}
	*now = now.Add(time.Second)
	restarted.Tick(ctx)
	if len(f.sent) != 2 || !strings.Contains(f.sent[1], "Curiosity answer") {
		t.Fatal(f.sent)
	}
	if s := restarted.Start(ctx, "curiositates 1m", []string{"owner"}, "Owner"); s != "" {
		t.Fatal(s)
	}
	if !strings.Contains(f.sent[2], "Prazo: 1 minuto.") {
		t.Fatal(f.sent)
	}
	*now = now.Add(time.Minute)
	restarted.Tick(ctx)
	if len(f.sent) != 4 {
		t.Fatal("one minute challenge did not expire")
	}
}

func TestDurationMigrationKeepsLegacyChallenge(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	if s := g.Start(ctx, "logica", []string{"owner"}, "Owner"); s != "" {
		t.Fatal(s)
	}
	a, e := g.get(ctx)
	if e != nil {
		t.Fatal(e)
	}
	deadline := a.Expires
	// Convert fixture to the schema shipped by the previous release.
	if _, e = g.DB.Exec("ALTER TABLE provocation_active DROP COLUMN duration_minutes"); e != nil {
		t.Fatal(e)
	}
	restarted := &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if e = restarted.Init(); e != nil {
		t.Fatal(e)
	}
	if e = restarted.Init(); e != nil {
		t.Fatal("migration should be idempotent", e)
	}
	a, e = restarted.get(ctx)
	if e != nil || a == nil || a.Minutes != 5 || a.Expires != deadline {
		t.Fatal("legacy challenge changed", a, e)
	}
	*now = now.Add(4*time.Minute + 59*time.Second)
	restarted.Tick(ctx)
	if len(f.sent) != 1 {
		t.Fatal("legacy challenge expired early")
	}
	*now = now.Add(time.Second)
	restarted.Tick(ctx)
	if len(f.sent) != 2 {
		t.Fatal("legacy expiry failed")
	}
	var count int
	if e = g.DB.QueryRow("SELECT COUNT(*) FROM provocation_history").Scan(&count); e != nil || count != 1 {
		t.Fatal("history not preserved", count, e)
	}
}
