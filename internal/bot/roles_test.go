package bot

import (
	"context"
	"strings"
	"testing"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"github.com/justdavinci/praeco-bot/internal/governance"
)

type govWriteFake struct {
	raw    string
	writes int
}

func (f *govWriteFake) RequirePrivate(context.Context, string) error         { return nil }
func (f *govWriteFake) Head(context.Context, string, string) (string, error) { return "head", nil }
func (f *govWriteFake) GetFile(context.Context, string, string, string, string) (githubapi.File, error) {
	return githubapi.File{Content: []byte(f.raw)}, nil
}
func (f *govWriteFake) CommitFiles(_ context.Context, _, _, _, _ string, files map[string]string) error {
	f.raw = files["GOVERNANCA.json"]
	f.writes++
	return nil
}
func TestRoleCommands(t *testing.T) {
	g := &groupFake{ps: []Participant{
		{IDs: []string{"123@lid", "456@s.whatsapp.net"}, Primary: "123@lid", Name: "Monarca", Admin: false},
		{IDs: []string{"999@lid"}, Primary: "999@lid", Name: "Outro admin", Admin: true},
		{IDs: []string{"789@lid"}, Primary: "789@lid", Name: "Membro"},
	}}
	repo := &govWriteFake{raw: `{"version":1,"monarca":"m","administradores":[],"diretor":"","conselho_editorial":[],"membros":{"m":{"nome":"Monarca","whatsapp_ids":["123@lid"]}}}`}
	syncRequests := 0
	gov := &governance.Store{API: repo, Repo: "private", Branch: "main", Path: "GOVERNANCA.json"}
	h := Handler{API: g, Store: &storeFake{}, Group: "one@g.us", Name: "Bot", MaxWarnings: 3, Location: time.UTC, Governance: gov, GovernanceChanged: func() { syncRequests++ }}
	send := func(actor, txt, id string, mentions ...string) {
		h.Handle(context.Background(), Message{Group: "one@g.us", SenderIDs: []string{actor}, Text: txt, ID: id, Mentioned: mentions})
	}
	send("999@lid", "!$nomina @membro administrator", "1", "789@lid")
	if repo.writes != 0 {
		t.Fatal("ordinary WhatsApp admin appointed")
	}
	send("456@s.whatsapp.net", "!$nomina @membro administrator", "2")
	if repo.writes != 0 {
		t.Fatal("fake mention accepted")
	}
	send("456@s.whatsapp.net", "!$nomina @membro administrator | Nome Público", "3", "789@lid")
	if repo.writes != 1 || !strings.Contains(g.replies[len(g.replies)-1], "ACTUS NOMINATIONIS") || !strings.Contains(g.replies[len(g.replies)-1], "Nome Público") || g.mentions[len(g.mentions)-1] != "789@lid" {
		t.Fatal("monarch appointment or decree failed")
	}
	send("456@s.whatsapp.net", "!$amove @membro administrator", "4", "789@lid")
	if syncRequests != 2 {
		t.Fatal("expected only successful office changes to request public synchronization")
	}
	if repo.writes != 2 || !strings.Contains(g.replies[len(g.replies)-1], "ACTUS EXONERATIONIS") {
		t.Fatal("role removal failed")
	}
	send("789@lid", "!$actiones", "5")
	if strings.Contains(g.replies[len(g.replies)-1], AppointCommand) || strings.Contains(g.replies[len(g.replies)-1], RemoveRoleCommand) {
		t.Fatal("role commands displayed publicly")
	}
}

func TestOrganizerCommandsAndTerm(t *testing.T) {
	g := &groupFake{ps: []Participant{
		{IDs: []string{"123@lid"}, Primary: "123@lid", Name: "Monarca"},
		{IDs: []string{"789@lid"}, Primary: "789@lid", Name: "Membro"},
	}}
	repo := &govWriteFake{raw: `{"version":1,"monarca":"m","administradores":[],"diretor":"","conselho_editorial":["e"],"membros":{"m":{"nome":"Monarca","whatsapp_ids":["123@lid"]},"e":{"nome":"Membro","whatsapp_ids":["789@lid"]}}}`}
	gov := &governance.Store{API: repo, Repo: "private", Branch: "main", Path: "GOVERNANCA.json"}
	h := Handler{API:g, Store:&storeFake{}, Group:"one@g.us", Name:"Bot", MaxWarnings:3, Location:time.UTC, Governance:gov}
	send := func(actor, command, id string) {
		h.Handle(context.Background(), Message{Group:"one@g.us", SenderIDs:[]string{actor}, Text:command, ID:id, Mentioned:[]string{"789@lid"}})
	}
	send("789@lid", "!$nomina @membro organizador", "o1")
	if repo.writes != 0 { t.Fatal("ordinary member appointed organizer") }
	send("123@lid", "!$formaliza @membro editor", "o2")
	send("123@lid", "!$nomina @membro organizador", "o3")
	state, err := gov.Read(context.Background(), "")
	if err != nil || repo.writes != 2 || len(state.Organizers) != 1 || len(state.Editorial) != 1 || state.Decisions[0].Action != "formalizacao" || state.Decisions[1].Role != governance.Organizer || state.Decisions[1].TermEnd == "" {
		t.Fatalf("unexpected formalization/appointment result: %v, writes=%d", err, repo.writes)
	}
	if !strings.Contains(g.replies[len(g.replies)-1], "Vigência:") { t.Fatal("missing term in notification") }
	send("123@lid", "!$renova @membro organizador", "o4")
	if repo.writes != 2 { t.Fatal("active term was renewed") }
	send("123@lid", "!$amove @membro organizador", "o5")
	state, err = gov.Read(context.Background(), "")
	if err != nil || len(state.Organizers) != 0 || len(state.Editorial) != 1 || repo.writes != 3 { t.Fatal("removal affected other role", err) }
}
