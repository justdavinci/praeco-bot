package provocation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/ledger"
)

// Letter accepts a single alternative, case-insensitively.
func Letter(text string) string {
	letter := strings.ToUpper(strings.TrimSpace(text))
	if len(letter) == 1 && letter[0] >= 'A' && letter[0] <= 'E' {
		return letter
	}
	return ""
}

// QuizKey reads the existing private bank format, without exposing the key
// in the outgoing prompt. Older free-text curiosities remain ungraded.
func (q Question) QuizKey() string {
	if q.Discipline != "curiositates" {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(q.Prompt), "\n")
	if len(lines) < 6 {
		return ""
	}
	for i, line := range lines[len(lines)-5:] {
		prefix := string(rune('A'+i)) + " - "
		if !strings.HasPrefix(line, prefix) || strings.TrimSpace(strings.TrimPrefix(line, prefix)) == "" {
			return ""
		}
	}
	first, _, _ := strings.Cut(strings.TrimSpace(q.Answer), "\n")
	first = strings.TrimSpace(first)
	key, ok := strings.CutPrefix(first, "Alternativa ")
	if !ok || !strings.HasSuffix(key, ".") {
		return ""
	}
	return Letter(strings.TrimSuffix(key, "."))
}

func (g *Game) initQuiz() error {
	_, err := g.DB.Exec(`
CREATE TABLE IF NOT EXISTS quiz_aliases (
  scope TEXT NOT NULL, alias TEXT NOT NULL, member_id TEXT NOT NULL,
  PRIMARY KEY(scope,alias)
);
CREATE TABLE IF NOT EXISTS quiz_answers (
  scope TEXT NOT NULL, prompt_id TEXT NOT NULL, member_id TEXT NOT NULL,
  name TEXT NOT NULL, letter TEXT NOT NULL CHECK(letter IN ('A','B','C','D','E')),
  correct INTEGER NOT NULL CHECK(correct IN (0,1)),
  graded INTEGER NOT NULL DEFAULT 0 CHECK(graded IN (0,1)),
  answered_at INTEGER NOT NULL,
  response_ms INTEGER CHECK(response_ms >= 0),
  speed_bonus INTEGER NOT NULL DEFAULT 0 CHECK(speed_bonus BETWEEN 0 AND 50),
  category TEXT NOT NULL DEFAULT 'sem_categoria',
  penalty INTEGER NOT NULL DEFAULT 0 CHECK(penalty>=0 AND (correct=0 OR penalty=0)),
  PRIMARY KEY(scope,prompt_id,member_id)
);
CREATE INDEX IF NOT EXISTS quiz_answers_member ON quiz_answers(scope,member_id,graded);
CREATE TABLE IF NOT EXISTS quiz_portrait_consent (
 scope TEXT NOT NULL, member_id TEXT NOT NULL, allowed INTEGER NOT NULL CHECK(allowed IN (0,1)),
 changed_at INTEGER NOT NULL, PRIMARY KEY(scope,member_id)
);
CREATE TABLE IF NOT EXISTS quiz_custom_portraits (
 scope TEXT NOT NULL, member_id TEXT NOT NULL, jpeg BLOB CHECK(jpeg IS NULL OR length(jpeg) BETWEEN 1 AND 524288),
 changed_at INTEGER NOT NULL, PRIMARY KEY(scope,member_id)
);
`)
	if err != nil {
		return err
	}
	// Preserve existing scores; historical responses have no reliable duration.
	tx, err := g.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query("PRAGMA table_info(quiz_answers)")
	if err != nil {
		return err
	}
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var def sql.NullString
		if err = rows.Scan(&cid, &name, &kind, &notnull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if !columns["response_ms"] {
		if _, err = tx.Exec("ALTER TABLE quiz_answers ADD COLUMN response_ms INTEGER CHECK(response_ms >= 0)"); err != nil {
			return err
		}
	}
	if !columns["speed_bonus"] {
		if _, err = tx.Exec("ALTER TABLE quiz_answers ADD COLUMN speed_bonus INTEGER NOT NULL DEFAULT 0 CHECK(speed_bonus BETWEEN 0 AND 50)"); err != nil {
			return err
		}
	}
	if !columns["category"] {
		if _, err = tx.Exec("ALTER TABLE quiz_answers ADD COLUMN category TEXT NOT NULL DEFAULT 'sem_categoria'"); err != nil {
			return err
		}
	}
	// Previously recorded wrong answers were worth zero and must stay that way.
	if !columns["penalty"] {
		if _, err = tx.Exec("ALTER TABLE quiz_answers ADD COLUMN penalty INTEGER NOT NULL DEFAULT 0 CHECK(penalty>=0 AND (correct=0 OR penalty=0))"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// resolveMember links only aliases supplied by verified group membership.
// If previously independent aliases are later linked, merge their histories,
// keeping the earliest answer for each challenge and avoiding double counts.
func (g *Game) resolveMember(ctx context.Context, tx *sql.Tx, ids []string) (string, error) {
	aliases := hashes(ids)
	if len(aliases) == 0 {
		return "", errors.New("missing verified member identity")
	}
	sort.Strings(aliases)
	known := map[string]bool{}
	for _, alias := range aliases {
		var member string
		err := tx.QueryRowContext(ctx, "SELECT member_id FROM quiz_aliases WHERE scope=? AND alias=?", g.scope(), alias).Scan(&member)
		if err == nil {
			known[member] = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	var members []string
	for id := range known {
		members = append(members, id)
	}
	sort.Strings(members)
	member := aliases[0]
	if len(members) > 0 {
		member = members[0]
	}
	for _, other := range members {
		if other == member {
			continue
		}
		// When aliases become linked, retain the earliest submission.
		_, err := tx.ExecContext(ctx, `
INSERT INTO quiz_answers(scope,prompt_id,member_id,name,letter,correct,graded,answered_at,response_ms,speed_bonus,category,penalty)
SELECT scope,prompt_id,?,name,letter,correct,graded,answered_at,response_ms,speed_bonus,category,penalty FROM quiz_answers WHERE scope=? AND member_id=?
ON CONFLICT(scope,prompt_id,member_id) DO UPDATE SET name=excluded.name,letter=excluded.letter,correct=excluded.correct,graded=excluded.graded,answered_at=excluded.answered_at,response_ms=excluded.response_ms,speed_bonus=excluded.speed_bonus,category=excluded.category,penalty=excluded.penalty
WHERE excluded.answered_at < quiz_answers.answered_at`, member, g.scope(), other)
		if err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM quiz_answers WHERE scope=? AND member_id=?", g.scope(), other); err != nil {
			return "", err
		}
		// Merge consent with the newest explicit decision; denial wins equal timestamps.
		if _, err = tx.ExecContext(ctx, `
INSERT INTO quiz_portrait_consent(scope,member_id,allowed,changed_at)
SELECT scope,?,allowed,changed_at FROM quiz_portrait_consent WHERE scope=? AND member_id=?
ON CONFLICT(scope,member_id) DO UPDATE SET allowed=excluded.allowed,changed_at=excluded.changed_at
WHERE excluded.changed_at>quiz_portrait_consent.changed_at OR (excluded.changed_at=quiz_portrait_consent.changed_at AND excluded.allowed=0)`, member, g.scope(), other); err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM quiz_portrait_consent WHERE scope=? AND member_id=?", g.scope(), other); err != nil {
			return "", err
		}
		// Uploaded portraits have their own timeline. A removal wins equal
		// timestamps, so merging aliases cannot silently resurrect a deleted image.
		if _, err = tx.ExecContext(ctx, `
INSERT INTO quiz_custom_portraits(scope,member_id,jpeg,changed_at)
SELECT scope,?,jpeg,changed_at FROM quiz_custom_portraits WHERE scope=? AND member_id=?
ON CONFLICT(scope,member_id) DO UPDATE SET jpeg=excluded.jpeg,changed_at=excluded.changed_at
WHERE excluded.changed_at>quiz_custom_portraits.changed_at OR (excluded.changed_at=quiz_custom_portraits.changed_at AND excluded.jpeg IS NULL)`, member, g.scope(), other); err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM quiz_custom_portraits WHERE scope=? AND member_id=?", g.scope(), other); err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE quiz_aliases SET member_id=? WHERE scope=? AND member_id=?", member, g.scope(), other); err != nil {
			return "", err
		}
	}
	for _, alias := range aliases {
		if _, err := tx.ExecContext(ctx, "INSERT INTO quiz_aliases(scope,alias,member_id) VALUES(?,?,?) ON CONFLICT(scope,alias) DO UPDATE SET member_id=excluded.member_id", g.scope(), alias, member); err != nil {
			return "", err
		}
	}
	return member, nil
}

func (g *Game) quizOpen(a *active, quote string) bool {
	return a != nil && a.Started && !a.Reveal && quote != "" &&
		a.PromptID == quote && g.now().UnixMilli() < a.Expires && a.Question.QuizKey() != ""
}

// AcceptsReply is a cheap preflight to avoid a membership lookup for unrelated
// replies. RecordAnswer rechecks the challenge under the same game lock.
func (g *Game) AcceptsReply(ctx context.Context, quote string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	a, err := g.get(ctx)
	if err != nil {
		g.log(err)
		return false
	}
	return g.quizOpen(a, quote)
}

// RecordAnswer is silent. Only the first valid, quoted answer counts.
func (g *Game) RecordAnswer(ctx context.Context, quote, text string, ids []string, name string) (bool, error) {
	return g.RecordAnswerAt(ctx, quote, text, ids, name, time.Time{})
}

// RecordAnswerAt measures when the inbound event reached the bot, before
// queueing and membership verification, rather than when the SQL write ran.
func (g *Game) RecordAnswerAt(ctx context.Context, quote, text string, ids []string, name string, receivedAt time.Time) (bool, error) {
	letter := Letter(text)
	if letter == "" || len(hashes(ids)) == 0 {
		return false, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	a, err := g.get(ctx)
	if err != nil || !g.quizOpen(a, quote) {
		return false, err
	}
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	member, err := g.resolveMember(ctx, tx, ids)
	if err != nil {
		return false, err
	}
	name = ledger.Clean(name, 80)
	if name == "" {
		name = "Membro"
	}
	now := g.now()
	if now.UnixMilli() >= a.Expires {
		return false, nil
	}
	if receivedAt.IsZero() || receivedAt.After(now) {
		receivedAt = now
	}
	start := time.UnixMilli(a.Expires).Add(-time.Duration(a.Minutes) * time.Minute)
	// A reply can reach the event handler just before the send acknowledgement.
	// Clamp to zero and round to one tenth of a second for consistent ties.
	elapsed := max(time.Duration(0), receivedAt.Sub(start)).Round(100 * time.Millisecond).Milliseconds()
	correct := letter == a.Question.QuizKey()
	// Podium bonuses are awarded only when the challenge closes.
	bonus := 0
	penalty := 0
	if !correct {
		penalty = a.WrongPenalty
	}
	category := a.Question.Category
	if category == "" {
		category = Unclassified
	}
	r, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO quiz_answers(scope,prompt_id,member_id,name,letter,correct,answered_at,response_ms,speed_bonus,category,penalty) VALUES(?,?,?,?,?,?,?,?,?,?,?)",
		g.scope(), a.PromptID, member, name, letter, correct, receivedAt.UnixMilli(), elapsed, bonus, category, penalty)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, tx.Commit()
}

const (
	correctPoints      = 100
	wrongAnswerPenalty = 40
)

var podiumBonuses = [...]int{50, 25, 10}

// Rank at closure, not at submission. Reset pending bonuses from older versions
// and set each award exactly once, even if delivery is retried.
func (g *Game) preparePodium(ctx context.Context, a *active) error {
	if a.Question.QuizKey() == "" {
		return nil
	}
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only the pending round is affected. Previously graded answers are preserved.
	if _, err = tx.ExecContext(ctx, "UPDATE quiz_answers SET speed_bonus=0 WHERE scope=? AND prompt_id=? AND graded=0", g.scope(), a.PromptID); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT member_id FROM quiz_answers WHERE scope=? AND prompt_id=? AND graded=0 AND correct=1 AND response_ms IS NOT NULL ORDER BY response_ms,answered_at,rowid LIMIT 3", g.scope(), a.PromptID)
	if err != nil {
		return err
	}
	var winners []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		winners = append(winners, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for i, id := range winners {
		if _, err = tx.ExecContext(ctx, "UPDATE quiz_answers SET speed_bonus=? WHERE scope=? AND prompt_id=? AND member_id=? AND graded=0", podiumBonuses[i], g.scope(), a.PromptID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func podiumMedal(bonus int) string {
	switch bonus {
	case 50:
		return "🥇 1º"
	case 25:
		return "🥈 2º"
	case 10:
		return "🥉 3º"
	default:
		return ""
	}
}

type Stats struct {
	Correct           int
	Wrong             int
	SpeedBonus        int
	PenaltyPoints     int
	TimedAnswers      int
	TimedCorrect      int
	TotalResponseMS   int64
	CorrectResponseMS int64
	BestCorrectMS     int64
}

func (s Stats) Total() int      { return s.Correct + s.Wrong }
func (s Stats) BasePoints() int { return correctPoints * s.Correct }
func (s Stats) Points() int     { return s.BasePoints() + s.SpeedBonus - s.PenaltyPoints }

func (s Stats) AverageResponse() string {
	if s.TimedAnswers == 0 {
		return "Sem tempo registrado"
	}
	return FormatResponseTime(s.TotalResponseMS / int64(s.TimedAnswers))
}
func (s Stats) AverageCorrect() string {
	if s.TimedCorrect == 0 {
		return "Sem tempo registrado"
	}
	return FormatResponseTime(s.CorrectResponseMS / int64(s.TimedCorrect))
}
func (s Stats) BestCorrect() string {
	if s.TimedCorrect == 0 {
		return "Sem tempo registrado"
	}
	return FormatResponseTime(s.BestCorrectMS)
}

func FormatResponseTime(ms int64) string {
	tenths := max(int64(0), (ms+50)/100)
	minutes := tenths / 600
	seconds := tenths / 10 % 60
	fraction := tenths % 10
	if minutes > 0 {
		return fmt.Sprintf("%dmin %02d,%ds", minutes, seconds, fraction)
	}
	return fmt.Sprintf("%d,%ds", seconds, fraction)
}

func (g *Game) quizResults(ctx context.Context, a *active) (string, error) {
	if a.Question.QuizKey() == "" {
		return "", nil
	}
	rows, err := g.DB.QueryContext(ctx, "SELECT name,letter,correct,response_ms,speed_bonus,penalty FROM quiz_answers WHERE scope=? AND prompt_id=? ORDER BY response_ms IS NULL,response_ms,answered_at,rowid", g.scope(), a.PromptID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var right, wrong []string
	var winner, winnerTime string
	for rows.Next() {
		var name, letter string
		var correct bool
		var elapsed sql.NullInt64
		var bonus, penalty int
		if err = rows.Scan(&name, &letter, &correct, &elapsed, &bonus, &penalty); err != nil {
			return "", err
		}
		latency := "sem tempo registrado"
		if elapsed.Valid {
			latency = FormatResponseTime(elapsed.Int64)
		}
		line := fmt.Sprintf("• %s — %s — %s", name, letter, latency)
		if correct {
			award := ""
			if medal := podiumMedal(bonus); medal != "" {
				award = fmt.Sprintf(" — %s (+%d bônus)", medal, bonus)
			}
			right = append(right, fmt.Sprintf("%s — %d pts%s", line, correctPoints+bonus, award))
			if bonus == podiumBonuses[0] && elapsed.Valid {
				winner, winnerTime = name, latency
			}
		} else {
			wrong = append(wrong, fmt.Sprintf("%s — %d pts", line, -penalty))
		}
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if len(right)+len(wrong) == 0 {
		return "\n\n_Nenhuma resposta registrada._", nil
	}
	format := func(names []string) string {
		if len(names) == 0 {
			return "—"
		}
		return strings.Join(names, "\n")
	}
	highlight := ""
	if winner != "" {
		highlight = fmt.Sprintf("\n\n⚡ *Acerto mais rápido:* %s — %s", winner, winnerTime)
	}
	return fmt.Sprintf("\n\n📊 *RESULTATA — %d resposta(s)*%s\n\n✅ *Acertaram (%d)*\n%s\n\n❌ *Erraram (%d)*\n%s", len(right)+len(wrong), highlight, len(right), format(right), len(wrong), format(wrong)), nil
}

// Finish atomically finalizes scores and releases the active challenge.
// Retries and crashes after WhatsApp acknowledgement do not add points twice.
func (g *Game) finish(ctx context.Context, a *active) error {
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE quiz_answers SET graded=1 WHERE scope=? AND prompt_id=?", g.scope(), a.PromptID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM provocation_active WHERE scope=? AND prompt_id=?", g.scope(), a.PromptID); err != nil {
		return err
	}
	return tx.Commit()
}
