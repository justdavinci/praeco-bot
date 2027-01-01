package calculus

import (
	"context"
	"fmt"
	"strconv"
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
	if f.fail {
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
			if expected != p.answer || expected < 0 || expected > 1000 || (level == Easy && expected > 100) {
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
	for _, s := range []string{"", "foo", "12.5", "1,2", "3+4", "1 2", "-1", "100000", "12\n13", "1.000", "+2"} {
		if _, ok := parseAnswer(s); ok {
			t.Fatalf("accepted non-integer guess %q", s)
		}
	}
	if n, ok := parseAnswer("  0042 "); !ok || n != 42 {
		t.Fatal("valid integer rejected")
	}
}

func TestConcurrentStartAndFirstCorrectAnswer(t *testing.T) {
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
	id := g.active.promptID
	answer := strconv.Itoa(g.active.problem.answer)
	if g.AcceptsReply("other", answer) || g.AcceptsReply(id, "2+2") || g.AcceptsReply(id, strconv.Itoa(g.active.problem.answer+1)) || !g.AcceptsReply(id, answer) {
		t.Fatal("incorrect reply routing")
	}
	if g.Answer(ctx, id, strconv.Itoa(g.active.problem.answer+1), "wrong", *now) || len(f.messages) != 1 {
		t.Fatal("incorrect answer produced a result")
	}
	*now = now.Add(4 * time.Second)
	wins := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			wins <- g.Answer(ctx, id, answer, fmt.Sprintf("Player %d", i), *now)
		}(i)
	}
	wg.Wait()
	close(wins)
	count = 0
	for won := range wins {
		if won {
			count++
		}
	}
	if count != 1 || len(f.messages) != 2 || !strings.Contains(f.messages[1].text, "4.0s") || !strings.Contains(f.messages[1].text, "VICTORIA") {
		t.Fatalf("duplicate or missing winner: %d, %v", count, f.messages)
	}
	if g.AcceptsReply(id, answer) {
		t.Fatal("finished round accepts replies")
	}
}

func TestSolveAndExpire(t *testing.T) {
	g, f, now := fixture()
	ctx := context.Background()
	if msg := g.Start(ctx, Easy, []string{"owner", "alias"}); msg != "" {
		t.Fatal(msg)
	}
	first := g.active.problem.expression
	if g.Solve(ctx, []string{"outsider"}, false) == "" || len(f.messages) != 1 {
		t.Fatal("unauthorized solution")
	}
	if msg := g.Solve(ctx, []string{"alias"}, false); msg != "" || len(f.messages) != 2 || !strings.Contains(f.messages[1].text, "SOLUTIO") {
		t.Fatal("owner could not solve", msg)
	}
	if msg := g.Start(ctx, Easy, nil); msg != "" || g.active.problem.expression == first {
		t.Fatal("could not start fresh problem", msg)
	}
	id, answer := g.active.promptID, strconv.Itoa(g.active.problem.answer)
	*now = now.Add(Duration)
	if g.AcceptsReply(id, answer) || g.Answer(ctx, id, answer, "late", *now) {
		t.Fatal("late answer accepted")
	}
	g.Tick(ctx)
	g.Tick(ctx)
	if len(f.messages) != 4 || !strings.Contains(f.messages[3].text, "TEMPUS EXPLETUM") || g.active != nil {
		t.Fatal("expiration did not close exactly once")
	}
	if msg := g.Start(ctx, Hard, nil); msg != "" {
		t.Fatal(msg)
	}
	if msg := g.Solve(ctx, nil, true); msg != "" || len(f.messages) != 6 {
		t.Fatal("administrator could not reveal", msg)
	}
}

func TestFailedDeliveryAndRetry(t *testing.T) {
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
	f.fail = true
	if !g.Answer(ctx, r.promptID, strconv.Itoa(r.problem.answer), "winner", *now) || g.active == nil {
		t.Fatal("failed result lost winner")
	}
	f.fail = false
	g.Tick(ctx)
	if len(f.messages) != 1 {
		t.Fatal("retry occurred too early")
	}
	*now = now.Add(15 * time.Second)
	g.Tick(ctx)
	g.Tick(ctx)
	if len(f.messages) != 2 || f.messages[1].id != r.solutionID || g.active != nil {
		t.Fatal("retry failed")
	}
	last := len(f.attempts) - 1
	if f.attempts[last] != f.attempts[last-1] {
		t.Fatal("retry used a new message ID")
	}
}
