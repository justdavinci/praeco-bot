package calculus

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const Duration = time.Minute

type Sender interface {
	Connected() bool
	NewID() string
	Send(context.Context, string, string) error
}

type round struct {
	problem              problem
	promptID, solutionID string
	owners               []string
	started, deadline    time.Time
	result               string
	sending              bool
	retryAt              time.Time
}

type Game struct {
	sender Sender
	now    func() time.Time
	Logf   func(string, ...any)
	mu     sync.Mutex
	active *round
	last   string
}

func New(sender Sender) *Game {
	return &Game{sender: sender, now: time.Now}
}

func (g *Game) Start(ctx context.Context, level Difficulty, owners []string) string {
	if level != Easy && level != Medium && level != Hard {
		return "Use !$calc facil, !$calc medio ou !$calc dificil."
	}
	g.Tick(ctx)
	g.mu.Lock()
	if r := g.active; r != nil {
		message := "⏳ Já existe um Calculus em andamento. Aguarde o término da rodada."
		if r.result == "" && !r.deadline.IsZero() {
			if remaining := r.deadline.Sub(g.now()).Round(time.Second); remaining > 0 {
				message = fmt.Sprintf("⏳ Já existe um Calculus em andamento. Restam %s.", remaining)
			}
		}
		g.mu.Unlock()
		return message
	}

	p := generate(level)
	for p.expression == g.last {
		p = generate(level)
	}
	// Reserve the only active round before releasing the mutex to send.
	r := &round{problem: p, promptID: g.sender.NewID(), solutionID: g.sender.NewID(), owners: append([]string(nil), owners...), sending: true}
	g.active = r
	g.mu.Unlock()

	prompt := fmt.Sprintf("🧮 *CERTAMEN — CALCULUS*\n\n*Dificuldade:* %s\n*Conta:* %s\n\nFaça de cabeça e responda citando esta mensagem, apenas com o número. O primeiro acerto vence!\n⏳ Tempo: 1 minuto.", level, p.expression)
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

func (g *Game) AcceptsReply(quote, text string) bool {
	answer, ok := parseAnswer(text)
	if !ok || quote == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.active
	// Ignore wrong guesses before they enter the shared command queue.
	// During prompt delivery, the handler can queue an extremely fast reply;
	// Answer will run only after Start has completed.
	return r != nil && r.promptID == quote && r.result == "" && answer == r.problem.answer &&
		(r.deadline.IsZero() || g.now().Before(r.deadline))
}

// Answer silently ignores incorrect numbers. The mutex ensures that at most
// one correct reply wins, even if several handlers receive it concurrently.
func (g *Game) Answer(ctx context.Context, quote, text, name string, received time.Time) bool {
	answer, ok := parseAnswer(text)
	if !ok {
		return false
	}
	g.mu.Lock()
	r := g.active
	if r == nil || r.promptID != quote || r.started.IsZero() || r.result != "" || answer != r.problem.answer {
		g.mu.Unlock()
		return false
	}
	if received.IsZero() {
		received = g.now()
	}
	if !received.Before(r.deadline) || !g.now().Before(r.deadline) {
		g.mu.Unlock()
		return false
	}
	elapsed := received.Sub(r.started)
	if elapsed < 0 {
		elapsed = 0
	}
	if strings.TrimSpace(name) == "" {
		name = "Membro"
	}
	r.result = fmt.Sprintf("🏆 *CALCULUS — VICTORIA*\n\n*Vencedor:* %s\n*Conta:* %s = %d\n*Tempo:* %.1fs\n\nParabéns!", name, r.problem.expression, r.problem.answer, elapsed.Seconds())
	g.mu.Unlock()
	g.Tick(ctx)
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
	if r.started.IsZero() || r.result != "" {
		g.mu.Unlock()
		return "⏳ Aguarde o envio da mensagem da rodada."
	}
	if g.now().Before(r.deadline) {
		r.result = fmt.Sprintf("📜 *CALCULUS — SOLUTIO*\n\n%s = *%d*.", r.problem.expression, r.problem.answer)
	}
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

// Tick expires rounds and retries a failed result using the original message
// ID. No mutex is held while waiting on the shared WhatsApp delivery queue.
func (g *Game) Tick(ctx context.Context) {
	g.mu.Lock()
	r := g.active
	now := g.now()
	if r == nil || r.started.IsZero() {
		g.mu.Unlock()
		return
	}
	if r.result == "" && !now.Before(r.deadline) {
		r.result = fmt.Sprintf("⌛ *CALCULUS — TEMPUS EXPLETUM*\n\nO tempo acabou! %s = *%d*.", r.problem.expression, r.problem.answer)
	}
	if r.result == "" || r.sending || now.Before(r.retryAt) {
		g.mu.Unlock()
		return
	}
	r.sending = true
	message := r.result
	g.mu.Unlock()

	var err error
	if g.sender.Connected() {
		err = g.sender.Send(ctx, message, r.solutionID)
	} else {
		err = fmt.Errorf("WhatsApp unavailable")
	}
	g.mu.Lock()
	if err == nil {
		g.active = nil
	} else {
		r.sending = false
		r.retryAt = g.now().Add(15 * time.Second)
	}
	g.mu.Unlock()
	if err != nil && g.Logf != nil {
		g.Logf("calculus result delivery deferred: %v", err)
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
