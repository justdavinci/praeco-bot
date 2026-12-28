package bot

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"github.com/justdavinci/praeco-bot/internal/schedule"
	_ "github.com/mattn/go-sqlite3"
)

type privateFake struct {
	ps      []Participant
	replies []string
	chat    string
}

func (f *privateFake) Participants(context.Context) ([]Participant, error) { return f.ps, nil }
func (f *privateFake) PrivateReply(_ context.Context, chat, text string) error {
	f.chat = chat
	f.replies = append(f.replies, text)
	return nil
}

type noticeRepo struct {
	raw    string
	writes int
}

func (f *noticeRepo) RequirePrivate(context.Context, string) error         { return nil }
func (f *noticeRepo) Head(context.Context, string, string) (string, error) { return "head", nil }
func (f *noticeRepo) GetFile(context.Context, string, string, string, string) (githubapi.File, error) {
	return githubapi.File{Content: []byte(f.raw)}, nil
}
func (f *noticeRepo) CommitFiles(_ context.Context, _, _, _, _ string, fs map[string]string) error {
	raw, ok := fs["AVISOS.md"]
	if !ok {
		return errors.New("unexpected file")
	}
	f.raw = raw
	f.writes++
	return nil
}
func TestPrivateCommands(t *testing.T) {
	ctx := context.Background()
	api := &privateFake{ps: []Participant{{IDs: []string{"123@lid", "456@s.whatsapp.net"}, Admin: true}, {IDs: []string{"789@lid"}}}}
	repo := &noticeRepo{raw: "# Avisos\n"}
	store := &schedule.Store{API: repo, Repo: "admin", Branch: "main", Path: "AVISOS.md", Location: time.UTC}
	db, e := sql.Open("sqlite3", t.TempDir()+"/scheduler.sqlite")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	planner := &schedule.Scheduler{DB: db, Notices: store}
	if e = planner.Init(); e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	h := PrivateHandler{API: api, Scheduler: planner, Store: store, Location: time.UTC, Now: func() time.Time { return now }}
	send := func(private bool, actor, chat, msg, id string) {
		h.Handle(ctx, Message{Private: private, Chat: chat, SenderIDs: []string{actor}, Text: msg, ID: id})
	}
	send(false, "123@lid", "123@lid", "!$notifica Teste | Mensagem", "1")
	send(true, "789@lid", "789@lid", "!$notifica Teste | Mensagem", "2")
	send(true, "outsider@lid", "outsider@lid", "!$notifica Teste | Mensagem", "3")
	send(true, "123@lid", "789@lid", "!$notifica Teste | Mensagem", "4")
	if repo.writes != 0 || len(api.replies) != 0 {
		t.Fatal("unauthorized notice or disclosure")
	}
	send(true, "123@lid", "456@s.whatsapp.net", "!$praenuntia @all 2026-12-30 18:00 | Leitura | Mensagem", "5")
	ns, e := store.Read(ctx)
	if e != nil || len(ns) != 1 || !ns[0].All || ns[0].At.Day() != 30 || api.chat != "456@s.whatsapp.net" {
		t.Fatal("valid admin schedule failed", e)
	}
	send(true, "123@lid", "456@s.whatsapp.net", "!$praenuntia @all 2026-12-30 18:00 | Leitura | Mensagem", "5")
	if repo.writes != 1 {
		t.Fatal("duplicate command")
	}
	send(true, "123@lid", "123@lid", "!$differ "+ns[0].ID+" | 2026-12-31 19:00", "6")
	ns, _ = store.Read(ctx)
	if ns[0].At.Day() != 31 {
		t.Fatal("reschedule failed")
	}
	send(true, "123@lid", "123@lid", "!$revoca-notitiam "+ns[0].ID, "7")
	ns, _ = store.Read(ctx)
	if !ns[0].Cancelled {
		t.Fatal("cancel failed")
	}
	send(true, "123@lid", "123@lid", "!$identitas", "8")
	if !strings.Contains(api.replies[len(api.replies)-1], "456@s.whatsapp.net") {
		t.Fatal("identity missing")
	}
	for _, cmd := range []string{NoticeCommand, ScheduleCommand, PrivateHelpCommand, IdentityCommand, CancelCommand, RescheduleCommand, NoticeListCommand} {
		if Known(cmd) || !PrivateKnown(cmd) {
			t.Fatal("private command exposed to group")
		}
	}
}
