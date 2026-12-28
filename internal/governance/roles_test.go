package governance

import (
	"context"
	"errors"
	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"strings"
	"testing"
	"time"
)

type roleRepo struct {
	raw              string
	writes           int
	private          bool
	conflict         bool
	changeOnConflict string
}

func (f *roleRepo) RequirePrivate(context.Context, string) error {
	if !f.private {
		return errors.New("not private")
	}
	return nil
}
func (f *roleRepo) Head(context.Context, string, string) (string, error) { return "base", nil }
func (f *roleRepo) GetFile(context.Context, string, string, string, string) (githubapi.File, error) {
	return githubapi.File{Content: []byte(f.raw)}, nil
}
func (f *roleRepo) CommitFiles(_ context.Context, _, _, _, _ string, files map[string]string) error {
	if f.conflict {
		f.conflict = false
		if f.changeOnConflict != "" {
			f.raw = f.changeOnConflict
		}
		return &githubapi.Error{Status: 422}
	}
	f.raw = files["GOVERNANCA.json"]
	f.writes++
	return nil
}

const baseRoster = `{"version":1,"monarca":"m","administradores":[],"diretor":"","conselho_editorial":[],"membros":{"m":{"nome":"Monarch","whatsapp_ids":["123@lid","456@s.whatsapp.net"]}}}`

func TestGovernanceRoleChanges(t *testing.T) {
	ctx := context.Background()
	repo := &roleRepo{raw: baseRoster, private: true}
	s := &Store{API: repo, Repo: "private", Branch: "main", Path: "GOVERNANCA.json"}
	monarch := Member{Name: "Actor", IDs: []string{"456@s.whatsapp.net", "123@lid"}}
	target := Member{Name: "Target", IDs: []string{"789@lid", "987@s.whatsapp.net"}}
	req := Change{Appoint: true, Role: Administrator, Event: strings.Repeat("a", 64), At: time.Now()}
	resolver := func(context.Context, Roster) (Member, Member, error) { return monarch, target, nil }
	bad := func(context.Context, Roster) (Member, Member, error) { return target, monarch, nil }
	if _, e := s.Change(ctx, req, bad); !errors.Is(e, ErrUnauthorized) || repo.writes != 0 {
		t.Fatal("non-monarch authorized", e)
	}
	r, e := s.Change(ctx, req, resolver)
	if e != nil || r.Duplicate || repo.writes != 1 {
		t.Fatal("appoint failed", e)
	}
	key := r.Decision.Member
	g, e := s.Read(ctx, "")
	if e != nil || !containsRole(g.Administrators, key) || len(g.Members[key].IDs) != 2 || len(g.Decisions) != 1 {
		t.Fatal("wrong roster", e)
	}
	r, e = s.Change(ctx, req, resolver)
	if e != nil || !r.Duplicate || repo.writes != 1 {
		t.Fatal("duplicate event not suppressed", e)
	}
	req.Role = Director
	req.Event = strings.Repeat("b", 64)
	if _, e = s.Change(ctx, req, resolver); e != nil {
		t.Fatal(e)
	}
	other := func(context.Context, Roster) (Member, Member, error) {
		return monarch, Member{Name: "Other", IDs: []string{"111@lid"}}, nil
	}
	req.Event = strings.Repeat("c", 64)
	if _, e = s.Change(ctx, req, other); !errors.Is(e, ErrOccupied) || repo.writes != 2 {
		t.Fatal("second director permitted", e)
	}
	req.Role = Administrator
	req.Appoint = false
	req.Event = strings.Repeat("d", 64)
	alias := func(context.Context, Roster) (Member, Member, error) {
		return monarch, Member{Name: "Different", IDs: []string{"987@s.whatsapp.net"}}, nil
	}
	if _, e = s.Change(ctx, req, alias); e != nil {
		t.Fatal("alias removal failed", e)
	}
	g, e = s.Read(ctx, "")
	if e != nil || len(g.Administrators) != 0 || g.Director != key || g.Members[key].Name != "Target" || len(g.Decisions) != 3 {
		t.Fatal("removal changed unrelated role or history", e)
	}
	// Replaying the original appointment after removal must not reappoint.
	req.Role = Administrator
	req.Appoint = true
	req.Event = strings.Repeat("a", 64)
	if r, e = s.Change(ctx, req, resolver); e != nil || !r.Duplicate || repo.writes != 3 {
		t.Fatal("replay changed roster", e)
	}
}
func TestConcurrentSuccessionAndUnknownFields(t *testing.T) {
	repo := &roleRepo{raw: baseRoster, private: true, conflict: true, changeOnConflict: strings.Replace(baseRoster, `"monarca":"m"`, `"monarca":""`, 1)}
	s := &Store{API: repo, Repo: "private", Branch: "main", Path: "GOVERNANCA.json"}
	req := Change{Appoint: true, Role: Editorial, Event: strings.Repeat("f", 64), At: time.Now()}
	resolver := func(context.Context, Roster) (Member, Member, error) {
		return Member{IDs: []string{"123@lid"}}, Member{Name: "Target", IDs: []string{"789@lid"}}, nil
	}
	if _, e := s.Change(context.Background(), req, resolver); !errors.Is(e, ErrUnauthorized) || repo.writes != 0 {
		t.Fatal("authority not rechecked after conflict", e)
	}
	repo.raw = strings.Replace(baseRoster, `"version":1`, `"version":1,"custom":true`, 1)
	if _, e := s.Change(context.Background(), req, resolver); e == nil || repo.writes != 0 {
		t.Fatal("unknown field overwritten")
	}
}
