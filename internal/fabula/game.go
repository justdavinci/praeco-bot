// Package fabula runs a voluntary, turn-based collaborative story.
package fabula

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	LobbyTime    = 90 * time.Second
	TurnTime     = time.Minute
	MaxPlayers   = 8
	MinPlayers   = 2
	Circuits     = 2
	MaxSentence  = 200
	retryDelay   = 15 * time.Second
)

type Sender interface {
	Connected() bool
	NewID() string
	Send(context.Context, string, string) error
}

type Player struct {
	IDs  []string
	Name string
}

type part struct{ author, text string }
type outgoing struct{ id, text string }

type phase uint8

const (
	lobby phase = iota
	playing
	finished
)

type round struct {
	genre    string
	players  []Player
	parts    []part
	phase    phase
	turn     int
	promptID string
	deadline time.Time
	outbox   []outgoing
	sending  bool
	retryAt  time.Time
}

type Game struct {
	sender Sender
	now    func() time.Time
	Logf   func(string, ...any)
	mu     sync.Mutex
	active *round
	used   map[string]int // most recent opening, per genre
}

func New(sender Sender) *Game {
	return &Game{sender: sender, now: time.Now, used: make(map[string]int)}
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) || strings.ContainsRune("*_~`", r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 40 {
		s = string(r[:40])
	}
	if s == "" {
		s = "Membro"
	}
	return s
}

func copyPlayer(p Player) Player {
	return Player{IDs: append([]string(nil), p.IDs...), Name: cleanName(p.Name)}
}

func same(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x != "" && x == y {
				return true
			}
		}
	}
	return false
}

func validPlayer(p Player) bool {
	for _, id := range p.IDs {
		if id != "" {
			return true
		}
	}
	return false
}

func sentence(s string) string {
	if !utf8.ValidString(s) {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	n := utf8.RuneCountInString(s)
	if n < 3 || n > MaxSentence || strings.HasPrefix(s, "!$") {
		return ""
	}
	return s
}

func (g *Game) enqueue(r *round, text string) string {
	id := g.sender.NewID()
	r.outbox = append(r.outbox, outgoing{id: id, text: text})
	return id
}

func (g *Game) Start(ctx context.Context, genre string, p Player) string {
	if !validPlayer(p) {
		return "Identidade indisponível."
	}
	if genre == "" {
		genre = genres[rand.IntN(len(genres))]
	}
	if len(openings[genre]) == 0 {
		return "Estilo inválido. Use !$fabula ajuda."
	}
	g.mu.Lock()
	if g.active != nil {
		g.mu.Unlock()
		return "📖 Já existe uma Fabula em andamento. Use !$fabula status."
	}
	choices := openings[genre]
	i := rand.IntN(len(choices))
	if prev, ok := g.used[genre]; ok && i == prev {
		i = (i + 1 + rand.IntN(len(choices)-1)) % len(choices)
	}
	g.used[genre] = i
	r := &round{genre: genre, players: []Player{copyPlayer(p)}, parts: []part{{"Praeco", choices[i]}}, phase: lobby}
	g.active = r
	g.enqueue(r, fmt.Sprintf("📖 *CERTAMEN — FABULA*\n\n*Estilo:* %s\n\n_%s_\n\n%s abriu uma história coletiva!\n\nEntre com *!$fabula iungere* (de 2 a %d pessoas). As inscrições duram 90 segundos. O organizador também pode iniciar com !$fabula incipere.\n\nCada participante acrescentará uma frase por turno, em duas voltas.", label(genre), choices[i], r.players[0].Name, MaxPlayers))
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

func (g *Game) Join(p Player) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.active
	if r == nil {
		return "Não há uma Fabula aberta. Use !$fabula."
	}
	if r.phase != lobby || r.deadline.IsZero() || !g.now().Before(r.deadline) {
		return "As inscrições não estão abertas."
	}
	if !validPlayer(p) {
		return "Identidade indisponível."
	}
	for _, member := range r.players {
		if same(member.IDs, p.IDs) {
			return "Você já está inscrito na Fabula."
		}
	}
	if len(r.players) >= MaxPlayers {
		return "A Fabula atingiu o limite de participantes."
	}
	p = copyPlayer(p)
	r.players = append(r.players, p)
	return fmt.Sprintf("✒️ %s entrou na Fabula! Lugar %d/%d na ordem de escrita.", p.Name, len(r.players), MaxPlayers)
}

func (g *Game) owner(r *round, ids []string, privileged bool) bool {
	return privileged || same(r.players[0].IDs, ids)
}

func (g *Game) Begin(ctx context.Context, ids []string, privileged bool) string {
	g.mu.Lock()
	r := g.active
	switch {
	case r == nil:
		g.mu.Unlock()
		return "Não há uma Fabula em andamento."
	case !g.owner(r, ids, privileged):
		g.mu.Unlock()
		return "🔒 Somente o organizador, um administrador ou o Monarca pode iniciar a história."
	case r.phase != lobby || len(r.outbox) != 0:
		g.mu.Unlock()
		return "Aguarde a abertura das inscrições ou o próximo turno."
	case len(r.players) < MinPlayers:
		g.mu.Unlock()
		return "São necessários pelo menos dois participantes."
	}
	g.startTurns(r)
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

// startTurns and nextTurn run under the mutex. A fresh turn timer starts
// only after the corresponding WhatsApp message has actually been sent.
func (g *Game) startTurns(r *round) {
	r.phase = playing
	r.turn = 0
	g.nextTurn(r, "")
}

func (g *Game) nextTurn(r *round, notice string) {
	r.deadline = time.Time{}
	if r.turn >= len(r.players)*Circuits {
		g.finish(r, notice)
		return
	}
	p := r.players[r.turn%len(r.players)]
	last := r.parts[len(r.parts)-1]
	text := fmt.Sprintf("✒️ *FABULA — TURNO %d/%d*\n\n%s*Último trecho (%s):*\n%s\n\n*Vez de:* %s\nResponda citando esta mensagem com uma frase de até %d caracteres. Você tem 60 segundos. Para passar a vez: !$fabula omittere.", r.turn+1, len(r.players)*Circuits, notice, last.author, last.text, p.Name, MaxSentence)
	r.promptID = g.enqueue(r, text)
}

func (g *Game) finish(r *round, notice string) {
	r.phase = finished
	r.deadline = time.Time{}
	r.promptID = ""
	if len(r.parts) == 1 {
		g.enqueue(r, "📜 *FABULA — FINIS*\n\n"+notice+"A história foi encerrada sem contribuições.")
		return
	}
	// Split only between contributions; retain each author's attribution.
	const limit = 2600
	var pages []string
	body := notice
	for _, p := range r.parts {
		line := fmt.Sprintf("*%s:* %s\n\n", p.author, p.text)
		if utf8.RuneCountInString(body)+utf8.RuneCountInString(line) > limit && body != "" {
			pages = append(pages, strings.TrimSpace(body))
			body = ""
		}
		body += line
	}
	if body != "" {
		pages = append(pages, strings.TrimSpace(body))
	}
	for i, page := range pages {
		g.enqueue(r, fmt.Sprintf("📜 *FABULA — FINIS*\n*História coletiva · %s · Parte %d/%d*\n\n%s", label(r.genre), i+1, len(pages), page))
	}
}

func (g *Game) AcceptsReply(quote, text string) bool {
	if quote == "" || sentence(text) == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.active
	return r != nil && r.phase == playing && r.promptID == quote
}

func (g *Game) Contribute(ctx context.Context, quote, text string, ids []string, received time.Time) bool {
	text = sentence(text)
	g.mu.Lock()
	r := g.active
	if text == "" || r == nil || r.phase != playing || r.promptID != quote || r.deadline.IsZero() || !same(r.players[r.turn%len(r.players)].IDs, ids) {
		g.mu.Unlock()
		return false
	}
	now := g.now()
	if received.IsZero() {
		received = now
	}
	if !received.Before(r.deadline) || !now.Before(r.deadline) {
		g.mu.Unlock()
		return false
	}
	r.parts = append(r.parts, part{r.players[r.turn%len(r.players)].Name, text})
	r.turn++
	g.nextTurn(r, "")
	g.mu.Unlock()
	g.Tick(ctx)
	return true
}

func (g *Game) Skip(ctx context.Context, ids []string, privileged bool) string {
	g.mu.Lock()
	r := g.active
	if r == nil || r.phase != playing || r.deadline.IsZero() {
		g.mu.Unlock()
		return "Não há um turno disponível."
	}
	p := r.players[r.turn%len(r.players)]
	if !same(p.IDs, ids) && !g.owner(r, ids, privileged) {
		g.mu.Unlock()
		return "🔒 Somente o participante da vez, o organizador, um administrador ou o Monarca pode passar este turno."
	}
	r.turn++
	g.nextTurn(r, fmt.Sprintf("%s passou a vez.\n\n", p.Name))
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

func (g *Game) End(ctx context.Context, ids []string, privileged bool) string {
	g.mu.Lock()
	r := g.active
	if r == nil {
		g.mu.Unlock()
		return "Não há uma Fabula em andamento."
	}
	if !g.owner(r, ids, privileged) {
		g.mu.Unlock()
		return "🔒 Somente o organizador, um administrador ou o Monarca pode encerrar a história."
	}
	if r.phase == finished || len(r.outbox) != 0 {
		g.mu.Unlock()
		return "⏳ Aguarde o envio da mensagem atual."
	}
	g.finish(r, "Encerrada pelo organizador ou pela administração.\n\n")
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

func (g *Game) Status() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.active
	if r == nil {
		return "Não há uma Fabula em andamento. Use !$fabula."
	}
	var names []string
	for _, p := range r.players {
		names = append(names, p.Name)
	}
	message := fmt.Sprintf("📖 *FABULA — STATUS*\n*Estilo:* %s\n*Ordem:* %s", label(r.genre), strings.Join(names, " → "))
	switch r.phase {
	case lobby:
		message += fmt.Sprintf("\n*Inscritos:* %d/%d\nEntre com !$fabula iungere.", len(r.players), MaxPlayers)
	case playing:
		message += fmt.Sprintf("\n*Turno:* %d/%d\n*Vez de:* %s", r.turn+1, len(r.players)*Circuits, r.players[r.turn%len(r.players)].Name)
	case finished:
		return message + "\nEncerrada; aguardando a publicação da história."
	}
	if r.deadline.IsZero() {
		return message + "\nAguardando envio."
	}
	remaining := r.deadline.Sub(g.now()).Round(time.Second)
	if remaining < 0 {
		remaining = 0
	}
	return message + fmt.Sprintf("\n*Tempo restante:* %s", remaining)
}

// Tick advances expired rounds and delivers the outbox through the shared
// WhatsApp queue. The mutex is never held during a send. The same message ID
// is retained after failure, and no player's timer runs during delivery.
func (g *Game) Tick(ctx context.Context) {
	for ctx.Err() == nil {
		g.mu.Lock()
		r := g.active
		now := g.now()
		if r == nil || r.sending {
			g.mu.Unlock()
			return
		}
		if len(r.outbox) == 0 && !r.deadline.IsZero() && !now.Before(r.deadline) {
			switch r.phase {
			case lobby:
				if len(r.players) < MinPlayers {
					g.finish(r, "Inscrições encerradas: eram necessários pelo menos dois participantes.\n\n")
				} else {
					g.startTurns(r)
				}
			case playing:
				p := r.players[r.turn%len(r.players)]
				r.turn++
				g.nextTurn(r, fmt.Sprintf("O tempo de %s terminou.\n\n", p.Name))
			}
		}
		if len(r.outbox) == 0 || now.Before(r.retryAt) {
			g.mu.Unlock()
			return
		}
		item := r.outbox[0]
		r.sending = true
		g.mu.Unlock()

		var err error
		if g.sender.Connected() {
			err = g.sender.Send(ctx, item.text, item.id)
		} else {
			err = fmt.Errorf("WhatsApp unavailable")
		}
		g.mu.Lock()
		r.sending = false
		if err != nil {
			r.retryAt = g.now().Add(retryDelay)
			g.mu.Unlock()
			if g.Logf != nil {
				g.Logf("fabula message delivery deferred: %v", err)
			}
			return
		}
		r.outbox = r.outbox[1:]
		r.retryAt = time.Time{}
		if len(r.outbox) == 0 {
			switch r.phase {
			case lobby:
				r.deadline = g.now().Add(LobbyTime)
			case playing:
				r.deadline = g.now().Add(TurnTime)
			case finished:
				g.active = nil
			}
			g.mu.Unlock()
			return
		}
		g.mu.Unlock()
	}
}

func (g *Game) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tickCtx, cancel := context.WithTimeout(ctx, time.Minute)
			g.Tick(tickCtx)
			cancel()
		}
	}
}
