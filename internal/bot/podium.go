package bot

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/heraldry"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	"github.com/justdavinci/praeco-bot/internal/safety"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const (
	VictorCommand   = "!$victor"
	PodiumCommand   = "!$podium"
	PortraitCommand = "!$imago"
)

type portraitAPI interface {
	Portrait(context.Context, Participant) (image.Image, error)
}
type imageAPI interface {
	ReplyImage(context.Context, []byte, string) error
}

func (h *Handler) handlePortraitConsent(ctx context.Context, args string, actor Participant, reply func(string, string)) {
	if h.Provocation == nil {
		reply("Consentimento indisponível.", "")
		return
	}
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "permittere", "autorizar":
		if err := h.Provocation.SetPortraitConsent(ctx, actor.IDs, true); err != nil {
			reply("Não foi possível registrar sua autorização.", "")
			return
		}
		reply("🖼️ *IMAGO — autorização registrada*\nSua foto, quando acessível ao bot, poderá aparecer nos cartões de campeão e pódio do Certamen e do grupo principal. Para revogar, use !$imago revocare.", "")
	case "revocare", "revogar":
		if err := h.Provocation.SetPortraitConsent(ctx, actor.IDs, false); err != nil {
			reply("Não foi possível revogar a autorização.", "")
			return
		}
		reply("🛡️ *IMAGO — autorização revogada*\nNovos cartões usarão o selo em vez da sua foto. Imagens já enviadas não podem ser recolhidas pelo bot.", "")
	case "":
		allowed, err := h.Provocation.PortraitAllowed(ctx, actor.IDs)
		if err != nil {
			reply("Não foi possível consultar sua autorização.", "")
			return
		}
		state := "não autorizada"
		if allowed {
			state = "autorizada"
		}
		reply("🖼️ *IMAGO*\nFoto nos cartões: "+state+".\n\n!$imago permittere — autorizar exibição da própria foto nos dois grupos.\n!$imago revocare — revogar.\nA visibilidade no WhatsApp continua sendo respeitada.", "")
	default:
		reply("Uso: !$imago permittere ou !$imago revocare. Somente você pode autorizar a sua foto.", "")
	}
}

// A player with no positive score is ranked normally but has not earned a
// positive-score podium. Preserve ties rather than electing an arbitrary winner.
func illustratedRows(rows []provocation.RankingEntry, champion bool) ([]provocation.RankingEntry, int) {
	var selected []provocation.RankingEntry
	eligible := 0
	for _, r := range rows {
		if r.Points() <= 0 || r.Correct == 0 {
			continue
		}
		if champion && r.Position != 1 {
			break
		}
		eligible++
		if len(selected) < 3 {
			selected = append(selected, r)
		}
	}
	if !champion {
		// Only additional members tied with the last illustrated rank matter.
		eligible = len(selected)
		if len(selected) > 0 {
			for _, r := range rows[len(selected):] {
				if r.Points() > 0 && r.Correct > 0 && r.Position == selected[len(selected)-1].Position {
					eligible++
				}
			}
		}
	}
	return selected, eligible - len(selected)
}

func (h *Handler) handleIllustrated(ctx context.Context, cmd, args string, actor Participant, ps []Participant, reply func(string, string)) {
	if h.Provocation == nil {
		reply("Classificação indisponível.", "")
		return
	}
	period, category, err := h.rankingFilter(args)
	if err != nil {
		reply("Uso: "+cmd+" [período] [área].\nEx.: "+cmd+" semanal historia.\nUse !$classificatio ajuda para os filtros.", "")
		return
	}
	members, roster, err := h.rankingRoster(ctx, actor, ps)
	if err != nil {
		reply("Não foi possível consultar os participantes do Certamen.", "")
		return
	}
	rows, err := h.Provocation.RankingPeriod(ctx, members, category, period)
	if err != nil {
		reply("Não foi possível consultar a classificação.", "")
		return
	}
	isVictor := cmd == VictorCommand
	chosen, extra := illustratedRows(rows, isVictor)
	if len(chosen) == 0 {
		reply("Ainda não há participante com pontuação positiva nesta classificação.", "")
		return
	}
	heading := "PODIUM"
	if isVictor {
		heading = "VICTOR"
		if len(chosen)+extra > 1 {
			heading = "VICTORES"
		}
	}
	area := "Geral"
	if category != "" {
		area = provocation.CategoryLabel(category)
	}
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	footer := "Classificação atual"
	if !period.End.IsZero() && !now.Before(period.End) {
		footer = "Classificação do período encerrado"
	}
	if len(chosen) > 1 && chosen[0].Position == chosen[1].Position {
		footer += " · empate na liderança"
	}
	card := heraldry.Card{Champion: isVictor, Heading: heading, Period: period.Display(), Area: area, Footer: footer}
	var caption strings.Builder
	fmt.Fprintf(&caption, "🏆 *%s — %s*\n_%s_\n\n%s\n", heading, area, period.Display(), footer)
	photoGroup := h.API
	if h.RankingAPI != nil {
		photoGroup = h.RankingAPI
	}
	photos, _ := photoGroup.(portraitAPI)
	sender, hasImage := h.API.(imageAPI)
	for _, row := range chosen {
		// Honors are lifetime distinctions, even in a weekly/monthly ranking.
		total, areas, e := h.Provocation.ProfileDetails(ctx, row.IDs)
		if e != nil {
			reply("Não foi possível consultar as distinções dos classificados.", "")
			return
		}
		honors := provocation.Honors(total, areas)
		m := heraldry.Member{Name: row.Name, Accuracy: row.Accuracy(), Position: row.Position, Points: row.Points(), Correct: row.Correct, Answers: row.Total(), Honors: honors}
		if hasImage && photos != nil {
			if target, ok := match(row.IDs, roster); ok {
				allowed, e := h.Provocation.PortraitAllowed(ctx, target.IDs)
				if e == nil && allowed {
					m.Portrait, e = photos.Portrait(ctx, target)
					if errors.Is(e, safety.ErrSuspended) {
						return
					}
				}
			}
		}
		card.Members = append(card.Members, m)
		fmt.Fprintf(&caption, "\n*%dº — %s* · %d pts · %s\n", row.Position, row.Name, row.Points(), row.Accuracy())
		if len(honors) == 0 {
			caption.WriteString("Sem distinções honoríficas.\n")
		} else {
			for _, title := range honors {
				fmt.Fprintf(&caption, "• %s\n", title)
			}
		}
	}
	if extra > 0 {
		fmt.Fprintf(&caption, "\n+ %d participante(s) empatado(s); consulte !$classificatio para a lista.\n", extra)
	}
	caption.WriteString("\n_Distinções acumuladas. Retratos somente com autorização e visibilidade no WhatsApp._")
	parts := updates.Split(strings.TrimSpace(caption.String()), 900)
	if len(parts) == 0 {
		return
	}
	if !hasImage {
		for _, part := range parts {
			reply(part, "")
		}
		return
	}
	// Do not persist member portraits or generated cards. Only send the final
	// composition through the same guarded queue as ordinary messages.
	jpg, e := heraldry.Render(card)
	if e != nil {
		for _, part := range parts {
			reply(part, "")
		}
		return
	}
	if e = sender.ReplyImage(ctx, jpg, parts[0]); e != nil {
		logf := h.Logf
		if logf == nil {
			logf = log.Printf
		}
		logf("illustrated ranking delivery failed") // never log protected photo links
		return
	}
	for _, part := range parts[1:] {
		reply(part, "")
	}
}
