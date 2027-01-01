package bot

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/calculus"
	"github.com/justdavinci/praeco-bot/internal/provocation"
)

func TestSolutionShortcutsAreIndependent(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	quizOut, calcOut := &quizTransport{}, &quizTransport{}
	quiz := &provocation.Game{
		DB: db, Sender: quizOut, Group: "cert@g.us",
		Source: profileBank{
			{ID: "C", Discipline: "curiositates", Category: "historia", Difficulty: "elementaris", Prompt: "Question?\n\nA - 1\nB - 2\nC - 3\nD - 4\nE - 5", Answer: "Alternativa B.\n\nTwo."},
			{ID: "L", Discipline: "logica", Difficulty: "elementaris", Prompt: "Logic question", Answer: "Logic answer"},
		},
	}
	if err := quiz.Init(); err != nil {
		t.Fatal(err)
	}
	owner := Participant{IDs: []string{"owner@lid"}, Primary: "owner@lid", Name: "Owner"}
	member := Participant{IDs: []string{"member@lid"}, Primary: "member@lid", Name: "Member"}
	admin := Participant{IDs: []string{"admin@lid"}, Primary: "admin@lid", Name: "Admin", Admin: true}
	api := &groupFake{ps: []Participant{owner, member, admin}}
	h := Handler{API: api, Group: "cert@g.us", CertamenOnly: true, Provocation: quiz, Calculus: calculus.New(calcOut)}
	event := 0
	send := func(actor Participant, text, quote string) {
		event++
		h.Handle(ctx, Message{Group: h.Group, Chat: h.Group, ID: fmt.Sprint(event), Text: text, QuoteID: quote, SenderIDs: actor.IDs})
	}
	lastReply := func() string {
		t.Helper()
		if len(api.replies) == 0 {
			t.Fatal("missing command reply")
		}
		return api.replies[len(api.replies)-1]
	}

	send(owner, "!$cur historia", "")
	send(owner, "!$calc", "")
	if len(quizOut.messages) != 1 || len(calcOut.messages) != 1 ||
		!strings.Contains(quizOut.messages[0], "!scur") || !strings.Contains(calcOut.messages[0], "!scalc") {
		t.Fatal("both challenges should start and advertise shortcuts")
	}
	send(member, "!scur", "")
	if !strings.Contains(lastReply(), "Somente") || len(quizOut.messages) != 1 {
		t.Fatal("unauthorized curiosity resolution")
	}
	send(member, "!scalc", "")
	if !strings.Contains(lastReply(), "Somente") || len(calcOut.messages) != 1 {
		t.Fatal("unauthorized calculus resolution")
	}
	send(owner, "!scur extra", "")
	if !strings.Contains(lastReply(), "Uso:") || len(quizOut.messages) != 1 {
		t.Fatal("invalid shortcut arguments")
	}
	send(owner, "!scalc extra", "")
	if !strings.Contains(lastReply(), "Uso:") || len(calcOut.messages) != 1 {
		t.Fatal("invalid calculus shortcut arguments")
	}
	send(member, "B", quizOut.ids[0])
	send(owner, "!SCUR", "")
	if len(quizOut.messages) != 2 || !strings.Contains(quizOut.messages[1], "Member — B") || len(calcOut.messages) != 1 {
		t.Fatal("curiosity shortcut must grade only its own game")
	}
	send(admin, "!scalc", "")
	if len(calcOut.messages) != 2 || !strings.Contains(calcOut.messages[1], "CALCULUS — SOLUTIO") || len(quizOut.messages) != 2 {
		t.Fatal("calculus shortcut must close only its own game")
	}

	send(owner, "!$provocatio logica", "")
	send(admin, "!scur", "")
	if !strings.Contains(lastReply(), "Não há uma rodada de curiosidades") || len(quizOut.messages) != 3 {
		t.Fatal("curiosity shortcut closed a different discipline")
	}
	send(admin, "!$solutio", "")
	if len(quizOut.messages) != 4 || !strings.Contains(quizOut.messages[3], "Logic answer") {
		t.Fatal("original solution command must remain functional")
	}
	h.CertamenOnly = false
	h.RedirectChallenges = true
	send(owner, "!scur", "")
	if !strings.Contains(lastReply(), "exclusivamente") {
		t.Fatal("curiosity shortcut escaped Certamen routing")
	}
	send(owner, "!scalc", "")
	if !strings.Contains(lastReply(), "exclusivamente") {
		t.Fatal("calculus shortcut escaped Certamen routing")
	}
}
