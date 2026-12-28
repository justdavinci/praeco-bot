package updates

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestParseAndLinks(t *testing.T) {
	md := "# Updates\n\n## 28 de dezembro de 2026\n\n### New statute\n<!-- praeco:id=statute -->\nSee [Statute](ESTATUTO.md).\n\n```md\n### Not an update\n```\n## 27 de dezembro de 2026\n### Previous\nOlder\n"
	e, err := Parse(md)
	if err != nil {
		t.Fatal(err)
	}
	if len(e) != 2 || e[0].Key != "statute" || e[0].Date != "28 de dezembro de 2026" {
		t.Fatalf("bad parse: %+v", e)
	}
	msg := Render("Test", SourceURL("owner/repo", "main", "ATUALIZACOES.md"), e[0], false)
	if !strings.Contains(msg[0], "https://github.com/owner/repo/blob/main/ESTATUTO.md") {
		t.Fatalf("relative URL not resolved: %s", msg[0])
	}
	if _, err := Parse("## 2026-12-28\n### Same\na\n### Same\nb"); err == nil {
		t.Fatal("duplicate heading accepted")
	}
}
func TestPersistentBaselineOutboxAndEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite3", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		return db
	}
	db := open()
	s, err := NewState(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	n := 0
	newID := func() string { n++; return fmt.Sprintf("id%d", n) }
	old := Entry{Key: "old", Title: "Old", Body: "previous"}
	ingest := func(es []Entry, edits bool) {
		if err := s.Ingest(ctx, "scope", "Bot", "https://example.test/updates.md", es, false, edits, newID); err != nil {
			t.Fatal(err)
		}
	}
	ingest([]Entry{old}, false)
	if _, ok, err := s.Next(ctx, "scope"); ok || err != nil {
		t.Fatal("initial history was queued")
	}
	newer := Entry{Key: "new", Title: "New", Body: "hello"}
	ingest([]Entry{newer, old}, false)
	ingest([]Entry{newer, old}, false)
	p, ok, err := s.Next(ctx, "scope")
	if err != nil || !ok || !strings.Contains(p.Text, "hello") {
		t.Fatalf("pending: %+v %v", p, err)
	}
	db.Close()
	db = open()
	defer db.Close()
	s, err = NewState(db)
	if err != nil {
		t.Fatal(err)
	}
	q, ok, err := s.Next(ctx, "scope")
	if err != nil || !ok || q.ID != p.ID {
		t.Fatal("outbox was not persistent")
	}
	if err = s.Ack(ctx, "scope", q.Seq); err != nil {
		t.Fatal(err)
	}
	ingest([]Entry{newer, old}, false)
	if _, ok, err = s.Next(ctx, "scope"); ok || err != nil {
		t.Fatal("duplicate announcement queued")
	}
	newer.Body = "corrected"
	ingest([]Entry{newer, old}, true)
	if p, ok, err = s.Next(ctx, "scope"); err != nil || !ok || !strings.Contains(p.Text, "ATUALIZAÇÃO DE COMUNICADO") {
		t.Fatal("edit notification absent")
	}
}
