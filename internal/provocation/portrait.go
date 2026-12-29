package provocation

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image/jpeg"
)

// Custom portraits are normalized by the bot before being stored. This
// second limit protects the persistent database from oversized writes.
const MaxCustomPortraitBytes = 512 << 10

type PortraitState struct {
	WhatsAppAllowed bool
	JPEG            []byte
}

// Only the verified member can authorize reuse of their visible WhatsApp photo.
// Revoking also removes any uploaded custom portrait; the tombstone prevents
// an old upload from reappearing if previously separate aliases are merged.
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
	changed := g.now().UnixMilli()
	if _, err = tx.ExecContext(ctx, `INSERT INTO quiz_portrait_consent(scope,member_id,allowed,changed_at) VALUES(?,?,?,?)
ON CONFLICT(scope,member_id) DO UPDATE SET allowed=excluded.allowed,changed_at=excluded.changed_at`, g.scope(), member, allowed, changed); err != nil {
		return err
	}
	if !allowed {
		if _, err = tx.ExecContext(ctx, `INSERT INTO quiz_custom_portraits(scope,member_id,jpeg,changed_at) VALUES(?,?,NULL,?)
ON CONFLICT(scope,member_id) DO UPDATE SET jpeg=NULL,changed_at=excluded.changed_at`, g.scope(), member, changed); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetCustomPortrait replaces only the caller's custom image. Uploading an
// image explicitly for this use does not authorize access to WhatsApp photos.
func (g *Game) SetCustomPortrait(ctx context.Context, ids []string, jpg []byte) error {
	if len(jpg) == 0 || len(jpg) > MaxCustomPortraitBytes {
		return errors.New("invalid custom portrait size")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil || cfg.Width != 512 || cfg.Height != 512 {
		return errors.New("invalid custom portrait dimensions")
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpg)); err != nil {
		return errors.New("invalid custom portrait image")
	}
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
	if _, err = tx.ExecContext(ctx, `INSERT INTO quiz_custom_portraits(scope,member_id,jpeg,changed_at) VALUES(?,?,?,?)
ON CONFLICT(scope,member_id) DO UPDATE SET jpeg=excluded.jpeg,changed_at=excluded.changed_at`, g.scope(), member, jpg, g.now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (g *Game) GetPortrait(ctx context.Context, ids []string) (PortraitState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var state PortraitState
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return state, err
	}
	defer tx.Rollback()
	member, err := g.resolveMember(ctx, tx, ids)
	if err != nil {
		return state, err
	}
	err = tx.QueryRowContext(ctx, "SELECT allowed FROM quiz_portrait_consent WHERE scope=? AND member_id=?", g.scope(), member).Scan(&state.WhatsAppAllowed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PortraitState{}, err
	}
	err = tx.QueryRowContext(ctx, "SELECT jpeg FROM quiz_custom_portraits WHERE scope=? AND member_id=?", g.scope(), member).Scan(&state.JPEG)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PortraitState{}, err
	}
	if err = tx.Commit(); err != nil {
		return PortraitState{}, err
	}
	return state, nil
}

func (g *Game) PortraitAllowed(ctx context.Context, ids []string) (bool, error) {
	state, err := g.GetPortrait(ctx, ids)
	return state.WhatsAppAllowed, err
}
