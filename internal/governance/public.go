// Public projection: never serialize a private roster or a decision directly.
package governance

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

const HierarchyPath = "HIERARQUIA.md"
const HistoryPath = "HISTORICO_NOMEACOES.md"
const generatedNote = "> Documento gerado automaticamente a partir da governança institucional. Não editar diretamente.\n\n"

var jidLike = regexp.MustCompile(`(?i)@(?:lid|s\.whatsapp\.net|g\.us)\b`)
var phoneLike = regexp.MustCompile(`(?:[0-9][ +().-]*){8,}`)

func publicName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || jidLike.MatchString(name) || phoneLike.MatchString(name) {
		return "Nome institucional reservado"
	}
	// Prevent display names from injecting Markdown, HTML, mentions or a table cell.
	name = strings.NewReplacer("\\", "\\\\", "|", "\\|", "*", "\\*", "_", "\\_", "`", "\\`", "~", "\\~", "[", "\\[", "]", "\\]", "#", "\\#", "!", "\\!", "@", "@").Replace(name)
	return strings.ReplaceAll(html.EscapeString(name), "@", "&#64;")
}

func PublicDocuments(g Roster, loc *time.Location) (hierarchy, history string) {
	return PublicDocumentsAt(g, loc, time.Now())
}

func PublicDocumentsAt(g Roster, loc *time.Location, now time.Time) (hierarchy, history string) {
	if loc == nil {
		loc = time.UTC
	}
	var a, b strings.Builder
	a.WriteString("# Hierarquia institucional\n\n" + generatedNote)
	role := func(label string, ids []string, kind Role) {
		a.WriteString("## " + label + "\n\n")
		if len(ids) == 0 {
			a.WriteString("Não designado.\n\n")
			return
		}
		for _, id := range ids {
			if m, ok := g.Members[id]; ok {
				a.WriteString("- " + publicName(m.Name) + g.TermSuffix(kind, id, now, loc) + "\n")
			}
		}
		a.WriteString("\n")
	}
	singleton := func(id string) []string {
		if id == "" {
			return nil
		}
		return []string{id}
	}
	role("Monarca", singleton(g.Monarch), "")
	role("Administração", g.Administrators, Administrator)
	role("Direção", singleton(g.Director), Director)
	role("Conselho Editorial", g.Editorial, Editorial)
	role("Organizadores", g.Organizers, Organizer)
	b.WriteString("# Histórico de nomeações e exonerações\n\n" + generatedNote)
	b.WriteString("Registro dos atos de nomeação, formalização, renovação e exoneração efetuados pelo Monarca, em ordem de registro. Vigências anteriores não documentadas não são inferidas.\n\n")
	b.WriteString("| Data e hora | Ato | Cargo | Titular | Monarca | Início da vigência | Término da vigência |\n|---|---|---|---|---|---|---|\n")
	if len(g.Decisions) == 0 {
		b.WriteString("| — | Nenhum ato registrado. | — | — | — | — | — |\n")
	}
	for _, d := range g.Decisions {
		action := "Nomeação"
		switch d.Action {
		case "exoneracao":
			action = "Exoneração"
		case "formalizacao":
			action = "Formalização"
		case "renovacao":
			action = "Renovação"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", d.At.In(loc).Format("02/01/2006 15:04 -07:00"), action, d.Role.Label(), publicName(d.MemberName), publicName(d.MonarchName), FormatTermDate(d.TermStart), FormatTermDate(d.TermEnd))
	}
	return a.String(), b.String()
}

type PublicAPI interface {
	RequirePublic(context.Context, string) error
	Head(context.Context, string, string) (string, error)
	GetFile(context.Context, string, string, string, string) (githubapi.File, error)
	CommitFiles(context.Context, string, string, string, string, map[string]string) error
}
type Publisher struct {
	Source                           *Store
	Public                           PublicAPI
	Repo, Branch, Hierarchy, History string
	Location                         *time.Location
	Interval                         time.Duration
	Logf                             func(string, ...any)
	Wake                             chan struct{}
}

func (p *Publisher) Notify() {
	select {
	case p.Wake <- struct{}{}:
	default:
	}
}

// Sync uses the private snapshot as canonical; the two public files are
// updated in one non-forced Git commit. No private file is ever copied.
func (p *Publisher) Sync(ctx context.Context) error {
	if p.Source == nil || p.Public == nil || strings.EqualFold(p.Source.Repo, p.Repo) || p.Hierarchy == "" || p.History == "" || p.Hierarchy == p.History {
		return errors.New("invalid public governance destination")
	}
	for i := 0; i < 4; i++ {
		g, e := p.Source.Read(ctx, "")
		if e != nil {
			return e
		}
		a, b := PublicDocuments(g, p.Location)
		if len(a) > 900*1024 || len(b) > 900*1024 {
			return errors.New("public governance document exceeds size limit")
		}
		head, e := p.Public.Head(ctx, p.Repo, p.Branch)
		if e != nil {
			return e
		}
		expected := map[string]string{p.Hierarchy: a, p.History: b}
		changed := false
		for path, value := range expected {
			f, e := p.Public.GetFile(ctx, p.Repo, head, path, "")
			if githubapi.IsStatus(e, 404) {
				changed = true
				continue
			}
			if e != nil {
				return e
			}
			if string(f.Content) != value {
				changed = true
			}
		}
		if !changed {
			return nil
		}
		if e = p.Public.RequirePublic(ctx, p.Repo); e != nil {
			return e
		}
		e = p.Public.CommitFiles(ctx, p.Repo, p.Branch, head, "docs(governance): synchronize public hierarchy and appointments", expected)
		if e == nil {
			return nil
		}
		if !githubapi.IsConflict(e) {
			return e
		} // a later pass observes an ambiguous successful write
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(i+1) * 200 * time.Millisecond):
		}
	}
	return errors.New("public branch changed repeatedly; synchronization will retry")
}
func (p *Publisher) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		syncCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		e := p.Sync(syncCtx)
		cancel()
		if e != nil && ctx.Err() == nil && p.Logf != nil {
			p.Logf("public governance synchronization failed; will retry: %v", e)
		}
		delay := time.NewTimer(max(30*time.Second, p.Interval))
		select {
		case <-ctx.Done():
			delay.Stop()
			return
		case <-p.Wake:
			delay.Stop()
		case <-delay.C:
		}
	}
}
