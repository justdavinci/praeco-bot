package bot

import (
	"context"
	"errors"
	"fmt"
	"github.com/justdavinci/praeco-bot/internal/ledger"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type WhatsApp struct {
	Client *whatsmeow.Client
	Group  types.JID
	sendMu sync.Mutex
}

func (w *WhatsApp) Connected() bool { return w.Client.IsConnected() && w.Client.IsLoggedIn() }
func (w *WhatsApp) NewID() string   { return string(w.Client.GenerateMessageID()) }
func (w *WhatsApp) Send(ctx context.Context, text, id string) error {
	return w.send(ctx, w.Group, text, id, nil)
}
func (w *WhatsApp) Reply(ctx context.Context, text, mention string) error {
	var ms []string
	if mention != "" {
		ms = []string{mention}
	}
	return w.send(ctx, w.Group, text, w.NewID(), ms)
}

func (w *WhatsApp) PrivateReply(ctx context.Context, chat, text string) error {
	jid, e := types.ParseJID(chat)
	if e != nil || jid.User == "" || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer) {
		return errors.New("invalid private recipient")
	}
	return w.send(ctx, jid.ToNonAD(), text, w.NewID(), nil)
}
func (w *WhatsApp) SendNotice(ctx context.Context, text, id string, all bool) error {
	if !all {
		return w.Send(ctx, text, id)
	}
	ps, e := w.Participants(ctx)
	if e != nil {
		return e
	}
	var own []string
	if w.Client.Store.ID != nil {
		own = ids(*w.Client.Store.ID, w.Client.Store.LID)
	}
	var recipients []string
	seen := map[string]bool{}
	for _, p := range ps {
		if p.Primary == "" || matches(own, p) || seen[p.Primary] {
			continue
		}
		seen[p.Primary] = true
		recipients = append(recipients, p.Primary)
	}
	sort.Strings(recipients)
	if len(recipients) == 0 {
		return w.Send(ctx, text, id)
	}
	// Real protocol mentions, in bounded groups to avoid oversized messages.
	for i := 0; i < len(recipients); i += 50 {
		next := min(i+50, len(recipients))
		batchID := id
		part := text
		if i > 0 {
			batchID = "3EB0" + strings.ToUpper(ledger.Fingerprint(fmt.Sprintf("%s:%d", id, i))[:16])
			part = "🔔 *Notificatio — menções adicionais*"
		}
		if e = w.send(ctx, w.Group, part, batchID, recipients[i:next]); e != nil {
			return e
		}
	}
	return nil
}
func (w *WhatsApp) send(ctx context.Context, chat types.JID, text, id string, mentions []string) error {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	if e := ctx.Err(); e != nil {
		return e
	}
	if !w.Connected() {
		return errors.New("WhatsApp not connected")
	}
	msg := &waE2E.Message{Conversation: proto.String(text)}
	if len(mentions) > 0 {
		var tags, normalized []string
		for _, raw := range mentions {
			jid, e := types.ParseJID(raw)
			if e != nil || jid.User == "" {
				return errors.New("invalid mention identity")
			}
			tags = append(tags, "@"+jid.User)
			normalized = append(normalized, jid.ToNonAD().String())
		}
		text += "\n\n" + strings.Join(tags, " ")
		msg = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(text), ContextInfo: &waE2E.ContextInfo{MentionedJID: normalized}}}
	}
	_, e := w.Client.SendMessage(ctx, chat, msg, whatsmeow.SendRequestExtra{ID: types.MessageID(id), Timeout: 35 * time.Second, CheckPermissions: true})
	return e
}
func ids(jids ...types.JID) []string {
	seen := map[string]bool{}
	var out []string
	for _, j := range jids {
		if j.IsEmpty() {
			continue
		}
		s := j.ToNonAD().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
func (w *WhatsApp) Participants(ctx context.Context) ([]Participant, error) {
	if !w.Connected() {
		return nil, errors.New("WhatsApp not connected")
	}
	group, err := w.Client.GetGroupInfo(ctx, w.Group)
	if err != nil {
		return nil, err
	}
	if group == nil || group.JID.ToNonAD() != w.Group.ToNonAD() {
		return nil, errors.New("unexpected group metadata")
	}
	ps := make([]Participant, 0, len(group.Participants))
	for _, p := range group.Participants {
		name := ""
		// Group metadata provides PN/LID aliases; contacts are best-effort.
		// Never use a raw phone number as a public display-name fallback.
		for _, j := range []types.JID{p.JID, p.LID, p.PhoneNumber} {
			if j.IsEmpty() {
				continue
			}
			c, e := w.Client.Store.Contacts.GetContact(ctx, j.ToNonAD())
			if e != nil || !c.Found {
				continue
			}
			for _, n := range []string{c.FullName, c.FirstName, c.PushName, c.BusinessName} {
				if strings.TrimSpace(n) != "" {
					name = n
					break
				}
			}
			if name != "" {
				break
			}
		}
		primary := ""
		if !p.JID.IsEmpty() {
			primary = p.JID.ToNonAD().String()
		}
		aliases := ids(p.JID, p.LID, p.PhoneNumber)
		// Use the library's verified identity mapping when metadata exposes only one addressing scheme.
		if w.Client.Store.LIDs != nil && p.LID.IsEmpty() && p.JID.Server == types.DefaultUserServer {
			if j, e := w.Client.Store.LIDs.GetLIDForPN(ctx, p.JID.ToNonAD()); e == nil && !j.IsEmpty() {
				aliases = ids(p.JID, p.LID, p.PhoneNumber, j)
			}
		}
		if w.Client.Store.LIDs != nil && p.PhoneNumber.IsEmpty() && p.JID.Server == types.HiddenUserServer {
			if j, e := w.Client.Store.LIDs.GetPNForLID(ctx, p.JID.ToNonAD()); e == nil && !j.IsEmpty() {
				aliases = ids(p.JID, p.LID, p.PhoneNumber, j)
			}
		}
		ps = append(ps, Participant{IDs: aliases, Primary: primary, Name: name, Admin: p.IsAdmin || p.IsSuperAdmin})
	}
	return ps, nil
}

// Start listens only to new, original text messages in the configured group.
// An event queue avoids running repository writes on WhatsApp's event handler.
func (w *WhatsApp) Start(ctx context.Context, h *Handler, private *PrivateHandler) uint32 {
	started := time.Now()
	q := make(chan Message, 128)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-q:
				commandCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
				if m.Private {
					if private != nil {
						private.Handle(commandCtx, m)
					}
				} else {
					h.Handle(commandCtx, m)
				}
				cancel()
			}
		}
	}()
	return w.Client.AddEventHandler(func(evt any) {
		switch e := evt.(type) {
		case *events.Message:
			if ctx.Err() != nil || e.Info.IsFromMe || e.Message == nil || e.IsEdit || e.SourceWebMsg != nil {
				return
			}
			chat := e.Info.Chat.ToNonAD()
			if e.Info.IsGroup {
				if chat != w.Group.ToNonAD() {
					return
				}
			} else if chat.Server != types.DefaultUserServer && chat.Server != types.HiddenUserServer {
				return
			}
			if e.Info.ID == "" || e.Info.Timestamp.IsZero() || e.Info.Timestamp.Before(started.Add(-30*time.Second)) || time.Since(e.Info.Timestamp) > 5*time.Minute {
				return
			}
			if e.Info.Edit != types.EditAttributeEmpty {
				return
			}
			text := e.Message.GetConversation()
			var mentions []string
			if ex := e.Message.GetExtendedTextMessage(); ex != nil {
				text = ex.GetText()
				for _, raw := range ex.GetContextInfo().GetMentionedJID() {
					j, err := types.ParseJID(raw)
					if err == nil && !j.IsEmpty() {
						mentions = append(mentions, j.ToNonAD().String())
					}
				}
			}
			cmd, _ := Command(text)
			if (e.Info.IsGroup && !Known(cmd)) || (!e.Info.IsGroup && !PrivateKnown(cmd)) {
				return
			}
			m := Message{Group: w.Group.ToNonAD().String(), Chat: chat.String(), Private: !e.Info.IsGroup, ID: string(e.Info.ID), Text: text, SenderIDs: ids(e.Info.Sender, e.Info.SenderAlt), Mentioned: mentions, PushName: e.Info.PushName}
			select {
			case q <- m:
			case <-ctx.Done():
			default:
				log.Printf("command queue full; command not processed")
			}
		case *events.Connected:
			log.Printf("WhatsApp connected")
		case *events.Disconnected:
			log.Printf("WhatsApp disconnected; pending announcements remain queued")
		case *events.LoggedOut:
			log.Printf("WhatsApp session logged out; manual re-pairing required")
		}
	})
}

func ParseGroup(s string) (types.JID, error) {
	j, err := types.ParseJID(s)
	if err != nil || j.Server != types.GroupServer || j.User == "" {
		return types.JID{}, fmt.Errorf("invalid group JID; use 'praeco groups'")
	}
	return j.ToNonAD(), nil
}
