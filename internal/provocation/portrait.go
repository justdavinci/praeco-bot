package provocation

import (
	"context"
	"database/sql"
	"errors"
)

// Only the verified member can authorize reuse of their visible WhatsApp photo.
// Store a hashed account reference and consent, never the picture or its URL.
func (g *Game) SetPortraitConsent(ctx context.Context, ids []string, allowed bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	member, err := g.resolveMember(ctx, tx, ids)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO quiz_portrait_consent(scope,member_id,allowed,changed_at) VALUES(?,?,?,?)
ON CONFLICT(scope,member_id) DO UPDATE SET allowed=excluded.allowed,changed_at=excluded.changed_at`, g.scope(), member, allowed, g.now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}
func (g *Game) PortraitAllowed(ctx context.Context, ids []string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	member, err := g.resolveMember(ctx, tx, ids)
	if err != nil {
		return false, err
	}
	var allowed bool
	err = tx.QueryRowContext(ctx, "SELECT allowed FROM quiz_portrait_consent WHERE scope=? AND member_id=?", g.scope(), member).Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return false, err
	}
	return allowed, tx.Commit()
}
