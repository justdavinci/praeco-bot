package bot

import (
	"context"
	"strings"
	"testing"
)

func TestDedicatedGroupIsolation(t *testing.T) {
	ctx := context.Background()
	p := Participant{IDs: []string{"admin"}, Primary: "admin", Name: "Admin", Admin: true}
	mainAPI := &groupFake{ps: []Participant{p}}
	certAPI := &groupFake{ps: []Participant{p}}
	store := &storeFake{}
	main := &Handler{Group: "main@g.us", API: mainAPI, Store: store, RedirectChallenges: true}
	cert := &Handler{Group: "cert@g.us", API: certAPI, Store: store, CertamenOnly: true}
	send := func(h *Handler, group, txt string) {
		h.Handle(ctx, Message{Group: group, ID: "test", SenderIDs: p.IDs, Text: txt})
	}
	send(main, main.Group, "!$cur")
	if len(mainAPI.replies) != 1 || !strings.Contains(mainAPI.replies[0], "exclusivamente") {
		t.Fatal(mainAPI.replies)
	}
	send(main, main.Group, "!$cur ranking")
	if !strings.Contains(mainAPI.replies[1], "Ranking indisponível") {
		t.Fatal(mainAPI.replies)
	}
	send(main, main.Group, "!$solutio")
	if !strings.Contains(mainAPI.replies[2], "exclusivamente") {
		t.Fatal(mainAPI.replies)
	}
	send(cert, cert.Group, "!$advertere @a razão")
	send(cert, cert.Group, "!$no-advertere M-0000000000000001")
	send(cert, cert.Group, "!$monitiones")
	send(cert, cert.Group, AppointCommand+" administrador @a")
	if certAPI.reads != 0 || store.warns != 0 || store.revokes != 0 || store.reads != 0 {
		t.Fatal("institutional commands processed in Certamen")
	}
	send(cert, main.Group, "!$actiones")
	if certAPI.reads != 0 {
		t.Fatal("wrong chat")
	}
	send(cert, cert.Group, "!$actiones")
	if len(certAPI.replies) != 1 || strings.Contains(certAPI.replies[0], "!$advertere") || !strings.Contains(certAPI.replies[0], "!$honores") {
		t.Fatal(certAPI.replies)
	}
	send(cert, cert.Group, "!$honores")
	if !strings.Contains(certAPI.replies[1], "Magister Certaminis") {
		t.Fatal(certAPI.replies)
	}
}
