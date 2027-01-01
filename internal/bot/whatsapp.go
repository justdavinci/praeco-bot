package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	"github.com/justdavinci/praeco-bot/internal/safety"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type WhatsApp struct {
	Client      *whatsmeow.Client
	Group       types.JID
	Guard       *safety.Guard
	Queue       *safety.Queue
	Typing      bool
	TypingMin   time.Duration
	typingSince map[string]time.Time
	typingMu    sync.Mutex
	typingCount map[string]int
}

func (w *WhatsApp) transportConnected() bool { return w.Client.IsConnected() && w.Client.IsLoggedIn() }
func (w *WhatsApp) Connected() bool {
	if !w.transportConnected() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return w.Guard.Check(ctx, false) == nil
}
func (w *WhatsApp) Admit(ctx context.Context, m Message, p Participant) bool {
	ok, e := w.Guard.Admit(ctx, m.Chat, m.ID, p.IDs, false, time.Now())
	if e != nil {
		log.Printf("command admission failed: %v", e)
	}
	return ok
}

// Quiz answers are silent and deduplicated by the quiz store; they do not
// consume the command cooldown, but must respect normal safety suspension.
func (w *WhatsApp) AdmitAnswer(ctx context.Context) bool {
	return w.Guard.Check(ctx, false) == nil
}

// BeginTyping exposes processing presence to command handlers. The queued
// delivery reuses its timestamp rather than waiting a second full interval.
func (w *WhatsApp) BeginTyping(ctx context.Context, chat string) func() {
	done, _ := w.beginTyping(ctx, chat, false)
	return done
}
func (w *WhatsApp) beginTyping(ctx context.Context, chat string, control bool) (func(), time.Time) {
	noop := func() {}
	if !w.Typing || !w.transportConnected() || w.Guard.Check(ctx, control) != nil {
		return noop, time.Time{}
	}
	jid, e := types.ParseJID(chat)
	if e != nil {
		return noop, time.Time{}
	}
	w.typingMu.Lock()
	if w.typingCount == nil {
		w.typingCount = map[string]int{}
	}
	if w.typingSince == nil {
		w.typingSince = map[string]time.Time{}
	}
	// Every individual message gets an indicator; sending a previous message
	// clears its presence even when the same command has more replies to send.
	if w.typingSince[chat].IsZero() {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		e = w.Client.SendChatPresence(c, jid, types.ChatPresenceComposing, types.ChatPresenceMediaText)
		cancel()
		if e != nil {
			w.typingMu.Unlock()
			w.restriction(e)
			return noop, time.Time{}
		}
		w.typingSince[chat] = time.Now()
	}
	since := w.typingSince[chat]
	w.typingCount[chat]++
	w.typingMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.typingMu.Lock()
			defer w.typingMu.Unlock()
			w.typingCount[chat]--
			if w.typingCount[chat] == 0 {
				delete(w.typingCount, chat)
				w.clearTypingLocked(chat, jid)
			}
		})
	}, since
}

// Clear real composing presence after delivery or cancellation; the next
// delivery to this chat will start a new indicator.
func (w *WhatsApp) clearTyping(chat types.JID) {
	w.typingMu.Lock()
	defer w.typingMu.Unlock()
	w.clearTypingLocked(chat.String(), chat)
}
func (w *WhatsApp) clearTypingLocked(key string, jid types.JID) {
	if w.typingSince[key].IsZero() {
		return
	}
	delete(w.typingSince, key)
	if w.transportConnected() {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if e := w.Client.SendChatPresence(c, jid, types.ChatPresencePaused, types.ChatPresenceMediaText); e != nil {
			w.restriction(e)
		}
	}
}
func (w *WhatsApp) restriction(e error) bool {
	restricted := errors.Is(e, whatsmeow.ErrIQRateOverLimit) || errors.Is(e, whatsmeow.ErrAppStateRateLimited) || errors.Is(e, whatsmeow.ErrIQForbidden) || errors.Is(e, whatsmeow.ErrNotLoggedIn) || errors.Is(e, whatsmeow.ErrNoPermissionInGroup)
	if restricted {
		w.hold("WhatsApp rejected or restricted operation")
	}
	return restricted
}
func (w *WhatsApp) hold(reason string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if e := w.Guard.Hold(ctx, reason); e != nil {
		log.Printf("failed to persist WhatsApp safety block: %v", e)
	}
	log.Printf("WhatsApp safety block: %s; stop service and review account in official app", reason)
	// Disconnect outside the event callback and do not automatically re-pair.
	go w.Client.Disconnect()
}
func (w *WhatsApp) NewID() string { return string(w.Client.GenerateMessageID()) }
func (w *WhatsApp) Send(ctx context.Context, text, id string) error {
	return w.send(ctx, w.Group, text, id, nil)
}
// SendTimed reports the acknowledgement time, before SQLite delivery
// bookkeeping and composing-presence cleanup. A buffered notification is
// safe even if the originating context expires while the queue is working.
func (w *WhatsApp) SendTimed(ctx context.Context,text,id string) (time.Time,error) {
	ack:=make(chan time.Time,1)
	err:=w.enqueueDelivery(ctx,w.Group,id,false,func(c context.Context) error {
		err:=w.sendDirect(c,w.Group,text,id,nil)
		if err==nil {ack<-time.Now()}
		return err
	})
	select {
	case sentAt:=<-ack: return sentAt,err
	default: return time.Time{},err
	}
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
	return w.enqueue(ctx, chat, text, id, mentions, false)
}
func (w *WhatsApp) enqueue(ctx context.Context, chat types.JID, text, id string, mentions []string, control bool) error {
	return w.enqueueDelivery(ctx, chat, id, control, func(c context.Context) error {
		return w.sendDirect(c, chat, text, id, mentions)
	})
}
func (w *WhatsApp) enqueueDelivery(ctx context.Context, chat types.JID, id string, control bool, send func(context.Context) error) error {
	return w.Queue.Send(safety.Job{
		Context: ctx, Chat: chat.String(), ID: id, Control: control, Restriction: w.restriction,
		Prepare: func(c context.Context) (time.Time, func()) {
			done, since := w.beginTyping(c, chat.String(), control)
			now := time.Now()
			ready := now.Add(remainingTypingDelay(since, now, w.TypingMin))
			return ready, func() {
				if !since.IsZero() {
					w.clearTyping(chat)
				}
				done()
			}
		},
		Send: func(c context.Context) error {
			if e := w.Guard.Check(c, control); e != nil {
				return e
			}
			return send(c)
		},
	})
}
func (w *WhatsApp) sendDirect(ctx context.Context, chat types.JID, text, id string, mentions []string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if !w.transportConnected() {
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
	if !w.transportConnected() {
		return nil, errors.New("WhatsApp not connected")
	}
	group, err := w.Client.GetGroupInfo(ctx, w.Group)
	if err != nil {
		w.restriction(err)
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

// Start listens to new, original text commands and explicit portrait uploads.
// An event queue avoids running repository writes on WhatsApp's event handler.
func (w *WhatsApp) Start(ctx context.Context, h *Handler, private *PrivateHandler, certamen ...*Handler) uint32 {
	handlers := map[string]*Handler{h.Group: h}
	for _, extra := range certamen {
		if extra != nil {
			handlers[extra.Group] = extra
		}
	}
	started := time.Now()
	q := make(chan Message, 128)
	controls := make(chan Message, 16)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-controls:
				c, cancel := context.WithTimeout(ctx, 30*time.Second)
				cmd, _ := Command(m.Text)
				w.control(c, h, m, cmd)
				cancel()
			}
		}
	}()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-q:
				commandCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
				if w.Guard.Check(commandCtx, false) != nil {
					// No mutation or response while suspended.
				} else if m.Private {
					if private != nil {
						private.Handle(commandCtx, m)
					}
				} else {
					if handler := handlers[m.Group]; handler != nil {
						handler.Handle(commandCtx, m)
					}
				}
				if m.calculusDone != nil {
					m.calculusDone()
				}
				cancel()
			}
		}
	}()
	return w.Client.AddEventHandler(func(evt any) {
		switch e := evt.(type) {
		case *events.Message:
			receivedAt := time.Now()
			if ctx.Err() != nil || e.Info.IsFromMe || e.Message == nil || e.IsEdit || e.SourceWebMsg != nil {
				return
			}
			chat := e.Info.Chat.ToNonAD()
			if e.Info.IsGroup {
				if handlers[chat.String()] == nil {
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
			var quoteID string
			if ex := e.Message.GetExtendedTextMessage(); ex != nil {
				text = ex.GetText()
				info := ex.GetContextInfo()
				if e.Info.IsGroup && info.GetStanzaID() != "" {
					// WhatsApp reply metadata, never a pasted message ID or plain mention.
					if remote := info.GetRemoteJID(); remote == "" || remote == chat.String() {
						quoteID = info.GetStanzaID()
					}
				}
				for _, raw := range info.GetMentionedJID() {
					j, err := types.ParseJID(raw)
					if err == nil && !j.IsEmpty() {
						mentions = append(mentions, j.ToNonAD().String())
					}
				}
			}
			caption, portrait := portraitMediaFromEvent(e)
			if portrait != nil {
				text = caption
				quoteID, mentions = "", nil
			}
			senderIDs := ids(e.Info.Sender, e.Info.SenderAlt)
			var duelRound string
			if !e.Info.IsGroup && portrait == nil && private != nil && private.Duellum != nil {
				if code, letter, ok := duelAnswerInput(text); ok {
					duelRound = private.Duellum.BindAnswer(code, letter, senderIDs, string(e.Info.ID), e.Info.Timestamp)
					if duelRound == "" { return }
				}
			}
			cmd, _ := Command(text)
			answer := e.Info.IsGroup && quoteID != "" && provocation.Letter(text) != ""
			var calculusDone func()
			if handler := handlers[chat.String()]; e.Info.IsGroup && handler != nil {
				calculusDone = handler.reserveCalculusReply(quoteID, text, receivedAt)
				if calculusDone==nil {calculusDone=handler.reserveAenigmaReply(quoteID,text,receivedAt)}
				if calculusDone != nil || handler.acceptsAnagramReply(quoteID, text) || handler.acceptsFabulaReply(quoteID, text) {
					answer = true
				}
			}
			if (e.Info.IsGroup && !Known(cmd) && !answer) || (!e.Info.IsGroup && duelRound == "" && !PrivateKnown(cmd) && !controlKnown(cmd)) {
				return
			}
			m := Message{Group: chat.String(), Chat: chat.String(), Private: !e.Info.IsGroup, ID: string(e.Info.ID), Text: text, QuoteID: quoteID, DuelRound: duelRound, ReceivedAt: receivedAt, calculusDone: calculusDone, SenderIDs: senderIDs, Mentioned: mentions, PushName: e.Info.PushName, PortraitUpload: portrait}
			if m.Private {
				m.Group = w.Group.ToNonAD().String()
			}
			target := q
			if m.Private && controlKnown(cmd) {
				target = controls
			}
			select {
			case target <- m:
			case <-ctx.Done():
				if calculusDone != nil {
					calculusDone()
				}
			default:
				if calculusDone != nil {
					calculusDone()
				}
				log.Printf("command queue full; command not processed")
			}
		case *events.Connected:
			log.Printf("WhatsApp connected")
		case *events.Disconnected:
			log.Printf("WhatsApp disconnected; pending announcements remain queued")
		case events.PermanentDisconnect:
			w.hold(fmt.Sprintf("WhatsApp permanent disconnect (%T)", e))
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
