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
const FormalizeRoleCommand = "!$formaliza"
const RenewRoleCommand = "!$renova"

func parseRole(s string) governance.Role {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "administrator", "administrador", "administradora":
		return governance.Administrator
	case "director", "diretor", "diretora":
		return governance.Director
	case "editor", "consiliarius", "conselheiro", "conselheira":
		return governance.Editorial
	case "organizer", "organizador", "organizadora":
		return governance.Organizer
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
	formalize := cmd == FormalizeRoleCommand
	renew := cmd == RenewRoleCommand
	usage := "Uso: "+cmd+" @membro administrator|director|editor|organizer"
	if appoint {
		usage += " [| nome público]"
	} else if formalize {
		usage = "Uso: "+cmd+" @membro editor|organizer [DD/MM/AAAA]"
	} else if renew {
		usage = "Uso: "+cmd+" @membro editor|organizer"
	}
	if len(m.Mentioned) != 1 || len(fields) < 2 || len(fields) > 3 || (len(fields) == 3 && !formalize) || !strings.HasPrefix(fields[0], "@") || parseRole(fields[1]) == "" || (!appoint && hasDisplay) || utf8.RuneCountInString(strings.TrimSpace(display)) > 80 || strings.ContainsAny(display, "\r\n") {
		reply(usage+". Use uma menção real.", "")
		return
	}
	role := parseRole(fields[1])
	if (formalize || renew) && !role.Temporary() {
		reply(usage+". O prazo só se aplica a Conselheiros Editoriais e Organizadores.", "")
		return
	}
	effectiveDate := ""
	if len(fields) == 3 {
		date, err := time.Parse("02/01/2006", fields[2])
		if err != nil || date.Format("02/01/2006") != fields[2] {
			reply(usage+". Informe uma data válida.", "")
			return
		}
		effectiveDate = date.Format("2006-01-02")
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
	result, e := h.Governance.Change(ctx, governance.Change{Appoint: appoint, Formalize: formalize, Renew: renew, Role: role, Event: event, At: now, Location: zone, EffectiveDate: effectiveDate, DisplayName: strings.TrimSpace(display)}, resolve)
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
		case errors.Is(e, governance.ErrTermRecorded):
			reply("Este cargo já possui vigência registrada. Após seu término e a aprovação administrativa, utilize !$renova.", "")
		case errors.Is(e, governance.ErrTermMissing):
			reply("Este titular ainda não possui vigência registrada. Utilize !$formaliza após receber o termo assinado.", "")
		case errors.Is(e, governance.ErrTermActive):
			reply("A vigência atual ainda não terminou. A renovação será registrada após seu término.", "")
		case errors.Is(e, governance.ErrTermDate):
			reply("A data da formalização é inválida, anterior à nomeação registrada ou posterior à data atual.", "")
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
	heading := "ACTUS NOMINATIONIS"
	act := map[governance.Role]string{
		governance.Administrator: "fica nomeado para integrar a *Administração*.",
		governance.Director:      "fica nomeado para assumir a titularidade da *Direção*.",
		governance.Editorial:     "fica nomeado para integrar o *Conselho Editorial*.",
		governance.Organizer:     "fica nomeado para o cargo de *Organizador*.",
	}[d.Role]
	end := "Que exerça suas atribuições com zelo, prudência e dedicação aos fins da instituição."
	if d.Action == "formalizacao" {
		heading = "ACTUS FORMALIZATIONIS"
		act = "tem formalizada a vigência no cargo de *" + d.Role.Label() + "*."
	} else if d.Action == "renovacao" {
		heading = "ACTUS RENOVATIONIS"
		act = "tem renovada a vigência no cargo de *" + d.Role.Label() + "*."
	} else if d.Action == "exoneracao" {
		heading = "ACTUS EXONERATIONIS"
		act = map[governance.Role]string{
			governance.Administrator: "fica exonerado de suas funções na *Administração*.",
			governance.Director:      "fica exonerado da titularidade da *Direção*.",
			governance.Editorial:     "fica exonerado de suas funções no *Conselho Editorial*.",
			governance.Organizer:     "fica exonerado do cargo de *Organizador*.",
		}[d.Role]
		end = "A composição da hierarquia institucional foi atualizada."
	}
	term := ""
	if d.TermStart != "" {
		term = "\n*Vigência:* " + governance.FormatTermDate(d.TermStart) + " a " + governance.FormatTermDate(d.TermEnd) + "\n"
	}
	text := fmt.Sprintf("📜 *%s*\n*%s*\n\nPor determinação de *%s*, Monarca vigente da instituição, *%s* %s\n\n*Data do ato:* %s\n%s\n%s\n\n_Ato registrado na governança institucional._",
		h.Name, heading, d.MonarchName, d.MemberName, act, d.At.In(zone).Format("02/01/2006 às 15:04"), term, end)
	reply(text, targetPrimary)
}
