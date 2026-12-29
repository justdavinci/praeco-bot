package bot

import (
	"context"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	"strings"
)

const (
	ProvocationCommand       = "!$provocatio"
	CurCommand               = "!$cur"
	SolutionCommand          = "!$solutio"
	ResolutionCommand        = "!$resolutio"
	ProvocationStatusCommand = "!$provocatio-status"
)

func (h *Handler) handleProvocation(ctx context.Context, cmd, args string, actor Participant, name string, ps []Participant, reply func(string, string)) {
	if h.Provocation == nil {
		reply("Desafios indisponíveis.", "")
		return
	}
	var msg string
	switch cmd {
	case CurCommand:
		sub, rest := Command(args)
		if sub == "ranking" || sub == "classificatio" {
			h.handleRanking(ctx, rest, actor, ps, reply)
			return
		}
		if strings.EqualFold(args, "ajuda") || strings.EqualFold(args, "help") {
			msg = provocation.CurHelp()
			break
		}
		if _, err := provocation.ParseFilter("curiosidades " + args); err != nil {
			if err == provocation.ErrDuration {
				msg = "⏳ Informe prazo de 1 a 20 minutos."
			} else {
				msg = provocation.CurHelp()
			}
			break
		}
		msg = h.Provocation.Start(ctx, "curiosidades "+args, actor.IDs, name)
	case ProvocationCommand:
		msg = h.Provocation.Start(ctx, args, actor.IDs, name)
	case ProvocationStatusCommand:
		if args != "" {
			msg = "Uso: " + ProvocationStatusCommand
		} else {
			msg = h.Provocation.Status(ctx)
		}
	case SolutionCommand, ResolutionCommand:
		if args != "" {
			msg = "Uso: " + cmd
			break
		}
		privileged := actor.Admin
		if !privileged && h.Governance != nil {
			g, e := h.Governance.Read(ctx, "")
			if e == nil {
				monarch, ok := match(g.MonarchIDs(), ps)
				privileged = ok && monarch.Primary != "" && monarch.Primary == actor.Primary
			}
		}
		msg = h.Provocation.Solve(ctx, actor.IDs, privileged)
	}
	if msg != "" {
		reply(msg, "")
	}
}

func certamenCommand(cmd string) bool {
	switch cmd {
	case HelpCommand, HonorsCommand, ProfileCommand, RankingCommand, VictorCommand, PodiumCommand, PortraitCommand, ProvocationCommand, CurCommand, SolutionCommand, ResolutionCommand, ProvocationStatusCommand:
		return true
	default:
		return false
	}
}
