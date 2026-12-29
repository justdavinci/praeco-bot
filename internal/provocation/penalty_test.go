package provocation

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPenaltyMigrationPreservesCompletedAndOpenRounds(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	q := quizQuestion()
	q.Category = "historia"
	g.Source = bankFake{q}
	submit := func(quote, letter, id string) {
		t.Helper()
		if ok, err := g.RecordAnswer(ctx, quote, letter, []string{id}, id); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	// Build historical completed and active rows, then remove the columns
	// to reproduce the release immediately before penalties existed.
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	submit(f.ids[0], "A", "wrong")
	submit(f.ids[0], "C", "right")
	g.Solve(ctx, []string{"owner"}, false)
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	oldQuote := f.ids[len(f.ids)-1]
	submit(oldQuote, "B", "wrong")
	if _, err := g.DB.Exec("ALTER TABLE quiz_answers DROP COLUMN penalty; ALTER TABLE provocation_active DROP COLUMN wrong_penalty"); err != nil {
		t.Fatal(err)
	}
	g = &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if err := g.Init(); err != nil {
		t.Fatal(err)
	}
	if err := g.Init(); err != nil {
		t.Fatal("migration must be idempotent", err)
	}
	if s, err := g.Profile(ctx, []string{"wrong"}); err != nil || s.Wrong != 1 || s.Points() != 0 || s.PenaltyPoints != 0 {
		t.Fatal(s, err)
	}
	if s, err := g.Profile(ctx, []string{"right"}); err != nil || s.Points() != 150 {
		t.Fatal(s, err)
	}
	a, err := g.get(ctx)
	if err != nil || a == nil || a.WrongPenalty != 0 || strings.Contains(g.prompt(a), "Erros descontam") {
		t.Fatal(a, err)
	}
	// A member responding to an old challenge after the upgrade is still
	// subject to the rules advertised when that challenge opened.
	submit(oldQuote, "D", "late")
	g.Solve(ctx, []string{"owner"}, false)
	if s, err := g.Profile(ctx, []string{"wrong"}); err != nil || s.Wrong != 2 || s.Points() != 0 || s.PenaltyPoints != 0 {
		t.Fatal(s, err)
	}
	if s, err := g.Profile(ctx, []string{"late"}); err != nil || s.Wrong != 1 || s.Points() != 0 {
		t.Fatal(s, err)
	}
	// New rounds preserve a negative balance, count only closed answers and
	// keep the same scoring rule through an expiry/retry across restarts.
	g.Start(ctx, "curiosidades 1m", []string{"owner"}, "Owner")
	newQuote := f.ids[len(f.ids)-1]
	if !strings.Contains(f.sent[len(f.sent)-1], "Erros descontam 40 pontos") {
		t.Fatal(f.sent)
	}
	submit(newQuote, "A", "wrong")
	submit(newQuote, "A", "late")
	if s, err := g.Profile(ctx, []string{"wrong"}); err != nil || s.Points() != 0 {
		t.Fatal("pending penalty leaked", s, err)
	}
	*now = now.Add(time.Minute)
	f.fail = true
	g.Tick(ctx)
	if s, err := g.Profile(ctx, []string{"wrong"}); err != nil || s.Points() != 0 {
		t.Fatal("failed solution applied penalty", s, err)
	}
	g = &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if err := g.Init(); err != nil {
		t.Fatal(err)
	}
	f.fail = false
	g.Tick(ctx)
	g.Tick(ctx)
	s, areas, err := g.ProfileDetails(ctx, []string{"wrong"})
	if err != nil || s.Wrong != 3 || s.Points() != -40 || s.PenaltyPoints != 40 || len(areas) != 1 || areas[0].Points() != -40 {
		t.Fatal(s, areas, err)
	}
	if !strings.Contains(f.sent[len(f.sent)-1], "-40 pts") {
		t.Fatal(f.sent)
	}
	for _, periodName := range []string{"historicus", "hebdomadalis", "menstruus"} {
		period, _ := ParsePeriod(periodName, *now, time.UTC)
		rows, err := g.RankingPeriod(ctx, []RankingMember{{IDs: []string{"wrong"}, Name: "Wrong"}, {IDs: []string{"right"}, Name: "Right"}, {IDs: []string{"late"}, Name: "Late"}}, "historia", period)
		if err != nil || len(rows) != 3 || rows[0].Points() != 150 || rows[1].Points() != -40 || rows[2].Points() != -40 || rows[1].Position != rows[2].Position {
			t.Fatal(periodName, rows, err)
		}
	}
}

func TestPenaltyAliasMergeKeepsFirstWrongAnswer(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{quizQuestion()}
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	quote := f.ids[0]
	if ok, err := g.RecordAnswer(ctx, quote, "A", []string{"pn"}, "Member"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	*now = now.Add(time.Second)
	if ok, err := g.RecordAnswer(ctx, quote, "C", []string{"lid"}, "Member"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	g.Solve(ctx, []string{"owner"}, false)
	s, err := g.Profile(ctx, []string{"pn", "lid"})
	if err != nil || s.Total() != 1 || s.Wrong != 1 || s.PenaltyPoints != 40 || s.Points() != -40 {
		t.Fatal(s, err)
	}
}
