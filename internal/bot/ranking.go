package bot

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/provocation"
)

const RankingCommand = "!$classificatio"
const rankingLimit = 10

func rankingHelp() string {
	return "🏆 *CLASSIFICATIO — categorias*\n\n!$classificatio — ranking geral\n!$classificatio [área] — ranking por área\n\n" + provocation.CategoryHelp() + "\n\nAtalho: !$cur ranking [área]."
}

func (h *Handler) handleRanking(ctx context.Context, args string, actor Participant, ps []Participant, reply func(string, string)) {
	if h.Provocation == nil {
		reply("Ranking indisponível.", "")
		return
	}
	args = strings.TrimSpace(args)
	var category string
	if args != "" && !strings.EqualFold(args, "geral") {
		category = provocation.ParseCategory(args)
		if category == "" {
			reply(rankingHelp(), "")
			return
		}
	}
	members := make([]provocation.RankingMember, 0, len(ps))
	for _, p := range ps {
		if p.Primary == "" || len(p.IDs) == 0 {
			continue
		}
		verified, ok := match(p.IDs, ps)
		if !ok || verified.Primary != p.Primary {
			continue
		}
		members = append(members, provocation.RankingMember{IDs: p.IDs, Name: p.Name, Self: p.Primary == actor.Primary})
	}
	rows, err := h.Provocation.Ranking(ctx, members, category)
	if err != nil {
		logf := h.Logf
		if logf == nil {
			logf = log.Printf
		}
		logf("ranking query failed: %v", err)
		reply("Não foi possível consultar a classificação.", "")
		return
	}
	heading := "Geral"
	if category != "" {
		heading = provocation.CategoryLabel(category)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "🏆 *CLASSIFICATIO — %s*\n\n", heading)
	if len(rows) == 0 {
		out.WriteString("Nenhuma resposta contabilizada nesta classificação.")
		reply(out.String(), "")
		return
	}
	line := func(row provocation.RankingEntry) string {
		return fmt.Sprintf("%d. %s — *%d pts* · %d/%d (%s)", row.Position, row.Name, row.Points(), row.Correct, row.Total(), row.Accuracy())
	}
	for _, r := range rows[:min(rankingLimit, len(rows))] {
		fmt.Fprintln(&out, line(r))
	}
	if len(rows) > rankingLimit {
		fmt.Fprintf(&out, "\n_Exibindo os %d primeiros de %d membros classificados._\n", rankingLimit, len(rows))
	}
	for _, r := range rows {
		if r.Self {
			fmt.Fprintf(&out, "\n*Sua posição:* %dº — %d pts · %s\n", r.Position, r.Points(), r.Accuracy())
			break
		}
	}
	out.WriteString("\n_Ordenado pela pontuação acumulada: acertos + bônus de velocidade. Empates compartilham posição._")
	reply(strings.TrimSpace(out.String()), "")
}
