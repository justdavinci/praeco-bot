package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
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
		if hasImage {
			if target, ok := match(row.IDs, roster); ok {
				state, e := h.Provocation.GetPortrait(ctx, target.IDs)
				if e == nil && len(state.JPEG) > 0 {
					m.Portrait, _ = jpeg.Decode(bytes.NewReader(state.JPEG))
				} else if e == nil && state.WhatsAppAllowed && photos != nil {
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
	caption.WriteString("\n_Distinções acumuladas._")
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
	// Do not persist generated cards. Only send the final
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
