package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

const JSONPath = "ADVERTENCIAS.json"
const MarkdownPath = "ADVERTENCIAS.md"

var ErrLimit = errors.New("limite de advertências vigentes atingido")
var ErrNotFound = errors.New("advertência não encontrada")
var ErrRevoked = errors.New("advertência já revogada")
var ErrProtected = errors.New("membro protegido pelo estatuto")
var ErrGovernance = errors.New("governança não verificável")

type Member struct {
	Aliases []string `json:"aliases"`
	Name    string   `json:"name"`
}
type Revocation struct {
	At     time.Time `json:"at"`
	By     Member    `json:"by"`
	Reason string    `json:"reason,omitempty"`
	Event  string    `json:"event"`
}
type Warning struct {
	ID      string      `json:"id"`
	Target  Member      `json:"target"`
	By      Member      `json:"by"`
	Reason  string      `json:"reason"`
	At      time.Time   `json:"at"`
	Event   string      `json:"event"`
	Revoked *Revocation `json:"revoked,omitempty"`
}
type Ledger struct {
	Version  int       `json:"version"`
	Warnings []Warning `json:"warnings"`
}
type Repository interface {
	RequirePrivate(context.Context, string) error
	Head(context.Context, string, string) (string, error)
	GetFile(context.Context, string, string, string, string) (githubapi.File, error)
	CommitFiles(context.Context, string, string, string, string, map[string]string) error
}
type Store struct {
	repo         Repository
	name, branch string
	mu           sync.Mutex
	// Protect checks the governance at the exact base of a warning commit.
	Protect func(context.Context, string, Member) error
}

func New(repo Repository, name, branch string) *Store {
	return &Store{repo: repo, name: name, branch: branch}
}

func Fingerprint(s string) string { d := sha256.Sum256([]byte(s)); return hex.EncodeToString(d[:]) }

func NewMember(jids []string, name string) Member {
	set := map[string]bool{}
	a := make([]string, 0, len(jids))
	for _, j := range jids {
		if j != "" {
			h := Fingerprint(j)
			if !set[h] {
				a = append(a, h)
				set[h] = true
			}
		}
	}
	sort.Strings(a)
	name = Clean(name, 80)
	if name == "" {
		name = "Membro"
		if len(a) > 0 {
			name += " " + strings.ToUpper(a[0][:6])
		}
	}
	return Member{Aliases: a, Name: name}
}
func Clean(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	// Drop control characters without letting user text forge bot headings.
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}
func Same(a, b Member) bool {
	for _, x := range a.Aliases {
		for _, y := range b.Aliases {
			if x == y {
				return true
			}
		}
	}
	return false
}
func (l Ledger) Expand(m Member) Member {
	seen := map[string]bool{}
	for _, x := range m.Aliases {
		seen[x] = true
	}
	changed := true
	for changed {
		changed = false
		for _, w := range l.Warnings {
			match := false
			for _, x := range w.Target.Aliases {
				if seen[x] {
					match = true
					break
				}
			}
			if match {
				for _, x := range w.Target.Aliases {
					if !seen[x] {
						seen[x] = true
						changed = true
					}
				}
			}
		}
	}
	m.Aliases = nil
	for x := range seen {
		m.Aliases = append(m.Aliases, x)
	}
	sort.Strings(m.Aliases)
	return m
}
func (l Ledger) Active(m Member) []Warning {
	m = l.Expand(m)
	var out []Warning
	for _, w := range l.Warnings {
		if w.Revoked == nil && Same(m, w.Target) {
			out = append(out, w)
		}
	}
	return out
}

var idRE = regexp.MustCompile(`^M-[0-9A-F]{16}$`)
var hashRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validMember(m Member) bool {
	if len(m.Aliases) == 0 || m.Name == "" {
		return false
	}
	for _, a := range m.Aliases {
		if !hashRE.MatchString(a) {
			return false
		}
	}
	return true
}
func (l Ledger) Validate() error {
	if l.Version != 1 {
		return fmt.Errorf("unsupported ledger version %d", l.Version)
	}
	ids, events := map[string]bool{}, map[string]bool{}
	for _, w := range l.Warnings {
		if !idRE.MatchString(w.ID) || ids[w.ID] || !hashRE.MatchString(w.Event) || events[w.Event] || !validMember(w.Target) || !validMember(w.By) || w.Reason == "" || w.At.IsZero() {
			return errors.New("invalid or duplicate warning record")
		}
		if w.Revoked != nil {
			r := w.Revoked
			if r.At.IsZero() || r.At.Before(w.At) || !validMember(r.By) || !hashRE.MatchString(r.Event) || events[r.Event] || r.Event == w.Event {
				return errors.New("invalid revocation record")
			}
			events[r.Event] = true
		}
		ids[w.ID], events[w.Event] = true, true
	}
	return nil
}

func (s *Store) read(ctx context.Context) (Ledger, string, error) {
	if err := s.repo.RequirePrivate(ctx, s.name); err != nil {
		return Ledger{}, "", err
	}
	head, err := s.repo.Head(ctx, s.name, s.branch)
	if err != nil {
		return Ledger{}, "", err
	}
	f, err := s.repo.GetFile(ctx, s.name, head, JSONPath, "")
	if githubapi.IsStatus(err, 404) {
		return Ledger{Version: 1, Warnings: []Warning{}}, head, nil
	}
	if err != nil {
		return Ledger{}, "", err
	}
	var l Ledger
	if err = json.Unmarshal(f.Content, &l); err != nil {
		return Ledger{}, "", errors.New("invalid JSON ledger; refusing to overwrite")
	}
	if err = l.Validate(); err != nil {
		return Ledger{}, "", err
	}
	return l, head, nil
}

func (s *Store) Read(ctx context.Context) (Ledger, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, _, err := s.read(ctx)
	return l, err
}

type Result struct {
	Warning     Warning
	ActiveCount int
	Duplicate   bool
}
type mutateFunc func(*Ledger) (Result, string, error)

func (s *Store) mutate(ctx context.Context, target *Member, fn mutateFunc) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for attempt := 0; attempt < 4; attempt++ {
		l, head, err := s.read(ctx)
		if err != nil {
			return Result{}, err
		}
		if target != nil && s.Protect != nil {
			if err = s.Protect(ctx, head, *target); err != nil {
				return Result{}, err
			}
		}
		result, message, err := fn(&l)
		if err != nil {
			return Result{}, err
		}
		if result.Duplicate {
			return result, nil
		}
		if err = l.Validate(); err != nil {
			return Result{}, err
		}
		b, err := json.MarshalIndent(l, "", "  ")
		if err != nil {
			return Result{}, err
		}
		err = s.repo.CommitFiles(ctx, s.name, s.branch, head, message, map[string]string{JSONPath: string(b) + "\n", MarkdownPath: l.Markdown()})
		if err == nil {
			return result, nil
		}
		// Recover from ref races or an ambiguous PATCH response. The next read
		// also tests the event ID, so a successful earlier write is not repeated.
		if !githubapi.IsConflict(err) {
			fresh, _, re := s.read(ctx)
			if re == nil {
				r, _, retryErr := fn(&fresh)
				if retryErr == nil && r.Duplicate {
					return r, nil
				}
			}
			return Result{}, err
		}
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 250 * time.Millisecond):
		}
	}
	return Result{}, errors.New("administrative branch changed repeatedly; retry the command")
}

func (s *Store) Warn(ctx context.Context, target, actor Member, reason, event string, now time.Time, limit int) (Result, error) {
	reason = Clean(reason, 600)
	if reason == "" || limit < 1 || !validMember(target) || !validMember(actor) || !hashRE.MatchString(event) || now.IsZero() {
		return Result{}, errors.New("invalid warning")
	}
	return s.mutate(ctx, &target, func(l *Ledger) (Result, string, error) {
		for _, w := range l.Warnings {
			if w.Event == event {
				return Result{w, len(l.Active(w.Target)), true}, "", nil
			}
			if w.Revoked != nil && w.Revoked.Event == event {
				return Result{}, "", errors.New("event already used")
			}
		}
		if n := len(l.Active(target)); n >= limit {
			return Result{}, "", ErrLimit
		}
		target = l.Expand(target)
		id := "M-" + strings.ToUpper(event[:16])
		for _, w := range l.Warnings {
			if w.ID == id {
				return Result{}, "", errors.New("warning ID collision")
			}
		}
		w := Warning{ID: id, Target: target, By: actor, Reason: reason, At: now.UTC(), Event: event}
		l.Warnings = append(l.Warnings, w)
		return Result{w, len(l.Active(target)), false}, "moderation: issue warning " + id, nil
	})
}

func (s *Store) Revoke(ctx context.Context, id string, actor Member, reason, event string, now time.Time) (Result, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	reason = Clean(reason, 600)
	if !idRE.MatchString(id) || !validMember(actor) || !hashRE.MatchString(event) || now.IsZero() {
		return Result{}, errors.New("invalid warning ID or revocation")
	}
	return s.mutate(ctx, nil, func(l *Ledger) (Result, string, error) {
		for _, w := range l.Warnings {
			if w.Event == event {
				return Result{}, "", errors.New("event already used")
			}
			if w.Revoked != nil && w.Revoked.Event == event {
				return Result{w, len(l.Active(w.Target)), true}, "", nil
			}
		}
		for i := range l.Warnings {
			w := &l.Warnings[i]
			if w.ID == id {
				if w.Revoked != nil {
					return Result{}, "", ErrRevoked
				}
				at := now.UTC()
				if at.Before(w.At) {
					at = w.At
				}
				w.Revoked = &Revocation{At: at, By: actor, Reason: reason, Event: event}
				return Result{*w, len(l.Active(w.Target)), false}, "moderation: revoke warning " + id, nil
			}
		}
		return Result{}, "", ErrNotFound
	})
}

func cell(s string) string {
	s = html.EscapeString(Clean(s, 600))
	return strings.NewReplacer("\\", "\\\\", "|", "\\|", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "`", "\\`", "@", "&#64;").Replace(s)
}
func (l Ledger) Markdown() string {
	var b strings.Builder
	b.WriteString("# Registro de advertências\n\n> Mural de advertências vigentes. O histórico de emissões e revogações permanece em ADVERTENCIAS.json. Arquivo gerado automaticamente.\n\n")
	b.WriteString("| ID | Membro | Motivo | Data (UTC) |\n|---|---|---|---|\n")
	n := 0
	for _, w := range l.Warnings {
		if w.Revoked != nil {
			continue
		}
		n++
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", w.ID, cell(w.Target.Name), cell(w.Reason), w.At.Format(time.RFC3339))
	}
	if n == 0 {
		b.WriteString("| — | — | Nenhuma advertência vigente. | — |\n")
	}
	return b.String()
}
