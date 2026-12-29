package provocation

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCertamenRoutePreservesCompletedScoresAndRotation(t *testing.T) {
	g, f, _ := fixture(t)
	ctx := context.Background()
	q := quizQuestion()
	q.Category = "historia"
	g.Source = bankFake{q}
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	first := f.ids[0]
	if ok, err := g.RecordAnswer(ctx, first, "C", []string{"p"}, "Participant"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	g.Solve(ctx, []string{"owner"}, false)
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	pending := f.ids[len(f.ids)-1]
	if ok, err := g.RecordAnswer(ctx, pending, "C", []string{"p"}, "Participant"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	cert := &Game{DB: g.DB, Source: g.Source, Sender: f, Group: "cert@g.us", StorageGroup: g.Group, Now: g.Now}
	if err := cert.Init(); err != nil {
		t.Fatal(err)
	}
	if cert.AcceptsReply(ctx, pending) || !strings.Contains(cert.Status(ctx), "Não há") {
		t.Fatal("previous chat's active prompt survived")
	}
	s, err := cert.Profile(ctx, []string{"p"})
	if err != nil || s.Correct != 1 || s.Points() != 150 {
		t.Fatal(s, err)
	}
	var n int
	if err = g.DB.QueryRow("SELECT COUNT(*) FROM provocation_history WHERE scope=?", g.scope()).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err = cert.Init(); err != nil {
		t.Fatal(err)
	}
	s, err = cert.Profile(ctx, []string{"p"})
	if err != nil || s.Points() != 150 {
		t.Fatal(s, err)
	}
}

func TestScheduledRoundOnceAndBusySkip(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{quizQuestion()}
	g.ScheduleTimes = []string{"20:00", "20:01", "20:06", "20:07"}
	g.Location = time.UTC
	g.Tick(ctx)
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "desafio programado") {
		t.Fatal(f.sent)
	}
	g.Tick(ctx)
	if len(f.sent) != 1 {
		t.Fatal("duplicate slot")
	}
	if s := g.Solve(ctx, []string{"member"}, false); !strings.Contains(s, "Somente") {
		t.Fatal(s)
	}
	*now = now.Add(time.Minute)
	g.Tick(ctx) // busy: do not start another prompt
	g.Solve(ctx, []string{"admin"}, true)
	g.Tick(ctx) // still in busy slot: do not start late
	if len(f.sent) != 2 {
		t.Fatal(f.sent)
	}
	*now = now.Add(5 * time.Minute)
	f.connected = false
	g.Tick(ctx)
	f.connected = true
	*now = now.Add(time.Minute) // no missed slot catch-up
	restarted := &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now, ScheduleTimes: g.ScheduleTimes, Location: time.UTC}
	if err := restarted.Init(); err != nil {
		t.Fatal(err)
	}
	restarted.Tick(ctx)
	if len(f.sent) != 3 {
		t.Fatal(f.sent)
	}
	restarted.Solve(ctx, nil, true)
	restarted.Tick(ctx)
	if len(f.sent) != 4 {
		t.Fatal("restart reused scheduled slot", f.sent)
	}
}

func TestCalendarRankingsUseLocalBoundaries(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	loc := time.FixedZone("UTC-3", -3*3600)
	q := quizQuestion()
	q.Category = "historia"
	g.Source = bankFake{q}
	*now = time.Date(2026, 12, 28, 2, 59, 0, 0, time.UTC) // Sunday local
	g.Start(ctx, "curiosidades", []string{"o"}, "Owner")
	g.RecordAnswer(ctx, f.ids[len(f.ids)-1], "C", []string{"a"}, "A")
	g.Solve(ctx, []string{"o"}, false)
	*now = time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC) // Monday local
	g.Start(ctx, "curiosidades", []string{"o"}, "Owner")
	g.RecordAnswer(ctx, f.ids[len(f.ids)-1], "C", []string{"b"}, "B")
	g.Solve(ctx, []string{"o"}, false)
	ms := []RankingMember{{IDs: []string{"a"}, Name: "A"}, {IDs: []string{"b"}, Name: "B"}}
	for _, tt := range []struct {
		period, name string
		count        int
	}{{"semana", "B", 1}, {"semana-anterior", "A", 1}, {"mensal", "", 2}, {"historico", "", 2}} {
		p, ok := ParsePeriod(tt.period, *now, loc)
		if !ok {
			t.Fatal(tt)
		}
		rows, err := g.RankingPeriod(ctx, ms, "historia", p)
		if err != nil || len(rows) != tt.count || (tt.name != "" && rows[0].Name != tt.name) {
			t.Fatal(tt, rows, err)
		}
	}
	*now = time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	p, _ := ParsePeriod("mensal", *now, loc)
	if rows, err := g.RankingPeriod(ctx, ms, "", p); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	p, _ = ParsePeriod("mes-anterior", *now, loc)
	if rows, err := g.RankingPeriod(ctx, ms, "", p); err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
}

func TestHonorsThresholds(t *testing.T) {
	if got := Honors(Stats{Correct: 9, Wrong: 100}, nil); len(got) != 0 {
		t.Fatal(got)
	}
	areas := []AreaStats{{"historia", Stats{Correct: 20}}, {"linguae", Stats{Correct: 50}}, {Unclassified, Stats{Correct: 200}}}
	got := Honors(Stats{Correct: 150, Wrong: 1000}, areas)
	if len(got) != 3 || !strings.Contains(got[0], "Magister") || !strings.Contains(got[1], "Peritus") || !strings.Contains(got[2], "Peritissimus") {
		t.Fatal(got)
	}
}
