// Package governance reads the private, versioned institutional roster.
package governance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"go.mau.fi/whatsmeow/types"
)

type Member struct {
	Name string   `json:"nome"`
	IDs  []string `json:"whatsapp_ids"`
}
type Roster struct {
	Version        int               `json:"version"`
	Monarch        string            `json:"monarca"`
	Administrators []string          `json:"administradores"`
	Director       string            `json:"diretor"`
	Editorial      []string          `json:"conselho_editorial"`
	Organizers     []string          `json:"organizadores,omitempty"`
	Members        map[string]Member `json:"membros"`
	Decisions      []Decision        `json:"historico_nomeacoes,omitempty"`
}

func Parse(data []byte) (Roster, error) {
	var g Roster
	if json.Unmarshal(data, &g) != nil || g.Version != 1 || g.Members == nil || len(g.Members) > 1000 {
		return Roster{}, errors.New("invalid governance schema")
	}
	owners := map[string]string{}
	for id, m := range g.Members {
		if strings.TrimSpace(id) == "" || len([]rune(m.Name)) > 80 || strings.TrimSpace(m.Name) == "" || strings.ContainsAny(m.Name, "\r\n") {
			return Roster{}, errors.New("invalid governance member")
		}
		for _, raw := range m.IDs {
			j, e := types.ParseJID(raw)
			if e != nil || j.User == "" || j.String() != j.ToNonAD().String() || (j.Server != types.DefaultUserServer && j.Server != types.HiddenUserServer) {
				return Roster{}, errors.New("invalid governance identity")
			}
			if previous, ok := owners[raw]; ok && previous != id {
				return Roster{}, errors.New("ambiguous governance identity")
			}
			owners[raw] = id
		}
	}
	if g.Monarch != "" {
		m, ok := g.Members[g.Monarch]
		if !ok || len(m.IDs) == 0 {
			return Roster{}, errors.New("monarch requires a verified WhatsApp identity")
		}
	}
	for _, role := range [][]string{g.Administrators, g.Editorial, g.Organizers} {
		seen := map[string]bool{}
		for _, id := range role {
			if _, ok := g.Members[id]; !ok || id == "" || seen[id] {
				return Roster{}, errors.New("invalid governance role")
			}
			seen[id] = true
		}
	}
	if g.Director != "" {
		if _, ok := g.Members[g.Director]; !ok {
			return Roster{}, errors.New("invalid director")
		}
	}
	if err := validateDecisions(g.Decisions); err != nil {
		return Roster{}, err
	}
	return g, nil
}

type API interface {
	RequirePrivate(context.Context, string) error
	Head(context.Context, string, string) (string, error)
	GetFile(context.Context, string, string, string, string) (githubapi.File, error)
}
type Store struct {
	API                API
	Repo, Branch, Path string
}

func (s *Store) Read(ctx context.Context, head string) (Roster, error) {
	if err := s.API.RequirePrivate(ctx, s.Repo); err != nil {
		return Roster{}, err
	}
	if head == "" {
		var e error
		head, e = s.API.Head(ctx, s.Repo, s.Branch)
		if e != nil {
			return Roster{}, e
		}
	}
	f, e := s.API.GetFile(ctx, s.Repo, head, s.Path, "")
	if e != nil {
		return Roster{}, e
	}
	return Parse(f.Content)
}
func (g Roster) MonarchIDs() []string { return g.Members[g.Monarch].IDs }
func (g Roster) Display() string { return g.DisplayAt(time.Now(), time.UTC) }

func (g Roster) DisplayAt(now time.Time, loc *time.Location) string {
	display := func(id string) string {
		if m, ok := g.Members[id]; ok {
			return m.Name
		}
		return "Não designado."
	}
	list := func(ids []string, role Role) string {
		if len(ids) == 0 {
			return "Não designados."
		}
		var lines []string
		for _, id := range ids {
			lines = append(lines, "• "+display(id)+g.TermSuffix(role, id, now, loc))
		}
		return strings.Join(lines, "\n")
	}
	return "👑 *Monarcha*\n" + display(g.Monarch) + "\n\n🛡️ *Administratores*\n" + list(g.Administrators, Administrator) + "\n\n📜 *Director*\n" + display(g.Director) + "\n\n🖋️ *Consilium Editoriale*\n" + list(g.Editorial, Editorial) + "\n\n📅 *Organizadores*\n" + list(g.Organizers, Organizer)
}
