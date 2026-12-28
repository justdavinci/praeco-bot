package schedule

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const grace = 15 * time.Minute
const mentionCooldown = 5 * time.Minute

type Sender interface {
	Connected() bool
	NewID() string
	SendNotice(context.Context, string, string, bool) error
}
type job struct {
	key, text   string
	at, expires time.Time
	all         bool
}
type Scheduler struct {
	DB                              *sql.DB
	Notices                         *Store
	Calendar                        updates.Fetcher
	Repo, Branch, Path, Group, Name string
	Location                        *time.Location
	Interval                        time.Duration
	MentionDailyLimit               int
	Sender                          Sender
	Logf                            func(string, ...any)
	Wake                            chan struct{}
	mu                              sync.RWMutex
	activities                      []Activity
	calendarOK                      bool
	// Serializes scheduled sends with private cancellation/rescheduling.
	Mutation sync.Mutex
}

func (s *Scheduler) Init() error {
	_, e := s.DB.Exec(`CREATE TABLE IF NOT EXISTS scheduled_delivery(
        scope TEXT NOT NULL, job_key TEXT NOT NULL, message_id TEXT NOT NULL,
        mention_all INTEGER NOT NULL, sent_at INTEGER NOT NULL DEFAULT 0,
        PRIMARY KEY(scope,job_key));`)
	if e == nil {
		_, e = s.DB.Exec(`CREATE TABLE IF NOT EXISTS mention_reservations(scope TEXT NOT NULL,job_key TEXT NOT NULL,reserved_at INTEGER NOT NULL,PRIMARY KEY(scope,job_key));`)
		if e == nil {
			_, e = s.DB.Exec(`INSERT OR IGNORE INTO mention_reservations SELECT scope,job_key,sent_at FROM scheduled_delivery WHERE mention_all=1 AND sent_at>0`)
		}
	}
	if s.Wake == nil {
		s.Wake = make(chan struct{}, 1)
	}
	return e
}
func (s *Scheduler) scope() string {
	return ledger.Fingerprint(s.Group + "\x00" + s.Notices.Repo + "\x00" + s.Notices.Branch + "\x00" + s.Notices.Path + "\x00" + s.Repo + "\x00" + s.Branch + "\x00" + s.Path)
}
func (s *Scheduler) Notify() {
	select {
	case s.Wake <- struct{}{}:
	default:
	}
}
func (s *Scheduler) Sent(ctx context.Context, id string) (bool, error) {
	return s.jobSent(ctx, "notice:"+id)
}
func (s *Scheduler) jobSent(ctx context.Context, key string) (bool, error) {
	var v int64
	e := s.DB.QueryRowContext(ctx, "SELECT sent_at FROM scheduled_delivery WHERE scope=? AND job_key=?", s.scope(), key).Scan(&v)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	return v > 0, e
}
func (s *Scheduler) reserve(ctx context.Context, j job, now time.Time) (string, bool, bool, error) {
	scope := s.scope()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", false, false, e
	}
	defer tx.Rollback()
	var id string
	var all bool
	var sent int64
	e = tx.QueryRowContext(ctx, "SELECT message_id,mention_all,sent_at FROM scheduled_delivery WHERE scope=? AND job_key=?", scope, j.key).Scan(&id, &all, &sent)
	if e == nil && sent > 0 {
		return id, all, true, tx.Commit()
	}
	existing := e == nil
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return "", false, false, e
	}
	if !existing {
		all = j.all
	} else {
		all = all && j.all
	}
	if all {
		var own int64
		e = tx.QueryRowContext(ctx, "SELECT reserved_at FROM mention_reservations WHERE scope=? AND job_key=?", scope, j.key).Scan(&own)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return "", false, false, e
		}
		if errors.Is(e, sql.ErrNoRows) {
			loc := s.Location
			if loc == nil {
				loc = time.UTC
			}
			local := now.In(loc)
			start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
			var latest int64
			var count int
			e = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(reserved_at),0),COALESCE(SUM(CASE WHEN reserved_at>=? AND reserved_at<? THEN 1 ELSE 0 END),0) FROM mention_reservations WHERE scope=?", start.Unix(), start.AddDate(0, 0, 1).Unix(), scope).Scan(&latest, &count)
			if e != nil {
				return "", false, false, e
			}
			limit := s.MentionDailyLimit
			if limit <= 0 {
				limit = 3
			}
			if count >= limit || (latest > 0 && now.Sub(time.Unix(latest, 0)) < mentionCooldown) {
				all = false
			}
			if all {
				if _, e = tx.ExecContext(ctx, "INSERT INTO mention_reservations VALUES(?,?,?)", scope, j.key, now.Unix()); e != nil {
					return "", false, false, e
				}
			}
		} else {
			// Do not carry an old collective-mention reservation into a new local day.
			loc := s.Location
			if loc == nil {
				loc = time.UTC
			}
			if time.Unix(own, 0).In(loc).Format("2006-01-02") != now.In(loc).Format("2006-01-02") {
				all = false
			}
		}
	}
	if existing {
		if _, e = tx.ExecContext(ctx, "UPDATE scheduled_delivery SET mention_all=? WHERE scope=? AND job_key=?", all, scope, j.key); e != nil {
			return "", false, false, e
		}
		return id, all, false, tx.Commit()
	}
	id = s.Sender.NewID()
	if _, e = tx.ExecContext(ctx, "INSERT INTO scheduled_delivery(scope,job_key,message_id,mention_all) VALUES(?,?,?,?)", scope, j.key, id, all); e != nil {
		return "", false, false, e
	}
	return id, all, false, tx.Commit()
}
func (s *Scheduler) deliver(ctx context.Context, j job, now time.Time) error {
	if now.Before(j.at) || now.After(j.expires) {
		return nil
	}
	id, all, sent, e := s.reserve(ctx, j, now)
	if e != nil || sent {
		return e
	}
	// An edit disabling mentions is respected even after a failed send.
	all = all && j.all
	c, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	if e = s.Sender.SendNotice(c, j.text, id, all); e != nil {
		return e
	}
	_, e = s.DB.ExecContext(ctx, "UPDATE scheduled_delivery SET sent_at=?, mention_all=? WHERE scope=? AND job_key=?", time.Now().Unix(), all, s.scope(), j.key)
	return e
}
func (s *Scheduler) Jobs(ns []Notice, as []Activity, now time.Time) []job {
	var out []job
	valid := func(at, expires time.Time) bool { return !now.Before(at) && !now.After(expires) }
	for _, n := range ns {
		if n.Cancelled || !valid(n.At, n.At.Add(grace)) {
			continue
		}
		out = append(out, job{"notice:" + n.ID, "🔔 *" + s.Name + " — NOTIFICATIO OFFICIALIS*\n\n*" + n.Title + "*\n\n" + n.Body, n.At, n.At.Add(grace), n.All})
	}
	for _, a := range as {
		if a.Cancelled {
			continue
		}
		for _, offset := range a.Reminders {
			at := a.Start.Add(-offset)
			expires := at.Add(grace)
			if offset > 0 && expires.After(a.Start) {
				expires = a.Start
			}
			// Do not send a late pre-event reminder after the event starts.
			if offset > 0 && !now.Before(a.Start) {
				continue
			}
			if !valid(at, expires) {
				continue
			}
			text := "📅 *" + s.Name + " — COMMEMORATIO*\n\n*" + a.Title + "*\nInício: " + a.Start.In(s.Location).Format("02/01/2006 às 15:04 MST")
			if a.Place != "" {
				text += "\nLocal: " + a.Place
			}
			if a.Body != "" {
				text += "\n\n" + a.Body
			}
			text += "\n\nCalendário oficial: " + updates.SourceURL(s.Repo, s.Branch, s.Path)
			key := fmt.Sprintf("activity:%s:%d:%d", a.ID, a.Start.Unix(), int64(offset))
			out = append(out, job{key, text, at, expires, a.All})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out
}
func (s *Scheduler) snapshot(as []Activity, ok bool) {
	s.mu.Lock()
	s.activities = as
	s.calendarOK = ok
	s.mu.Unlock()
}
func (s *Scheduler) CalendarText(now time.Time, mode string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.calendarOK {
		return "Calendário temporariamente indisponível. Consulte o repositório oficial."
	}
	var b strings.Builder
	n := 0
	for _, a := range s.activities {
		if a.Cancelled || a.Start.Before(now) || (mode == "!$agenda" && a.Start.In(s.Location).Format("2006-01-02") != now.In(s.Location).Format("2006-01-02")) {
			continue
		}
		fmt.Fprintf(&b, "• *%s*\n  %s", a.Title, a.Start.In(s.Location).Format("02/01/2006 às 15:04 MST"))
		if a.Duration > 0 {
			fmt.Fprintf(&b, " — %s", a.Duration)
		}
		if a.Place != "" {
			fmt.Fprintf(&b, "\n  Local: %s", a.Place)
		}
		b.WriteString("\n\n")
		n++
		if n == 20 || mode == "!$proxima" {
			break
		}
	}
	if n == 0 {
		b.WriteString("Nenhuma atividade futura registrada.\n\n")
	}
	return strings.TrimSpace(b.String()) + "\n\nCalendário oficial: " + updates.SourceURL(s.Repo, s.Branch, s.Path)
}
func (s *Scheduler) Run(ctx context.Context) {
	var ns []Notice
	var as []Activity
	var nextN, nextC time.Time
	noticeOK := false
	var etag string
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		if !now.Before(nextN) {
			// An unavailable private repository is fail-closed; never send from a stale snapshot.
			loaded, e := s.Notices.Read(ctx)
			noticeOK = e == nil
			ns = loaded
			if e != nil {
				s.Logf("private notice poll failed: %v", e)
			}
			nextN = now.Add(s.Interval)
		}
		if !now.Before(nextC) {
			f, e := s.Calendar.GetFile(ctx, s.Repo, s.Branch, s.Path, etag)
			if e == nil && !f.NotModified {
				as, e = ParseCalendar(string(f.Content), s.Location)
			}
			if e != nil {
				as = nil
				etag = ""
				s.snapshot(nil, false)
				s.Logf("calendar poll failed: %v", e)
			} else {
				if !f.NotModified {
					etag = f.ETag
				}
				s.snapshot(as, true)
			}
			nextC = now.Add(max(3*time.Minute, s.Interval))
		}
		if s.Sender.Connected() {
			// Refresh private notices immediately before a due dispatch, so
			// cancelled/reagended notices from GitHub or DM are not replayed.
			count := 0
			for _, j := range s.Jobs(nil, as, time.Now()) {
				sent, e := s.jobSent(ctx, j.key)
				if e != nil {
					break
				}
				if sent {
					continue
				}
				if count >= 10 {
					break
				}
				count++
				if e := s.deliver(ctx, j, time.Now()); e != nil {
					s.Logf("calendar reminder delivery failed: %v", e)
					break
				}
			}
			if noticeOK && len(s.Jobs(ns, nil, time.Now())) > 0 {
				s.Mutation.Lock()
				fresh, e := s.Notices.Read(ctx)
				if e == nil {
					ns = fresh
					// Bound each pass to avoid a backlog burst.
					count := 0
					for _, j := range s.Jobs(ns, nil, time.Now()) {
						sent, checkErr := s.jobSent(ctx, j.key)
						if checkErr != nil {
							break
						}
						if sent {
							continue
						}
						if count >= 10 {
							break
						}
						count++
						if e = s.deliver(ctx, j, time.Now()); e != nil {
							s.Logf("notice delivery failed: %v", e)
							break
						}
					}
				} else {
					noticeOK = false
					s.Logf("notice refresh failed: %v", e)
				}
				s.Mutation.Unlock()
				// Already-sent entries are excluded from subsequent dispatch refreshes.
				filtered := ns[:0]
				for _, n := range ns {
					sent, e := s.Sent(ctx, n.ID)
					if e != nil || !sent {
						filtered = append(filtered, n)
					}
				}
				ns = filtered
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.Wake:
			nextN = time.Time{}
		}
	}
}
