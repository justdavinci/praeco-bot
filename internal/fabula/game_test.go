package fabula

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSender struct {
	mu   sync.Mutex
	n    int
	sent []outgoing
	fail bool
}

func (f *fakeSender) Connected() bool { return true }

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
	f.sent = append(f.sent, outgoing{id: id, text: text})
	return nil
}

var (
	alice = Player{[]string{"alice@lid", "alice@phone"}, "Alice"}
	bob   = Player{[]string{"bob@lid"}, "Bob"}
)

func fixture() (*Game, *fakeSender, *time.Time) {
	s := &fakeSender{}
	g := New(s)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	return g, s, &now
}

func TestFullStoryWithAttribution(t *testing.T) {
	ctx := context.Background()
	g, s, now := fixture()
	if msg := g.Start(ctx, "medieval", alice); msg != "" {
		t.Fatal(msg)
	}
	if g.Start(ctx, "medieval", bob) == "" || !strings.Contains(g.Join(bob), "2/8") || !strings.Contains(g.Join(bob), "já") {
		t.Fatal("incorrect lobby or duplicate registration")
	}
	if g.Begin(ctx, bob.IDs, false) == "" {
		t.Fatal("non-organizer started early")
	}
	if msg := g.Begin(ctx, []string{"alice@phone"}, false); msg != "" {
		t.Fatal(msg)
	}
	quote := s.sent[1].id
	if !g.AcceptsReply(quote, "Uma frase.") || g.AcceptsReply("wrong", "Uma frase.") || g.AcceptsReply(quote, "!$fabula status") {
		t.Fatal("invalid reply gate")
	}
	if g.Contribute(ctx, quote, "Bob tentou furar a fila.", bob.IDs, *now) || g.Contribute(ctx, "wrong", "Mensagem errada.", alice.IDs, *now) || g.Contribute(ctx, quote, strings.Repeat("a", 201), alice.IDs, *now) {
		t.Fatal("invalid contribution accepted")
	}
	for i, p := range []Player{alice, bob, alice, bob} {
		q := g.active.promptID
		if !g.Contribute(ctx, q, fmt.Sprintf("Trecho número %d.", i+1), p.IDs, *now) {
			t.Fatalf("turn %d was rejected", i+1)
		}
		if g.Contribute(ctx, q, "Resposta duplicada.", p.IDs, *now) {
			t.Fatal("duplicate accepted")
		}
	}
	if g.active != nil || len(s.sent) != 6 {
		t.Fatalf("expected opening, 4 turns, final; got %v", s.sent)
	}
	final := s.sent[len(s.sent)-1].text
	pos := -1
	for _, line := range []string{"*Praeco:*", "*Alice:* Trecho número 1.", "*Bob:* Trecho número 2.", "*Alice:* Trecho número 3.", "*Bob:* Trecho número 4."} {
		n := strings.Index(final, line)
		if n <= pos {
			t.Fatalf("missing or misplaced contribution %q: %s", line, final)
		}
		pos = n
	}
}

func TestLobbyAndTurnTimeout(t *testing.T) {
	ctx := context.Background()
	g, s, now := fixture()
	g.Start(ctx, "filosofica", alice)
	*now = now.Add(LobbyTime)
	g.Tick(ctx)
	if g.active != nil || !strings.Contains(s.sent[1].text, "dois participantes") {
		t.Fatal("empty lobby did not close")
	}
	g.Start(ctx, "absurda", alice)
	g.Join(bob)
	*now = now.Add(LobbyTime)
	g.Tick(ctx)
	if g.active == nil || g.active.phase != playing || g.active.turn != 0 {
		t.Fatal("lobby did not autostart")
	}
	q := g.active.promptID
	*now = now.Add(TurnTime)
	if g.Contribute(ctx, q, "Cheguei tarde.", alice.IDs, *now) {
		t.Fatal("late contribution accepted")
	}
	g.Tick(ctx)
	if g.active.turn != 1 || !strings.Contains(s.sent[len(s.sent)-1].text, "O tempo de Alice terminou") {
		t.Fatal("skipped round not advanced")
	}
	if g.Skip(ctx, []string{"stranger"}, false) == "" || g.End(ctx, bob.IDs, false) == "" {
		t.Fatal("unauthorized skip/end")
	}
	if msg := g.Skip(ctx, bob.IDs, false); msg != "" {
		t.Fatal(msg)
	}
	if g.active.turn != 2 {
		t.Fatal("manual skip not applied")
	}
	if msg := g.End(ctx, []string{"admin"}, true); msg != "" || g.active != nil {
		t.Fatalf("administrator could not end: %s", msg)
	}
}

func TestDeliveryRetryAndStartClock(t *testing.T) {
	ctx := context.Background()
	g, s, now := fixture()
	s.fail = true
	g.Start(ctx, "humoristica", alice)
	first := g.active.outbox[0].id
	if !g.active.deadline.IsZero() || len(s.sent) != 0 {
		t.Fatal("timer started before delivery")
	}
	s.fail = false
	*now = now.Add(retryDelay)
	g.Tick(ctx)
	if s.sent[0].id != first || !g.active.deadline.Equal(now.Add(LobbyTime)) {
		t.Fatal("opening retry changed ID or timer")
	}
	g.Join(bob)
	s.fail = true
	g.Begin(ctx, alice.IDs, false)
	id := g.active.promptID
	if g.Contribute(ctx, id, "Ainda não.", alice.IDs, *now) {
		t.Fatal("accepted before delivery")
	}
	s.fail = false
	*now = now.Add(retryDelay)
	g.Tick(ctx)
	if s.sent[1].id != id || !g.active.deadline.Equal(now.Add(TurnTime)) {
		t.Fatal("turn retry changed ID or timer")
	}
}

func TestConcurrentContributionOnlyOnce(t *testing.T) {
	ctx := context.Background()
	g, _, now := fixture()
	g.Start(ctx, "", alice)
	g.Join(bob)
	g.Begin(ctx, alice.IDs, false)
	q := g.active.promptID
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- g.Contribute(ctx, q, "Um trecho.", alice.IDs, *now)
		}()
	}
	wg.Wait()
	close(results)
	n := 0
	for result := range results {
		if result {
			n++
		}
	}
	if n != 1 || len(g.active.parts) != 2 || g.active.turn != 1 {
		t.Fatalf("accepted %d contributions for one turn", n)
	}
}

func TestMaximumPlayersAndLongStory(t *testing.T) {
	ctx := context.Background()
	g, s, now := fixture()
	g.Start(ctx, "medieval", alice)
	for i := 1; i < MaxPlayers; i++ {
		p := Player{[]string{fmt.Sprint(i)}, strings.Repeat("N", 40)}
		if msg := g.Join(p); !strings.Contains(msg, "entrou") {
			t.Fatal(msg)
		}
	}
	if !strings.Contains(g.Join(bob), "limite") {
		t.Fatal("lobby capacity not enforced")
	}
	g.Begin(ctx, alice.IDs, false)
	for i := 0; i < MaxPlayers*Circuits; i++ {
		p := g.active.players[i%MaxPlayers]
		if !g.Contribute(ctx, g.active.promptID, strings.Repeat("x", MaxSentence), p.IDs, *now) {
			t.Fatal("max-length contribution rejected")
		}
	}
	if g.active != nil {
		t.Fatal("story didn't complete")
	}
	n := 0
	for _, msg := range s.sent {
		if strings.Contains(msg.text, "FABULA — FINIS") {
			n += strings.Count(msg.text, strings.Repeat("x", MaxSentence))
			if len([]rune(msg.text)) > 2800 {
				t.Fatal("oversized final message")
			}
		}
	}
	if n != MaxPlayers*Circuits {
		t.Fatalf("lost contributions: %d", n)
	}
}
