package governance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

type Role string

const (
	Administrator Role = "administrator"
	Director      Role = "director"
	Editorial     Role = "editor"
	Organizer     Role = "organizer"
)

func (r Role) Label() string {
	switch r {
	case Administrator:
		return "Administração"
	case Director:
		return "Direção"
	case Editorial:
		return "Conselho Editorial"
	case Organizer:
		return "Organizador"
	}
	return ""
}

var (
	ErrUnauthorized = errors.New("exclusive authority of the monarch")
	ErrIdentity     = errors.New("identity not uniquely verified")
	ErrOccupied     = errors.New("director role already occupied")
	ErrAlready      = errors.New("member already holds the role")
	ErrAbsent       = errors.New("member does not hold the role")
	ErrTermRecorded = errors.New("the role already has a recorded term")
	ErrTermMissing  = errors.New("the role has no recorded term")
	ErrTermActive   = errors.New("the recorded term has not ended")
	ErrTermDate     = errors.New("invalid term effective date")
)

type Decision struct {
	Event       string    `json:"evento"`
	Action      string    `json:"acao"`
	Role        Role      `json:"cargo"`
	Monarch     string    `json:"monarca"`
	Member      string    `json:"membro"`
	At          time.Time `json:"data"`
	MonarchName string    `json:"nome_monarca"`
	MemberName  string    `json:"nome_membro"`
	TermStart   string    `json:"inicio_vigencia,omitempty"`
	TermEnd     string    `json:"termino_vigencia,omitempty"`
}
type Change struct {
	Appoint     bool
	Formalize   bool
	Renew       bool
	EffectiveDate string // optional YYYY-MM-DD for documented formalization
	Location    *time.Location
	Role        Role
	Event       string
	At          time.Time
	DisplayName string
}
type Result struct {
	Decision  Decision
	Duplicate bool
}
type Resolve func(context.Context, Roster) (actor, target Member, err error)
type Writer interface {
	API
	CommitFiles(context.Context, string, string, string, string, map[string]string) error
}

var eventRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validateDecisions(ds []Decision) error {
	seen := map[string]bool{}
	for _, d := range ds {
		if !eventRE.MatchString(d.Event) || seen[d.Event] || d.Role.Label() == "" || (d.Action != "nomeacao" && d.Action != "exoneracao" && d.Action != "formalizacao" && d.Action != "renovacao") || d.Monarch == "" || d.Member == "" || d.At.IsZero() || d.MonarchName == "" || d.MemberName == "" {
			return errors.New("invalid or duplicate governance decision")
		}
		if err := validateTermDecision(d); err != nil {
			return err
		}
		seen[d.Event] = true
	}
	return nil
}
func sameIDs(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x != "" && x == y {
				return true
			}
		}
	}
	return false
}
func mergeIDs(a, b []string) []string {
	m := map[string]bool{}
	for _, list := range [][]string{a, b} {
		for _, id := range list {
			if id != "" {
				m[id] = true
			}
		}
	}
	out := make([]string, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) || strings.ContainsRune("*_~`", r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 80 {
		s = string(r[:80])
	}
	return s
}
func memberID(ids []string) string {
	digest := sha256.Sum256([]byte(ids[0]))
	return "membro-" + hex.EncodeToString(digest[:8])
}
func containsRole(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}
func removeRole(ids []string, id string) []string {
	out := make([]string, 0, len(ids))
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}
func memberKey(g Roster, ids []string) (string, error) {
	key := ""
	for id, m := range g.Members {
		if sameIDs(m.IDs, ids) {
			if key != "" && key != id {
				return "", ErrIdentity
			}
			key = id
		}
	}
	return key, nil
}
func (s *Store) snapshot(ctx context.Context) (Roster, string, error) {
	if e := s.API.RequirePrivate(ctx, s.Repo); e != nil {
		return Roster{}, "", e
	}
	head, e := s.API.Head(ctx, s.Repo, s.Branch)
	if e != nil {
		return Roster{}, "", e
	}
	f, e := s.API.GetFile(ctx, s.Repo, head, s.Path, "")
	if e != nil {
		return Roster{}, "", e
	}
	g, e := Parse(f.Content)
	if e != nil {
		return Roster{}, "", e
	}
	// Refuse unknown schema fields instead of discarding user extensions on rewrite.
	dec := json.NewDecoder(bytes.NewReader(f.Content))
	dec.DisallowUnknownFields()
	var strict Roster
	if e = dec.Decode(&strict); e != nil {
		return Roster{}, "", errors.New("unsupported governance fields; refusing to overwrite")
	}
	return g, head, nil
}
func (s *Store) Change(ctx context.Context, c Change, resolve Resolve) (Result, error) {
	w, ok := s.API.(Writer)
	if !ok {
		return Result{}, errors.New("governance writer unavailable")
	}
	if c.Role.Label() == "" || !eventRE.MatchString(c.Event) || c.At.IsZero() || resolve == nil || (c.Formalize && c.Renew) || ((c.Formalize || c.Renew) && (!c.Role.Temporary() || c.Appoint)) || (c.EffectiveDate != "" && !c.Formalize) {
		return Result{}, errors.New("invalid governance request")
	}
	for attempt := 0; attempt < 4; attempt++ {
		g, head, e := s.snapshot(ctx)
		if e != nil {
			return Result{}, e
		}
		if len(g.MonarchIDs()) == 0 {
			return Result{}, ErrUnauthorized
		}
		// Re-resolve identities against live group membership for each exact branch base.
		actor, target, e := resolve(ctx, g)
		if e != nil {
			return Result{}, e
		}
		if !sameIDs(g.MonarchIDs(), actor.IDs) {
			return Result{}, ErrUnauthorized
		}
		actorKey, e := memberKey(g, actor.IDs)
		if e != nil || actorKey != g.Monarch {
			return Result{}, ErrUnauthorized
		}
		if len(target.IDs) == 0 {
			return Result{}, ErrIdentity
		}
		for _, d := range g.Decisions {
			if d.Event == c.Event {
				return Result{Decision: d, Duplicate: true}, nil
			}
		}
		ids := mergeIDs(nil, target.IDs)
		if len(ids) == 0 {
			return Result{}, ErrIdentity
		}
		key, e := memberKey(g, ids)
		if e != nil {
			return Result{}, e
		}
		if key == "" {
			if !c.Appoint {
				return Result{}, ErrAbsent
			}
			key = memberID(ids)
			if _, ok := g.Members[key]; ok {
				return Result{}, ErrIdentity
			}
			// Never infer the identity of manually added records solely from a name.
			name := cleanName(c.DisplayName)
			if name == "" {
				name = cleanName(target.Name)
			}
			if name == "" {
				name = "Membro " + strings.ToUpper(key[len(key)-6:])
			}
			g.Members[key] = Member{Name: name, IDs: ids}
		} else {
			m := g.Members[key]
			m.IDs = mergeIDs(m.IDs, ids)
			if c.Appoint && cleanName(c.DisplayName) != "" {
				m.Name = cleanName(c.DisplayName)
			}
			g.Members[key] = m
		}
		switch c.Role {
		case Administrator, Editorial, Organizer:
			roles := &g.Administrators
			if c.Role == Editorial {
				roles = &g.Editorial
			} else if c.Role == Organizer {
				roles = &g.Organizers
			}
			has := containsRole(*roles, key)
			if c.Formalize || c.Renew {
				if !has {
					return Result{}, ErrAbsent
				}
				last, ok := g.LastRoleDecision(c.Role, key)
				if c.Formalize && ok && last.TermStart != "" {
					return Result{}, ErrTermRecorded
				}
				if c.Renew {
					if !ok || last.TermEnd == "" {
						return Result{}, ErrTermMissing
					}
					if localDate(c.At, c.Location) < last.TermEnd {
						return Result{}, ErrTermActive
					}
				}
				// The role is already held. Formalization/renewal updates the decision log only.
			} else if c.Appoint {
				if has {
					return Result{}, ErrAlready
				}
				*roles = append(*roles, key)
			} else {
				if !has {
					return Result{}, ErrAbsent
				}
				*roles = removeRole(*roles, key)
			}
		case Director:
			if c.Appoint {
				if g.Director == key {
					return Result{}, ErrAlready
				}
				if g.Director != "" {
					return Result{}, ErrOccupied
				}
				g.Director = key
			} else {
				if g.Director != key {
					return Result{}, ErrAbsent
				}
				g.Director = ""
			}
		}
		action := "nomeacao"
		switch {
		case c.Formalize:
			action = "formalizacao"
		case c.Renew:
			action = "renovacao"
		case !c.Appoint:
			action = "exoneracao"
		}
		d := Decision{Event: c.Event, Action: action, Role: c.Role, Monarch: g.Monarch, Member: key, At: c.At.UTC(), MonarchName: g.Members[g.Monarch].Name, MemberName: g.Members[key].Name}
		if c.Role.Temporary() && action != "exoneracao" {
			start := localDate(c.At, c.Location)
			if c.EffectiveDate != "" {
				start = c.EffectiveDate
				if start > localDate(c.At, c.Location) {
					return Result{}, ErrTermDate
				}
				if last, ok := g.LastRoleDecision(c.Role, key); ok && start < localDate(last.At, c.Location) {
					return Result{}, ErrTermDate
				}
			}
			end, err := addThreeMonths(start)
			if err != nil {
				return Result{}, ErrTermDate
			}
			d.TermStart, d.TermEnd = start, end
		}
		g.Decisions = append(g.Decisions, d)
		raw, e := json.MarshalIndent(g, "", "  ")
		if e != nil || len(raw) > 900*1024 {
			return Result{}, errors.New("governance file exceeds safe write limit")
		}
		if _, e = Parse(raw); e != nil {
			return Result{}, e
		}
		commit := fmt.Sprintf("governance: %s %s (%s)", action, c.Role, c.Event[:12])
		e = w.CommitFiles(ctx, s.Repo, s.Branch, head, commit, map[string]string{s.Path: string(raw) + "\n"})
		if e == nil {
			return Result{Decision: d}, nil
		}
		if !githubapi.IsConflict(e) {
			// A lost ref-update response may have followed a successful commit.
			fresh, _, readErr := s.snapshot(ctx)
			if readErr == nil {
				for _, saved := range fresh.Decisions {
					if saved.Event == c.Event {
						return Result{Decision: saved}, nil
					}
				}
			}
			return Result{}, e
		}
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
		}
	}
	return Result{}, errors.New("concurrent governance changes; retry")
}
