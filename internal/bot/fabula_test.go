package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/fabula"
)

func TestFabulaDispatch(t *testing.T) {
	ctx := context.Background()
	transport := &quizTransport{}
	game := fabula.New(transport)
	owner := Participant{IDs: []string{"owner@lid"}, Name: "Owner"}
	guest := Participant{IDs: []string{"guest@lid"}, Name: "Guest"}
	api := &groupFake{ps: []Participant{owner, guest}}
	h := Handler{API: api, Group: "cert@g.us", Fabula: game, CertamenOnly: true}
	send := func(text, quote string, ids []string) {
		h.Handle(ctx, Message{Group: h.Group, ID: "event", Text: text, QuoteID: quote, SenderIDs: ids})
	}
	send(FabulaCommand+" medieval", "", owner.IDs)
	send(FabulaCommand+" iungere", "", guest.IDs)
	send(FabulaCommand+" incipere", "", owner.IDs)
	if len(transport.messages) != 2 || !strings.Contains(transport.messages[1], "Vez de:* Owner") {
		t.Fatalf("start not dispatched: %v", transport.messages)
	}
	id := transport.ids[1]
	reads := api.reads
	send("Contribuição fora do jogo.", "unrelated", owner.IDs)
	if api.reads != reads {
		t.Fatal("unrelated chat queried membership")
	}
	send("Intruso tentou participar.", id, []string{"stranger@lid"})
	send("Furei a ordem.", id, guest.IDs)
	if len(transport.messages) != 2 {
		t.Fatal("invalid author advanced the game")
	}
	send("O rei abriu a porta.", id, owner.IDs)
	if len(transport.messages) != 3 || !strings.Contains(transport.messages[2], "Vez de:* Guest") {
		t.Fatal("turn did not advance")
	}
	send(FabulaCommand+" finis", "", owner.IDs)
	if len(transport.messages) != 4 || !strings.Contains(transport.messages[3], "*Owner:* O rei abriu a porta.") {
		t.Fatal("final story missing attribution")
	}
	h.CertamenOnly = false
	h.RedirectChallenges = true
	send(FabulaCommand, "", owner.IDs)
	if last := api.replies[len(api.replies)-1]; !strings.Contains(last, "Certamen") || len(transport.messages) != 4 {
		t.Fatal("main group failed to redirect")
	}
}
