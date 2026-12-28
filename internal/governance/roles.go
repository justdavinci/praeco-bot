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
)

func (r Role) Label() string {
	switch r {
	case Administrator:
		return "Administração"
	case Director:
		return "Direção"
	case Editorial:
		return "Conselho Editorial"
	}
	return ""
}

var (
	ErrUnauthorized = errors.New("exclusive authority of the monarch")
	ErrIdentity     = errors.New("identity not uniquely verified")
	ErrOccupied     = errors.New("director role already occupied")
	ErrAlready      = errors.New("member already holds the role")
	ErrAbsent       = errors.New("member does not hold the role")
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
}
type Change struct {
	Appoint     bool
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
		if !eventRE.MatchString(d.Event) || seen[d.Event] || d.Role.Label() == "" || (d.Action != "nomeacao" && d.Action != "exoneracao") || d.Monarch == "" || d.Member == "" || d.At.IsZero() || d.MonarchName == "" || d.MemberName == "" {
			return errors.New("invalid or duplicate governance decision")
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
	if c.Role.Label() == "" || !eventRE.MatchString(c.Event) || c.At.IsZero() || resolve == nil {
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
		case Administrator, Editorial:
			roles := &g.Administrators
			if c.Role == Editorial {
				roles = &g.Editorial
			}
			has := containsRole(*roles, key)
			if c.Appoint {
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
		if !c.Appoint {
			action = "exoneracao"
		}
		d := Decision{Event: c.Event, Action: action, Role: c.Role, Monarch: g.Monarch, Member: key, At: c.At.UTC(), MonarchName: g.Members[g.Monarch].Name, MemberName: g.Members[key].Name}
		g.Decisions = append(g.Decisions, d)
		raw, e := json.MarshalIndent(g, "", "  ")
		if e != nil || len(raw) > 900*1024 {
			return Result{}, errors.New("governance file exceeds safe write limit")
		}
		if _, e = Parse(raw); e != nil {
			return Result{}, e
		}
		commit := fmt.Sprintf("governance: %s %s (%s)", map[bool]string{true: "appoint", false: "remove"}[c.Appoint], c.Role, c.Event[:12])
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
