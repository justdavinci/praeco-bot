package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const (
	WarnCommand      = "!$advertere"
	RevokeCommand    = "!$no-advertere"
	ListCommand      = "!$monitiones"
	HelpCommand      = "!$actiones"
	HierarchyCommand = "!$hierarchia"
	CalendarCommand  = "!$calendarium"
	AgendaCommand    = "!$agenda"
	NextCommand      = "!$proxima"
	HonorsCommand    = "!$honores"
)

type Message struct {
	Group, ID, Text string
	QuoteID         string
	ReceivedAt      time.Time
	Chat            string
	Private         bool
	SenderIDs       []string
	Mentioned       []string
	PushName        string
}
type Participant struct {
	IDs           []string
	Primary, Name string
	Admin         bool
}
type GroupAPI interface {
	Participants(context.Context) ([]Participant, error)
	// Mention is optional and only comes from verified group metadata.
	Reply(context.Context, string, string) error
}
type WarningStore interface {
	Warn(context.Context, ledger.Member, ledger.Member, string, string, time.Time, int) (ledger.Result, error)
	Revoke(context.Context, string, ledger.Member, string, string, time.Time) (ledger.Result, error)
	Read(context.Context) (ledger.Ledger, error)
}
type Handler struct {
	API                GroupAPI
	Store              WarningStore
	Group, Name        string
	MaxWarnings        int
	Location           *time.Location
	Logf               func(string, ...any)
	Now                func() time.Time
	Governance         *governance.Store
	GovernanceChanged  func()
	CalendarText       func(time.Time, string) string
	Scripture          ScriptureAPI
	Provocation        *provocation.Game
	CertamenOnly       bool     // this handler is the dedicated challenge group
	RedirectChallenges bool     // main group has a separate Certamen
	RankingAPI         GroupAPI // common Certamen roster for rankings
}

func Command(text string) (string, string) {
	t := strings.TrimSpace(text)
	i := strings.IndexFunc(t, func(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '\r' })
	if i < 0 {
		return strings.ToLower(t), ""
	}
	return strings.ToLower(t[:i]), strings.TrimSpace(t[i:])
}
func Known(c string) bool {
	return c == VictorCommand || c == PodiumCommand || c == PortraitCommand || c == HonorsCommand || c == ProfileCommand || c == RankingCommand || c == ProvocationCommand || c == CurCommand || c == SolutionCommand || c == ResolutionCommand || c == ProvocationStatusCommand || c == WarnCommand || c == RevokeCommand || c == ListCommand || c == HelpCommand || c == HierarchyCommand || c == CalendarCommand || c == AgendaCommand || c == NextCommand || c == AppointCommand || c == RemoveRoleCommand || c == ScriptureCommand || c == VerbumCommand
}

func matches(ids []string, p Participant) bool {
	for _, a := range ids {
		if a != "" {
			for _, b := range p.IDs {
				if a == b {
					return true
				}
			}
		}
	}
	return false
}
func match(ids []string, ps []Participant) (Participant, bool) {
	var result Participant
	n := 0
	for _, p := range ps {
		if matches(ids, p) {
			result = p
			n++
		}
	}
	return result, n == 1 // Ambiguous identity fails closed.
}

func (h *Handler) Handle(ctx context.Context, m Message) {
	if m.Private || m.Group != h.Group || m.ID == "" {
		return
	}
	cmd, args := Command(m.Text)
	answer := m.QuoteID != "" && provocation.Letter(m.Text) != ""
	if h.RedirectChallenges && answer {
		return
	}
	if h.CertamenOnly && !answer && !certamenCommand(cmd) {
		return
	}
	if answer {
		if h.Provocation == nil || !h.Provocation.AcceptsReply(ctx, m.QuoteID) {
			return
		}
	} else if !Known(cmd) {
		return
	}
	logf := h.Logf
	if logf == nil {
		logf = log.Printf
	}
	reply := func(s, mention string) {
		if err := h.API.Reply(ctx, s, mention); err != nil {
			logf("command reply failed: %v", err)
		}
	}
	ps, err := h.API.Participants(ctx)
	if err != nil {
		logf("group authorization failed: %v", err)
		// Do not send unsolicited replies when group membership cannot be verified.
		return
	}
	actor, ok := match(m.SenderIDs, ps)
	if !ok {
		return
	}
	if answer {
		if a, ok := h.API.(interface{ AdmitAnswer(context.Context) bool }); ok && !a.AdmitAnswer(ctx) {
			return
		}
		name := actor.Name
		if name == "" {
			name = m.PushName
		}
		if _, err := h.Provocation.RecordAnswerAt(ctx, m.QuoteID, m.Text, actor.IDs, name, m.ReceivedAt); err != nil {
			logf("quiz answer persistence failed: %v", err)
		}
		return
	}
	if a, ok := h.API.(interface {
		Admit(context.Context, Message, Participant) bool
	}); ok && !a.Admit(ctx, m, actor) {
		return
	}
	if a, ok := h.API.(interface {
		BeginTyping(context.Context, string) func()
	}); ok {
		defer a.BeginTyping(ctx, m.Chat)()
	}
	if (cmd == WarnCommand || cmd == RevokeCommand) && !actor.Admin {
		reply("🔒 Este comando é exclusivo dos administradores do grupo.", "")
		return
	}
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	zone := h.Location
	if zone == nil {
		zone = time.UTC
	}
	event := ledger.Fingerprint(m.Group + "\x00" + m.ID)
	name := actor.Name
	if name == "" {
		name = m.PushName
	}
	issuer := ledger.NewMember(actor.IDs, name)
	switch cmd {
	case VictorCommand, PodiumCommand:
		h.handleIllustrated(ctx, cmd, args, actor, ps, reply)
	case PortraitCommand:
		h.handlePortraitConsent(ctx, args, actor, reply)
	case HonorsCommand:
		if args != "" {
			reply("Uso: "+HonorsCommand, "")
			return
		}
		reply(provocation.HonorsHelp, "")
	case RankingCommand:
		h.handleRanking(ctx, args, actor, ps, reply)
	case ProfileCommand:
		h.handleProfile(ctx, m, args, actor, ps, reply, logf)
	case ProvocationCommand, CurCommand, SolutionCommand, ResolutionCommand, ProvocationStatusCommand:
		if h.RedirectChallenges {
			sub, rest := Command(args)
			if cmd == CurCommand && (sub == "ranking" || sub == "classificatio") {
				h.handleRanking(ctx, rest, actor, ps, reply)
			} else {
				reply("⚔️ Os desafios acontecem exclusivamente no grupo Certamen. Use este comando lá.", "")
			}
			return
		}
		h.handleProvocation(ctx, cmd, args, actor, name, ps, reply)
	case ScriptureCommand, VerbumCommand:
		h.handleScripture(ctx, cmd, args, reply)
	case AppointCommand, RemoveRoleCommand:
		h.changeRole(ctx, m, cmd, args, event, now, zone, reply, logf)
	case HelpCommand:
		if args != "" {
			reply("Uso: "+HelpCommand, "")
			return
		}
		if h.CertamenOnly {
			reply("⚔️ *CERTAMEN — COMANDOS*\n\n*!$provocatio* [disciplina] [dificuldade] [tempo] — Desafio intelectual.\n*!$cur* [área] [dificuldade] [tempo] — Curiosidades.\n*!$solutio* / *!$resolutio* — Revelar solução.\n*!$provocatio-status* — Desafio ativo.\n*!$persona* [@membro] — Perfil e distinções.\n*!$classificatio* [período] [área] — Ranking histórico, semanal ou mensal.\n*!$honores* — Distinções honoríficas.\n*!$victor* [período] [área] — Campeão ilustrado.\n*!$podium* [período] [área] — Pódio ilustrado.\n*!$imago* — Autorizar ou revogar sua foto.\n\nUse !$cur ajuda ou !$classificatio ajuda para detalhes.", "")
			return
		}
		gameHelp := "Use os comandos de desafio neste grupo."
		if h.RedirectChallenges {
			gameHelp = "⚔️ Os desafios e suas resoluções acontecem no grupo Certamen."
		}
		reply(fmt.Sprintf("🏛️ *%s — COMANDOS*\n\n"+
			"*!$actiones* — Exibir comandos.\n"+
			"*!$monitiones* — Consultar advertências vigentes.\n"+
			"*!$hierarchia* — Consultar hierarquia institucional.\n"+
			"*!$scriptura* — Guia dos livros bíblicos e consulta de versículos.\n"+
			"*!$provocatio [disciplina] [dificuldade] [tempo]* — Desafio intelectual (use ajuda para modalidades).\n"+
			"*!$cur* [área] [dificuldade] [tempo] — Curiosidades (use !$cur ajuda).\n"+
			"*!$solutio* (ou *!$resolutio*) — Revelar a resolução do desafio (solicitante, administrador ou Monarca).\n"+
			"*!$persona* [@membro] — Consultar perfil e desempenho em curiosidades.\n"+
			"*!$classificatio* [período] [área] — Ranking histórico, semanal ou mensal (atalho: !$cur ranking).\n"+
			"*!$honores* — Distinções honoríficas.\n"+
			"*!$victor* [período] [área] — Campeão ilustrado.\n"+
			"*!$podium* [período] [área] — Pódio ilustrado.\n"+
			"*!$imago* — Autorizar ou revogar sua foto.\n"+
			"*!$provocatio-status* — Consultar desafio ativo.\n%s\n\n"+
			"*Administradores*\n"+
			"*!$advertere @membro motivo* — Emitir advertência. Use uma menção real.\n"+
			"*!$no-advertere ID [motivo]* — Revogar uma advertência por ID.\n\n"+
			"Limite: %d advertências vigentes. O bot não bane membros automaticamente.", h.Name, gameHelp, h.MaxWarnings), "")
	case HierarchyCommand:
		if args != "" {
			reply("Uso: "+HierarchyCommand, "")
			return
		}
		if h.Governance == nil {
			reply("Governança indisponível.", "")
			return
		}
		g, e := h.Governance.Read(ctx, "")
		if e != nil {
			logf("governance query failed: %v", e)
			reply("Governança indisponível.", "")
			return
		}
		for _, part := range updates.Split(g.Display(), 2800) {
			reply("🏛️ *"+h.Name+" — ORDO INSTITUTIONIS*\n\n"+part, "")
		}
	case CalendarCommand, AgendaCommand, NextCommand:
		if args != "" {
			reply("Uso: "+cmd, "")
			return
		}
		if h.CalendarText == nil {
			reply("Calendário indisponível.", "")
			return
		}
		for _, part := range updates.Split(h.CalendarText(now, cmd), 2800) {
			reply("📅 *"+h.Name+" — CALENDARIUM*\n\n"+part, "")
		}
	case WarnCommand:
		if len(m.Mentioned) != 1 {
			reply("Uso: !$advertere @membro motivo\nSelecione exatamente um membro pela menção do WhatsApp.", "")
			return
		}
		target, ok := match(m.Mentioned, ps)
		if !ok || target.Primary == "" {
			reply("Não foi possível identificar o membro no grupo.", "")
			return
		}
		// The mention metadata is authoritative. Reject pasted names and
		// require the command's first argument to be the selected mention.
		fields := strings.Fields(args)
		if len(fields) < 2 || !strings.HasPrefix(fields[0], "@") {
			reply("Uso: !$advertere @membro motivo", "")
			return
		}
		reason := ledger.Clean(strings.Join(fields[1:], " "), 600)
		if reason == "" {
			reply("Informe o motivo da advertência.", "")
			return
		}
		if utf8.RuneCountInString(strings.Join(fields[1:], " ")) > 600 {
			reply("Limite do motivo: 600 caracteres.", "")
			return
		}
		r, e := h.Store.Warn(ctx, ledger.NewMember(target.IDs, target.Name), issuer, reason, event, now, h.MaxWarnings)
		if e != nil {
			if errors.Is(e, ledger.ErrProtected) {
				reply("🛡️ *IMPEDIMENTUM STATUTARIUM*\nO Monarca não está sujeito a advertências ordinárias.", "")
			} else if errors.Is(e, ledger.ErrGovernance) {
				reply("Não foi possível verificar a identidade do Monarca; nenhuma advertência foi registrada.", "")
			} else if errors.Is(e, ledger.ErrLimit) {
				reply("O membro já atingiu o limite de advertências vigentes.", "")
			} else {
				logf("warning persistence failed: %v", e)
				reply("Não foi possível confirmar o registro da advertência. Consulte o mural antes de tentar novamente.", "")
			}
			return
		}
		if r.Duplicate {
			return
		}
		w := r.Warning
		msg := fmt.Sprintf("🚨 *%s — MONITIO*\n\n*Membro:* %s\n*Motivo:* %s\n*Data:* %s\n*Advertências vigentes:* %d/%d\n*Registro:* %s", h.Name, w.Target.Name, w.Reason, w.At.In(zone).Format("02/01/2006 15:04 MST"), r.ActiveCount, h.MaxWarnings, w.ID)
		if r.ActiveCount == h.MaxWarnings {
			msg += "\n\n⚠️ Limite atingido. Decisão administrativa necessária."
		}
		reply(msg, target.Primary)
	case RevokeCommand:
		fields := strings.Fields(args)
		if len(fields) == 0 {
			reply("Uso: !$no-advertere M-ID [motivo]", "")
			return
		}
		reason := strings.Join(fields[1:], " ")
		id := strings.ToUpper(fields[0])
		if len(id) != 18 || !strings.HasPrefix(id, "M-") {
			reply("Informe o ID completo, conforme consta no mural (M-...).", "")
			return
		}
		if utf8.RuneCountInString(reason) > 600 {
			reply("Limite do motivo: 600 caracteres.", "")
			return
		}
		r, e := h.Store.Revoke(ctx, id, issuer, reason, event, now)
		if e != nil {
			switch {
			case errors.Is(e, ledger.ErrNotFound):
				reply("Advertência não encontrada.", "")
			case errors.Is(e, ledger.ErrRevoked):
				reply("A advertência já foi revogada.", "")
			default:
				logf("revocation persistence failed: %v", e)
				reply("Não foi possível confirmar a revogação. Consulte o mural antes de tentar novamente.", "")
			}
			return
		}
		if r.Duplicate {
			return
		}
		w := r.Warning
		msg := fmt.Sprintf("✅ *%s — ADVERTÊNCIA REVOGADA*\n\n*Membro:* %s\n*Registro:* %s\n*Data:* %s\n*Advertências vigentes:* %d/%d\n\nO histórico administrativo foi preservado.", h.Name, w.Target.Name, w.ID, w.Revoked.At.In(zone).Format("02/01/2006 15:04 MST"), r.ActiveCount, h.MaxWarnings)
		if w.Revoked.Reason != "" {
			msg += "\nMotivo da revogação: " + w.Revoked.Reason
		}
		reply(msg, "")
	case ListCommand:
		if args != "" {
			reply("Uso: "+ListCommand, "")
			return
		}
		l, e := h.Store.Read(ctx)
		if e != nil {
			logf("ledger query failed: %v", e)
			reply("Não foi possível consultar o mural.", "")
			return
		}
		// Show only current group members. Private history also retains
		// revoked warnings and records of former participants.
		type row struct {
			Name     string
			Warnings []ledger.Warning
		}
		var rows []row
		seen := map[string]bool{}
		for _, p := range ps {
			member := ledger.NewMember(p.IDs, p.Name)
			var active []ledger.Warning
			for _, w := range l.Active(member) {
				if !seen[w.ID] {
					active = append(active, w)
					seen[w.ID] = true
				}
			}
			if len(active) > 0 {
				display := member.Name
				if p.Name == "" {
					display = active[0].Target.Name
				}
				rows = append(rows, row{display, active})
			}
		}
		sort.Slice(rows, func(i, j int) bool { return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name) })
		var b strings.Builder
		if len(rows) == 0 {
			b.WriteString("Nenhuma advertência vigente entre os membros atuais.")
		}
		for _, row := range rows {
			fmt.Fprintf(&b, "*%s — %d/%d*\n", row.Name, len(row.Warnings), h.MaxWarnings)
			for _, w := range row.Warnings {
				fmt.Fprintf(&b, "• %s — %s — %s\n", w.ID, w.At.In(zone).Format("02/01/2006"), w.Reason)
			}
			b.WriteString("\n")
		}
		parts := updates.Split(strings.TrimSpace(b.String()), 2900)
		for i, p := range parts {
			head := "📜 *" + h.Name + " — REGISTRUM MONITIONUM*"
			if len(parts) > 1 {
				head += fmt.Sprintf(" (%d/%d)", i+1, len(parts))
			}
			reply(head+"\n\n"+p, "")
		}
	}
}
