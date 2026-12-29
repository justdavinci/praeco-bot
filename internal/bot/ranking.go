package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/provocation"
)

const RankingCommand = "!$classificatio"
const rankingLimit = 10

func rankingHelp() string {
	return "🏆 *CLASSIFICATIO*\n\n!$classificatio [período] [área]\nPeríodos: historicus (padrão), hebdomadalis (semana), menstruus (mês), hebdomadalis-praeterita (semana anterior), menstruus-praeteritus (mês anterior).\nEx.: !$classificatio semanal historia.\nSem área: geral; generalis: cultura geral.\n\n" + provocation.CategoryHelp() + "\n\nAtalho: !$cur ranking [período] [área]."
}

func (h *Handler) rankingFilter(args string) (provocation.Period, string, error) {
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	period := provocation.Period{Label: "Histórico"}
	var category string
	var periodSet, areaSet bool
	for _, arg := range strings.Fields(args) {
		if p, ok := provocation.ParsePeriod(arg, now, h.Location); ok && !periodSet {
			period, periodSet = p, true
		} else if !areaSet && strings.EqualFold(arg, "geral") {
			areaSet = true
		} else if c := provocation.ParseCategory(arg); !areaSet && c != "" {
			category, areaSet = c, true
		} else {
			return provocation.Period{}, "", errors.New("invalid ranking filter")
		}
	}
	return period, category, nil
}

func (h *Handler) rankingRoster(ctx context.Context, actor Participant, ps []Participant) ([]provocation.RankingMember, []Participant, error) {
	// Both groups display the same ranking of current Certamen participants.
	if h.RankingAPI != nil {
		var err error
		ps, err = h.RankingAPI.Participants(ctx)
		if err != nil {
			return nil, nil, err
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
		members = append(members, provocation.RankingMember{IDs: p.IDs, Name: p.Name, Self: matches(actor.IDs, p)})
	}
	return members, ps, nil
}

func (h *Handler) handleRanking(ctx context.Context, args string, actor Participant, ps []Participant, reply func(string, string)) {
	if h.Provocation == nil {
		reply("Ranking indisponível.", "")
		return
	}
	period, category, err := h.rankingFilter(args)
	if err != nil {
		reply(rankingHelp(), "")
		return
	}
	members, _, err := h.rankingRoster(ctx, actor, ps)
	if err != nil {
		reply("Não foi possível consultar os participantes do Certamen.", "")
		return
	}
	rows, err := h.Provocation.RankingPeriod(ctx, members, category, period)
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
	fmt.Fprintf(&out, "🏆 *CLASSIFICATIO — %s*\n_%s_\n\n", heading, period.Display())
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
	out.WriteString("\n_Ordenado pela pontuação líquida: acertos + bônus de velocidade − penalidades. Empates compartilham posição._")
	reply(strings.TrimSpace(out.String()), "")
}
