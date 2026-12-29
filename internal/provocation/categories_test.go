package provocation

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestCategoryFilters(t *testing.T) {
	for _, tc := range []struct {
		args, subject, category string
		minutes                 int
	}{
		{"curiosidades história 10min", "curiositates", "historia", 10},
		{"filosofia curiosidades", "curiositates", "philosophia", 5},
		{"curiositates matemática difícil", "curiositates", "mathematica", 5},
		{"matematica", "mathematica", "", 5},
		{"curiosidades cultura-geral", "curiositates", "generalis", 5},
		{"cultura-geral", "curiositates", "", 5},
		{"curiosidades", "curiositates", "", 5},
	} {
		f, e := ParseFilter(tc.args)
		if e != nil || f.Discipline != tc.subject || f.Category != tc.category || f.Minutes != tc.minutes {
			t.Fatal(tc, f, e)
		}
	}
	for _, a := range []string{"historia", "curiosidades historia astronomia", "curiosidades logica", "curiosidades sem_categoria", "curiosidades historia 21min"} {
		if _, e := ParseFilter(a); e == nil {
			t.Fatal("accepted", a)
		}
	}
	f, _ := ParseFilter("curiosidades história")
	q := quizQuestion()
	q.Category = "historia"
	if !f.Matches(q) {
		t.Fatal("matching area rejected")
	}
	q.Category = "astronomia"
	if f.Matches(q) {
		t.Fatal("wrong area accepted")
	}
}
func TestCategoryCompanionFile(t *testing.T) {
	files := map[string]string{
		"main.json":             "{\"version\":1,\"questoes\":[{\"id\":\"L\",\"disciplina\":\"logica\",\"dificuldade\":\"elementaris\",\"enunciado\":\"Q\",\"resolucao\":\"A\"}]}",
		"curio.json":            "{\"version\":1,\"questoes\":[{\"id\":\"CUR\",\"disciplina\":\"curiositates\",\"dificuldade\":\"elementaris\",\"enunciado\":\"Q\",\"resolucao\":\"A\"}]}",
		"curio_CATEGORIAS.json": "{\"version\":1,\"categorias\":{\"CUR\":\"astronomia\"}}",
	}
	r := Repository{API: privateBankRepo{files}, Repo: "private", Branch: "main", Path: "main.json", CuriositiesPath: "curio.json"}
	qs, e := r.Load(context.Background())
	if e != nil || len(qs) != 2 || qs[0].Category != "" || qs[1].Category != "astronomia" {
		t.Fatal(qs, e)
	}
	delete(files, "curio_CATEGORIAS.json")
	qs, e = r.Load(context.Background())
	if e != nil || qs[1].Category != "generalis" {
		t.Fatal(qs, e)
	}
	files["curio_CATEGORIAS.json"] = "{\"version\":1,\"categorias\":{\"CUR\":\"bad\"}}"
	if _, e = r.Load(context.Background()); e == nil {
		t.Fatal("invalid map accepted")
	}
	if path := os.Getenv("PRAECO_TEST_CATEGORIES"); path != "" {
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		mapData, e := parseCategories(raw)
		if e != nil {
			t.Fatal(e)
		}
		bank, e := os.ReadFile(os.Getenv("PRAECO_TEST_CURIOSITIES"))
		if e != nil {
			t.Fatal(e)
		}
		qs, e := Parse(bank)
		if e != nil {
			t.Fatal(e)
		}
		for _, q := range qs {
			if mapData[q.ID] == "" {
				t.Fatal("missing category", q.ID)
			}
		}
		if len(qs) != len(mapData) {
			t.Fatal("mapping count mismatch")
		}
		t.Logf("validated %d categorized questions", len(qs))
	}
}
func TestProfileAreasAndMigration(t *testing.T) {
	g, f, _ := fixture(t)
	ctx := context.Background()
	history := quizQuestion()
	history.Category = "historia"
	astronomy := quizQuestion()
	astronomy.ID = "CUR-Y"
	astronomy.Category = "astronomia"
	g.Source = bankFake{history, astronomy}
	g.Start(ctx, "curiosidades historia", []string{"owner"}, "Owner")
	if !strings.Contains(f.sent[0], "Área:* História") {
		t.Fatal(f.sent)
	}
	if ok, e := g.RecordAnswer(ctx, f.ids[0], "C", []string{"member", "alias"}, "Member"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	g.Start(ctx, "curiosidades astronomia", []string{"owner"}, "Owner")
	if ok, e := g.RecordAnswer(ctx, f.ids[len(f.ids)-1], "A", []string{"alias"}, "Member"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	total, areas, e := g.ProfileDetails(ctx, []string{"member"})
	if e != nil || total.Total() != 1 || len(areas) != 1 {
		t.Fatal(total, areas, e)
	}
	g.Solve(ctx, []string{"owner"}, false)
	total, areas, e = g.ProfileDetails(ctx, []string{"alias"})
	if e != nil || total.Total() != 2 || len(areas) != 2 || areas[0].Category != "historia" || areas[0].Correct != 1 || areas[1].Category != "astronomia" || areas[1].Wrong != 1 {
		t.Fatal(total, areas, e)
	}
	// Simulate old schema. Historical results cannot be assigned an invented area.
	if _, e = g.DB.Exec("ALTER TABLE quiz_answers DROP COLUMN category"); e != nil {
		t.Fatal(e)
	}
	if e = g.Init(); e != nil {
		t.Fatal(e)
	}
	total, areas, e = g.ProfileDetails(ctx, []string{"alias"})
	if e != nil || total.Total() != 2 || len(areas) != 1 || areas[0].Category != Unclassified || areas[0].Total() != 2 {
		t.Fatal(total, areas, e)
	}
}
