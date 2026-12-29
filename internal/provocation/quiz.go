package provocation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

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
  PRIMARY KEY(scope,prompt_id,member_id)
);
CREATE INDEX IF NOT EXISTS quiz_answers_member ON quiz_answers(scope,member_id,graded);
`)
	return err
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
INSERT INTO quiz_answers(scope,prompt_id,member_id,name,letter,correct,graded,answered_at)
SELECT scope,prompt_id,?,name,letter,correct,graded,answered_at FROM quiz_answers WHERE scope=? AND member_id=?
ON CONFLICT(scope,prompt_id,member_id) DO UPDATE SET name=excluded.name,letter=excluded.letter,correct=excluded.correct,graded=excluded.graded,answered_at=excluded.answered_at
WHERE excluded.answered_at < quiz_answers.answered_at`, member, g.scope(), other)
		if err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM quiz_answers WHERE scope=? AND member_id=?", g.scope(), other); err != nil {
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
	r, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO quiz_answers(scope,prompt_id,member_id,name,letter,correct,answered_at) VALUES(?,?,?,?,?,?,?)",
		g.scope(), a.PromptID, member, name, letter, letter == a.Question.QuizKey(), g.now().UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, tx.Commit()
}

type Stats struct {
	Correct int
	Wrong   int
}

func (s Stats) Total() int { return s.Correct + s.Wrong }

// Profile scores only completed challenges, never answers to an open round.
func (g *Game) Profile(ctx context.Context, ids []string) (Stats, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var s Stats
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return s, err
	}
	defer tx.Rollback()
	member, err := g.resolveMember(ctx, tx, ids)
	if err != nil {
		return s, err
	}
	err = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(correct),0), COALESCE(SUM(1-correct),0) FROM quiz_answers WHERE scope=? AND member_id=? AND graded=1", g.scope(), member).Scan(&s.Correct, &s.Wrong)
	if err != nil {
		return s, err
	}
	return s, tx.Commit()
}

func (g *Game) quizResults(ctx context.Context, a *active) (string, error) {
	if a.Question.QuizKey() == "" {
		return "", nil
	}
	rows, err := g.DB.QueryContext(ctx, "SELECT name,letter,correct FROM quiz_answers WHERE scope=? AND prompt_id=? ORDER BY lower(name),member_id", g.scope(), a.PromptID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var right, wrong []string
	for rows.Next() {
		var name, letter string
		var correct bool
		if err = rows.Scan(&name, &letter, &correct); err != nil {
			return "", err
		}
		line := fmt.Sprintf("• %s — %s", name, letter)
		if correct {
			right = append(right, line)
		} else {
			wrong = append(wrong, line)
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
	return fmt.Sprintf("\n\n📊 *RESULTATA — %d resposta(s)*\n\n✅ *Acertaram (%d)*\n%s\n\n❌ *Erraram (%d)*\n%s", len(right)+len(wrong), len(right), format(right), len(wrong), format(wrong)), nil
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
