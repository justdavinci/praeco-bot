package githubapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitHubPrivateAndAtomicCommit(t *testing.T) {
	var seq []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seq = append(seq, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer fake-token" {
			t.Error("missing auth")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/a/private":
			w.Write([]byte(`{"private":true,"archived":false}`))
		case "GET /repos/a/private/git/commits/parent":
			w.Write([]byte(`{"tree":{"sha":"base"}}`))
		case "POST /repos/a/private/git/trees":
			var p struct {
				Base string `json:"base_tree"`
				Tree []map[string]any
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil || p.Base != "base" || len(p.Tree) != 2 {
				t.Error("expected two files in one tree")
			}
			w.Write([]byte(`{"sha":"tree"}`))
		case "POST /repos/a/private/git/commits":
			var p struct{ Parents []string }
			json.NewDecoder(r.Body).Decode(&p)
			if len(p.Parents) != 1 || p.Parents[0] != "parent" {
				t.Error("wrong parent")
			}
			w.Write([]byte(`{"sha":"newcommit"}`))
		case "PATCH /repos/a/private/git/refs/heads/main":
			var p struct {
				SHA   string
				Force bool
			}
			json.NewDecoder(r.Body).Decode(&p)
			if p.Force || p.SHA != "newcommit" {
				t.Error("unsafe ref update")
			}
			w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := New("fake-token")
	c.base = server.URL
	c.http = server.Client()
	if err := c.RequirePrivate(context.Background(), "a/private"); err != nil {
		t.Fatal(err)
	}
	if err := c.CommitFiles(context.Background(), "a/private", "main", "parent", "test", map[string]string{"ADVERTENCIAS.json": "{}", "ADVERTENCIAS.md": "# mural"}); err != nil {
		t.Fatal(err)
	}
	if len(seq) != 5 {
		t.Fatal(seq)
	}
}
func TestConditionalGet(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == "etag" {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", "etag")
		w.Write([]byte(`{"type":"file","sha":"blob","encoding":"base64","content":"aGVsbG8="}`))
	}))
	defer server.Close()
	c := New("")
	c.base = server.URL
	c.http = server.Client()
	f, err := c.GetFile(context.Background(), "a/b", "main", "ATUALIZACOES.md", "")
	if err != nil || string(f.Content) != "hello" || f.ETag != "etag" {
		t.Fatal(f, err)
	}
	f, err = c.GetFile(context.Background(), "a/b", "main", "ATUALIZACOES.md", f.ETag)
	if err != nil || !f.NotModified {
		t.Fatal(f, err)
	}
}
