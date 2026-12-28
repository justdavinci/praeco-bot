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
	if repo.writes != 1 || !strings.Contains(g.replies[len(g.replies)-1], "DECRETUM NOMINATIONIS") || !strings.Contains(g.replies[len(g.replies)-1], "Nome Público") || g.mentions[len(g.mentions)-1] != "789@lid" {
		t.Fatal("monarch appointment or decree failed")
	}
	send("456@s.whatsapp.net", "!$amove @membro administrator", "4", "789@lid")
	if syncRequests != 2 {
		t.Fatal("expected only successful office changes to request public synchronization")
	}
	if repo.writes != 2 || !strings.Contains(g.replies[len(g.replies)-1], "DECRETUM EXONERATIONIS") {
		t.Fatal("role removal failed")
	}
	send("789@lid", "!$actiones", "5")
	if strings.Contains(g.replies[len(g.replies)-1], AppointCommand) || strings.Contains(g.replies[len(g.replies)-1], RemoveRoleCommand) {
		t.Fatal("role commands displayed publicly")
	}
}
