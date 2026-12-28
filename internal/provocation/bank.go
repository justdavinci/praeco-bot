// Package provocation implements an on-demand, persistent group challenge.
package provocation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

type Question struct {
	ID         string `json:"id"`
	Discipline string `json:"disciplina"`
	Difficulty string `json:"dificuldade"`
	Prompt     string `json:"enunciado"`
	Answer     string `json:"resolucao"`
	Source     string `json:"fonte,omitempty"`
}
type file struct {
	Version   int        `json:"version"`
	Questions []Question `json:"questoes"`
}

var disciplines = map[string]string{
	"grammatica":  "Gramática latina",
	"logica":      "Lógica",
	"rhetorica":   "Retórica",
	"philosophia": "Filosofia",
	"poetica":     "Poética e literatura",
	"mathematica": "Matemática",
}
var difficulties = map[string]string{
	"elementaris": "Elementaris — fácil",
	"intermedius": "Intermedius — intermediário",
	"provectus":   "Provectus — avançado",
}

func (q Question) DisciplineLabel() string { return disciplines[q.Discipline] }
func (q Question) DifficultyLabel() string { return difficulties[q.Difficulty] }

var idRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,79}$`)

func Parse(data []byte) ([]Question, error) {
	if len(data) > 2<<20 {
		return nil, errors.New("question bank too large")
	}
	var b file
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&b); e != nil {
		return nil, fmt.Errorf("invalid bank JSON: %w", e)
	}
	if e := dec.Decode(new(any)); e != io.EOF {
		return nil, errors.New("unexpected data after question bank")
	}
	if b.Version != 1 || len(b.Questions) == 0 || len(b.Questions) > 5000 {
		return nil, errors.New("invalid question bank version or size")
	}
	seen := map[string]bool{}
	for _, q := range b.Questions {
		if !idRE.MatchString(q.ID) || seen[q.ID] || disciplines[q.Discipline] == "" || difficulties[q.Difficulty] == "" ||
			strings.TrimSpace(q.Prompt) == "" || strings.TrimSpace(q.Answer) == "" || utf8.RuneCountInString(q.Prompt) > 1400 || utf8.RuneCountInString(q.Answer) > 1800 || utf8.RuneCountInString(q.Source) > 500 {
			return nil, fmt.Errorf("invalid or duplicate question ID %q", q.ID)
		}
		seen[q.ID] = true
	}
	return b.Questions, nil
}

type Source interface {
	Load(context.Context) ([]Question, error)
}
type RepoAPI interface {
	RequirePrivate(context.Context, string) error
	GetFile(context.Context, string, string, string, string) (githubapi.File, error)
}
type Repository struct {
	API                RepoAPI
	Repo, Branch, Path string
}

func (r Repository) Load(ctx context.Context) ([]Question, error) {
	if e := r.API.RequirePrivate(ctx, r.Repo); e != nil {
		return nil, e
	}
	f, e := r.API.GetFile(ctx, r.Repo, r.Branch, r.Path, "")
	if e != nil {
		return nil, e
	}
	return Parse(f.Content)
}

type Filter struct{ Discipline, Difficulty string }

func (f Filter) Matches(q Question) bool {
	return (f.Discipline == "" || f.Discipline == q.Discipline) && (f.Difficulty == "" || f.Difficulty == q.Difficulty)
}

const Help = "⚔️ *PROVOCATIO — modalidades*\n\nDisciplinas: grammatica (ou latinitas), logica, rhetorica, philosophia, poetica, mathematica.\nDificuldades: elementaris (fácil), intermedius (médio), provectus (difícil).\n\nExemplos:\n!$provocatio\n!$provocatio logica\n!$provocatio provectus\n!$provocatio grammatica intermedius\n\n!$solutio — revelar (solicitante, administrador ou Monarca).\n!$provocatio-status — consultar o desafio atual.\nPrazo: 5 minutos."

func normalize(s string) string {
	return strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c").Replace(strings.ToLower(s))
}
func ParseFilter(args string) (Filter, error) {
	var f Filter
	for _, a := range strings.Fields(normalize(args)) {
		switch a {
		case "grammatica", "gramatica", "latinitas", "latim", "latina":
			a = "grammatica"
		case "logica":
			a = "logica"
		case "rhetorica", "retorica":
			a = "rhetorica"
		case "philosophia", "filosofia":
			a = "philosophia"
		case "poetica", "literatura":
			a = "poetica"
		case "mathematica", "matematica":
			a = "mathematica"
		case "elementaris", "facil", "iniciante", "basico":
			a = "elementaris"
		case "intermedius", "medio", "intermediario":
			a = "intermedius"
		case "provectus", "dificil", "avancado":
			a = "provectus"
		}
		if disciplines[a] != "" && f.Discipline == "" {
			f.Discipline = a
		} else if difficulties[a] != "" && f.Difficulty == "" {
			f.Difficulty = a
		} else {
			return Filter{}, errors.New("invalid or repeated modality")
		}
	}
	return f, nil
}
