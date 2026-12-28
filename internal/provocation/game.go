package provocation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/justdavinci/praeco-bot/internal/ledger"
)

const duration = 5 * time.Minute

type Sender interface {
	Connected() bool
	NewID() string
	Send(context.Context, string, string) error
}
type Game struct {
	DB     *sql.DB
	Source Source
	Sender Sender
	Group  string
	Now    func() time.Time
	Logf   func(string, ...any)
	mu     sync.Mutex
}
type active struct {
	Question                   Question
	Owners                     []string
	Name, PromptID, SolutionID string
	Created, Expires           int64
	Started, Reveal            bool
}

func (g *Game) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}
func (g *Game) scope() string { return ledger.Fingerprint(g.Group) }
func (g *Game) Init() error {
	_, e := g.DB.Exec(`
 CREATE TABLE IF NOT EXISTS provocation_active(scope TEXT PRIMARY KEY, question TEXT NOT NULL, owners TEXT NOT NULL, name TEXT NOT NULL, prompt_id TEXT NOT NULL, solution_id TEXT NOT NULL, created INTEGER NOT NULL, expires INTEGER NOT NULL, started INTEGER NOT NULL DEFAULT 0, reveal INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS provocation_history(scope TEXT NOT NULL,question_id TEXT NOT NULL,seq INTEGER NOT NULL,PRIMARY KEY(scope,question_id));
 `)
	return e
}
func (g *Game) get(ctx context.Context) (*active, error) {
	var a active
	var q, owners string
	e := g.DB.QueryRowContext(ctx, "SELECT question,owners,name,prompt_id,solution_id,created,expires,started,reveal FROM provocation_active WHERE scope=?", g.scope()).Scan(&q, &owners, &a.Name, &a.PromptID, &a.SolutionID, &a.Created, &a.Expires, &a.Started, &a.Reveal)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal([]byte(q), &a.Question); e != nil {
		return nil, e
	}
	if e = json.Unmarshal([]byte(owners), &a.Owners); e != nil {
		return nil, e
	}
	return &a, nil
}
func (g *Game) remove(ctx context.Context, a *active) error {
	_, e := g.DB.ExecContext(ctx, "DELETE FROM provocation_active WHERE scope=? AND prompt_id=?", g.scope(), a.PromptID)
	return e
}
func hashes(ids []string) []string {
	h := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			h = append(h, ledger.Fingerprint(id))
		}
	}
	return h
}
func (a *active) owned(ids []string) bool {
	for _, id := range hashes(ids) {
		for _, owner := range a.Owners {
			if id == owner {
				return true
			}
		}
	}
	return false
}
func (g *Game) choose(ctx context.Context, all []Question, f Filter) (Question, bool, error) {
	rows, e := g.DB.QueryContext(ctx, "SELECT question_id,seq FROM provocation_history WHERE scope=?", g.scope())
	if e != nil {
		return Question{}, false, e
	}
	history := map[string]int64{}
	for rows.Next() {
		var id string
		var i int64
		if e = rows.Scan(&id, &i); e != nil {
			rows.Close()
			return Question{}, false, e
		}
		history[id] = i
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return Question{}, false, e
	}
	var options []Question
	var earliest int64
	for _, q := range all {
		if !f.Matches(q) {
			continue
		}
		n := history[q.ID]
		if len(options) == 0 || n < earliest {
			earliest = n
			options = []Question{q}
		} else if n == earliest {
			options = append(options, q)
		}
	}
	if len(options) == 0 {
		return Question{}, false, nil
	}
	return options[rand.IntN(len(options))], true, nil
}
func (g *Game) prompt(a *active) string {
	q := a.Question
	return fmt.Sprintf("⚔️ *PROVOCATIO — %s*\n\n*Disciplina:* %s\n*Dificuldade:* %s\n\n%s\n\nSolicitado por: %s\nPrazo: 5 minutos.\n\nDiscuta no grupo. O solicitante, um administrador ou o Monarca pode usar *!$solutio*.", q.ID, q.DisciplineLabel(), q.DifficultyLabel(), q.Prompt, a.Name)
}
func (g *Game) solution(a *active) string {
	q := a.Question
	s := fmt.Sprintf("📜 *SOLUTIO — %s*\n\n%s", q.ID, q.Answer)
	if q.Source != "" {
		s += "\n\n*Fonte do exercício:* " + q.Source
	}
	return s + "\n\n✅ Desafio encerrado."
}
func (g *Game) status(a *active) string {
	if a == nil {
		return "Não há uma provocatio em andamento. Use !$provocatio para iniciar."
	}
	if !a.Started {
		return "⏳ *PROVOCATIO IN CURSU*\n\nO desafio está aguardando confirmação de envio."
	}
	left := time.UnixMilli(a.Expires).Sub(g.now())
	if a.Reveal || left <= 0 {
		return "⏳ *PROVOCATIO IN CURSU*\n\nO desafio terminou. A resolução está aguardando envio."
	}
	left = left.Round(time.Second)
	if left < time.Second {
		left = time.Second
	}
	return fmt.Sprintf("⏳ *PROVOCATIO IN CURSU — %s*\n\nSolicitado por: %s\nDisciplina: %s\nDificuldade: %s\nTempo restante: %dm %02ds.", a.Question.ID, a.Name, a.Question.DisciplineLabel(), a.Question.DifficultyLabel(), int(left/time.Minute), int(left/time.Second)%60)
}

// advanceLocked delivers a persisted pending prompt or solution with a stable
// message ID. It never holds a SQL transaction while calling the transport.
func (g *Game) advanceLocked(ctx context.Context, a *active) error {
	if a == nil {
		return nil
	}
	if !a.Started {
		if !g.Sender.Connected() {
			if g.now().UnixMilli() >= a.Expires {
				return g.remove(ctx, a)
			}
			return nil
		}
		// Retry the identical ID, including after a restart. A persisted ack is deduped
		// by the shared safety queue. Do not start a stale undelivered challenge.
		if g.now().UnixMilli() >= a.Expires {
			return g.remove(ctx, a)
		}
		if e := g.Sender.Send(ctx, g.prompt(a), a.PromptID); e != nil {
			return e
		}
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tx, e := g.DB.BeginTx(c, nil)
		if e != nil {
			return e
		}
		defer tx.Rollback()
		_, e = tx.ExecContext(c, "UPDATE provocation_active SET started=1,expires=? WHERE scope=? AND prompt_id=?", g.now().Add(duration).UnixMilli(), g.scope(), a.PromptID)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(c, `INSERT INTO provocation_history(scope,question_id,seq) VALUES(?,?,(SELECT COALESCE(MAX(seq),0)+1 FROM provocation_history WHERE scope=?)) ON CONFLICT(scope,question_id) DO UPDATE SET seq=excluded.seq`, g.scope(), a.Question.ID, g.scope())
		if e != nil {
			return e
		}
		return tx.Commit()
	}
	if !a.Reveal && g.now().UnixMilli() < a.Expires {
		return nil
	}
	if !g.Sender.Connected() {
		return nil
	}
	if e := g.Sender.Send(ctx, g.solution(a), a.SolutionID); e != nil {
		return e
	}
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return g.remove(c, a)
}
func (g *Game) log(e error) {
	if e != nil && g.Logf != nil {
		g.Logf("provocation: %v", e)
	}
}
func (g *Game) Start(ctx context.Context, args string, ids []string, name string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	a, e := g.get(ctx)
	if e != nil {
		g.log(e)
		return "Não foi possível consultar os desafios."
	}
	if a != nil {
		// If the old challenge has expired, close it before permitting a new one.
		if a.Reveal || g.now().UnixMilli() >= a.Expires {
			if e = g.advanceLocked(ctx, a); e != nil {
				g.log(e)
				return g.status(a)
			}
			a, e = g.get(ctx)
			if e != nil {
				g.log(e)
				return "Não foi possível consultar os desafios."
			}
		}
		if a != nil {
			return g.status(a)
		}
	}
	if strings.EqualFold(strings.TrimSpace(args), "ajuda") || strings.EqualFold(strings.TrimSpace(args), "help") {
		return Help
	}
	f, e := ParseFilter(args)
	if e != nil {
		return Help
	}
	if len(hashes(ids)) == 0 || !g.Sender.Connected() {
		return ""
	}
	all, e := g.Source.Load(ctx)
	if e != nil {
		g.log(e)
		return "Banco de questões indisponível no momento."
	}
	q, ok, e := g.choose(ctx, all, f)
	if e != nil {
		g.log(e)
		return "Não foi possível selecionar uma questão."
	}
	if !ok {
		return "Não há questões cadastradas para essa combinação. Use !$provocatio ajuda."
	}
	name = ledger.Clean(name, 80)
	if name == "" {
		name = "Membro"
	}
	qJSON, e := json.Marshal(q)
	if e != nil {
		return "Não foi possível registrar o desafio."
	}
	owners, _ := json.Marshal(hashes(ids))
	now := g.now()
	a = &active{Question: q, Owners: hashes(ids), Name: name, PromptID: g.Sender.NewID(), SolutionID: g.Sender.NewID(), Created: now.UnixMilli(), Expires: now.Add(duration).UnixMilli()}
	_, e = g.DB.ExecContext(ctx, "INSERT INTO provocation_active(scope,question,owners,name,prompt_id,solution_id,created,expires) VALUES(?,?,?,?,?,?,?,?)", g.scope(), string(qJSON), string(owners), a.Name, a.PromptID, a.SolutionID, a.Created, a.Expires)
	if e != nil {
		g.log(e)
		return "Não foi possível registrar o desafio."
	}
	if e = g.advanceLocked(ctx, a); e != nil {
		g.log(e)
		return ""
	} // Do not emit extra spam on uncertain delivery.
	return ""
}
func (g *Game) Status(ctx context.Context) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	a, e := g.get(ctx)
	if e != nil {
		g.log(e)
		return "Não foi possível consultar os desafios."
	}
	return g.status(a)
}
func (g *Game) Solve(ctx context.Context, ids []string, privileged bool) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	a, e := g.get(ctx)
	if e != nil {
		g.log(e)
		return "Não foi possível consultar os desafios."
	}
	if a == nil {
		return g.status(a)
	}
	if !privileged && !a.owned(ids) {
		return "🔒 Somente quem iniciou o desafio, um administrador ou o Monarca pode revelar a resolução."
	}
	if !a.Started || a.Reveal {
		return g.status(a)
	}
	_, e = g.DB.ExecContext(ctx, "UPDATE provocation_active SET reveal=1 WHERE scope=? AND prompt_id=?", g.scope(), a.PromptID)
	if e != nil {
		g.log(e)
		return "Não foi possível solicitar a resolução."
	}
	a.Reveal = true
	if e = g.advanceLocked(ctx, a); e != nil {
		g.log(e)
	}
	return ""
}
func (g *Game) Tick(ctx context.Context) {
	g.mu.Lock()
	defer g.mu.Unlock()
	a, e := g.get(ctx)
	if e != nil {
		g.log(e)
		return
	}
	if a != nil {
		g.log(g.advanceLocked(ctx, a))
	}
}
func (g *Game) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		c, cancel := context.WithTimeout(ctx, 60*time.Second)
		g.Tick(c)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
