package bot

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	_ "github.com/mattn/go-sqlite3"
)

type profileBank []provocation.Question

func (p profileBank) Load(context.Context) ([]provocation.Question, error) { return p, nil }

type quizTransport struct {
	messages []string
	ids      []string
	n        int
}

func (t *quizTransport) Connected() bool { return true }
func (t *quizTransport) NewID() string   { t.n++; return fmt.Sprint(t.n) }
func (t *quizTransport) Send(_ context.Context, s, id string) error {
	t.messages = append(t.messages, s)
	t.ids = append(t.ids, id)
	return nil
}

func TestProfileRoles(t *testing.T) {
	monarch := Participant{Primary: "king@lid", IDs: []string{"king@lid", "king@s.whatsapp.net"}}
	director := Participant{Primary: "director@lid", IDs: []string{"director@lid", "director@s.whatsapp.net"}}
	ordinary := Participant{Primary: "member@lid", IDs: []string{"member@lid"}, Admin: true}
	ps := []Participant{monarch, director, ordinary}
	r := governance.Roster{Monarch: "king", Director: "director", Administrators: []string{"director"}, Editorial: []string{"director"}, Members: map[string]governance.Member{
		"king":     {Name: "Luan I", IDs: []string{"king@s.whatsapp.net"}},
		"director": {Name: "Director", IDs: []string{"director@s.whatsapp.net"}},
	}}
	if role, n := profileRoles(r, monarch, ps); role != "Monarca" || n != "Luan I" {
		t.Fatal(role, n)
	}
	if role, _ := profileRoles(r, director, ps); role != "Administrador · Diretor · Conselho Editorial" {
		t.Fatal(role)
	}
	if role, _ := profileRoles(r, ordinary, ps); role != "Membro" {
		t.Fatal(role)
	}
	r.Director = ""
	r.Administrators = nil
	r.Editorial = nil
	if role, _ := profileRoles(r, director, ps); role != "Membro" {
		t.Fatal("stale role", role)
	}
}

func TestHandlerQuotedQuizAndProfile(t *testing.T) {
	ctx := context.Background()
	db, e := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	f := &quizTransport{}
	game := &provocation.Game{DB: db, Source: profileBank{{ID: "C", Discipline: "curiositates", Category: "historia", Difficulty: "elementaris", Prompt: "Question?\n\nA - 1\nB - 2\nC - 3\nD - 4\nE - 5", Answer: "Alternativa B.\n\nTwo."}}, Sender: f, Group: "group@g.us"}
	if e = game.Init(); e != nil {
		t.Fatal(e)
	}
	api := &groupFake{ps: []Participant{{Primary: "owner@lid", IDs: []string{"owner@lid"}, Name: "Owner"}, {Primary: "member@lid", IDs: []string{"member@lid", "member@s.whatsapp.net"}, Name: "Member"}}}
	h := Handler{API: api, Group: "group@g.us", Provocation: game}
	send := func(id, who, text, quote string, mention ...string) {
		h.Handle(ctx, Message{Group: h.Group, ID: id, Chat: h.Group, Text: text, QuoteID: quote, SenderIDs: []string{who}, Mentioned: mention})
	}
	send("start", "owner@lid", "!$cur historia", "")
	if len(f.ids) != 1 {
		t.Fatal(f.messages)
	}
	quote := f.ids[0]
	send("notquoted", "member@lid", "A", "")
	send("badquote", "member@lid", "A", "wrong")
	send("outsider", "missing@lid", "B", quote)
	send("first", "member@s.whatsapp.net", "b", quote)
	send("duplicate", "member@lid", "A", quote)
	if len(api.replies) != 0 {
		t.Fatal("answers must be silent", api.replies)
	}
	send("close", "owner@lid", "!$resolutio", "")
	if len(f.messages) != 2 || !strings.Contains(f.messages[1], "• Member — B") {
		t.Fatal(f.messages)
	}
	send("profile", "member@lid", "!$persona", "")
	if len(api.replies) != 1 || !strings.Contains(api.replies[0], "Acertos: 1") || !strings.Contains(api.replies[0], "100,0%") || !strings.Contains(api.replies[0], "Pontuação líquida:") || !strings.Contains(api.replies[0], "Tempo médio:") || !strings.Contains(api.replies[0], "Tempos registrados: 1/1") || !strings.Contains(api.replies[0], "História: 1/1 (100,0%)") {
		t.Fatal(api.replies)
	}
	send("otherprofile", "owner@lid", "!$persona @member", "", "member@lid")
	if !strings.Contains(api.replies[1], "Acertos: 1") {
		t.Fatal(api.replies)
	}
	send("rank", "member@lid", "!$classificatio", "")
	if len(api.replies) != 3 || !strings.Contains(api.replies[2], "CLASSIFICATIO — Geral") || !strings.Contains(api.replies[2], "1. Member") {
		t.Fatal(api.replies)
	}
	send("rank-area", "owner@lid", "!$cur ranking historia", "")
	if len(api.replies) != 4 || !strings.Contains(api.replies[3], "CLASSIFICATIO — História") || !strings.Contains(api.replies[3], "1. Member") {
		t.Fatal(api.replies)
	}
	send("rank-empty", "owner@lid", "!$classificatio astronomia", "")
	if len(api.replies) != 5 || !strings.Contains(api.replies[4], "Nenhuma resposta") {
		t.Fatal(api.replies)
	}
	send("unauthorized", "not-in-group", "!$persona", "")
	if len(api.replies) != 5 {
		t.Fatal(api.replies)
	}
	send("start2", "owner@lid", "!$cur historia", "")
	send("wrong", "member@lid", "A", f.ids[len(f.ids)-1])
	send("close2", "owner@lid", "!$solutio", "")
	send("profile2", "member@lid", "!$persona", "")
	for _, expected := range []string{"Pontuação líquida:* 110 pts", "Pontos por acertos: +100 pts", "Bônus de velocidade: +50 pts", "Pontos perdidos por erros: -40 pts", "História: 1/2 (50,0%) — 110 pts"} {
		if !strings.Contains(api.replies[len(api.replies)-1], expected) {
			t.Fatal(expected, api.replies)
		}
	}
}
