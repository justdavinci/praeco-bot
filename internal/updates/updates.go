package updates

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
)

type Entry struct{ Key, Date, Title, Body string }

func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func (e Entry) Hash() string { return digest(e.Date + "\x00" + e.Title + "\x00" + e.Body) }

var idMarker = regexp.MustCompile(`^\s*<!--\s*praeco:id=([A-Za-z0-9._-]+)\s*-->\s*$`)
var dateHeading = regexp.MustCompile(`(?i)^(\d{1,2}\s+de\s+.+\s+de\s+\d{4}|\d{4}-\d{2}-\d{2}|\d{1,2}/\d{1,2}/\d{4})$`)

// Parse supports dated ## headings and ### announcements, or flat ## entries.
// Headings inside fenced code blocks do not create announcements.
func Parse(markdown string) ([]Entry, error) {
	var entries []Entry
	keys := map[string]bool{}
	var date, title, customID string
	var body []string
	var fenced string
	flush := func() error {
		if title == "" {
			body = nil
			customID = ""
			return nil
		}
		key := customID
		if key == "" {
			key = digest(strings.ToLower(strings.TrimSpace(date)) + "\x00" + strings.ToLower(strings.TrimSpace(title)))
		}
		if keys[key] {
			return fmt.Errorf("duplicate announcement heading or id: %q", title)
		}
		keys[key] = true
		entries = append(entries, Entry{Key: key, Date: date, Title: title, Body: strings.TrimSpace(strings.Join(body, "\n"))})
		title, customID = "", ""
		body = nil
		return nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			if fenced == "" {
				fenced = trim[:3]
			} else if strings.HasPrefix(trim, fenced) {
				fenced = ""
			}
			if title != "" {
				body = append(body, line)
			}
			continue
		}
		if fenced != "" {
			if title != "" {
				body = append(body, line)
			}
			continue
		}
		if strings.HasPrefix(line, "## ") {
			if err := flush(); err != nil {
				return nil, err
			}
			h := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			date = ""
			if dateHeading.MatchString(h) {
				date = h
			} else {
				title = h
			}
			continue
		}
		if strings.HasPrefix(line, "### ") {
			if err := flush(); err != nil {
				return nil, err
			}
			title = strings.TrimSpace(strings.TrimPrefix(line, "### "))
			continue
		}
		if title != "" {
			if m := idMarker.FindStringSubmatch(line); m != nil {
				if customID != "" {
					return nil, errors.New("multiple praeco IDs on one announcement")
				}
				customID = m[1]
				continue
			}
			body = append(body, line)
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return entries, nil
}

func SourceURL(repo, branch, path string) string {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return "https://github.com/" + repo + "/blob/" + url.PathEscape(branch) + "/" + strings.Join(parts, "/")
}

var markdownLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

func readable(s, source string) string {
	s = markdownLink.ReplaceAllStringFunc(s, func(m string) string {
		match := markdownLink.FindStringSubmatch(m)
		u, err := url.Parse(match[2])
		if err != nil {
			return match[1]
		}
		base, _ := url.Parse(source)
		if u.Scheme == "" {
			u = base.ResolveReference(u)
		}
		if u.Scheme != "https" && u.Scheme != "http" {
			return match[1]
		}
		return match[1] + " (" + u.String() + ")"
	})
	return strings.ReplaceAll(s, "**", "*")
}

// Split into safe text-sized chunks, preserving long unbroken strings too.
func Split(s string, max int) []string {
	var out []string
	r := []rune(s)
	for len(r) > max {
		cut := max
		for i := max - 1; i > max/2; i-- {
			if r[i] == '\n' || r[i] == ' ' {
				cut = i + 1
				break
			}
		}
		out = append(out, strings.TrimSpace(string(r[:cut])))
		r = r[cut:]
	}
	if len(r) > 0 {
		out = append(out, strings.TrimSpace(string(r)))
	}
	return out
}
func Render(name, source string, e Entry, edited bool) []string {
	label := "COMUNICADO INSTITUCIONAL"
	if edited {
		label = "ATUALIZAÇÃO DE COMUNICADO"
	}
	head := "🏛️ *" + name + " — " + label + "*\n\n*" + readable(e.Title, source) + "*"
	if e.Date != "" {
		head += "\nData: " + e.Date
	}
	body := readable(e.Body, source)
	if body == "" {
		body = "Consulte o registro oficial."
	}
	parts := Split(body, 2600)
	out := make([]string, 0, len(parts))
	for i, p := range parts {
		h := head
		if len(parts) > 1 {
			h += fmt.Sprintf("\nParte %d/%d", i+1, len(parts))
		}
		out = append(out, h+"\n\n"+p+"\n\nRegistro oficial: "+source)
	}
	return out
}

type State struct{ DB *sql.DB }

func NewState(db *sql.DB) (*State, error) {
	_, err := db.Exec(`
	CREATE TABLE IF NOT EXISTS monitor_initialized(scope TEXT PRIMARY KEY);
	CREATE TABLE IF NOT EXISTS monitor_seen(scope TEXT NOT NULL, entry_key TEXT NOT NULL, hash TEXT NOT NULL, PRIMARY KEY(scope,entry_key));
	CREATE TABLE IF NOT EXISTS monitor_outbox(seq INTEGER PRIMARY KEY AUTOINCREMENT, scope TEXT NOT NULL, message_id TEXT NOT NULL UNIQUE, text TEXT NOT NULL);
	`)
	if err != nil {
		return nil, err
	}
	return &State{db}, nil
}

type Pending struct {
	Seq      int64
	ID, Text string
}

// Ingest stores seen hashes and the pending messages in the same transaction.
// The initial snapshot is a baseline by default, not a bulk announcement.
func (s *State) Ingest(ctx context.Context, scope, name, source string, entries []Entry, announceExisting, announceEdits bool, newID func() string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var initial int
	err = tx.QueryRowContext(ctx, "SELECT 1 FROM monitor_initialized WHERE scope=?", scope).Scan(&initial)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	first := initial != 1
	// Source changelogs commonly list newest first. Deliver oldest first.
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		h := e.Hash()
		var old string
		err = tx.QueryRowContext(ctx, "SELECT hash FROM monitor_seen WHERE scope=? AND entry_key=?", scope, e.Key).Scan(&old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		isNew := errors.Is(err, sql.ErrNoRows)
		edited := !isNew && old != h
		if (first && announceExisting) || (!first && (isNew || (edited && announceEdits))) {
			for _, msg := range Render(name, source, e, edited) {
				if _, err = tx.ExecContext(ctx, "INSERT INTO monitor_outbox(scope,message_id,text) VALUES(?,?,?)", scope, newID(), msg); err != nil {
					return err
				}
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO monitor_seen(scope,entry_key,hash) VALUES(?,?,?) ON CONFLICT(scope,entry_key) DO UPDATE SET hash=excluded.hash", scope, e.Key, h); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO monitor_initialized(scope) VALUES(?)", scope); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *State) Next(ctx context.Context, scope string) (Pending, bool, error) {
	var p Pending
	err := s.DB.QueryRowContext(ctx, "SELECT seq,message_id,text FROM monitor_outbox WHERE scope=? ORDER BY seq LIMIT 1", scope).Scan(&p.Seq, &p.ID, &p.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}
func (s *State) Ack(ctx context.Context, scope string, seq int64) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM monitor_outbox WHERE scope=? AND seq=?", scope, seq)
	return err
}

type Fetcher interface {
	GetFile(context.Context, string, string, string, string) (githubapi.File, error)
}
type Sender interface {
	Connected() bool
	NewID() string
	Send(context.Context, string, string) error
}
type Monitor struct {
	Fetcher                         Fetcher
	Sender                          Sender
	State                           *State
	Name, Repo, Branch, Path, Group string
	Interval                        time.Duration
	AnnounceExisting, AnnounceEdits bool
	Logf                            func(string, ...any)
}

func (m *Monitor) scope() string {
	return digest(m.Group + "\x00" + m.Repo + "\x00" + m.Branch + "\x00" + m.Path)
}
func (m *Monitor) Run(ctx context.Context) {
	var etag string
	scope := m.scope()
	source := SourceURL(m.Repo, m.Branch, m.Path)
	for {
		if ctx.Err() != nil {
			return
		}
		delay := m.Interval
		f, err := m.Fetcher.GetFile(ctx, m.Repo, m.Branch, m.Path, etag)
		if err != nil {
			m.Logf("announcement poll failed: %v", err)
			if githubapi.IsStatus(err, 403) || githubapi.IsStatus(err, 429) {
				delay = max(delay, 5*time.Minute)
			}
		} else if !f.NotModified {
			entries, e := Parse(string(f.Content))
			if e == nil {
				e = m.State.Ingest(ctx, scope, m.Name, source, entries, m.AnnounceExisting, m.AnnounceEdits, m.Sender.NewID)
			}
			if e != nil {
				m.Logf("announcement snapshot rejected: %v", e)
			} else {
				etag = f.ETag
			}
		}
		// Drain existing outbox even if a poll failed. Retries reuse the
		// message ID; absolute exactly-once delivery is not guaranteed.
		for i := 0; i < 20 && m.Sender.Connected() && ctx.Err() == nil; i++ {
			p, ok, e := m.State.Next(ctx, scope)
			if e != nil {
				m.Logf("outbox read failed: %v", e)
				break
			}
			if !ok {
				break
			}
			sendCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			e = m.Sender.Send(sendCtx, p.Text, p.ID)
			cancel()
			if e != nil {
				m.Logf("announcement send failed; queued for retry: %v", e)
				break
			}
			if e = m.State.Ack(ctx, scope, p.Seq); e != nil {
				m.Logf("outbox acknowledgement failed: %v", e)
				break
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
