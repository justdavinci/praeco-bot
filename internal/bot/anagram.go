package bot

import (
	"context"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/anagram"
)

const AnagramCommand = "!$anagramma"

const anagramHelp = "📜 *ANAGRAMMA — COMANDOS*\n\n*!$anagramma* — Palavra em português.\n*!$anagramma latim* — Palavra em latim.\n*!$anagramma solutio* — Revelar a palavra (solicitante, administrador ou Monarca).\n\nResponda citando a mensagem do desafio, sem precisar escrever acentos. O primeiro acerto vence; a rodada dura 2 minutos."

func (h *Handler) acceptsAnagramReply(quote, text string) bool {
	return !h.RedirectChallenges && h.Anagram != nil && h.Anagram.AcceptsReply(quote, text)
}

func (h *Handler) handleAnagram(ctx context.Context, args string, actor Participant, ps []Participant, reply func(string, string)) {
	if h.RedirectChallenges {
		reply("⚔️ O Anagramma acontece exclusivamente no grupo Certamen. Use este comando lá.", "")
		return
	}
	if h.Anagram == nil {
		reply("Anagramma indisponível.", "")
		return
	}
	var msg string
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "", "pt", "português", "portugues":
		msg = h.Anagram.Start(ctx, anagram.Portuguese, actor.IDs)
	case "la", "latim", "latine":
		msg = h.Anagram.Start(ctx, anagram.Latin, actor.IDs)
	case "solutio":
		privileged := actor.Admin
		if !privileged && h.Governance != nil {
			if g, err := h.Governance.Read(ctx, ""); err == nil {
				monarch, ok := match(g.MonarchIDs(), ps)
				privileged = ok && monarch.Primary != "" && monarch.Primary == actor.Primary
			}
		}
		msg = h.Anagram.Solve(ctx, actor.IDs, privileged)
	default:
		msg = anagramHelp
	}
	if msg != "" {
		reply(msg, "")
	}
}
