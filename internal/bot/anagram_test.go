package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/anagram"
)

func TestAnagramDispatch(t *testing.T) {
	ctx := context.Background()
	transport := &quizTransport{}
	game, err := anagram.New(transport, []anagram.Word{{Word: "lógica", Language: anagram.Portuguese, Hint: "Disciplina"}})
	if err != nil {
		t.Fatal(err)
	}
	owner := Participant{IDs: []string{"owner@lid"}, Name: "Owner"}
	winner := Participant{IDs: []string{"winner@lid"}, Name: "Winner"}
	api := &groupFake{ps: []Participant{owner, winner}}
	h := Handler{API: api, Group: "cert@g.us", Anagram: game, CertamenOnly: true}
	send := func(text, quote string, ids []string) {
		h.Handle(ctx, Message{Group: h.Group, ID: "event", Text: text, QuoteID: quote, SenderIDs: ids})
	}
	send(AnagramCommand, "", owner.IDs)
	if len(transport.messages) != 1 || len(api.replies) != 0 {
		t.Fatalf("start not dispatched: %v / %v", transport.messages, api.replies)
	}
	id := transport.ids[0]
	reads := api.reads
	send("lógica", "unrelated", winner.IDs)
	send("lógica", "", winner.IDs)
	if api.reads != reads {
		t.Fatal("unrelated chat queried membership")
	}
	send("lógica", id, []string{"stranger@lid"})
	send("errada", id, winner.IDs)
	if len(transport.messages) != 1 {
		t.Fatal("non-member or incorrect guess won")
	}
	send("LOGICA", id, winner.IDs)
	send("LOGICA", id, owner.IDs)
	if len(transport.messages) != 2 || !strings.Contains(transport.messages[1], "Winner") {
		t.Fatalf("winner missing: %v", transport.messages)
	}

	h.CertamenOnly = false
	h.RedirectChallenges = true
	send(AnagramCommand, "", owner.IDs)
	if len(api.replies) != 1 || !strings.Contains(api.replies[0], "Certamen") || len(transport.messages) != 2 {
		t.Fatal("main group failed to redirect")
	}
}
