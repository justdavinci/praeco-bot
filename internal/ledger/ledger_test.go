package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

type fakeRepo struct {
	data      []byte
	md        string
	private   bool
	commits   int
	conflict  bool
	ambiguous bool
}

func (f *fakeRepo) RequirePrivate(context.Context, string) error {
	if !f.private {
		return errors.New("public")
	}
	return nil
}
func (f *fakeRepo) Head(context.Context, string, string) (string, error) { return "head", nil }
func (f *fakeRepo) GetFile(context.Context, string, string, string, string) (githubapi.File, error) {
	if f.data == nil {
		return githubapi.File{}, &githubapi.Error{Status: 404}
	}
	return githubapi.File{Content: f.data}, nil
}
func (f *fakeRepo) CommitFiles(_ context.Context, _, _, _, _ string, files map[string]string) error {
	if f.conflict {
		f.conflict = false
		return &githubapi.Error{Status: 422}
	}
	f.commits++
	f.data = []byte(files[JSONPath])
	f.md = files[MarkdownPath]
	if f.ambiguous {
		f.ambiguous = false
		return errors.New("connection interrupted")
	}
	return nil
}
func TestWarningsRevocationsAndDedup(t *testing.T) {
	ctx := context.Background()
	f := &fakeRepo{private: true, conflict: true}
	s := New(f, "owner/private", "main")
	target := NewMember([]string{"phone@s.whatsapp.net"}, "Member")
	by := NewMember([]string{"admin@s.whatsapp.net"}, "Admin")
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	event := Fingerprint("event-1")
	r, err := s.Warn(ctx, target, by, "violação", event, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.ActiveCount != 1 || r.Duplicate || f.commits != 1 {
		t.Fatalf("unexpected result: %+v", r)
	}
	id := r.Warning.ID
	r, err = s.Warn(ctx, target, by, "violação", event, now, 1)
	if err != nil || !r.Duplicate || f.commits != 1 {
		t.Fatal("duplicate event changed ledger")
	}
	// A participant appearing in a LID-addressed group matches old PN records via aliases.
	withLID := NewMember([]string{"phone@s.whatsapp.net", "lid@lid"}, "Member")
	_, err = s.Warn(ctx, withLID, by, "second", Fingerprint("event-2"), now, 1)
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("expected limit, got %v", err)
	}
	f.ambiguous = true
	r, err = s.Revoke(ctx, id, by, "corrected", Fingerprint("revoke"), now.Add(time.Hour))
	if err != nil || r.ActiveCount != 0 {
		t.Fatalf("revoke failed: %+v %v", r, err)
	}
	if strings.Contains(f.md, id) {
		t.Fatal("revoked warning remains on active mural")
	}
	var l Ledger
	if err = json.Unmarshal(f.data, &l); err != nil {
		t.Fatal(err)
	}
	if len(l.Warnings) != 1 || l.Warnings[0].Revoked == nil {
		t.Fatal("history lost")
	}
	if strings.Contains(string(f.data), "phone@s.whatsapp.net") {
		t.Fatal("raw JID leaked into ledger")
	}
	_, err = s.Revoke(ctx, id, by, "again", Fingerprint("revoke2"), now)
	if !errors.Is(err, ErrRevoked) {
		t.Fatalf("expected already revoked error: %v", err)
	}
}
func TestPrivateAndCorruptLedgerFailClosed(t *testing.T) {
	ctx := context.Background()
	f := &fakeRepo{}
	s := New(f, "owner/public", "main")
	member := NewMember([]string{"jid@lid"}, "Member")
	if _, err := s.Warn(ctx, member, member, "reason", Fingerprint("event"), time.Now(), 3); err == nil || f.commits != 0 {
		t.Fatal("public repository write allowed")
	}
	f.private = true
	f.data = []byte("corrupt")
	if _, err := s.Warn(ctx, member, member, "reason", Fingerprint("event"), time.Now(), 3); err == nil || f.commits != 0 {
		t.Fatal("corrupt ledger was overwritten")
	}
}

func TestGuardRecheckedAfterConflict(t *testing.T) {
	f := &fakeRepo{private: true, conflict: true}
	s := New(f, "private", "main")
	calls := 0
	s.Protect = func(_ context.Context, _ string, _ Member) error {
		calls++
		if calls > 1 {
			return ErrProtected
		}
		return nil
	}
	m := NewMember([]string{"x@lid"}, "X")
	_, e := s.Warn(context.Background(), m, m, "reason", Fingerprint("new"), time.Now(), 3)
	if !errors.Is(e, ErrProtected) || calls != 2 || f.commits != 0 {
		t.Fatal("governance was not rechecked at new base")
	}
}
