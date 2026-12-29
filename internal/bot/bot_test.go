package bot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/justdavinci/praeco-bot/internal/ledger"
)

type groupFake struct {
	ps       []Participant
	replies  []string
	mentions []string
	reads    int
}

func (f *groupFake) Participants(context.Context) ([]Participant, error) { f.reads++; return f.ps, nil }
func (f *groupFake) Reply(_ context.Context, s, m string) error {
	f.replies = append(f.replies, s)
	f.mentions = append(f.mentions, m)
	return nil
}

type storeFake struct{ warns, revokes, reads int }

func (f *storeFake) Warn(_ context.Context, t, a ledger.Member, r, e string, at time.Time, _ int) (ledger.Result, error) {
	f.warns++
	return ledger.Result{Warning: ledger.Warning{ID: "M-0000000000000001", Target: t, By: a, Reason: r, At: at}, ActiveCount: 1}, nil
}
func (f *storeFake) Revoke(_ context.Context, id string, a ledger.Member, r, e string, at time.Time) (ledger.Result, error) {
	f.revokes++
	return ledger.Result{Warning: ledger.Warning{ID: id, Target: ledger.Member{Name: "Target"}, Revoked: &ledger.Revocation{At: at, By: a, Reason: r}}}, nil
}
func (f *storeFake) Read(context.Context) (ledger.Ledger, error) {
	f.reads++
	return ledger.Ledger{Version: 1}, nil
}
func TestPermissionsAndMention(t *testing.T) {
	g := &groupFake{ps: []Participant{
		{IDs: []string{"admin@lid", "admin@s.whatsapp.net"}, Primary: "admin@lid", Name: "Admin", Admin: true},
		{IDs: []string{"member@lid"}, Primary: "member@lid", Name: "Member"},
	}}
	s := &storeFake{}
	h := Handler{API: g, Store: s, Group: "one@g.us", Name: "Bot", MaxWarnings: 3, Location: time.UTC}
	ctx := context.Background()
	send := func(group, actor, txt string, mentions ...string) {
		h.Handle(ctx, Message{Group: group, ID: "id", Text: txt, SenderIDs: []string{actor}, Mentioned: mentions})
	}
	send("other@g.us", "admin@lid", "!$advertere @member reason", "member@lid")
	if g.reads != 0 || s.warns != 0 {
		t.Fatal("other group was processed")
	}
	send("one@g.us", "member@lid", "!$advertere @Admin reason", "admin@lid")
	if s.warns != 0 || !strings.Contains(g.replies[len(g.replies)-1], "exclusivo") {
		t.Fatal("non-admin could warn")
	}
	send("one@g.us", "admin@lid", "!$advertere @Member reason")
	if s.warns != 0 {
		t.Fatal("pasted name accepted instead of protocol mention")
	}
	send("one@g.us", "admin@s.whatsapp.net", "!$advertere @Member reason", "member@lid")
	if s.warns != 1 || g.mentions[len(g.mentions)-1] != "member@lid" {
		t.Fatal("admin LID/phone alias or mention failed")
	}
	send("one@g.us", "member@lid", "!$no-advertere M-0000000000000001")
	if s.revokes != 0 {
		t.Fatal("member revoked warning")
	}
	send("one@g.us", "admin@lid", "!$no-advertere M-0000000000000001")
	if s.revokes != 1 {
		t.Fatal("admin revocation failed")
	}
	send("one@g.us", "member@lid", "!$monitiones")
	if s.reads != 1 {
		t.Fatal("member could not consult mural")
	}
	send("one@g.us", "missing@lid", "!$monitiones")
	if s.reads != 1 {
		t.Fatal("non-member could consult mural")
	}
	send("one@g.us", "member@lid", "!$actiones")
	if !strings.Contains(g.replies[len(g.replies)-1], "!$advertere") {
		t.Fatal("help missing")
	}
	help := g.replies[len(g.replies)-1]
	if !strings.Contains(help, HierarchyCommand) || strings.Contains(help, NoticeCommand) || strings.Contains(help, ScheduleCommand) || !strings.Contains(help, CalendarCommand) {
		t.Fatal("public help leaked hidden commands or omitted hierarchy")
	}
}
