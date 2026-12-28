package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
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

func (w *WhatsApp) Connected() bool                                 { return w.Client.IsConnected() && w.Client.IsLoggedIn() }
func (w *WhatsApp) NewID() string                                   { return string(w.Client.GenerateMessageID()) }
func (w *WhatsApp) Send(ctx context.Context, text, id string) error { return w.send(ctx, text, id, "") }
func (w *WhatsApp) Reply(ctx context.Context, text, mention string) error {
	return w.send(ctx, text, w.NewID(), mention)
}

func (w *WhatsApp) send(ctx context.Context, text, id, mention string) error {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !w.Connected() {
		return errors.New("WhatsApp not connected")
	}
	msg := &waE2E.Message{Conversation: proto.String(text)}
	if mention != "" {
		jid, err := types.ParseJID(mention)
		if err != nil {
			return err
		}
		// Mention separately, so an unavailable contact display name does
		// not prevent identifying the warned member inside the group.
		text += "\n\nMembro mencionado: @" + jid.User
		msg = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:        proto.String(text),
			ContextInfo: &waE2E.ContextInfo{MentionedJID: []string{jid.ToNonAD().String()}},
		}}
	}
	_, err := w.Client.SendMessage(ctx, w.Group, msg, whatsmeow.SendRequestExtra{ID: types.MessageID(id), Timeout: 35 * time.Second, CheckPermissions: true})
	return err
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
		ps = append(ps, Participant{IDs: ids(p.JID, p.LID, p.PhoneNumber), Primary: primary, Name: name, Admin: p.IsAdmin || p.IsSuperAdmin})
	}
	return ps, nil
}

// Start listens only to new, original text messages in the configured group.
// An event queue avoids running repository writes on WhatsApp's event handler.
func (w *WhatsApp) Start(ctx context.Context, h *Handler) uint32 {
	started := time.Now()
	q := make(chan Message, 128)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-q:
				commandCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
				h.Handle(commandCtx, m)
				cancel()
			}
		}
	}()
	return w.Client.AddEventHandler(func(evt any) {
		switch e := evt.(type) {
		case *events.Message:
			if ctx.Err() != nil || e.Info.IsFromMe || !e.Info.IsGroup || e.Info.Chat.ToNonAD() != w.Group.ToNonAD() || e.Message == nil || e.IsEdit || e.SourceWebMsg != nil {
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
			if !Known(cmd) {
				return
			}
			m := Message{Group: w.Group.ToNonAD().String(), ID: string(e.Info.ID), Text: text, SenderIDs: ids(e.Info.Sender, e.Info.SenderAlt), Mentioned: mentions, PushName: e.Info.PushName}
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
