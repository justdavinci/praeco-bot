package calculus

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/justdavinci/praeco-bot/internal/updates"
)

const Duration = time.Minute

// Briefly drain answers received before the deadline but still in the bot's
// shared command queue. No new answers are accepted during this grace period.
const maxDrain = 20 * time.Second

type Sender interface {
	Connected() bool
	NewID() string
	Send(context.Context, string, string) error
}

type submission struct {
	name, text string
	correct    bool
	elapsed    time.Duration
	received   time.Time
	ids        []string
	points, bonus int
	rapid bool
	unlocked []string
}

type outbound struct {
	id, text string
}

type round struct {
	problem           problem
	mode Mode
	level Difficulty
	closed, expired, scored bool
	promptID          string
	owners            []string
	started, deadline time.Time
	answered          map[string]bool
	answers           []submission
	pending           int
	results           []outbound
	next              int
	sending           bool
	retryAt           time.Time
}

type Game struct {
	sender Sender
	now    func() time.Time
	Logf   func(string, ...any)
	Store *Store
	mu     sync.Mutex
	active *round
	last   string
}

func New(sender Sender) *Game {
	return &Game{sender: sender, now: time.Now}
}

// Start keeps the original arithmetic-only entry point for callers.
func (g *Game) Start(ctx context.Context, level Difficulty, owners []string) string {
	return g.StartMode(ctx, Arithmetic, level, owners)
}

func (g *Game) StartMode(ctx context.Context, mode Mode, level Difficulty, owners []string) string {
	if level != Easy && level != Medium && level != Hard {
		return "Use !$calc facil, !$calc medio ou !$calc dificil."
	}
	if mode != Arithmetic && mode != Fractions && mode != Sequences && mode != Riddles {
		return "Modalidade indisponível. Use !$calc ajuda."
	}
	g.Tick(ctx)
	g.mu.Lock()
	if r := g.active; r != nil {
		message := "⏳ Já existe um Calculus em andamento. Aguarde o término da rodada."
		if !r.closed && !r.deadline.IsZero() {
			if remaining := r.deadline.Sub(g.now()).Round(time.Second); remaining > 0 {
				message = fmt.Sprintf("⏳ Já existe um Calculus em andamento. Restam %s.", remaining)
			}
		}
		g.mu.Unlock()
		return message
	}

	p := generateProblem(mode, level)
	for p.expression == g.last {
		p = generateProblem(mode, level)
	}
	r := &round{problem: p, mode: mode, level: level, promptID: g.sender.NewID(), owners: append([]string(nil), owners...), answered: make(map[string]bool), sending: true}
	g.active = r
	g.mu.Unlock()

	label := "Conta"
	instruction := "Responda citando esta mensagem, apenas com o resultado numérico."
	if mode == Fractions {
		instruction = "Responda citando esta mensagem com o resultado exato (ex.: 3/4 ou 0,75). Frações equivalentes são aceitas."
	} else if mode == Sequences {
		label = "Sequência"
		instruction = "Descubra o padrão mais simples e responda citando esta mensagem, apenas com o próximo número."
	} else if mode == Riddles {
		label = "Enigma"
		instruction = "Responda citando esta mensagem com um número ou fração exata, sem unidades."
	}
	prompt := fmt.Sprintf("🧮 *CERTAMEN — CALCULUS*\n\n*Modalidade:* %s\n*Dificuldade:* %s\n*%s:* %s\n\n%s\nApenas a primeira resposta válida de cada membro conta. Os resultados e tempos serão revelados no final. O solicitante, um administrador ou o Monarca pode encerrar com *!scalc*.\n⏳ Tempo: 1 minuto.", mode, level, label, p.expression, instruction)
	err := g.sender.Send(ctx, prompt, r.promptID)

	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil {
		g.active = nil
		return "Não foi possível enviar o Calculus. Tente novamente mais tarde."
	}
	g.last = p.expression
	r.started = g.now()
	r.deadline = r.started.Add(Duration)
	r.sending = false
	return ""
}

func (g *Game) openForReply(r *round, quote string, received time.Time) bool {
	now := g.now()
	if received.IsZero() || received.After(now) {
		received = now
	}
	return r != nil && quote != "" && r.promptID == quote && !r.closed &&
		(r.deadline.IsZero() || (received.Before(r.deadline) && now.Before(r.deadline.Add(maxDrain))))
}

func (g *Game) AcceptsReply(quote, text string, received time.Time) bool {
	if _, ok := parseAnswer(text); !ok {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.openForReply(g.active, quote, received)
}

// ReserveReply tracks an eligible inbound event while it waits in the bot
// queue. The caller must release on processing, rejection, or enqueue failure.
func (g *Game) ReserveReply(quote, text string, received time.Time) func() {
	if _, ok := parseAnswer(text); !ok {
		return nil
	}
	g.mu.Lock()
	r := g.active
	if !g.openForReply(r, quote, received) {
		g.mu.Unlock()
		return nil
	}
	r.pending++
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			r.pending--
			g.mu.Unlock()
		})
	}
}

// Answer is silent for both right and wrong answers; only the first valid
// numeric reply from a verified member can be recorded in this round.
func (g *Game) Answer(quote, text, name string, ids []string, received time.Time) bool {
	answer, ok := parseAnswer(text)
	if !ok {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.active
	if !g.openForReply(r, quote, received) || r.started.IsZero() {
		return false
	}
	validID, duplicate := false, false
	for _, id := range ids {
		if id != "" {
			validID = true
			duplicate = duplicate || r.answered[id]
		}
	}
	if !validID {
		return false
	}
	// Remember all verified aliases even on a repeated attempt.
	for _, id := range ids {
		if id != "" {
			r.answered[id] = true
		}
	}
	if duplicate {
		return false
	}
	now := g.now()
	if received.IsZero() || received.After(now) {
		received = now
	}
	elapsed := max(time.Duration(0), received.Sub(r.started))
	if strings.TrimSpace(name) == "" {
		name = "Membro"
	}
	r.answers = append(r.answers, submission{
		name: cleanName(name), text: strings.Join(strings.Fields(text), " "),
		correct: answer.Cmp(r.problem.answer) == 0, elapsed: elapsed, received: received,
		ids: append([]string(nil), ids...),
	})
	return true
}

func (g *Game) Solve(ctx context.Context, ids []string, privileged bool) string {
	g.mu.Lock()
	r := g.active
	if r == nil {
		g.mu.Unlock()
		return "Não há um Calculus em andamento."
	}
	for _, id := range ids {
		for _, owner := range r.owners {
			if id != "" && id == owner {
				privileged = true
			}
		}
	}
	if !privileged {
		g.mu.Unlock()
		return "🔒 Somente quem iniciou o Calculus, um administrador ou o Monarca pode revelar a solução."
	}
	if r.started.IsZero() || r.closed {
		g.mu.Unlock()
		return "⏳ Aguarde o envio da mensagem da rodada."
	}
	r.closed, r.expired = true, !g.now().Before(r.deadline)
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

func formatTime(elapsed time.Duration) string {
	return strings.ReplaceAll(fmt.Sprintf("%.1fs", elapsed.Seconds()), ".", ",")
}

func renderResults(r *round, expired bool) string {
	title := "📜 *CALCULUS — SOLUTIO*"
	if expired {
		title = "⌛ *CALCULUS — TEMPUS EXPLETUM*"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n*Desafio:* %s\n*Resposta correta:* %s", title, r.problem.expression, r.problem.answer.RatString())
	if r.problem.explanation != "" {
		fmt.Fprintf(&b, "\n*Resolução:* %s", r.problem.explanation)
	}
	a := append([]submission(nil), r.answers...)
	sort.SliceStable(a, func(i, j int) bool {
		return a[i].received.Before(a[j].received)
	})
	var right, wrong []string
	for _, entry := range a {
		line := fmt.Sprintf("%s — %s — %s", entry.name, entry.text, formatTime(entry.elapsed))
		if r.scored {
			line += fmt.Sprintf(" — %+d pts", entry.points)
			if entry.bonus > 0 {
				line += fmt.Sprintf(" (+%d velocidade)", entry.bonus)
			}
		}
		if entry.correct {
			right = append(right, line)
		} else {
			wrong = append(wrong, "• "+line)
		}
	}
	if len(a) == 0 {
		b.WriteString("\n\n_Nenhuma resposta registrada._")
		return b.String()
	}
	fmt.Fprintf(&b, "\n\n📊 *RESULTATA — %d resposta(s)*\n\n✅ *Acertaram (%d) — ranking de velocidade*", len(a), len(right))
	if len(right) == 0 {
		b.WriteString("\n—")
	}
	medals := []string{"🥇", "🥈", "🥉"}
	for i, entry := range right {
		prefix := fmt.Sprintf("%d.", i+1)
		if i < len(medals) {
			prefix = medals[i] + " " + prefix
		}
		fmt.Fprintf(&b, "\n%s %s", prefix, entry)
	}
	fmt.Fprintf(&b, "\n\n❌ *Erraram (%d)*", len(wrong))
	if len(wrong) == 0 {
		b.WriteString("\n—")
	}
	for _, entry := range wrong {
		fmt.Fprintf(&b, "\n%s", entry)
	}
	for _, entry := range a {
		if len(entry.unlocked) > 0 {
			fmt.Fprintf(&b, "\n\n🏅 *%s* conquistou: %s", entry.name, strings.Join(entry.unlocked, " · "))
		}
	}
	return b.String()
}

// closeRound is called under the mutex and freezes the result exactly once.
func (g *Game) closeRound(r *round, expired bool) {
	parts := updates.Split(renderResults(r, expired), 2500)
	for i, part := range parts {
		if len(parts) > 1 {
			part = fmt.Sprintf("*CALCULUS — RESULTATA (%d/%d)*\n\n%s", i+1, len(parts), part)
		}
		r.results = append(r.results, outbound{g.sender.NewID(), part})
	}
}

// Tick expires rounds and retries only the unsent result parts using the same
// message IDs. Never hold the mutex while waiting on the WhatsApp queue.
func (g *Game) Tick(ctx context.Context) {
	g.mu.Lock()
	r := g.active
	now := g.now()
	if r == nil || r.started.IsZero() {
		g.mu.Unlock()
		return
	}
	if !r.closed && !now.Before(r.deadline) {
		if r.pending > 0 && now.Before(r.deadline.Add(maxDrain)) {
			g.mu.Unlock()
			return
		}
		r.closed, r.expired = true, true
	}
	if !r.closed || r.sending || now.Before(r.retryAt) {
		g.mu.Unlock()
		return
	}
	// Freeze before grading; retries cannot accept new submissions.
	if len(r.results) == 0 {
		if g.Store != nil {
			entries, err := g.Store.record(ctx,r)
			if err != nil {
				r.retryAt = g.now().Add(15*time.Second)
				g.mu.Unlock()
				if g.Logf != nil { g.Logf("calculus grading deferred: %v",err) }
				return
			}
			r.answers,r.scored=entries,true
		}
		g.closeRound(r,r.expired)
	}
	r.sending = true
	g.mu.Unlock()

	for {
		g.mu.Lock()
		part := r.results[r.next]
		g.mu.Unlock()
		var err error
		if g.sender.Connected() {
			err = g.sender.Send(ctx, part.text, part.id)
		} else {
			err = fmt.Errorf("WhatsApp unavailable")
		}
		g.mu.Lock()
		if err != nil {
			r.sending = false
			r.retryAt = g.now().Add(15 * time.Second)
			g.mu.Unlock()
			if g.Logf != nil {
				g.Logf("calculus result delivery deferred: %v", err)
			}
			return
		}
		r.next++
		if r.next == len(r.results) {
			g.active = nil
			g.mu.Unlock()
			return
		}
		g.mu.Unlock()
	}
}

func (g *Game) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tickCtx, cancel := context.WithTimeout(ctx, time.Minute)
			g.Tick(tickCtx)
			cancel()
		}
	}
}
