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

	"github.com/justdavinci/praeco-bot/internal/anagram"
	"github.com/justdavinci/praeco-bot/internal/calculus"
	"github.com/justdavinci/praeco-bot/internal/duellum"
	"github.com/justdavinci/praeco-bot/internal/fabula"
	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/liturgy"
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
	DuelRound       string // bound at event intake; never supplied by the user
	ReceivedAt      time.Time
	calculusDone    func() // releases the in-flight timed answer reservation
	Chat            string
	Private         bool
	SenderIDs       []string
	Mentioned       []string
	PushName        string
	PortraitUpload  *portraitUpload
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
	Liturgy            *liturgy.Service
	Provocation        *provocation.Game
	Anagram            *anagram.Game
	Calculus           *calculus.Game
	Aenigma            *calculus.Game
	Fabula             *fabula.Game
	Duellum            *duellum.Game
	CertamenOnly       bool     // this handler is the dedicated challenge group
	RedirectChallenges bool     // main group has a separate Certamen
	Administration     updates.Sender // private team destination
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
	anagramAnswer := h.acceptsAnagramReply(m.QuoteID, m.Text)
	calculusAnswer := h.acceptsCalculusReply(m.QuoteID, m.Text, m.ReceivedAt)
	aenigmaAnswer := h.acceptsAenigmaReply(m.QuoteID,m.Text,m.ReceivedAt)
	fabulaAnswer := h.acceptsFabulaReply(m.QuoteID, m.Text)
	answer := fabulaAnswer || anagramAnswer || calculusAnswer || aenigmaAnswer || (m.QuoteID != "" && provocation.Letter(m.Text) != "")
	if h.RedirectChallenges && answer {
		return
	}
	if h.CertamenOnly && !answer && !certamenCommand(cmd) {
		return
	}
	if answer {
		if !fabulaAnswer && !anagramAnswer && !calculusAnswer && !aenigmaAnswer && (h.Provocation == nil || !h.Provocation.AcceptsReply(ctx, m.QuoteID)) {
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
		if fabulaAnswer {
			h.Fabula.Contribute(ctx, m.QuoteID, m.Text, actor.IDs, m.ReceivedAt)
			return
		}
		if anagramAnswer {
			h.Anagram.Answer(ctx, m.QuoteID, m.Text, ledger.Clean(name, 80), m.ReceivedAt)
			return
		}
		if aenigmaAnswer {
			h.Aenigma.Answer(m.QuoteID,m.Text,ledger.Clean(name,80),actor.IDs,m.ReceivedAt)
			return
		}
		if calculusAnswer {
			h.Calculus.Answer(m.QuoteID, m.Text, ledger.Clean(name, 80), actor.IDs, m.ReceivedAt)
			return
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
	case AdministrationCommand:
		sendAdministration(ctx,h.Administration,args,m,actor,zone,func(s string){reply(s,"")})
	case VictorCommand, PodiumCommand:
		h.handleIllustrated(ctx, cmd, args, actor, ps, reply)
	case PortraitCommand:
		handlePortrait(ctx, h.Provocation, h.API, m, args, actor, func(s string) { reply(s, "") })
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
	case DuellumCommand:
		h.handleDuellum(ctx, args, event, name, m, actor, ps, reply)
	case FabulaCommand:
		h.handleFabula(ctx, args, actor, name, ps, reply)
	case AenigmaCommand:
		h.handleAenigma(ctx,args,actor,ps,reply)
	case AenigmaSolutionCommand:
		if args!="" {reply("Uso: "+AenigmaSolutionCommand,"");return}
		h.handleAenigma(ctx,"solutio",actor,ps,reply)
	case CalculusCommand:
		h.handleCalculus(ctx, args, actor, ps, reply)
	case CalculusSolutionCommand:
		if args != "" {
			reply("Uso: "+CalculusSolutionCommand, "")
			return
		}
		h.handleCalculus(ctx, "solutio", actor, ps, reply)
	case AnagramCommand:
		h.handleAnagram(ctx, args, actor, ps, reply)
	case ProvocationCommand, CurCommand, CurSolutionCommand, SolutionCommand, ResolutionCommand, ProvocationStatusCommand:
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
	case LiturgyCommand:
		h.handleLiturgy(ctx, args, now, reply)
	case ScriptureCommand, VerbumCommand:
		h.handleScripture(ctx, cmd, args, reply)
	case AppointCommand, RemoveRoleCommand, FormalizeRoleCommand, RenewRoleCommand:
		h.changeRole(ctx, m, cmd, args, event, now, zone, reply, logf)
	case HelpCommand:
		if args != "" {
			reply("Uso: "+HelpCommand, "")
			return
		}
		reply(h.publicHelp(), "")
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
		for _, part := range updates.Split(g.DisplayAt(now, zone), 2800) {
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
