package bot

import (
	"context"
	"errors"
	"testing"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/ledger"
)

type govRepo struct {
	raw  string
	ref  string
	fail bool
}

func (f *govRepo) RequirePrivate(context.Context, string) error {
	if f.fail {
		return errors.New("failed")
	}
	return nil
}
func (f *govRepo) Head(context.Context, string, string) (string, error) { return "current", nil }
func (f *govRepo) GetFile(_ context.Context, _, ref, _, _ string) (githubapi.File, error) {
	f.ref = ref
	return githubapi.File{Content: []byte(f.raw)}, nil
}
func TestProtectMonarch(t *testing.T) {
	f := &govRepo{raw: `{"version":1,"monarca":"m","administradores":[],"diretor":"","conselho_editorial":[],"membros":{"m":{"nome":"M","whatsapp_ids":["123@lid"]}}}`}
	g := &governance.Store{API: f, Repo: "private", Branch: "main", Path: "GOVERNANCA.json"}
	wa := &groupFake{ps: []Participant{{IDs: []string{"123@lid", "456@s.whatsapp.net"}}, {IDs: []string{"789@lid"}}}}
	guard := ProtectMonarch(g, wa)
	ctx := context.Background()
	if e := guard(ctx, "base", ledger.NewMember([]string{"456@s.whatsapp.net"}, "")); !errors.Is(e, ledger.ErrProtected) || f.ref != "base" {
		t.Fatal("alias protection or exact snapshot failed", e)
	}
	if e := guard(ctx, "base", ledger.NewMember([]string{"789@lid"}, "")); e != nil {
		t.Fatal(e)
	}
	f.fail = true
	if e := guard(ctx, "base", ledger.NewMember([]string{"789@lid"}, "")); !errors.Is(e, ledger.ErrGovernance) {
		t.Fatal("did not fail closed")
	}
}
