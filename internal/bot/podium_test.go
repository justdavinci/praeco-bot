package bot

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/jpeg"
	"net/url"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/provocation"
	_ "github.com/mattn/go-sqlite3"
)

type illustratedFake struct {
	groupFake
	fetches  []string
	cards    [][]byte
	captions []string
}

func (f *illustratedFake) Portrait(_ context.Context, p Participant) (image.Image, error) {
	f.fetches = append(f.fetches, p.Primary)
	return image.NewRGBA(image.Rect(0, 0, 10, 10)), nil
}
func (f *illustratedFake) ReplyImage(_ context.Context, data []byte, caption string) error {
	f.cards = append(f.cards, data)
	f.captions = append(f.captions, caption)
	return nil
}
func TestIllustratedCommandsRespectConsentAndSeparateRanks(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	f := &quizTransport{}
	game := &provocation.Game{DB: db, Source: profileBank{{ID: "C", Discipline: "curiositates", Category: "historia", Difficulty: "elementaris", Prompt: "Question?\n\nA - 1\nB - 2\nC - 3\nD - 4\nE - 5", Answer: "Alternativa B.\n\nTwo."}}, Sender: f, Group: "cert@g.us"}
	if err = game.Init(); err != nil {
		t.Fatal(err)
	}
	p := []Participant{{Primary: "a@lid", IDs: []string{"a@lid"}, Name: "Alice"}, {Primary: "b@lid", IDs: []string{"b@lid"}, Name: "Bob"}, {Primary: "c@lid", IDs: []string{"c@lid"}, Name: "Carol"}}
	api := &illustratedFake{groupFake: groupFake{ps: p}}
	main := &illustratedFake{groupFake: groupFake{ps: p}}
	h := Handler{API: api, Group: "cert@g.us", Provocation: game, CertamenOnly: true}
	mainHandler := Handler{API: main, Group: "main@g.us", Provocation: game, RedirectChallenges: true, RankingAPI: api}
	send := func(h *Handler, id, who, text string) {
		h.Handle(ctx, Message{Group: h.Group, ID: id, SenderIDs: []string{who}, Text: text})
	}
	// One leader, another positive-score member, and a negative-score member.
	game.Start(ctx, "curiosidades historia", p[0].IDs, "Alice")
	for i, letter := range []string{"B", "B", "A"} {
		if ok, e := game.RecordAnswer(ctx, f.ids[0], letter, p[i].IDs, p[i].Name); !ok || e != nil {
			t.Fatal(ok, e)
		}
	}
	game.Solve(ctx, p[0].IDs, false)
	send(&h, "victor", "b@lid", "!$victor")
	if len(api.cards) != 1 || len(api.fetches) != 0 || !strings.Contains(api.captions[0], "Alice") {
		t.Fatal(len(api.cards), api.fetches, api.captions)
	}
	// An instruction to authorize someone else is rejected.
	send(&h, "bad", "b@lid", "!$imago permittere @Alice")
	send(&h, "consent", "a@lid", "!$imago permittere")
	send(&mainHandler, "podium", "b@lid", "!$podium historia")
	if len(main.cards) != 1 || len(api.fetches) != 1 || api.fetches[0] != "a@lid" || strings.Contains(main.captions[0], "Carol") || !strings.Contains(main.captions[0], "Bob") {
		t.Fatal(len(main.cards), api.fetches, main.captions)
	}
	if _, e := jpeg.Decode(bytes.NewReader(main.cards[0])); e != nil {
		t.Fatal(e)
	}
	send(&h, "revoke", "a@lid", "!$imago revocare")
	send(&h, "victor2", "b@lid", "!$victor semanal")
	if len(api.cards) != 2 || len(api.fetches) != 1 {
		t.Fatal(len(api.cards), api.fetches)
	}
	send(&h, "invalid", "b@lid", "!$podium foobar")
	if len(api.cards) != 2 {
		t.Fatal("invalid filter sent image")
	}
}
func TestIllustratedRowsTieAndNoNegativePodium(t *testing.T) {
	rows := []provocation.RankingEntry{
		{Position: 1, Name: "A", Stats: provocation.Stats{Correct: 2}},
		{Position: 1, Name: "B", Stats: provocation.Stats{Correct: 2}},
		{Position: 1, Name: "C", Stats: provocation.Stats{Correct: 2}},
		{Position: 1, Name: "D", Stats: provocation.Stats{Correct: 2}},
		{Position: 5, Name: "E", Stats: provocation.Stats{Wrong: 1, PenaltyPoints: 40}},
	}
	for _, victor := range []bool{true, false} {
		got, more := illustratedRows(rows, victor)
		if len(got) != 3 || more != 1 || got[2].Position != 1 {
			t.Fatal(got, more)
		}
	}
	got, more := illustratedRows(rows[4:], false)
	if len(got) != 0 || more != 0 {
		t.Fatal(got, more)
	}
}
func TestPortraitURLAndDecodeConstraints(t *testing.T) {
	for _, tt := range []struct {
		raw     string
		allowed bool
	}{
		{"https://pps.whatsapp.net/v/t1", true}, {"https://scontent.xx.fbcdn.net/v/a", true},
		{"http://pps.whatsapp.net", false}, {"https://whatsapp.net.evil.example/a", false}, {"https://user@pps.whatsapp.net/a", false},
		{"https://127.0.0.1/a", false}, {"https://pps.whatsapp.net:444/a", false},
	} {
		u, e := url.Parse(tt.raw)
		if e != nil || allowedPortraitURL(u) != tt.allowed {
			t.Fatal(tt, e)
		}
	}
	if _, e := decodePortrait([]byte("invalid")); e == nil {
		t.Fatal("invalid accepted")
	}
	var b bytes.Buffer
	if e := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 20)), nil); e != nil {
		t.Fatal(e)
	}
	if _, e := decodePortrait(b.Bytes()); e != nil {
		t.Fatal(e)
	}
}
