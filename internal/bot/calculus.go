package bot

import (
	"context"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/calculus"
)

const CalculusCommand = "!$calc"

const calculusHelp = "🧮 *CALCULUS — COMANDOS*\n\n*!$calc* — Cálculo mental (nível médio).\n*!$calc facil* — Operações simples.\n*!$calc medio* — Operações moderadas.\n*!$calc dificil* — Contas mais trabalhosas, mas possíveis de cabeça.\n*!$calc solutio* — Revelar o resultado (solicitante, administrador ou Monarca).\n\nResponda citando a mensagem do desafio, apenas com o número. O primeiro acerto vence; a rodada dura 1 minuto."

func (h *Handler) acceptsCalculusReply(quote, text string) bool {
	return !h.RedirectChallenges && h.Calculus != nil && h.Calculus.AcceptsReply(quote, text)
}

func (h *Handler) handleCalculus(ctx context.Context, args string, actor Participant, ps []Participant, reply func(string, string)) {
	if h.RedirectChallenges {
		reply("⚔️ O Calculus acontece exclusivamente no grupo Certamen. Use este comando lá.", "")
		return
	}
	if h.Calculus == nil {
		reply("Calculus indisponível.", "")
		return
	}
	var msg string
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "facil", "fácil":
		msg = h.Calculus.Start(ctx, calculus.Easy, actor.IDs)
	case "", "medio", "médio":
		msg = h.Calculus.Start(ctx, calculus.Medium, actor.IDs)
	case "dificil", "difícil":
		msg = h.Calculus.Start(ctx, calculus.Hard, actor.IDs)
	case "solutio":
		privileged := actor.Admin
		if !privileged && h.Governance != nil {
			if g, err := h.Governance.Read(ctx, ""); err == nil {
				monarch, ok := match(g.MonarchIDs(), ps)
				privileged = ok && monarch.Primary != "" && monarch.Primary == actor.Primary
			}
		}
		msg = h.Calculus.Solve(ctx, actor.IDs, privileged)
	default:
		msg = calculusHelp
	}
	if msg != "" {
		reply(msg, "")
	}
}
