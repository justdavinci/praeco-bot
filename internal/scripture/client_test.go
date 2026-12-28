package scripture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBookAndReferenceAliases(t *testing.T) {
	cases := []struct {
		input, code          string
		chapter, first, last int
	}{
		{"jo 3,16", "JHN", 3, 16, 16},
		{"JO 3,16", "JHN", 3, 16, 16},
		{"João 3:16", "JHN", 3, 16, 16},
		{"SÃO JOÃO 3, 16-18", "JHN", 3, 16, 18},
		{"JÓ 1,1", "JOB", 1, 1, 1},
		{"Job 1:1", "JOB", 1, 1, 1},
		{"1 CORÍNTIOS 13,4", "1CO", 13, 4, 4},
		{"1 Cor 13,4–7", "1CO", 13, 4, 7},
		{"1JO 4,8", "1JN", 4, 8, 8},
		{"2 João 1,1", "2JN", 1, 1, 1},
		{"Tb 12,6", "TOB", 12, 6, 6},
		{"Dn 14,1", "DAG", 14, 1, 1},
		{"Est 16,1", "ESG", 16, 1, 1},
	}
	for _, c := range cases {
		r, e := Parse(c.input)
		if e != nil || r.Book.Code != c.code || r.Chapter != c.chapter || r.First != c.first || r.Last != c.last {
			t.Fatalf("%q => %+v, %v", c.input, r, e)
		}
	}
	for _, input := range []string{"", "nope 1,1", "Jo 22,1", "Jo 3,0", "Jo 3,20-16", "Jo 3,1-15", "Jo 3", "Jo 3 16", "../../../ 1,1", "Jd 2,1"} {
		if _, e := Parse(input); !errors.Is(e, ErrReference) {
			t.Fatalf("invalid reference accepted: %q", input)
		}
	}
	if len(Books()) != 73 {
		t.Fatalf("book count=%d", len(Books()))
	}
	// Every abbreviation printed by the guide must also resolve to that book.
	for _, book := range Books() {
		parsed, e := Parse(book.Abbrev + " 1,1")
		if e != nil || parsed.Book.Code != book.Code {
			t.Fatalf("broken guide alias %s", book.Abbrev)
		}
	}
	guide := strings.Join(Guide(), "\n")
	for _, expected := range []string{"ANTIGO TESTAMENTO", "NOVO TESTAMENTO", "!$verbum Jo 3,16", "Macabeus", "Sabedoria", "Jó/Job", "Vulgata"} {
		if !strings.Contains(guide, expected) {
			t.Fatalf("guide missing %s", expected)
		}
	}
}

func TestFetchAndCache(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/JHN/3.json" {
			t.Errorf("unexpected API path: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(chapter{Work: Edition, Book: "JHN", Chapter: 3, Verses: []Verse{{16, "Texto de teste."}, {17, "Outro texto."}, {18, ""}}})
	}))
	defer srv.Close()
	c := &Client{base: srv.URL, http: srv.Client(), cache: map[string]cachedChapter{}}
	ref, _ := Parse("Jo 3,16-17")
	vs, e := c.Fetch(context.Background(), ref)
	if e != nil || len(vs) != 2 || vs[0].Number != 16 || vs[1].Number != 17 {
		t.Fatal("fetch failed", e)
	}
	ref, _ = Parse("JO 3,17")
	if _, e = c.Fetch(context.Background(), ref); e != nil || hits != 1 {
		t.Fatal("cache failed", e)
	}
	ref, _ = Parse("Jo 3,99")
	if _, e = c.Fetch(context.Background(), ref); !errors.Is(e, ErrNotFound) {
		t.Fatal("missing verse accepted", e)
	}
	ref, _ = Parse("Jo 3,18")
	if _, e = c.Fetch(context.Background(), ref); !errors.Is(e, ErrMerged) {
		t.Fatal("empty merged verse not handled", e)
	}
}
func TestUpstreamErrors(t *testing.T) {
	for _, test := range []struct {
		status int
		body   string
		want   error
	}{
		{404, "", ErrNotFound},
		{503, "", ErrUnavailable},
		{200, "not json", ErrUnavailable},
		{200, `{"work":"wrong","book":"JHN","chapter":3,"verses":[{"n":16,"text":"wrong"}]}`, ErrUnavailable},
		{200, `{"work":"pt-figueiredo-1791","book":"JHN","chapter":3,"verses":[{"n":16,"text":"a"},{"n":16,"text":"b"}]}`, ErrUnavailable},
	} {
		t.Run(fmt.Sprintf("%d-%s", test.status, test.body), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(test.status); fmt.Fprint(w, test.body) }))
			defer srv.Close()
			c := &Client{base: srv.URL, http: srv.Client(), cache: map[string]cachedChapter{}}
			ref, _ := Parse("Jo 3,16")
			if _, e := c.Fetch(context.Background(), ref); !errors.Is(e, test.want) {
				t.Fatalf("got %v want %v", e, test.want)
			}
		})
	}
}
