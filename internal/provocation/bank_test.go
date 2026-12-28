package provocation

import (
	"context"
	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"testing"
)

type privateBankRepo struct{ files map[string]string }

func (r privateBankRepo) RequirePrivate(context.Context, string) error { return nil }
func (r privateBankRepo) GetFile(_ context.Context, _ string, _ string, path string, _ string) (githubapi.File, error) {
	s, ok := r.files[path]
	if !ok {
		return githubapi.File{}, &githubapi.Error{Status: 404}
	}
	return githubapi.File{Content: []byte(s)}, nil
}
func TestCuriositiesRepository(t *testing.T) {
	base := `{"version":1,"questoes":[{"id":"L","disciplina":"logica","dificuldade":"elementaris","enunciado":"Q","resolucao":"A"}]}`
	curio := `{"version":1,"questoes":[{"id":"C","disciplina":"curiositates","dificuldade":"elementaris","enunciado":"Q","resolucao":"A"}]}`
	files := map[string]string{"main.json": base}
	r := Repository{API: privateBankRepo{files}, Repo: "private", Branch: "main", Path: "main.json", CuriositiesPath: "curio.json"}
	qs, e := r.Load(context.Background())
	if e != nil || len(qs) != 1 {
		t.Fatal("missing optional file", qs, e)
	}
	files["curio.json"] = curio
	qs, e = r.Load(context.Background())
	if e != nil || len(qs) != 2 || qs[1].Discipline != "curiositates" {
		t.Fatal(qs, e)
	}
	files["curio.json"] = base
	if _, e = r.Load(context.Background()); e == nil {
		t.Fatal("invalid question from optional bank accepted")
	}
}
