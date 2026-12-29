package provocation

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSpeedBonus(t *testing.T) {
	for _, tc := range []struct {
		correct bool
		ms      int64
		want    int
	}{
		{true, -50, 50}, {true, 0, 50}, {true, 100, 49}, {true, 12000, 40},
		{true, 30000, 25}, {true, 58800, 1}, {true, 59900, 0}, {true, 60000, 0},
		{true, 120000, 0}, {false, 0, 0}, {false, 30000, 0},
	} {
		if got := speedBonus(tc.correct, tc.ms); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	for _, tc := range []struct {
		ms   int64
		want string
	}{
		{0, "0,0s"}, {8400, "8,4s"}, {59951, "1min 00,0s"}, {72600, "1min 12,6s"},
	} {
		if got := FormatResponseTime(tc.ms); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}

func TestSpeedUsesArrivalAndRanksCorrectAnswers(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{quizQuestion()}
	g.Start(ctx, "curiosidades 5m", []string{"owner"}, "Owner")
	quote := f.ids[0]
	start := *now
	// Processing happens much later than the receipt. Bonus uses arrival.
	*now = now.Add(45 * time.Second)
	submit := func(id, name, letter string, elapsed time.Duration) {
		t.Helper()
		ok, err := g.RecordAnswerAt(ctx, quote, letter, []string{id}, name, start.Add(elapsed))
		if err != nil || !ok {
			t.Fatal(id, ok, err)
		}
	}
	submit("slow", "Zoe", "C", 24*time.Second)
	submit("fast", "Alice", "C", 8400*time.Millisecond)
	submit("tied", "Bob", "C", 8440*time.Millisecond)
	submit("wrong", "Wrong", "B", time.Second)
	// Duplicate doesn't overwrite the first response's timing or points.
	if ok, e := g.RecordAnswerAt(ctx, quote, "C", []string{"slow"}, "Zoe", start.Add(time.Second)); e != nil || ok {
		t.Fatal(ok, e)
	}
	if s, e := g.Profile(ctx, []string{"fast"}); e != nil || s.Points() != 0 || s.TimedAnswers != 0 {
		t.Fatal(s, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	result := f.sent[1]
	for _, part := range []string{"Acertos mais rápidos (empate):* Alice, Bob — 8,4s", "Alice — C — 8,4s — 143 pts (+43 bônus)", "Bob — C — 8,4s — 143 pts (+43 bônus)", "Zoe — C — 24,0s — 130 pts (+30 bônus)", "Wrong — B — 1,0s — 0 pts"} {
		if !strings.Contains(result, part) {
			t.Fatalf("missing %q: %s", part, result)
		}
	}
	if strings.Index(result, "• Alice") > strings.Index(result, "• Zoe") {
		t.Fatal("correct answers not sorted by response time", result)
	}
	s, e := g.Profile(ctx, []string{"fast"})
	if e != nil || s.Correct != 1 || s.SpeedBonus != 43 || s.Points() != 143 || s.AverageResponse() != "8,4s" || s.BestCorrect() != "8,4s" {
		t.Fatal(s, e)
	}
	if s, e = g.Profile(ctx, []string{"wrong"}); e != nil || s.Points() != 0 || s.AverageResponse() != "1,0s" || s.BestCorrect() != "Sem tempo registrado" {
		t.Fatal(s, e)
	}
	// Second round; a slow correct response still gives base points.
	g.Start(ctx, "curiosidades 20m", []string{"owner"}, "Owner")
	quote = f.ids[len(f.ids)-1]
	start = *now
	*now = now.Add(90 * time.Second)
	submit("fast", "Alice", "C", 80*time.Second)
	g.Solve(ctx, []string{"owner"}, false)
	// New game instance verifies persistence and automatic migration idempotence.
	g = &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if e = g.Init(); e != nil {
		t.Fatal(e)
	}
	s, e = g.Profile(ctx, []string{"fast"})
	if e != nil || s.Correct != 2 || s.Points() != 243 || s.SpeedBonus != 43 || s.AverageResponse() != "44,2s" || s.AverageCorrect() != "44,2s" {
		t.Fatal(s, e)
	}
}

func TestSpeedMigrationPreservesLegacyAnswers(t *testing.T) {
	g, f, _ := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{quizQuestion()}
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	quote := f.ids[0]
	if ok, e := g.RecordAnswer(ctx, quote, "C", []string{"member", "alias"}, "Member"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	// Restore exactly the legacy columns while keeping historical scored answers.
	if _, e := g.DB.Exec("ALTER TABLE quiz_answers DROP COLUMN response_ms; ALTER TABLE quiz_answers DROP COLUMN speed_bonus;"); e != nil {
		t.Fatal(e)
	}
	g = &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if e := g.Init(); e != nil {
		t.Fatal(e)
	}
	if e := g.Init(); e != nil {
		t.Fatal(e)
	}
	got, e := g.Profile(ctx, []string{"alias"})
	if e != nil || got != (Stats{Correct: 1}) || got.Points() != 100 || got.AverageResponse() != "Sem tempo registrado" {
		t.Fatal(got, e)
	}
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	quote = f.ids[len(f.ids)-1]
	if ok, e := g.RecordAnswer(ctx, quote, "B", []string{"member"}, "Member"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	got, e = g.Profile(ctx, []string{"alias"})
	if e != nil || got.Correct != 1 || got.Wrong != 1 || got.TimedAnswers != 1 || got.Points() != 100 || got.BestCorrect() != "Sem tempo registrado" {
		t.Fatal(got, e)
	}
}
