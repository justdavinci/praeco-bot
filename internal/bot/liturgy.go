package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/liturgy"
)

const LiturgyCommand = "!$liturgia"

func (h *Handler) handleLiturgy(ctx context.Context, args string, now time.Time, reply func(string, string)) {
	if args != "" {
		reply("Uso: !$liturgia — consultar a liturgia de hoje.", "")
		return
	}
	loc := h.Location
	if loc == nil {
		loc = time.UTC
	}
	if h.Liturgy != nil {
		if msg, err := h.Liturgy.Message(ctx, now.In(loc)); err == nil {
			reply(msg, "")
			return
		}
	}
	reply("Não foi possível consultar a liturgia neste momento. Consulte as leituras oficiais: "+liturgy.OfficialURL, "")
}

func (h *PrivateHandler) handleLiturgySchedule(ctx context.Context, args string, actor Participant, ps []Participant, reply func(string)) {
	// Verify the current sovereign using the same private governance roster as
	// the appointment and emergency commands. A WhatsApp admin is not enough.
	if h.Governance == nil {
		return
	}
	g, err := h.Governance.Read(ctx, "")
	if err != nil {
		return
	}
	monarch, ok := match(g.MonarchIDs(), ps)
	if !ok || monarch.Primary == "" || monarch.Primary != actor.Primary {
		return
	}
	if h.Liturgy == nil {
		reply("Agendamento litúrgico indisponível.")
		return
	}
	args = strings.ToLower(strings.TrimSpace(args))
	const help = "\n\n!$liturgia HH:MM — definir horário diário.\n!$liturgia suspende — desativar.\n!$liturgia — consultar configuração."
	switch args {
	case "":
		st, err := h.Liturgy.Status(ctx)
		if err != nil {
			reply("Não foi possível consultar o agendamento.")
			return
		}
		if st.Clock == "" {
			reply("✠ *LITURGIA DIURNA*\nEnvio automático desativado." + help)
			return
		}
		reply(fmt.Sprintf("✠ *LITURGIA DIURNA*\nHorário diário: %s\nPróximo envio: %s\nDestino: grupo principal.", st.Clock, st.Next.Format("02/01/2006 às 15:04 MST")) + help)
	case "suspende", "off", "desativar":
		if err := h.Liturgy.Disable(ctx); err != nil {
			reply("Não foi possível desativar o envio.")
			return
		}
		reply("✠ *LITURGIA DIURNA — SUSPENSA*\nO envio automático foi desativado. Use !$liturgia HH:MM para reativá-lo.")
	default:
		if _, _, err := liturgy.ParseClock(args); err != nil {
			reply("Informe o horário no formato HH:MM." + help)
			return
		}
		st, err := h.Liturgy.Configure(ctx, args)
		if err != nil {
			reply("Não foi possível salvar o horário.")
			return
		}
		reply(fmt.Sprintf("✠ *LITURGIA DIURNA — HORARIUM*\n\nPor determinação do Monarca, a liturgia será publicada diariamente às *%s*, no grupo principal.\nPróximo envio: %s.", st.Clock, st.Next.Format("02/01/2006 às 15:04 MST")))
	}
}
