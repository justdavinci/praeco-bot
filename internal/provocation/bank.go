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
	"strconv"
	"strings"
	"unicode/utf8"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

type Question struct {
	ID         string `json:"id"`
	Discipline string `json:"disciplina"`
	Difficulty string `json:"dificuldade"`
	Category   string `json:"categoria,omitempty"`
	Prompt     string `json:"enunciado"`
	Answer     string `json:"resolucao"`
	Source     string `json:"fonte,omitempty"`
}
type file struct {
	Version   int        `json:"version"`
	Questions []Question `json:"questoes"`
}

var disciplines = map[string]string{
	"grammatica":   "Gramática latina",
	"logica":       "Lógica",
	"rhetorica":    "Retórica",
	"philosophia":  "Filosofia",
	"poetica":      "Poética e literatura",
	"mathematica":  "Matemática",
	"curiositates": "Curiosidades e cultura geral",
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
		if q.Category != "" && (q.Discipline != "curiositates" || ParseCategory(q.Category) != q.Category) {
			return nil, fmt.Errorf("invalid question category %q", q.ID)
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
	CuriositiesPath    string
}

func (r Repository) Load(ctx context.Context) ([]Question, error) {
	if e := r.API.RequirePrivate(ctx, r.Repo); e != nil {
		return nil, e
	}
	f, e := r.API.GetFile(ctx, r.Repo, r.Branch, r.Path, "")
	if e != nil {
		return nil, e
	}
	questions, e := Parse(f.Content)
	if e != nil {
		return nil, e
	}
	if r.CuriositiesPath == "" || r.CuriositiesPath == r.Path {
		return r.applyCategories(ctx, r.Path, questions)
	}
	extra, e := r.API.GetFile(ctx, r.Repo, r.Branch, r.CuriositiesPath, "")
	// An optional bank may not exist in other installations. The original bank
	// remains usable with the previous version of Praeco during an upgrade.
	if githubapi.IsStatus(e, 404) {
		return r.applyCategories(ctx, r.Path, questions)
	}
	if e != nil {
		return nil, e
	}
	curiosities, e := Parse(extra.Content)
	if e != nil {
		return nil, e
	}
	ids := map[string]bool{}
	for _, q := range questions {
		ids[q.ID] = true
	}
	for _, q := range curiosities {
		if q.Discipline != "curiositates" || ids[q.ID] {
			return nil, fmt.Errorf("invalid or duplicate curiosity ID %q", q.ID)
		}
		ids[q.ID] = true
	}
	questions, e = r.applyCategories(ctx, r.Path, questions)
	if e != nil {
		return nil, e
	}
	curiosities, e = r.applyCategories(ctx, r.CuriositiesPath, curiosities)
	if e != nil {
		return nil, e
	}
	return append(questions, curiosities...), nil
}

const (
	DefaultMinutes = 5
	MaxMinutes     = 20
)

var ErrDuration = errors.New("challenge duration must be a whole number of minutes between 1 and 20")
var minutesRE = regexp.MustCompile(`^([0-9]+)(m|min|minuto|minutos)?$`)

type Filter struct {
	Discipline, Difficulty, Category string
	Minutes                          int
}

func (f Filter) Matches(q Question) bool {
	return (f.Discipline == "" || f.Discipline == q.Discipline) && (f.Difficulty == "" || f.Difficulty == q.Difficulty) && (f.Category == "" || f.Category == q.CuriosityCategory())
}

const Help = "⚔️ *PROVOCATIO — modalidades*\n\nDisciplinas: grammatica (ou latinitas), logica, rhetorica, philosophia, poetica, mathematica, curiositates (ou curiosidades).\nDificuldades: elementaris (fácil), intermedius (médio), provectus (difícil).\nPrazo: de 1 a 20 minutos; padrão de 5 minutos.\n\nExemplos:\n!$provocatio\n!$provocatio logica\n!$provocatio provectus\n!$provocatio grammatica intermedius 15min\n!$provocatio curiosidades 20min\n!$cur [área] [dificuldade] [tempo] — atalho para curiosidades; !$cur ajuda lista áreas.\n\n!$solutio ou !$resolutio — revelar (solicitante, administrador ou Monarca). !scur encerra exclusivamente as curiosidades.\nEm curiosidades de múltipla escolha, cite a mensagem e envie apenas A, B, C, D ou E. Confira seu desempenho com !$persona.\n!$provocatio-status — consultar o desafio atual."

func normalize(s string) string {
	return strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c").Replace(strings.ToLower(s))
}
func ParseFilter(args string) (Filter, error) {
	f := Filter{Minutes: DefaultMinutes}
	fields := strings.Fields(normalize(args))
	hasMinutes := false
	isCuriosity, explicitCuriosity := false, false
	for _, a := range fields {
		switch a {
		case "curiositates", "curiosidade", "curiosidades", "curiositas":
			isCuriosity, explicitCuriosity = true, true
		case "cultura-geral":
			isCuriosity = true
		}
	}
	for i := 0; i < len(fields); i++ {
		a := fields[i]
		if m := minutesRE.FindStringSubmatch(a); m != nil {
			n, e := strconv.Atoi(m[1])
			if e != nil || n < 1 || n > MaxMinutes || hasMinutes {
				return Filter{}, ErrDuration
			}
			if m[2] == "" && i+1 < len(fields) {
				switch fields[i+1] {
				case "m", "min", "minuto", "minutos":
					i++
				}
			}
			f.Minutes = n
			hasMinutes = true
			continue
		}
		if isCuriosity && (a != "cultura-geral" || explicitCuriosity) {
			if category := ParseCategory(a); category != "" {
				if f.Category != "" {
					return Filter{}, errors.New("repeated curiosity category")
				}
				f.Category = category
				continue
			}
		}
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
		case "curiositates", "curiosidade", "curiosidades", "curiositas", "cultura-geral":
			a = "curiositates"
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
