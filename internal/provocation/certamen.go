package provocation

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Keep all historical scores and question rotation in the original scope.
// An active prompt belongs to the chat it was sent to; never reveal it in
// a different chat after reconfiguration. Only that unfinished round is lost.
func (g *Game) initRoute() error {
	_, err := g.DB.Exec(`
CREATE TABLE IF NOT EXISTS provocation_route(scope TEXT PRIMARY KEY,chat TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS provocation_slots(scope TEXT NOT NULL,slot TEXT NOT NULL,PRIMARY KEY(scope,slot));
`)
	if err != nil {
		return err
	}
	tx, err := g.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var old string
	err = tx.QueryRow("SELECT chat FROM provocation_route WHERE scope=?", g.scope()).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		old = g.Group
		if g.StorageGroup != "" {
			old = g.StorageGroup
		}
	} else if err != nil {
		return err
	}
	if old != g.Group {
		if _, err = tx.Exec("DELETE FROM quiz_answers WHERE scope=? AND graded=0", g.scope()); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM provocation_active WHERE scope=?", g.scope()); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT INTO provocation_route(scope,chat) VALUES(?,?) ON CONFLICT(scope) DO UPDATE SET chat=excluded.chat", g.scope(), g.Group); err != nil {
		return err
	}
	return tx.Commit()
}

// Scheduled rounds are opt-in and use the same game mutex, rotation and
// delivery queue. No backlog after downtime; busy slots are skipped. Claim
// each local calendar slot persistently before attempting to send it.
func (g *Game) scheduleLocked(ctx context.Context) {
	if len(g.ScheduleTimes) == 0 {
		return
	}
	loc := g.Location
	if loc == nil {
		loc = time.UTC
	}
	now := g.now().In(loc)
	for _, clock := range g.ScheduleTimes {
		if now.Format("15:04") != clock || !g.Sender.Connected() {
			continue
		}
		slot := now.Format("2006-01-02 15:04")
		r, err := g.DB.ExecContext(ctx, "INSERT OR IGNORE INTO provocation_slots(scope,slot) VALUES(?,?)", g.scope(), slot)
		if err != nil {
			g.log(err)
			return
		}
		n, err := r.RowsAffected()
		if err != nil {
			g.log(err)
			return
		}
		if n != 1 {
			return
		}
		a, err := g.get(ctx)
		if err != nil {
			g.log(err)
			return
		}
		if a != nil {
			return
		}
		if msg := g.startLocked(ctx, "curiosidades 5min", nil, "Certamen — desafio programado", true); msg != "" && g.Logf != nil {
			g.Logf("scheduled challenge skipped: %s", msg)
		}
		return
	}
}
