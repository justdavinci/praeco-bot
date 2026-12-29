package bot

import (
	"context"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/fabula"
)

const FabulaCommand = "!$fabula"

const fabulaHelp = "📖 *FABULA — COMANDOS*\n\n*!$fabula* [medieval|absurda|humoristica|filosofica] — Abrir uma história.\n*!$fabula iungere* — Participar.\n*!$fabula incipere* — Iniciar antes do fim das inscrições.\n*!$fabula status* — Ver ordem e turno.\n*!$fabula omittere* — Passar a vez.\n*!$fabula finis* — Encerrar e publicar a história.\n\nDe 2 a 8 escritores, em ordem de entrada, com dois turnos de 60 segundos cada. Responda citando sua mensagem de turno com uma frase de até 200 caracteres. O organizador, administradores e Monarca podem iniciar ou encerrar antecipadamente."

func (h *Handler) acceptsFabulaReply(quote, text string) bool {
	return !h.RedirectChallenges && h.Fabula != nil && h.Fabula.AcceptsReply(quote, text)
}

func (h *Handler) handleFabula(ctx context.Context, args string, actor Participant, name string, ps []Participant, reply func(string, string)) {
	if h.RedirectChallenges {
		reply("⚔️ A Fabula acontece exclusivamente no grupo Certamen. Use este comando lá.", "")
		return
	}
	if h.Fabula == nil {
		reply("Fabula indisponível.", "")
		return
	}
	privileged := func() bool {
		if actor.Admin {
			return true
		}
		if h.Governance != nil {
			if g, err := h.Governance.Read(ctx, ""); err == nil {
				monarch, ok := match(g.MonarchIDs(), ps)
				return ok && monarch.Primary != "" && monarch.Primary == actor.Primary
			}
		}
		return false
	}
	p := fabula.Player{IDs: actor.IDs, Name: name}
	sub := strings.ToLower(strings.TrimSpace(args))
	var msg string
	switch sub {
	case "", "medieval", "absurda", "humoristica", "filosofica":
		msg = h.Fabula.Start(ctx, sub, p)
	case "humorística":
		msg = h.Fabula.Start(ctx, "humoristica", p)
	case "filosófica":
		msg = h.Fabula.Start(ctx, "filosofica", p)
	case "iungere", "entrar":
		msg = h.Fabula.Join(p)
	case "incipere", "iniciar":
		msg = h.Fabula.Begin(ctx, actor.IDs, privileged())
	case "status":
		msg = h.Fabula.Status()
	case "omittere", "passar":
		msg = h.Fabula.Skip(ctx, actor.IDs, privileged())
	case "finis", "encerrar":
		msg = h.Fabula.End(ctx, actor.IDs, privileged())
	default:
		msg = fabulaHelp
	}
	if msg != "" {
		reply(msg, "")
	}
}
