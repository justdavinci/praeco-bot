package provocation

import (
	"context"
	"testing"
	"time"
)

func TestRankingByPointsAndArea(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	h := quizQuestion()
	h.Category = "historia"
	a := quizQuestion()
	a.ID = "CUR-Y"
	a.Category = "astronomia"
	g.Source = bankFake{h, a}
	members := []RankingMember{
		{IDs: []string{"a", "a-alt"}, Name: "Alice", Self: true},
		{IDs: []string{"b"}, Name: "Bob"},
		{IDs: []string{"c"}, Name: "Carol"},
		{IDs: []string{"zero"}, Name: "No answers"},
	}
	start := func(area string) string {
		t.Helper()
		if msg := g.Start(ctx, "curiosidades "+area, []string{"owner"}, "Owner"); msg != "" {
			t.Fatal(msg)
		}
		return f.ids[len(f.ids)-1]
	}
	answer := func(quote, letter, id, name string, after time.Duration) {
		t.Helper()
		*now = now.Add(after)
		ok, e := g.RecordAnswer(ctx, quote, letter, []string{id}, name)
		if e != nil || !ok {
			t.Fatal(id, ok, e)
		}
	}
	quote := start("historia")
	answer(quote, "C", "a", "Alice", 12*time.Second) // 150 points
	answer(quote, "C", "b", "Bob", 0)                // same timestamp, second registered
	answer(quote, "A", "c", "Carol", 0)
	answer(quote, "C", "former", "Former member", 0)
	if rows, e := g.Ranking(ctx, members, ""); e != nil || len(rows) != 0 {
		t.Fatal("open quiz leaked", rows, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	rows, e := g.Ranking(ctx, members, "historia")
	if e != nil || len(rows) != 3 || rows[0].Name != "Alice" || rows[0].Points() != 150 || rows[0].Position != 1 || !rows[0].Self || rows[1].Name != "Bob" || rows[1].Points() != 125 || rows[1].Position != 2 || rows[2].Position != 3 || rows[2].Points() != -40 {
		t.Fatal(rows, e)
	}
	quote = start("astronomia")
	answer(quote, "C", "b", "Bob", 0)
	answer(quote, "C", "a-alt", "Alice", 30*time.Second)
	answer(quote, "C", "c", "Carol", 30*time.Second)
	g.Solve(ctx, []string{"owner"}, false)
	rows, e = g.Ranking(ctx, members, "")
	if e != nil || len(rows) != 3 || rows[0].Name != "Alice" || rows[0].Points() != 275 || rows[0].Position != 1 || rows[1].Name != "Bob" || rows[1].Points() != 275 || rows[1].Position != 1 || rows[2].Name != "Carol" || rows[2].Points() != 70 {
		t.Fatal(rows, e)
	}
	rows, e = g.Ranking(ctx, members, "astronomia")
	if e != nil || len(rows) != 3 || rows[0].Points() != 150 || rows[1].Points() != 125 || rows[2].Points() != 110 {
		t.Fatal(rows, e)
	}
	rows, e = g.Ranking(ctx, members, "religio")
	if e != nil || len(rows) != 0 {
		t.Fatal(rows, e)
	}
	if _, e = g.Ranking(ctx, members, "bad"); e == nil {
		t.Fatal("invalid category accepted")
	}
}

func TestRankingAliasMergeKeepsOnlyFirstAnswer(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	q := quizQuestion()
	q.Category = "historia"
	g.Source = bankFake{q}
	g.Start(ctx, "curiosidades historia", []string{"owner"}, "Owner")
	quote := f.ids[0]
	*now = now.Add(12 * time.Second)
	if ok, e := g.RecordAnswer(ctx, quote, "C", []string{"pn"}, "A"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	*now = now.Add(time.Second)
	if ok, e := g.RecordAnswer(ctx, quote, "C", []string{"lid"}, "A"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	rows, e := g.Ranking(ctx, []RankingMember{{IDs: []string{"pn", "lid"}, Name: "A"}}, "historia")
	if e != nil || len(rows) != 1 || rows[0].Total() != 1 || rows[0].Points() != 150 {
		t.Fatal(rows, e)
	}
}
