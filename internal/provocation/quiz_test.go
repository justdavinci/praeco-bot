package provocation

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func quizQuestion() Question {
	return Question{ID: "CUR-X", Discipline: "curiositates", Difficulty: "elementaris",
		Prompt: "Which number?\n\nA - One\nB - Two\nC - Three\nD - Four\nE - Five",
		Answer: "Alternativa C.\n\nThree is correct."}
}

func TestQuizKeyAndLetter(t *testing.T) {
	q := quizQuestion()
	if q.QuizKey() != "C" {
		t.Fatal("valid question rejected")
	}
	for _, bad := range []Question{
		{Discipline: "logica", Prompt: q.Prompt, Answer: q.Answer},
		{Discipline: q.Discipline, Prompt: "Question without options", Answer: q.Answer},
		{Discipline: q.Discipline, Prompt: strings.Replace(q.Prompt, "D - Four", "C - Four", 1), Answer: q.Answer},
		{Discipline: q.Discipline, Prompt: q.Prompt, Answer: "Alternativa F."},
		{Discipline: q.Discipline, Prompt: q.Prompt, Answer: "Unknown"},
	} {
		if bad.QuizKey() != "" {
			t.Fatal("graded malformed/non-curiosity question", bad)
		}
	}
	for input, want := range map[string]string{" c ": "C", "e": "E", "D": "D", "A": "A", "b": "B", "A.": "", "F": "", "AB": "", "": "", "A - one": ""} {
		if got := Letter(input); got != want {
			t.Fatalf("%q: %q != %q", input, got, want)
		}
	}
	if path := os.Getenv("PRAECO_TEST_CURIOSITIES"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		qs, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range qs {
			if q.QuizKey() == "" {
				t.Fatalf("%s is not scorable", q.ID)
			}
		}
		t.Logf("validated %d multiple-choice questions", len(qs))
	}
}

func TestQuizRoundAndProfile(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{quizQuestion()}
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "citando esta mensagem") ||
		strings.Contains(f.sent[0], "Three is correct") || strings.Contains(f.sent[0], "Alternativa C.") {
		t.Fatal(f.sent)
	}
	quote := f.ids[0]
	submit := func(q, letter string, ids []string, name string, want bool) {
		t.Helper()
		got, err := g.RecordAnswer(ctx, q, letter, ids, name)
		if err != nil || got != want {
			t.Fatalf("record %s/%s: %v %v, want %v", q, letter, got, err, want)
		}
	}
	submit("", "C", []string{"person"}, "Alice", false)
	submit("other-message", "C", []string{"person"}, "Alice", false)
	submit(quote, "C.", []string{"person"}, "Alice", false)
	submit(quote, "c", []string{"person", "alias"}, "Alice", true)
	submit(quote, "A", []string{"alias"}, "Alice", false)
	submit(quote, "B", []string{"another"}, "Bob", true)
	stats, err := g.Profile(ctx, []string{"person"})
	if err != nil || stats.Total() != 0 {
		t.Fatal("open answer revealed", stats, err)
	}
	if reply := g.Solve(ctx, []string{"another"}, false); !strings.Contains(reply, "Somente") {
		t.Fatal(reply)
	}
	// Restart and fail the first solution dispatch; the scores remain pending.
	g = &Game{DB: g.DB, Source: g.Source, Sender: f, Group: g.Group, Now: g.Now}
	if err := g.Init(); err != nil {
		t.Fatal(err)
	}
	f.fail = true
	g.Solve(ctx, []string{"owner"}, false)
	if got, err := g.Profile(ctx, []string{"alias"}); err != nil || got.Total() != 0 {
		t.Fatal(got, err)
	}
	submit(quote, "D", []string{"late"}, "Late", false)
	f.fail = false
	g.Tick(ctx)
	if len(f.sent) != 2 || !strings.Contains(f.sent[1], "Acertaram (1)") || !strings.Contains(f.sent[1], "• Alice — C") || !strings.Contains(f.sent[1], "Erraram (1)") || !strings.Contains(f.sent[1], "• Bob — B") || !strings.Contains(f.sent[1], "Alternativa C.") {
		t.Fatal(f.sent)
	}
	g.Tick(ctx)
	if len(f.sent) != 2 {
		t.Fatal("duplicated solution")
	}
	for _, tc := range []struct {
		ids  []string
		want Stats
	}{
		{[]string{"alias"}, Stats{Correct: 1, TimedAnswers: 1, TimedCorrect: 1, SpeedBonus: 50}},
		{[]string{"person"}, Stats{Correct: 1, TimedAnswers: 1, TimedCorrect: 1, SpeedBonus: 50}},
		{[]string{"another"}, Stats{Wrong: 1, TimedAnswers: 1, PenaltyPoints: 40}},
		{[]string{"late"}, Stats{}},
	} {
		got, err := g.Profile(ctx, tc.ids)
		if err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	// A repeated question is a new round; users can answer again.
	g.Start(ctx, "curiosidades 1m", []string{"owner"}, "Owner")
	quote2 := f.ids[len(f.ids)-1]
	submit(quote, "C", []string{"alias"}, "Alice", false)
	submit(quote2, "D", []string{"alias"}, "Alice", true)
	*now = now.Add(time.Minute)
	submit(quote2, "C", []string{"late"}, "Late", false)
	g.Tick(ctx)
	got, err := g.Profile(ctx, []string{"person", "alias"})
	if err != nil || got != (Stats{Correct: 1, Wrong: 1, TimedAnswers: 2, TimedCorrect: 1, SpeedBonus: 50, PenaltyPoints: 40}) {
		t.Fatal(got, err)
	}
}

func TestQuizMergePreviouslyUnlinkedAliases(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	g.Source = bankFake{quizQuestion()}
	g.Start(ctx, "curiosidades", []string{"owner"}, "Owner")
	quote := f.ids[0]
	if ok, e := g.RecordAnswer(ctx, quote, "C", []string{"pn"}, "Member"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	*now = now.Add(time.Second)
	if ok, e := g.RecordAnswer(ctx, quote, "A", []string{"lid"}, "Member"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	if ok, e := g.RecordAnswer(ctx, quote, "E", []string{"lid", "pn"}, "Member"); e != nil || ok {
		t.Fatal("linked member got a second answer", ok, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	if !strings.Contains(f.sent[1], "1 resposta(s)") {
		t.Fatal(f.sent)
	}
	for _, ids := range [][]string{{"pn"}, {"lid"}, {"pn", "lid"}} {
		if got, e := g.Profile(ctx, ids); e != nil || got != (Stats{Correct: 1, TimedAnswers: 1, TimedCorrect: 1, SpeedBonus: 50}) {
			t.Fatal(ids, got, e)
		}
	}
}

func TestQuizIgnoresOtherDisciplines(t *testing.T) {
	g, f, _ := fixture(t)
	ctx := context.Background()
	q := quizQuestion()
	q.Discipline = "logica"
	g.Source = bankFake{q}
	g.Start(ctx, "logica", []string{"owner"}, "Owner")
	if g.AcceptsReply(ctx, f.ids[0]) {
		t.Fatal("accepted logic reply")
	}
	if ok, e := g.RecordAnswer(ctx, f.ids[0], "C", []string{"member"}, "Member"); e != nil || ok {
		t.Fatal(ok, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	if strings.Contains(f.sent[1], "RESULTATA") {
		t.Fatal(f.sent)
	}
}
