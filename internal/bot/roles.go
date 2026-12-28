package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justdavinci/praeco-bot/internal/governance"
)

const AppointCommand = "!$nomina"
const RemoveRoleCommand = "!$amove"

func parseRole(s string) governance.Role {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "administrator", "administrador", "administradora":
		return governance.Administrator
	case "director", "diretor", "diretora":
		return governance.Director
	case "editor", "consiliarius", "conselheiro", "conselheira":
		return governance.Editorial
	default:
		return ""
	}
}
func (h *Handler) changeRole(ctx context.Context, m Message, cmd, args, event string, now time.Time, zone *time.Location, reply func(string, string), logf func(string, ...any)) {
	if h.Governance == nil {
		reply("Governança indisponível.", "")
		return
	}
	main, display, hasDisplay := strings.Cut(args, "|")
	fields := strings.Fields(main)
	appoint := cmd == AppointCommand
	if len(m.Mentioned) != 1 || len(fields) != 2 || !strings.HasPrefix(fields[0], "@") || parseRole(fields[1]) == "" || (!appoint && hasDisplay) || utf8.RuneCountInString(strings.TrimSpace(display)) > 80 || strings.ContainsAny(display, "\r\n") {
		reply("Uso: "+cmd+" @membro administrator|director|editor"+map[bool]string{true: " [| nome público]", false: ""}[appoint]+". Use uma menção real.", "")
		return
	}
	var targetPrimary string
	resolve := func(ctx context.Context, g governance.Roster) (governance.Member, governance.Member, error) {
		ps, e := h.API.Participants(ctx)
		if e != nil {
			return governance.Member{}, governance.Member{}, governance.ErrIdentity
		}
		actor, actorOK := match(m.SenderIDs, ps)
		monarch, monarchOK := match(g.MonarchIDs(), ps)
		if !actorOK || !monarchOK || !matches(monarch.IDs, actor) {
			return governance.Member{}, governance.Member{}, governance.ErrUnauthorized
		}
		target, targetOK := match(m.Mentioned, ps)
		if !targetOK || target.Primary == "" {
			return governance.Member{}, governance.Member{}, governance.ErrIdentity
		}
		targetPrimary = target.Primary
		return governance.Member{Name: actor.Name, IDs: actor.IDs}, governance.Member{Name: target.Name, IDs: target.IDs}, nil
	}
	result, e := h.Governance.Change(ctx, governance.Change{Appoint: appoint, Role: parseRole(fields[1]), Event: event, At: now, DisplayName: strings.TrimSpace(display)}, resolve)
	if e != nil {
		switch {
		case errors.Is(e, governance.ErrUnauthorized):
			reply("🔒 *POTESTAS MONARCHAE*\nEste ato é reservado exclusivamente ao Monarca vigente, cuja identidade deve estar verificada.", "")
		case errors.Is(e, governance.ErrIdentity):
			reply("Não foi possível verificar de modo inequívoco os membros envolvidos.", "")
		case errors.Is(e, governance.ErrOccupied):
			reply("A Direção já possui titular. Exonere-o expressamente antes de nomear outro.", "")
		case errors.Is(e, governance.ErrAlready):
			reply("O membro já ocupa esse cargo. Nenhuma alteração realizada.", "")
		case errors.Is(e, governance.ErrAbsent):
			reply("O membro não ocupa esse cargo ou ainda não possui identidade vinculada ao registro.", "")
		default:
			logf("governance change failed: %v", e)
			reply("Não foi possível confirmar a alteração da governança. Consulte !$hierarchia antes de repetir.", "")
		}
		return
	}
	if result.Duplicate {
		return
	}
	if h.GovernanceChanged != nil {
		h.GovernanceChanged()
	}
	d := result.Decision
	heading := "DECRETUM NOMINATIONIS"
	act := map[governance.Role]string{
		governance.Administrator: "fica nomeado para integrar a *Administração*.",
		governance.Director:      "fica nomeado para assumir a titularidade da *Direção*.",
		governance.Editorial:     "fica nomeado para integrar o *Conselho Editorial*.",
	}[d.Role]
	end := "Que exerça suas atribuições com zelo, prudência e dedicação aos fins da instituição."
	if !appoint {
		heading = "DECRETUM EXONERATIONIS"
		act = map[governance.Role]string{
			governance.Administrator: "fica exonerado de suas funções na *Administração*.",
			governance.Director:      "fica exonerado da titularidade da *Direção*.",
			governance.Editorial:     "fica exonerado de suas funções no *Conselho Editorial*.",
		}[d.Role]
		end = "A composição da hierarquia institucional foi atualizada."
	}
	text := fmt.Sprintf("📜 *%s*\n*%s*\n\nPor determinação de *%s*, Monarca vigente da instituição, *%s* %s\n\n*Data:* %s\n\n%s\n\n_Ato registrado na governança institucional._",
		h.Name, heading, d.MonarchName, d.MemberName, act, d.At.In(zone).Format("02/01/2006 às 15:04"), end)
	reply(text, targetPrimary)
}
