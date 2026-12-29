package anagram

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type message struct{ text, id string }

type fakeSender struct {
	mu        sync.Mutex
	n         int
	messages  []message
	connected bool
	fail      bool
}

func (f *fakeSender) Connected() bool { return f.connected }

func (f *fakeSender) NewID() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	return fmt.Sprint(f.n)
}

func (f *fakeSender) Send(_ context.Context, text, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return fmt.Errorf("unavailable")
	}
	f.messages = append(f.messages, message{text, id})
	return nil
}

func TestBankAndScramble(t *testing.T) {
	words, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, w := range words {
		count[w.Language]++
		original := Normalize(w.Word)
		for i := 0; i < 30; i++ {
			s := strings.ToLower(scramble(original))
			if s == original || signature(s) != signature(original) {
				t.Fatalf("invalid shuffle of %s: %s", original, s)
			}
		}
	}
	if count[Portuguese] < 50 || count[Latin] < 30 {
		t.Fatalf("insufficient words: %v", count)
	}
	for _, s := range []string{"LÓGICA", " logica ", "lo\u0301gica"} {
		if Normalize(s) != "logica" {
			t.Fatalf("normalization failed: %q", s)
		}
	}
	for _, s := range []string{"lo gica", "logica!", "abc", "12345"} {
		if Normalize(s) != "" {
			t.Fatalf("invalid guess accepted: %q", s)
		}
	}
}

func fixture(t *testing.T) (*Game, *fakeSender, *time.Time) {
	t.Helper()
	f := &fakeSender{connected: true}
	g, err := New(f, []Word{{"lógica", Portuguese, "Disciplina"}, {"virtude", Portuguese, "Disposição"}, {"veritas", Latin, "Verdade"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	return g, f, &now
}

func TestFirstCorrectQuotedReplyWins(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	if msg := g.Start(ctx, Latin, []string{"owner"}); msg != "" {
		t.Fatal(msg)
	}
	id := f.messages[0].id
	if g.Start(ctx, Latin, nil) == "" || g.AcceptsReply("other", "veritas") || g.Answer(ctx, id, "falsitas", "wrong", *now) {
		t.Fatal("invalid reply or duplicate round accepted")
	}
	*now = now.Add(3 * time.Second)
	var wg sync.WaitGroup
	wins := make(chan bool, 2)
	for _, name := range []string{"A", "B"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			wins <- g.Answer(ctx, id, "VERITAS", name, *now)
		}(name)
	}
	wg.Wait()
	close(wins)
	n := 0
	for win := range wins {
		if win {
			n++
		}
	}
	if n != 1 || len(f.messages) != 2 || !strings.Contains(f.messages[1].text, "3.0s") {
		t.Fatalf("expected exactly one winner, got %d: %v", n, f.messages)
	}
	if g.AcceptsReply(id, "veritas") {
		t.Fatal("finished round accepts answers")
	}
}

func TestSolveExpiryAndNoRepeats(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	if msg := g.Start(ctx, Portuguese, []string{"a", "b"}); msg != "" {
		t.Fatal(msg)
	}
	first := g.active.word.Word
	if g.Solve(ctx, []string{"stranger"}, false) == "" || len(f.messages) != 1 {
		t.Fatal("unauthorized solution")
	}
	if msg := g.Solve(ctx, []string{"b"}, false); msg != "" {
		t.Fatal(msg)
	}
	if len(f.messages) != 2 || !strings.Contains(f.messages[1].text, first) {
		t.Fatal("solution not revealed")
	}
	if msg := g.Start(ctx, Portuguese, nil); msg != "" {
		t.Fatal(msg)
	}
	second := g.active.word.Word
	if first == second {
		t.Fatal("word repeated before exhaustion")
	}
	id := g.active.promptID
	*now = now.Add(Duration)
	if g.Answer(ctx, id, second, "late", *now) {
		t.Fatal("late answer accepted")
	}
	g.Tick(ctx)
	g.Tick(ctx)
	if len(f.messages) != 4 || !strings.Contains(f.messages[3].text, "TEMPUS EXPLETUM") || g.active != nil {
		t.Fatalf("expiration failed: %v", f.messages)
	}
}

func TestFailedSendAndResultRetry(t *testing.T) {
	g, f, now := fixture(t)
	ctx := context.Background()
	f.fail = true
	if g.Start(ctx, Latin, nil) == "" || g.active != nil {
		t.Fatal("failed prompt left active round")
	}
	f.fail = false
	if msg := g.Start(ctx, Latin, nil); msg != "" {
		t.Fatal(msg)
	}
	r := g.active
	f.fail = true
	if !g.Answer(ctx, r.promptID, "veritas", "A", *now) || g.active == nil {
		t.Fatal("failed result delivery lost the winner")
	}
	f.fail = false
	g.Tick(ctx)
	if len(f.messages) != 1 {
		t.Fatal("retry requested too early")
	}
	*now = now.Add(15 * time.Second)
	g.Tick(ctx)
	if len(f.messages) != 2 || f.messages[1].id != r.solutionID || g.active != nil {
		t.Fatal("stable-id retry failed")
	}
}
