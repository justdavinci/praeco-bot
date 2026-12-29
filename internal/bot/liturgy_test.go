package bot

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/liturgy"
)

type liturgyDayFake struct{}

func (liturgyDayFake) Fetch(_ context.Context, d time.Time) (liturgy.Day, error) {
	return liturgy.Day{Date: d.Format("02/01/2006"), Celebrations: []liturgy.Celebration{{Name: "Celebração de teste", Color: "Branco", Principal: true, Readings: []liturgy.Reading{{Order: 1, Kind: "evangelho", Label: "Evangelho", Options: []liturgy.Option{{Reference: "Jo 3,16"}}}}}}}, nil
}
func TestMonarchOnlyLiturgySchedule(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 29, 6, 0, 0, 0, time.UTC)
	daily := &liturgy.Daily{DB: db, Group: "main", Now: func() time.Time { return now }}
	if err = daily.Init(); err != nil {
		t.Fatal(err)
	}
	p := []Participant{{Primary: "123@lid", IDs: []string{"123@lid", "456@s.whatsapp.net"}, Name: "Monarca"}, {Primary: "789@lid", IDs: []string{"789@lid"}, Name: "Admin", Admin: true}, {Primary: "000@lid", IDs: []string{"000@lid"}, Name: "Member"}}
	repo := &govWriteFake{raw: `{"version":1,"monarca":"m","administradores":[],"diretor":"","conselho_editorial":[],"membros":{"m":{"nome":"Monarca","whatsapp_ids":["123@lid"]}}}`}
	gov := &governance.Store{API: repo, Repo: "private", Branch: "main", Path: "GOVERNANCA.json"}
	api := &privateFake{ps: p}
	h := &PrivateHandler{API: api, Governance: gov, Liturgy: daily}
	send := func(private bool, actor, chat, text string) {
		h.Handle(ctx, Message{Private: private, Chat: chat, SenderIDs: []string{actor}, ID: "cmd", Text: text})
	}
	send(true, "789@lid", "789@lid", "!$liturgia 07:00")
	send(true, "000@lid", "000@lid", "!$liturgia 07:00")
	send(true, "123@lid", "789@lid", "!$liturgia 07:00")
	send(false, "123@lid", "123@lid", "!$liturgia 07:00")
	if len(api.replies) != 0 {
		t.Fatal("private schedule leaked to unauthorized party")
	}
	st, err := daily.Status(ctx)
	if err != nil || st.Clock != "" {
		t.Fatal(st, err)
	}
	send(true, "456@s.whatsapp.net", "456@s.whatsapp.net", "!$liturgia 07:00")
	st, err = daily.Status(ctx)
	if err != nil || st.Clock != "07:00" || len(api.replies) != 1 || !strings.Contains(api.replies[0], "Monarca") {
		t.Fatal(st, err, api.replies)
	}
	send(true, "123@lid", "123@lid", "!$liturgia")
	if !strings.Contains(api.replies[len(api.replies)-1], "07:00") {
		t.Fatal("missing private schedule status")
	}
	group := &groupFake{ps: p}
	handler := &Handler{API: group, Group: "main", Name: "Praeco", Liturgy: &liturgy.Service{Source: liturgyDayFake{}}, Now: func() time.Time { return now }}
	handler.Handle(ctx, Message{Group: "main", SenderIDs: p[0].IDs, ID: "cmd", Text: "!$liturgia 08:00"})
	st, err = daily.Status(ctx)
	if err != nil || st.Clock != "07:00" || !strings.Contains(group.replies[0], "Uso:") {
		t.Fatal("public schedule mutation or disclosure")
	}
	handler.Handle(ctx, Message{Group: "main", SenderIDs: p[2].IDs, ID: "cmd", Text: "!$liturgia"})
	if !strings.Contains(group.replies[1], "Jo 3,16") {
		t.Fatal("manual lookup failed", group.replies)
	}
	handler.Handle(ctx, Message{Group: "main", SenderIDs: p[2].IDs, ID: "cmd", Text: "!$actiones"})
	if !strings.Contains(group.replies[2], "*!$liturgia*") || strings.Contains(group.replies[2], "!$liturgia HH:MM") {
		t.Fatal("wrong public help visibility")
	}
	send(true, "789@lid", "789@lid", "!$liturgia suspende")
	st, err = daily.Status(ctx)
	if err != nil || st.Clock != "07:00" {
		t.Fatal("administrator disabled schedule")
	}
	send(true, "123@lid", "123@lid", "!$liturgia suspende")
	st, err = daily.Status(ctx)
	if err != nil || st.Clock != "" {
		t.Fatal("monarch could not disable schedule")
	}
}
