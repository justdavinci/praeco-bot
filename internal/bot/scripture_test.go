package bot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/justdavinci/praeco-bot/internal/scripture"
)

type bibleFake struct {
	calls int
	ref   scripture.Reference
	err   error
}

func (f *bibleFake) Fetch(_ context.Context, r scripture.Reference) ([]scripture.Verse, error) {
	f.calls++
	f.ref = r
	return []scripture.Verse{{Number: r.First, Text: "Texto de teste do versículo."}}, f.err
}
func TestScriptureCommands(t *testing.T) {
	group := &groupFake{ps: []Participant{{IDs: []string{"member@lid"}, Name: "Member", Admin: false}}}
	bible := &bibleFake{}
	handler := &Handler{API: group, Store: &storeFake{}, Group: "g@g.us", Name: "Bot", Location: time.UTC, Scripture: bible}
	send := func(groupID, actor, text string, private bool) {
		handler.Handle(context.Background(), Message{Group: groupID, SenderIDs: []string{actor}, Text: text, ID: "x", Private: private})
	}
	send("g@g.us", "member@lid", "!$actiones", false)
	if !strings.Contains(group.replies[len(group.replies)-1], ScriptureCommand) || !strings.Contains(group.replies[len(group.replies)-1], VerbumCommand) {
		t.Fatal("help must advertise the guide and verse lookup")
	}
	send("g@g.us", "member@lid", "!$scriptura", false)
	if !strings.Contains(strings.Join(group.replies, "\n"), "!$verbum Jo 3,16") {
		t.Fatal("missing guide")
	}
	send("g@g.us", "member@lid", "!$VERBUM JO 3,16", false)
	last := group.replies[len(group.replies)-1]
	if bible.calls != 1 || bible.ref.Book.Code != "JHN" || !strings.Contains(last, "João 3,16") || !strings.Contains(last, "Figueiredo") {
		t.Fatal("verse command failed")
	}
	send("g@g.us", "member@lid", "!$verbum jo 3,16", true)
	send("other@g.us", "member@lid", "!$verbum jo 3,16", false)
	send("g@g.us", "outsider@lid", "!$verbum jo 3,16", false)
	send("g@g.us", "member@lid", "!$verbum bad 3,16", false)
	if bible.calls != 1 {
		t.Fatal("invalid or wrong-scope command accessed API")
	}
	bible.err = scripture.ErrUnavailable
	send("g@g.us", "member@lid", "!$verbum Jo 3,16", false)
	if !strings.Contains(group.replies[len(group.replies)-1], "Tente novamente") {
		t.Fatal("upstream failure not communicated")
	}
}
