package governance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

type publicRepoFake struct {
	files     map[string]string
	writes    int
	public    bool
	conflict  bool
	ambiguous bool
}

func (f *publicRepoFake) RequirePublic(context.Context, string) error {
	if !f.public {
		return errors.New("not public")
	}
	return nil
}
func (f *publicRepoFake) Head(context.Context, string, string) (string, error) {
	return "public-head", nil
}
func (f *publicRepoFake) GetFile(_ context.Context, _, _, path, _ string) (githubapi.File, error) {
	v, ok := f.files[path]
	if !ok {
		return githubapi.File{}, &githubapi.Error{Status: 404}
	}
	return githubapi.File{Content: []byte(v)}, nil
}
func (f *publicRepoFake) CommitFiles(_ context.Context, _, _, _, _ string, files map[string]string) error {
	if f.conflict {
		f.conflict = false
		return &githubapi.Error{Status: 422}
	}
	for k, v := range files {
		f.files[k] = v
	}
	f.writes++
	if f.ambiguous {
		f.ambiguous = false
		return errors.New("response lost")
	}
	return nil
}
func TestPublicProjection(t *testing.T) {
	g := Roster{Version: 1, Monarch: "private-monarch-key", Administrators: []string{"private-admin-key"}, Members: map[string]Member{
		"private-monarch-key": {Name: "Líder", IDs: []string{"123456789012345@lid"}},
		"private-admin-key":   {Name: "Name | <Test>", IDs: []string{"5511999999999@s.whatsapp.net"}},
		"unassigned":          {Name: "Unassigned private member", IDs: []string{"2222222222@lid"}},
	}, Decisions: []Decision{
		{Event: strings.Repeat("a", 64), Action: "nomeacao", Role: Administrator, Monarch: "private-monarch-key", Member: "private-admin-key", At: time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC), MonarchName: "Líder", MemberName: "Name | <Test>"},
		{Event: strings.Repeat("b", 64), Action: "exoneracao", Role: Editorial, Monarch: "private-monarch-key", Member: "unassigned", At: time.Date(2026, 12, 28, 19, 0, 0, 0, time.UTC), MonarchName: "Líder", MemberName: "Former"},
	}}
	a, b := PublicDocuments(g, time.FixedZone("BRT", -3*3600))
	all := a + "\n" + b
	for _, secret := range []string{"123456789012345@lid", "5511999999999@s.whatsapp.net", "private-admin-key", "private-monarch-key", "Unassigned private member", strings.Repeat("a", 64), "@lid"} {
		if strings.Contains(all, secret) {
			t.Fatal("private field leaked")
		}
	}
	for _, want := range []string{"Líder", "Name \\| &lt;Test&gt;", "Nomeação", "Exoneração", "Former", "28/12/2026 15:00 -03:00"} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(a, "Former") {
		t.Fatal("history holder appeared in active hierarchy")
	}
	if publicName("1234567890123@lid") != "Nome institucional reservado" || publicName("+55 (11) 99999-9999") != "Nome institucional reservado" {
		t.Fatal("display-name identifier leaked")
	}
}
func TestPublisherRecoveryAndIdempotency(t *testing.T) {
	ctx := context.Background()
	r := &roleRepo{raw: baseRoster, private: true}
	s := &Store{API: r, Repo: "private", Branch: "main", Path: "GOVERNANCA.json"}
	pub := &publicRepoFake{files: map[string]string{"README.md": "preserve"}, public: true, conflict: true}
	p := &Publisher{Source: s, Public: pub, Repo: "public", Branch: "main", Hierarchy: HierarchyPath, History: HistoryPath, Location: time.UTC}
	if e := p.Sync(ctx); e != nil || pub.writes != 1 {
		t.Fatal("initial sync", e)
	}
	if e := p.Sync(ctx); e != nil || pub.writes != 1 {
		t.Fatal("unchanged projection committed again", e)
	}
	resolver := func(context.Context, Roster) (Member, Member, error) {
		return Member{IDs: []string{"123@lid"}}, Member{Name: "New person", IDs: []string{"789@lid"}}, nil
	}
	if _, e := s.Change(ctx, Change{Appoint: true, Role: Editorial, Event: strings.Repeat("d", 64), At: time.Now()}, resolver); e != nil {
		t.Fatal(e)
	}
	pub.ambiguous = true
	if e := p.Sync(ctx); e == nil || pub.writes != 2 {
		t.Fatal("ambiguous commit not handled", e)
	}
	if e := p.Sync(ctx); e != nil || pub.writes != 2 {
		t.Fatal("retry duplicated commit", e)
	}
	if !strings.Contains(pub.files[HierarchyPath], "New person") || !strings.Contains(pub.files[HistoryPath], "New person") || pub.files["README.md"] != "preserve" {
		t.Fatal("projection not synchronized")
	}
	if _, e := s.Change(ctx, Change{Appoint: false, Role: Editorial, Event: strings.Repeat("e", 64), At: time.Now()}, resolver); e != nil {
		t.Fatal(e)
	}
	if e := p.Sync(ctx); e != nil || strings.Contains(pub.files[HierarchyPath], "New person") || !strings.Contains(pub.files[HistoryPath], "Exoneração") {
		t.Fatal("removal not reflected", e)
	}
	pub.public = false
	pub.files[HierarchyPath] = "stale"
	if e := p.Sync(ctx); e == nil {
		t.Fatal("non-public repository mutation allowed")
	}
	r.private = false
	if e := p.Sync(ctx); e == nil {
		t.Fatal("non-private source accepted")
	}
}
