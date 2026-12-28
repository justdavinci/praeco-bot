// Package safety implements conservative, persistent delivery and command controls.
package safety

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

var ErrSuspended = errors.New("delivery suspended")

type State struct {
	Manual   bool
	Hard     bool
	Reason   string
	Failures int
	Until    int64
}

func (s State) Allowed(control bool, now time.Time) bool {
	return !s.Hard && (control || !s.Manual) && now.Unix() >= s.Until
}
func (s State) String() string {
	until := "—"
	if s.Until > time.Now().Unix() {
		until = time.Unix(s.Until, 0).UTC().Format(time.RFC3339)
	}
	return fmt.Sprintf("Pausa manual: %t\nBloqueio de segurança: %t\nFalhas consecutivas: %d\nPausa automática até (UTC): %s\nMotivo: %s", s.Manual, s.Hard, s.Failures, until, s.Reason)
}

type Guard struct {
	DB        *sql.DB
	Cooldown  time.Duration
	Threshold int
	Pause     time.Duration
	latched   atomic.Bool
}

func New(db *sql.DB, cooldown time.Duration, threshold int, pause time.Duration) (*Guard, error) {
	g := &Guard{DB: db, Cooldown: cooldown, Threshold: threshold, Pause: pause}
	_, err := db.Exec(`
 CREATE TABLE IF NOT EXISTS safety_state(id INTEGER PRIMARY KEY CHECK(id=1),manual INTEGER NOT NULL DEFAULT 0,hard INTEGER NOT NULL DEFAULT 0,reason TEXT NOT NULL DEFAULT '',failures INTEGER NOT NULL DEFAULT 0,until_at INTEGER NOT NULL DEFAULT 0);
 INSERT OR IGNORE INTO safety_state(id) VALUES(1);
 CREATE TABLE IF NOT EXISTS safety_inbound(event TEXT PRIMARY KEY,seen_at INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS safety_users(identity TEXT PRIMARY KEY,last_at INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS safety_sent(event TEXT PRIMARY KEY,sent_at INTEGER NOT NULL);
 `)
	return g, err
}
func (g *Guard) Status(ctx context.Context) (State, error) {
	var s State
	err := g.DB.QueryRowContext(ctx, "SELECT manual,hard,reason,failures,until_at FROM safety_state WHERE id=1").Scan(&s.Manual, &s.Hard, &s.Reason, &s.Failures, &s.Until)
	if g.latched.Load() {
		s.Hard = true
	}
	return s, err
}
func (g *Guard) Check(ctx context.Context, control bool) error {
	s, e := g.Status(ctx)
	if e != nil {
		return e
	}
	if !s.Allowed(control, time.Now()) {
		return ErrSuspended
	}
	return nil
}
func (g *Guard) Manual(ctx context.Context, paused bool) error {
	_, e := g.DB.ExecContext(ctx, "UPDATE safety_state SET manual=? WHERE id=1", paused)
	return e
}
func (g *Guard) Hold(ctx context.Context, reason string) error {
	g.latched.Store(true)
	_, e := g.DB.ExecContext(ctx, "UPDATE safety_state SET hard=1, reason=? WHERE id=1", reason)
	return e
}

// Failure never clears an explicit restriction. A persistent series of ordinary
// failures opens the circuit; the next successful delivery after expiry resets it.
func (g *Guard) Failure(ctx context.Context) error {
	_, e := g.DB.ExecContext(ctx, `UPDATE safety_state SET failures=failures+1,
 until_at=CASE WHEN failures+1>=? THEN ? ELSE until_at END,
 reason=CASE WHEN failures+1>=? THEN 'consecutive delivery failures' ELSE reason END
 WHERE id=1 AND hard=0`, g.Threshold, time.Now().Add(g.Pause).Unix(), g.Threshold)
	return e
}
func (g *Guard) Success(ctx context.Context) error {
	_, e := g.DB.ExecContext(ctx, "UPDATE safety_state SET failures=0,until_at=0,reason='' WHERE id=1 AND hard=0")
	return e
}
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// Admit records every verified incoming command, including rejected cooldown
// commands. All verified PN/LID aliases share the same cooldown.
func (g *Guard) Admit(ctx context.Context, chat, event string, aliases []string, control bool, now time.Time) (bool, error) {
	if g.latched.Load() || len(aliases) == 0 || event == "" {
		return false, nil
	}
	tx, e := g.DB.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	var s State
	e = tx.QueryRowContext(ctx, "SELECT manual,hard,reason,failures,until_at FROM safety_state WHERE id=1").Scan(&s.Manual, &s.Hard, &s.Reason, &s.Failures, &s.Until)
	if e != nil {
		return false, e
	}
	if !control && !s.Allowed(false, now) {
		return false, nil
	}
	if control && s.Hard {
		return false, nil
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM safety_inbound WHERE seen_at<?", now.Add(-48*time.Hour).UnixMilli()); e != nil {
		return false, e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM safety_users WHERE last_at<?", now.Add(-24*time.Hour).UnixMilli()); e != nil {
		return false, e
	}
	r, e := tx.ExecContext(ctx, "INSERT OR IGNORE INTO safety_inbound VALUES(?,?)", digest(chat+"\x00"+event), now.UnixMilli())
	if e != nil {
		return false, e
	}
	n, e := r.RowsAffected()
	if e != nil || n == 0 {
		return false, e
	}
	if !control {
		for _, a := range aliases {
			var last int64
			e = tx.QueryRowContext(ctx, "SELECT last_at FROM safety_users WHERE identity=?", digest(a)).Scan(&last)
			if e != nil && !errors.Is(e, sql.ErrNoRows) {
				return false, e
			}
			if e == nil && now.UnixMilli()-last < g.Cooldown.Milliseconds() {
				return false, tx.Commit()
			}
		}
		for _, a := range aliases {
			if _, e = tx.ExecContext(ctx, "INSERT INTO safety_users VALUES(?,?) ON CONFLICT(identity) DO UPDATE SET last_at=excluded.last_at", digest(a), now.UnixMilli()); e != nil {
				return false, e
			}
		}
	}
	return true, tx.Commit()
}
func (g *Guard) Sent(ctx context.Context, chat, id string) (bool, error) {
	var n int
	e := g.DB.QueryRowContext(ctx, "SELECT 1 FROM safety_sent WHERE event=?", digest(chat+"\x00"+id)).Scan(&n)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	return n == 1, e
}
func (g *Guard) MarkSent(ctx context.Context, chat, id string) error {
	_, e := g.DB.ExecContext(ctx, "INSERT OR IGNORE INTO safety_sent VALUES(?,?)", digest(chat+"\x00"+id), time.Now().Unix())
	return e
}
