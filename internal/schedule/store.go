package schedule

import (
	"context"
	"errors"
	"fmt"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

type Repository interface {
	RequirePrivate(context.Context, string) error
	Head(context.Context, string, string) (string, error)
	GetFile(context.Context, string, string, string, string) (githubapi.File, error)
	CommitFiles(context.Context, string, string, string, string, map[string]string) error
}
type Store struct {
	API                Repository
	Repo, Branch, Path string
	Location           *time.Location
}

func (s *Store) read(ctx context.Context) ([]Notice, string, error) {
	if e := s.API.RequirePrivate(ctx, s.Repo); e != nil {
		return nil, "", e
	}
	head, e := s.API.Head(ctx, s.Repo, s.Branch)
	if e != nil {
		return nil, "", e
	}
	f, e := s.API.GetFile(ctx, s.Repo, head, s.Path, "")
	if githubapi.IsStatus(e, 404) {
		return nil, head, nil
	}
	if e != nil {
		return nil, "", e
	}
	ns, e := ParseNotices(string(f.Content), s.Location)
	return ns, head, e
}
func (s *Store) Read(ctx context.Context) ([]Notice, error) { ns, _, e := s.read(ctx); return ns, e }
func (s *Store) change(ctx context.Context, message string, fn func([]Notice) ([]Notice, bool, error)) error {
	for i := 0; i < 4; i++ {
		ns, head, e := s.read(ctx)
		if e != nil {
			return e
		}
		ns, changed, e := fn(ns)
		if e != nil || !changed {
			return e
		}
		raw := NoticesMarkdown(ns)
		if len(raw) > 900*1024 {
			return errors.New("notice register exceeds safe file size; archive old entries")
		}
		if _, e = ParseNotices(raw, s.Location); e != nil {
			return e
		}
		e = s.API.CommitFiles(ctx, s.Repo, s.Branch, head, message, map[string]string{s.Path: raw})
		if e == nil {
			return nil
		}
		if !githubapi.IsConflict(e) {
			// A lost response may have followed a successful commit.
			latest, _, re := s.read(ctx)
			if re == nil {
				_, changed, re = fn(latest)
				if re == nil && !changed {
					return nil
				}
			}
			return e
		}
	}
	return errors.New("concurrent administrative changes; retry")
}
func (s *Store) Create(ctx context.Context, n Notice) error {
	return s.change(ctx, "notices: schedule "+n.ID, func(ns []Notice) ([]Notice, bool, error) {
		for _, old := range ns {
			if old.ID == n.ID {
				return ns, false, nil
			}
		}
		return append(ns, n), true, nil
	})
}
func (s *Store) Cancel(ctx context.Context, id string) error {
	return s.change(ctx, "notices: cancel "+id, func(ns []Notice) ([]Notice, bool, error) {
		for i, n := range ns {
			if n.ID == id {
				if n.Cancelled {
					return ns, false, nil
				}
				ns[i].Cancelled = true
				return ns, true, nil
			}
		}
		return nil, false, fmt.Errorf("aviso não encontrado")
	})
}
func (s *Store) Reschedule(ctx context.Context, id string, at time.Time) error {
	return s.change(ctx, "notices: reschedule "+id, func(ns []Notice) ([]Notice, bool, error) {
		for i, n := range ns {
			if n.ID == id {
				if n.Cancelled {
					return nil, false, errors.New("aviso cancelado")
				}
				if n.At.Equal(at) {
					return ns, false, nil
				}
				ns[i].At = at
				return ns, true, nil
			}
		}
		return nil, false, errors.New("aviso não encontrado")
	})
}
