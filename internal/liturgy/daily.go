package liturgy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/justdavinci/praeco-bot/internal/ledger"
)

const grace = 15 * time.Minute
const retryDelay = time.Minute

type Messenger interface {
	Connected() bool
	NewID() string
	Send(context.Context, string, string) error
}
type MessageSource interface {
	Message(context.Context, time.Time) (string, error)
}
type Status struct {
	Clock string
	Next  time.Time
}
type Daily struct {
	DB       *sql.DB
	Group    string
	Location *time.Location
	Source   MessageSource
	Sender   Messenger
	Now      func() time.Time
	Logf     func(string, ...any)
	mu       sync.Mutex
}

func (d *Daily) Init() error {
	_, err := d.DB.Exec(`
CREATE TABLE IF NOT EXISTS liturgy_settings(
 scope TEXT PRIMARY KEY, clock TEXT NOT NULL, effective_day TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS liturgy_delivery(
 scope TEXT NOT NULL, day TEXT NOT NULL, message_id TEXT NOT NULL,
 retry_after INTEGER NOT NULL DEFAULT 0, sent_at INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(scope,day)
);`)
	return err
}
func (d *Daily) scope() string { return ledger.Fingerprint(d.Group) }
func (d *Daily) local() *time.Location {
	if d.Location == nil {
		return time.UTC
	}
	return d.Location
}
func (d *Daily) now() time.Time {
	if d.Now != nil {
		return d.Now().In(d.local())
	}
	return time.Now().In(d.local())
}
func ParseClock(clock string) (int, int, error) {
	t, err := time.Parse("15:04", clock)
	if err != nil || t.Format("15:04") != clock {
		return 0, 0, errors.New("invalid daily time")
	}
	return t.Hour(), t.Minute(), nil
}
func (d *Daily) scheduled(day time.Time, clock string) (time.Time, error) {
	h, m, err := ParseClock(clock)
	if err != nil {
		return time.Time{}, err
	}
	day = day.In(d.local())
	return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, d.local()), nil
}
func dayKey(t time.Time) string { return t.Format("2006-01-02") }
func (d *Daily) setting(ctx context.Context) (clock, effective string, err error) {
	err = d.DB.QueryRowContext(ctx, "SELECT clock,effective_day FROM liturgy_settings WHERE scope=?", d.scope()).Scan(&clock, &effective)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}
func (d *Daily) sent(ctx context.Context, day string) (bool, error) {
	var sent int64
	err := d.DB.QueryRowContext(ctx, "SELECT sent_at FROM liturgy_delivery WHERE scope=? AND day=?", d.scope(), day).Scan(&sent)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return sent > 0, err
}

// A newly selected time must be in the future. If it already passed today
// or today's delivery succeeded, start tomorrow rather than backfilling.
func (d *Daily) Configure(ctx context.Context, clock string) (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	at, err := d.scheduled(now, clock)
	if err != nil {
		return Status{}, err
	}
	sent, err := d.sent(ctx, dayKey(now))
	if err != nil {
		return Status{}, err
	}
	if !at.After(now) || sent {
		at = at.AddDate(0, 0, 1)
	}
	_, err = d.DB.ExecContext(ctx, `INSERT INTO liturgy_settings(scope,clock,effective_day) VALUES(?,?,?)
ON CONFLICT(scope) DO UPDATE SET clock=excluded.clock,effective_day=excluded.effective_day`, d.scope(), clock, dayKey(at))
	if err != nil {
		return Status{}, err
	}
	return Status{Clock: clock, Next: at}, nil
}
func (d *Daily) Disable(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.DB.ExecContext(ctx, `INSERT INTO liturgy_settings(scope,clock,effective_day) VALUES(?,'','')
ON CONFLICT(scope) DO UPDATE SET clock='',effective_day=''`, d.scope())
	return err
}
func (d *Daily) Status(ctx context.Context) (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	clock, effective, err := d.setting(ctx)
	if err != nil || clock == "" {
		return Status{}, err
	}
	now := d.now()
	at, err := d.scheduled(now, clock)
	if err != nil {
		return Status{}, err
	}
	sent, err := d.sent(ctx, dayKey(now))
	if err != nil {
		return Status{}, err
	}
	if sent || !now.Before(at.Add(grace)) || dayKey(now) < effective {
		at = at.AddDate(0, 0, 1)
	}
	return Status{Clock: clock, Next: at}, nil
}

// Tick is serialized with configuration and uses a stable WhatsApp ID per
// local calendar date. Never send earlier than the configured time or
// backfill a missed day; retry temporary failures only in the grace interval.
func (d *Daily) tick(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.Sender == nil || d.Source == nil || !d.Sender.Connected() {
		return nil
	}
	clock, effective, err := d.setting(ctx)
	if err != nil || clock == "" {
		return err
	}
	now := d.now()
	day := dayKey(now)
	if day < effective {
		return nil
	}
	at, err := d.scheduled(now, clock)
	if err != nil {
		return err
	}
	expires := at.Add(grace)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, d.local()).AddDate(0, 0, 1)
	if midnight.Before(expires) {
		expires = midnight
	}
	if now.Before(at) || !now.Before(expires) {
		return nil
	}
	var id string
	var next, sent int64
	err = d.DB.QueryRowContext(ctx, "SELECT message_id,retry_after,sent_at FROM liturgy_delivery WHERE scope=? AND day=?", d.scope(), day).Scan(&id, &next, &sent)
	if errors.Is(err, sql.ErrNoRows) {
		id = d.Sender.NewID()
		_, err = d.DB.ExecContext(ctx, "INSERT OR IGNORE INTO liturgy_delivery(scope,day,message_id) VALUES(?,?,?)", d.scope(), day, id)
		if err != nil {
			return err
		}
		err = d.DB.QueryRowContext(ctx, "SELECT message_id,retry_after,sent_at FROM liturgy_delivery WHERE scope=? AND day=?", d.scope(), day).Scan(&id, &next, &sent)
	}
	if err != nil {
		return err
	}
	if sent > 0 || now.Unix() < next {
		return nil
	}
	res, err := d.DB.ExecContext(ctx, "UPDATE liturgy_delivery SET retry_after=? WHERE scope=? AND day=? AND sent_at=0 AND retry_after<=?", now.Add(retryDelay).Unix(), d.scope(), day, now.Unix())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return err
	}
	// Use a bounded send deadline, including the normal globally paced queue.
	// The extra now check after fetching avoids a late send after midnight.
	remaining := expires.Sub(now)
	c, cancel := context.WithTimeout(ctx, min(remaining, 85*time.Second))
	defer cancel()
	text, err := d.Source.Message(c, now)
	if err != nil {
		return fmt.Errorf("daily liturgy lookup: %w", err)
	}
	if !d.now().Before(expires) || dayKey(d.now()) != day {
		return nil
	}
	if err = d.Sender.Send(c, text, id); err != nil {
		return fmt.Errorf("daily liturgy send: %w", err)
	}
	_, err = d.DB.ExecContext(ctx, "UPDATE liturgy_delivery SET sent_at=? WHERE scope=? AND day=?", d.now().Unix(), d.scope(), day)
	return err
}
func (d *Daily) Run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := d.tick(ctx); err != nil && d.Logf != nil {
			d.Logf("scheduled daily liturgy failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
