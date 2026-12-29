package bot

import "context"

const (
	ProvocationCommand       = "!$provocatio"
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
