package calculus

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
	attempts  []string
	connected bool
	fail      bool
	failAt    int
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
	f.attempts = append(f.attempts, id)
	if f.fail || (f.failAt > 0 && len(f.attempts) == f.failAt) {
		return fmt.Errorf("unavailable")
	}
	f.messages = append(f.messages, message{text, id})
	return nil
}

func fixture() (*Game, *fakeSender, *time.Time) {
	f := &fakeSender{connected: true}
	g := New(f)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	return g, f, &now
}

func TestGeneratedProblems(t *testing.T) {
	for _, level := range []Difficulty{Easy, Medium, Hard} {
		kinds := map[string]bool{}
		for i := 0; i < 1000; i++ {
			p := generate(level)
			var a, b, c, expected int
			var op string
			if strings.HasPrefix(p.expression, "(") {
				if level != Hard {
					t.Fatalf("compound expression at %s: %s", level, p.expression)
				}
				n, err := fmt.Sscanf(p.expression, "(%d × %d) + %d", &a, &b, &c)
				if n != 3 || err != nil {
					t.Fatal(p.expression, err)
				}
				expected = a*b + c
				op = "compound"
			} else {
				n, err := fmt.Sscanf(p.expression, "%d %s %d", &a, &op, &b)
				if n != 3 || err != nil {
					t.Fatal(p.expression, err)
				}
				switch op {
				case "+":
					expected = a + b
				case "−":
					expected = a - b
				case "×":
					expected = a * b
				case "÷":
					if b == 0 || a%b != 0 {
						t.Fatalf("non-exact division: %s", p.expression)
					}
					expected = a / b
				default:
					t.Fatalf("unknown operator: %s", p.expression)
				}
			}
			if !p.answer.IsInt() || int64(expected) != p.answer.Num().Int64() || expected < 0 || expected > 1000 || (level == Easy && expected > 100) {
				t.Fatalf("invalid %s problem: %+v wants %d", level, p, expected)
			}
			kinds[op] = true
		}
		want := 4
		if level == Hard {
			want = 5
		}
		if len(kinds) != want {
			t.Fatalf("missing operation kinds at %s: %v", level, kinds)
		}
	}
}

func TestExactNumericAnswers(t *testing.T) {
	for text, want := range map[string]string{"0042": "42", "2/4": "1/2", "0,5": "1/2", "0.500": "1/2", "02 / 004": "1/2", "−0,25": "-1/4", "-3/9": "-1/3"} {
		n, ok := parseAnswer(text)
		if !ok || n.RatString() != want {
			t.Fatalf("parse %q: %v, want %s", text, n, want)
		}
	}
	for _, text := range []string{"", "foo", "3+4", "1 2", "2/0", "2/-4", "1/2/3", "0x2", "1e3", "NaN", "12\n13", "100000000000", "0,3333333"} {
		if _, ok := parseAnswer(text); ok {
			t.Fatalf("accepted invalid guess %q", text)
		}
	}
}

func TestConcurrentStartAndAllAnswers(t *testing.T) {
	g, f, now := fixture()
	ctx := context.Background()
	var wg sync.WaitGroup
	starts := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			starts <- g.Start(ctx, Medium, []string{"owner"})
		}()
	}
	wg.Wait()
	close(starts)
	count := 0
	for s := range starts {
		if s == "" {
			count++
		}
	}
	if count != 1 || len(f.messages) != 1 {
		t.Fatalf("duplicate start: %d starts, %d messages", count, len(f.messages))
	}
	r := g.active
	id := r.promptID
	answer := r.problem.answer.RatString()
	if g.AcceptsReply("other", answer, *now) || g.AcceptsReply(id, "2+2", *now) || !g.AcceptsReply(id, "-12345", *now) {
		t.Fatal("incorrect reply routing")
	}
	*now = now.Add(5 * time.Second)
	if !g.Answer(id, "-12345", "Wrong", []string{"wrong", "alias"}, r.started.Add(time.Second)) {
		t.Fatal("wrong answer not recorded")
	}
	if g.Answer(id, answer, "Wrong", []string{"alias"}, *now) {
		t.Fatal("second answer through alias accepted")
	}
	if !g.Answer(id, answer, "Second", []string{"second"}, r.started.Add(4 * time.Second)) ||
		!g.Answer(id, answer, "First", []string{"first"}, r.started.Add(2 * time.Second)) {
		t.Fatal("correct answers not recorded")
	}
	// Multiple replies from one member still count once.
	wins := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wins <- g.Answer(id, answer, "Third", []string{"third"}, *now)
		}()
	}
	wg.Wait()
	close(wins)
	count = 0
	for won := range wins {
		if won {
			count++
		}
	}
	if count != 1 || len(f.messages) != 1 || len(r.answers) != 4 {
		t.Fatal("duplicate member or premature result", count, len(f.messages), len(r.answers))
	}
	if g.Solve(ctx, []string{"outsider"}, false) == "" || len(f.messages) != 1 {
		t.Fatal("unauthorized solution")
	}
	if msg := g.Solve(ctx, []string{"owner"}, false); msg != "" || len(f.messages) != 2 {
		t.Fatal("owner failed to reveal", msg)
	}
	result := f.messages[1].text
	first, second, third := strings.Index(result, "🥇 1. First"), strings.Index(result, "🥈 2. Second"), strings.Index(result, "🥉 3. Third")
	if first < 0 || second <= first || third <= second || !strings.Contains(result, "❌ *Erraram (1)*\n• Wrong — -12345 — 1,0s") ||
		!strings.Contains(result, "2,0s") || !strings.Contains(result, "4,0s") {
		t.Fatal("incorrect ranked results", result)
	}
	if g.AcceptsReply(id, answer, *now) {
		t.Fatal("finished round accepts replies")
	}
}

func TestEquivalentFractionAndExpiryDrain(t *testing.T) {
	g, f, now := fixture()
	ctx := context.Background()
	if msg := g.StartMode(ctx, Fractions, Easy, nil); msg != "" {
		t.Fatal(msg)
	}
	r := g.active
	r.problem = rationalProblem("1/4 + 1/4", 1, 2, "Somar.")
	id := r.promptID
	*now = r.deadline.Add(-time.Second)
	received := *now
	release := g.ReserveReply(id, "0,5", received)
	if release == nil {
		t.Fatal("on-time answer not reserved")
	}
	if !g.Answer(id, "2/4", "A", []string{"a"}, received) {
		t.Fatal("equivalent fraction rejected")
	}
	*now = r.deadline.Add(time.Second)
	g.Tick(ctx)
	if len(f.messages) != 1 {
		t.Fatal("expired before pending inbound was processed")
	}
	if g.ReserveReply(id, "1/2", *now) != nil {
		t.Fatal("late answer admitted")
	}
	if !g.Answer(id, "0,5", "B", []string{"b"}, received) {
		t.Fatal("timely queued answer lost")
	}
	release()
	release()
	g.Tick(ctx)
	g.Tick(ctx)
	if len(f.messages) != 2 || !strings.Contains(f.messages[1].text, "TEMPUS EXPLETUM") ||
		!strings.Contains(f.messages[1].text, "Acertaram (2)") || g.active != nil {
		t.Fatal("expiry result incorrect", f.messages)
	}
}

func TestDrainIsBounded(t *testing.T) {
	g, f, now := fixture()
	ctx := context.Background()
	if msg := g.Start(ctx, Easy, nil); msg != "" {
		t.Fatal(msg)
	}
	r := g.active
	release := g.ReserveReply(r.promptID, "7", *now)
	if release == nil {
		t.Fatal("reservation failed")
	}
	*now = r.deadline.Add(maxDrain)
	g.Tick(ctx)
	release()
	if g.active != nil || len(f.messages) != 2 || !strings.Contains(f.messages[1].text, "Nenhuma resposta") {
		t.Fatal("drain did not expire")
	}
}

func TestFailedDeliveryAndMultipartRetry(t *testing.T) {
	g, f, now := fixture()
	ctx := context.Background()
	f.fail = true
	if g.Start(ctx, Easy, nil) == "" || g.active != nil {
		t.Fatal("failed question left active round")
	}
	f.fail = false
	if msg := g.Start(ctx, Hard, nil); msg != "" {
		t.Fatal(msg)
	}
	r := g.active
	for i := 0; i < 60; i++ {
		if !g.Answer(r.promptID, r.problem.answer.RatString(), fmt.Sprintf("%02d %s", i, strings.Repeat("Nome ", 12)), []string{fmt.Sprint(i)}, *now) {
			t.Fatal("answer rejected")
		}
	}
	f.failAt = len(f.attempts) + 2
	if msg := g.Solve(ctx, nil, true); msg != "" || g.active == nil || len(r.results) < 2 || r.next != 1 {
		t.Fatal("failed second result part lost state", msg, r.next, len(r.results))
	}
	failedID := f.attempts[len(f.attempts)-1]
	attempts := len(f.attempts)
	g.Tick(ctx)
	if len(f.attempts) != attempts {
		t.Fatal("retry too early")
	}
	*now = now.Add(15 * time.Second)
	g.Tick(ctx)
	g.Tick(ctx)
	if g.active != nil || len(f.messages) != 1 + len(r.results) || f.attempts[attempts] != failedID {
		t.Fatal("multipart retry lost or duplicated parts")
	}
}
