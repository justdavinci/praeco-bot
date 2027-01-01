package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/calculus"
)

func TestCalculusDispatch(t *testing.T) {
	ctx := context.Background()
	transport := &quizTransport{}
	game := calculus.New(transport)
	owner := Participant{IDs: []string{"owner@lid"}, Name: "Owner"}
	winner := Participant{IDs: []string{"winner@lid"}, Name: "Winner"}
	api := &groupFake{ps: []Participant{owner, winner}}
	h := Handler{API: api, Group: "cert@g.us", Calculus: game, CertamenOnly: true}
	send := func(text, quote string, ids []string) {
		h.Handle(ctx, Message{Group: h.Group, ID: "event", Text: text, QuoteID: quote, SenderIDs: ids})
	}
	send(CalculusCommand+" fácil", "", owner.IDs)
	if len(transport.messages) != 1 || len(api.replies) != 0 {
		t.Fatalf("start not dispatched: %v / %v", transport.messages, api.replies)
	}
	if !strings.Contains(transport.messages[0], "*Dificuldade:* Fácil") {
		t.Fatal("difficulty not forwarded")
	}
	id := transport.ids[0]
	var a, b, answer int
	var op string
	for _, line := range strings.Split(transport.messages[0], "\n") {
		if strings.HasPrefix(line, "*Conta:* ") {
			if n, err := fmt.Sscanf(strings.TrimPrefix(line, "*Conta:* "), "%d %s %d", &a, &op, &b); n != 3 || err != nil {
				t.Fatal("invalid prompt", line)
			}
		}
	}
	switch op {
	case "+":
		answer = a + b
	case "−":
		answer = a - b
	case "×":
		answer = a * b
	case "÷":
		answer = a / b
	default:
		t.Fatal("operation missing")
	}
	correct := strconv.Itoa(answer)
	reads := api.reads
	send(correct, "unrelated", winner.IDs)
	send(correct, "", winner.IDs)
	if api.reads != reads {
		t.Fatal("unrelated replies queried membership")
	}
	send(correct, id, []string{"stranger@lid"})
	send(strconv.Itoa(answer+1), id, winner.IDs)
	if len(transport.messages) != 1 {
		t.Fatal("incorrect guess or non-member won")
	}
	send(correct, id, winner.IDs)
	send(correct, id, owner.IDs)
	if len(transport.messages) != 1 {
		t.Fatal("response closed the round too early")
	}
	send(CalculusCommand+" solutio", "", owner.IDs)
	if len(transport.messages) != 2 || !strings.Contains(transport.messages[1], "❌ *Erraram (1)*\n• Winner") ||
		!strings.Contains(transport.messages[1], "🥇 1. Owner") {
		t.Fatalf("winner missing: %v", transport.messages)
	}
	h.CertamenOnly = false
	h.RedirectChallenges = true
	send(CalculusCommand, "", owner.IDs)
	if len(api.replies) != 1 || !strings.Contains(api.replies[0], "Certamen") || len(transport.messages) != 2 {
		t.Fatal("main group failed to redirect")
	}
}

func TestCalculusOptions(t *testing.T) {
	for _, tc := range []struct {
		args string
		mode calculus.Mode
		level calculus.Difficulty
	}{
		{"", calculus.Arithmetic, calculus.Medium},
		{"fácil", calculus.Arithmetic, calculus.Easy},
		{"frac", calculus.Fractions, calculus.Medium},
		{"SEQ difícil", calculus.Sequences, calculus.Hard},
		{"medio enigmas", calculus.Riddles, calculus.Medium},
	} {
		if mode, level, ok := calculusOptions(tc.args); !ok || mode != tc.mode || level != tc.level {
			t.Fatal(tc.args, mode, level, ok)
		}
	}
	for _, args := range []string{"seq frac", "facil dificil", "???", "enigma 5", "ajuda"} {
		if _, _, ok := calculusOptions(args); ok {
			t.Fatal("invalid options accepted", args)
		}
	}
}
