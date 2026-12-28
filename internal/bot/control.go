package bot

import (
	"context"
	"log"
	"time"

	"go.mau.fi/whatsmeow/types"
)

func controlKnown(cmd string) bool {
	return cmd == "!$siste" || cmd == "!$resume" || cmd == "!$status"
}

// These commands are only recognized in private chats of the current monarch.
// They never override a platform restriction or an automatic delivery circuit.
func (w *WhatsApp) control(ctx context.Context, h *Handler, m Message, cmd string) {
	if !m.Private || h.Governance == nil {
		return
	}
	_, args := Command(m.Text)
	if args != "" {
		return
	}
	st, e := w.Guard.Status(ctx)
	if e != nil || st.Hard {
		return
	}
	ps, e := w.Participants(ctx)
	if e != nil {
		return
	}
	actor, ok := match(m.SenderIDs, ps)
	if !ok || !matches([]string{m.Chat}, actor) {
		return
	}
	g, e := h.Governance.Read(ctx, "")
	if e != nil {
		return
	}
	monarch, ok := match(g.MonarchIDs(), ps)
	if !ok || monarch.Primary == "" || monarch.Primary != actor.Primary {
		return
	}
	accepted, e := w.Guard.Admit(ctx, m.Chat, m.ID, actor.IDs, true, time.Now())
	if e != nil || !accepted {
		return
	}
	var text string
	switch cmd {
	case "!$siste":
		if e = w.Guard.Manual(ctx, true); e != nil {
			log.Printf("manual suspension: %v", e)
			return
		}
		text = "🛑 *SUSPENSIO*\n\nPor ordem do Monarca, o Praeco suspendeu comandos e envios automáticos."
	case "!$resume":
		if e = w.Guard.Manual(ctx, false); e != nil {
			log.Printf("manual resumption: %v", e)
			return
		}
		text = "✅ *RESTITUTIO*\n\nPausa manual removida. Bloqueios de segurança e pausas automáticas continuam válidos."
	case "!$status":
		text = "📜 *STATUS PRAECONIS*\n\n" + st.String()
	}
	jid, e := types.ParseJID(m.Chat)
	if e != nil {
		return
	}
	if e = w.enqueue(ctx, jid.ToNonAD(), text, w.NewID(), nil, true); e != nil {
		log.Printf("private safety control response not sent: %v", e)
	}
}
