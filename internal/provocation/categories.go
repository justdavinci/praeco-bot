package provocation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"io"
	"strings"
)

const Unclassified = "sem_categoria"
const GeneralCategory = "generalis"

type Category struct{ ID, Label string }

var categoryList = []Category{
	{"historia", "História"}, {"geographia", "Geografia"}, {"astronomia", "Astronomia"},
	{"scientia", "Ciências naturais"}, {"philosophia", "Filosofia"}, {"artes", "Literatura e artes"},
	{"religio", "Religião"}, {"linguae", "Línguas e etimologia"}, {"mathematica", "Matemática"}, {"generalis", "Cultura geral"},
}

func CategoryLabel(id string) string {
	if id == Unclassified {
		return "Sem categoria (histórico)"
	}
	for _, c := range categoryList {
		if c.ID == id {
			return c.Label
		}
	}
	return ""
}
func ParseCategory(input string) string {
	s := normalize(strings.TrimSpace(input))
	switch s {
	case "geografia":
		s = "geographia"
	case "ciencia", "ciencias", "ciencias-naturais", "ciencias_naturais":
		s = "scientia"
	case "filosofia":
		s = "philosophia"
	case "literatura", "poetica", "arte":
		s = "artes"
	case "religiao", "teologia":
		s = "religio"
	case "linguas", "latim", "etimologia", "lingua":
		s = "linguae"
	case "matematica":
		s = "mathematica"
	case "geral", "cultura-geral", "cultura_geral":
		s = "generalis"
	}
	if s != Unclassified && CategoryLabel(s) != "" {
		return s
	}
	return ""
}
func CategoryHelp() string {
	var lines []string
	for _, c := range categoryList {
		lines = append(lines, "• "+c.ID+" — "+c.Label)
	}
	return strings.Join(lines, "\n")
}
func CurHelp() string {
	return "⚔️ *CURIOSITATES*\n\n!$cur [área] [dificuldade] [tempo]\n\n" + CategoryHelp() + "\n\nDificuldades: elementaris, intermedius, provectus. Prazo: 1–20 minutos (padrão 5).\nExemplos: !$cur historia; !$cur astronomia 10min; !$cur 3min.\n\nCite a pergunta e responda A–E. Acertos: +100 pts e bônus de pódio; erros: -40 pts; abstenção: 0 pts. !scur (ou !$solutio) revela; !$persona mostra o desempenho. !$cur ranking [área] mostra a classificação."
}
func (q Question) CuriosityCategory() string {
	if q.Discipline != "curiositates" {
		return ""
	}
	if q.Category != "" && ParseCategory(q.Category) == q.Category {
		return q.Category
	}
	return GeneralCategory
}

// Metadata is separate, so older strict bank decoders remain compatible.
func CategoryPath(bankPath string) string {
	return strings.TrimSuffix(bankPath, ".json") + "_CATEGORIAS.json"
}

type categoryFile struct {
	Version    int               `json:"version"`
	Categories map[string]string `json:"categorias"`
}

func parseCategories(data []byte) (map[string]string, error) {
	if len(data) > 1<<20 {
		return nil, errors.New("category mapping too large")
	}
	var f categoryFile
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("unexpected category mapping data")
	}
	if f.Version != 1 || f.Categories == nil || len(f.Categories) > 5000 {
		return nil, errors.New("invalid category mapping")
	}
	for id, c := range f.Categories {
		if !idRE.MatchString(id) || c == "" || ParseCategory(c) != c {
			return nil, fmt.Errorf("invalid category for question %q", id)
		}
	}
	return f.Categories, nil
}
func (r Repository) applyCategories(ctx context.Context, bankPath string, questions []Question) ([]Question, error) {
	var hasCuriosity bool
	for _, q := range questions {
		if q.Discipline == "curiositates" {
			hasCuriosity = true
			break
		}
	}
	if !hasCuriosity {
		return questions, nil
	}
	f, err := r.API.GetFile(ctx, r.Repo, r.Branch, CategoryPath(bankPath), "")
	var cats map[string]string
	if err == nil {
		cats, err = parseCategories(f.Content)
		if err != nil {
			return nil, err
		}
	} else if !githubapi.IsStatus(err, 404) {
		return nil, err
	}
	for i := range questions {
		q := &questions[i]
		if q.Discipline != "curiositates" {
			continue
		}
		if c, ok := cats[q.ID]; ok {
			q.Category = c
		} else {
			q.Category = q.CuriosityCategory()
		}
	}
	return questions, nil
}
