package provocation

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFormatResponseTime(t *testing.T) {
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
	submit("fourth", "Fourth", "C", 35*time.Second)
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
	for _, part := range []string{"Acerto mais rápido:* Alice — 8,4s", "Alice — C — 8,4s — 150 pts — 🥇 1º (+50 bônus)", "Bob — C — 8,4s — 125 pts — 🥈 2º (+25 bônus)", "Zoe — C — 24,0s — 110 pts — 🥉 3º (+10 bônus)", "Fourth — C — 35,0s — 100 pts", "Wrong — B — 1,0s — -40 pts"} {
		if !strings.Contains(result, part) {
			t.Fatalf("missing %q: %s", part, result)
		}
	}
	if strings.Index(result, "• Alice") > strings.Index(result, "• Zoe") {
		t.Fatal("correct answers not sorted by response time", result)
	}
	s, e := g.Profile(ctx, []string{"fast"})
	if e != nil || s.Correct != 1 || s.SpeedBonus != 50 || s.Points() != 150 || s.AverageResponse() != "8,4s" || s.BestCorrect() != "8,4s" {
		t.Fatal(s, e)
	}
	if s, e = g.Profile(ctx, []string{"wrong"}); e != nil || s.Points() != -40 || s.PenaltyPoints != 40 || s.AverageResponse() != "1,0s" || s.BestCorrect() != "Sem tempo registrado" {
		t.Fatal(s, e)
	}
	if s, e = g.Profile(ctx, []string{"fourth"}); e != nil || s.Points() != 100 || s.SpeedBonus != 0 {
		t.Fatal(s, e)
	}
	// Second round: one correct responder wins even after one minute.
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
	if e != nil || s.Correct != 2 || s.Points() != 300 || s.SpeedBonus != 100 || s.AverageResponse() != "44,2s" || s.AverageCorrect() != "44,2s" {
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
	if e != nil || got.Correct != 1 || got.Wrong != 1 || got.TimedAnswers != 1 || got.Points() != 60 || got.PenaltyPoints != 40 || got.BestCorrect() != "Sem tempo registrado" {
		t.Fatal(got, e)
	}
}

func TestPodiumAtExpiryRetryAndPreservedHistory(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{quizQuestion()}
	// Complete a previous round and emulate a historical old-rule bonus.
	g.Start(ctx, "curiosidades 1m", []string{"owner"}, "Owner")
	old := f.ids[0]
	if ok, e := g.RecordAnswer(ctx, old, "C", []string{"member"}, "Member"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	if _, e := g.DB.Exec("UPDATE quiz_answers SET speed_bonus=43 WHERE prompt_id=?", old); e != nil {
		t.Fatal(e)
	}
	g.Start(ctx, "curiosidades 1m", []string{"owner"}, "Owner")
	quote := f.ids[len(f.ids)-1]
	for _, id := range []string{"one", "two", "three", "four"} {
		*now = now.Add(time.Second)
		if ok, e := g.RecordAnswer(ctx, quote, "C", []string{id}, id); e != nil || !ok {
			t.Fatal(ok, e)
		}
	}
	// Simulate a round already opened by the prior version.
	if _, e := g.DB.Exec("UPDATE quiz_answers SET speed_bonus=50 WHERE prompt_id=?", quote); e != nil {
		t.Fatal(e)
	}
	f.fail = true
	*now = now.Add(time.Minute)
	g.Tick(ctx)
	if s, e := g.Profile(ctx, []string{"one"}); e != nil || s.Points() != 0 {
		t.Fatal("pending podium leaked", s, e)
	}
	g = &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if e := g.Init(); e != nil {
		t.Fatal(e)
	}
	f.fail = false
	g.Tick(ctx)
	g.Tick(ctx)
	for _, tc := range []struct {
		id            string
		points, bonus int
	}{
		{"member", 143, 43}, {"one", 150, 50}, {"two", 125, 25}, {"three", 110, 10}, {"four", 100, 0},
	} {
		s, e := g.Profile(ctx, []string{tc.id})
		if e != nil || s.Points() != tc.points || s.SpeedBonus != tc.bonus {
			t.Fatal(tc, s, e)
		}
	}
	var n, sum int
	if e := g.DB.QueryRow("SELECT COUNT(*), SUM(speed_bonus) FROM quiz_answers WHERE prompt_id=? AND graded=1 AND speed_bonus>0", quote).Scan(&n, &sum); e != nil || n != 3 || sum != 85 {
		t.Fatal(n, sum, e)
	}
}
