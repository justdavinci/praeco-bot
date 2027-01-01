package bot

import (
	"context"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/calculus"
)

const (
	CalculusCommand         = "!$calc"
	CalculusSolutionCommand = "!scalc"
)

const calculusHelp = "🧮 *CALCULUS — COMANDOS*\n\n*!$calc* — Aritmética (nível médio).\n*!$calc frac* — Frações.\n*!$calc seq* — Sequências numéricas.\n*!$calc enigma* — Enigmas matemáticos.\n\nAcrescente *facil*, *medio* ou *dificil* a qualquer modalidade (ex.: !$calc frac dificil).\n*!scalc* ou *!$calc solutio* — Encerrar e mostrar resultados (solicitante, administrador ou Monarca).\n*!$calc perfil* — Seu desempenho e conquistas.\n*!$calc ranking* — Classificação geral do Calculus.\n*!$calc conquistas* — Pontuação e títulos.\n\nResponda citando a mensagem com apenas o resultado numérico; a primeira resposta válida por membro conta. A rodada dura 1 minuto e revela todos os acertos, erros e tempos ao final."

func (h *Handler) acceptsCalculusReply(quote, text string, received time.Time) bool {
	return !h.RedirectChallenges && h.Calculus != nil && h.Calculus.AcceptsReply(quote, text, received)
}

func (h *Handler) reserveCalculusReply(quote, text string, received time.Time) func() {
	if h.RedirectChallenges || h.Calculus == nil {
		return nil
	}
	return h.Calculus.ReserveReply(quote, text, received)
}

func calculusOptions(args string) (calculus.Mode, calculus.Difficulty, bool) {
	mode, level := calculus.Arithmetic, calculus.Medium
	seenMode, seenLevel := false, false
	for _, word := range strings.Fields(strings.ToLower(args)) {
		switch word {
		case "arit", "aritmetica", "aritmética", "frac", "fracao", "fração", "fracoes", "frações", "seq", "sequencia", "sequência", "sequencias", "sequências", "enigma", "enigmas":
			if seenMode {
				return mode, level, false
			}
			seenMode = true
			switch word {
			case "frac", "fracao", "fração", "fracoes", "frações":
				mode = calculus.Fractions
			case "seq", "sequencia", "sequência", "sequencias", "sequências":
				mode = calculus.Sequences
			case "enigma", "enigmas":
				mode = calculus.Riddles
			}
		case "facil", "fácil", "medio", "médio", "dificil", "difícil":
			if seenLevel {
				return mode, level, false
			}
			seenLevel = true
			switch word {
			case "facil", "fácil":
				level = calculus.Easy
			case "dificil", "difícil":
				level = calculus.Hard
			}
		default:
			return mode, level, false
		}
	}
	return mode, level, true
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
	case "conquistas", "honores":
		msg = calculus.HonorsText()
	case "perfil", "persona":
		if h.Calculus.Store == nil {
			msg = "Perfil do Calculus indisponível."
		} else if st, err := h.Calculus.Store.Profile(ctx, calculus.Player{IDs: actor.IDs, Name: actor.Name}); err != nil {
			msg = "Não foi possível consultar seu perfil."
		} else {
			msg = st.Profile()
		}
	case "ranking", "classificatio":
		if h.Calculus.Store == nil {
			msg = "Classificação do Calculus indisponível."
		} else {
			players := make([]calculus.Player, 0, len(ps))
			for _, p := range ps {
				players = append(players, calculus.Player{IDs: p.IDs, Name: p.Name})
			}
			ranking, err := h.Calculus.Store.Ranking(ctx, players)
			if err != nil {
				msg = "Não foi possível consultar a classificação."
			} else {
				msg = ranking
			}
		}
	case "solutio", "resolutio":
		privileged := actor.Admin
		if !privileged && h.Governance != nil {
			if g, err := h.Governance.Read(ctx, ""); err == nil {
				monarch, ok := match(g.MonarchIDs(), ps)
				privileged = ok && monarch.Primary != "" && monarch.Primary == actor.Primary
			}
		}
		msg = h.Calculus.Solve(ctx, actor.IDs, privileged)
	default:
		mode, level, ok := calculusOptions(args)
		if ok {
			msg = h.Calculus.StartMode(ctx, mode, level, actor.IDs)
		} else {
			msg = calculusHelp
		}
	}
	if msg != "" {
		reply(msg, "")
	}
}
