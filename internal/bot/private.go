package bot

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justdavinci/praeco-bot/internal/duellum"
	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/liturgy"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	"github.com/justdavinci/praeco-bot/internal/schedule"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const (
	NoticeCommand      = "!$notifica"
	ScheduleCommand    = "!$praenuntia"
	NoticeListCommand  = "!$notitiae"
	CancelCommand      = "!$revoca-notitiam"
	RescheduleCommand  = "!$differ"
	IdentityCommand    = "!$identitas"
	PrivateHelpCommand = "!$secretarium"
)

func PrivateKnown(c string) bool {
	switch c {
	case NoticeCommand, ScheduleCommand, NoticeListCommand, CancelCommand, RescheduleCommand, IdentityCommand, PrivateHelpCommand, PortraitCommand, LiturgyCommand, DuellumCommand, AdministrationCommand:
		return true
	}
	return false
}

type PrivateAPI interface {
	Participants(context.Context) ([]Participant, error)
	PrivateReply(context.Context, string, string) error
}
type PrivateHandler struct {
	API         PrivateAPI
	Administration updates.Sender
	Scheduler   *schedule.Scheduler
	Provocation *provocation.Game
	Duellum     *duellum.Game
	DuelAPI     GroupAPI
	Governance  *governance.Store
	Liturgy     *liturgy.Daily
	Store       *schedule.Store
	Location    *time.Location
	Logf        func(string, ...any)
	Now         func() time.Time
}

func (h *PrivateHandler) Handle(ctx context.Context, m Message) {
	if !m.Private || m.Chat == "" || m.ID == "" {
		return
	}
	if code, letter, ok := duelAnswerInput(m.Text); ok {
		h.handleDuelAnswer(ctx, m, code, letter)
		return
	}
	cmd, args := Command(m.Text)
	if !PrivateKnown(cmd) {
		return
	}
	if cmd == DuellumCommand { return }
	reply := func(text string) {
		if e := h.API.PrivateReply(ctx, m.Chat, text); e != nil && h.Logf != nil {
			h.Logf("private reply failed: %v", e)
		}
	}
	ps, e := h.API.Participants(ctx)
	if e != nil {
		return
	}
	actor, ok := match(m.SenderIDs, ps)
	if !ok || !matches([]string{m.Chat}, actor) {
		return
	}
	if cmd != IdentityCommand && cmd != PortraitCommand && cmd != LiturgyCommand && cmd != AdministrationCommand && !actor.Admin {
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
	if cmd == AdministrationCommand {
		sendAdministration(ctx,h.Administration,args,m,actor,h.Location,reply)
		return
	}
	if cmd == LiturgyCommand {
		h.handleLiturgySchedule(ctx, args, actor, ps, reply)
		return
	}
	if cmd == PortraitCommand {
		handlePortrait(ctx, h.Provocation, h.API, m, args, actor, reply)
		return
	}
	// Identity retrieval reveals only the querying member's own aliases.
	if cmd == IdentityCommand {
		reply("🔐 *IDENTITAS*\n\nSeus identificadores verificados:\n" + strings.Join(actor.IDs, "\n") + "\n\nCompartilhe apenas com a administração responsável pela governança.")
		return
	}
	if !actor.Admin {
		return
	}
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	if h.Location == nil {
		h.Location = time.UTC
	}
	switch cmd {
	case PrivateHelpCommand:
		reply("🔐 *SECRETARIUM* — comandos privados\n\n" +
			"!$notifica [@all] título | mensagem\n" +
			"!$praenuntia [@all] AAAA-MM-DD HH:MM | título | mensagem\n" +
			"!$notitiae — consultar avisos privados\n" +
			"!$revoca-notitiam ID — cancelar aviso\n" +
			"!$differ ID | AAAA-MM-DD HH:MM — reagendar\n" +
			"!$identitas — consultar sua identidade\n\n@all é um sinal opcional de menção coletiva.")
	case NoticeCommand, ScheduleCommand:
		all := false
		if strings.HasPrefix(args, "@all ") {
			all = true
			args = strings.TrimSpace(args[5:])
		}
		at := now
		if cmd == ScheduleCommand {
			raw, rest, ok := strings.Cut(args, "|")
			if !ok {
				reply("Uso: !$praenuntia [@all] AAAA-MM-DD HH:MM | título | mensagem")
				return
			}
			at, e = schedule.Date(strings.TrimSpace(raw), h.Location)
			if e != nil || !at.After(now) {
				reply("Informe uma data futura: AAAA-MM-DD HH:MM.")
				return
			}
			args = rest
		}
		title, body, ok := strings.Cut(args, "|")
		title, body = strings.TrimSpace(title), strings.TrimSpace(body)
		if !ok || title == "" || body == "" || strings.ContainsAny(title, "\r\n") || utf8.RuneCountInString(title) > 160 || utf8.RuneCountInString(body) > 2000 || strings.Contains("\n"+body, "\n## ") {
			reply("Informe título e mensagem separados por | (limite: 160 e 2000 caracteres).")
			return
		}
		id := "N-" + strings.ToUpper(ledger.Fingerprint(m.Chat + "\x00" + m.ID)[:16])
		n := schedule.Notice{ID: id, Title: title, Body: body, Created: now, At: at, All: all}
		h.Scheduler.Mutation.Lock()
		e = h.Store.Create(ctx, n)
		h.Scheduler.Mutation.Unlock()
		if e != nil {
			if h.Logf != nil {
				h.Logf("notice creation failed: %v", e)
			}
			reply("Não foi possível confirmar o registro. Consulte !$notitiae antes de repetir.")
			return
		}
		h.Scheduler.Notify()
		allText := "não"
		if all {
			allText = "sim"
		}
		reply(fmt.Sprintf("✅ *NOTIFICATIO REGISTRATA*\n\n%s\nRegistro: %s\nEnvio: %s\nMenção coletiva: %s\n\nO aviso foi salvo; o envio será realizado pelo agendador.", title, id, at.In(h.Location).Format("02/01/2006 às 15:04 MST"), allText))
	case NoticeListCommand:
		ns, e := h.Store.Read(ctx)
		if e != nil {
			reply("Não foi possível consultar os avisos.")
			return
		}
		var b strings.Builder
		for i := len(ns) - 1; i >= 0; i-- {
			n := ns[i]
			state := "agendado"
			sent, se := h.Scheduler.Sent(ctx, n.ID)
			if se != nil {
				state = "entrega desconhecida"
			} else if sent {
				state = "enviado"
			} else if n.Cancelled {
				state = "cancelado"
			} else if now.After(n.At.Add(15 * time.Minute)) {
				state = "expirado"
			}
			fmt.Fprintf(&b, "• %s — %s\n  %s — %s\n\n", n.ID, n.Title, n.At.In(h.Location).Format("02/01/2006 15:04"), state)
			if len(ns)-i >= 30 {
				break
			}
		}
		if b.Len() == 0 {
			b.WriteString("Nenhum aviso registrado.")
		}
		for _, text := range updates.Split(b.String(), 2800) {
			reply("🔐 *REGISTRUM NOTITIARUM*\n\n" + text)
		}
	case CancelCommand, RescheduleCommand:
		id, rest, _ := strings.Cut(args, "|")
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 80 || strings.ContainsAny(id, " \n\r\t") {
			reply("Informe o ID do aviso, conforme !$notitiae.")
			return
		}
		h.Scheduler.Mutation.Lock()
		sent, e := h.Scheduler.Sent(ctx, id)
		if e != nil || sent {
			h.Scheduler.Mutation.Unlock()
			reply("Não é possível alterar um aviso já enviado ou cuja entrega não pôde ser verificada.")
			return
		}
		if cmd == CancelCommand {
			e = h.Store.Cancel(ctx, id)
		} else {
			var t time.Time
			t, e = schedule.Date(strings.TrimSpace(rest), h.Location)
			if e != nil || !t.After(now) {
				h.Scheduler.Mutation.Unlock()
				reply("Uso: !$differ ID | AAAA-MM-DD HH:MM (horário futuro).")
				return
			}
			e = h.Store.Reschedule(ctx, id, t)
		}
		h.Scheduler.Mutation.Unlock()
		if e != nil {
			if h.Logf != nil {
				h.Logf("notice change failed: %v", e)
			}
			reply("Não foi possível alterar o aviso. Confira o ID e o estado no registro.")
			return
		}
		h.Scheduler.Notify()
		reply("✅ Registro atualizado: " + id + ".")
	}
}
