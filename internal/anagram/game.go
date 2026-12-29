// Package anagram implements an independent, single-round word game.
package anagram

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	Portuguese = "pt"
	Latin      = "la"
	Duration   = 2 * time.Minute
)

//go:embed words.json
var bankJSON []byte

type Word struct {
	Word     string `json:"word"`
	Language string `json:"language"`
	Hint     string `json:"hint"`
}

// Normalize accepts lowercase/uppercase Portuguese and Latin words, ignoring
// accents (including decomposed accents), but never spaces or punctuation.
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		switch r {
		case 'á', 'à', 'â', 'ã', 'ä', 'ā':
			r = 'a'
		case 'é', 'è', 'ê', 'ë', 'ē':
			r = 'e'
		case 'í', 'ì', 'î', 'ï', 'ī':
			r = 'i'
		case 'ó', 'ò', 'ô', 'õ', 'ö', 'ō':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü', 'ū':
			r = 'u'
		case 'ç':
			r = 'c'
		case 'ȳ', 'ý', 'ÿ':
			r = 'y'
		}
		if r < 'a' || r > 'z' {
			return ""
		}
		b.WriteRune(r)
	}
	if b.Len() < 4 || b.Len() > 24 {
		return ""
	}
	return b.String()
}

func signature(s string) string {
	letters := []byte(s)
	sort.Slice(letters, func(i, j int) bool { return letters[i] < letters[j] })
	return string(letters)
}

func validate(words []Word) error {
	if len(words) == 0 {
		return fmt.Errorf("empty anagram bank")
	}
	seen := make(map[string]bool)
	for _, w := range words {
		n := Normalize(w.Word)
		if n == "" || strings.TrimSpace(w.Hint) == "" || (w.Language != Portuguese && w.Language != Latin) {
			return fmt.Errorf("invalid anagram entry: %q", w.Word)
		}
		if strings.Count(n, n[:1]) == len(n) {
			return fmt.Errorf("cannot scramble %q", w.Word)
		}
		key := w.Language + ":" + signature(n)
		if seen[key] {
			return fmt.Errorf("duplicate anagram signature: %q", w.Word)
		}
		seen[key] = true
	}
	return nil
}

func Load() ([]Word, error) {
	var words []Word
	if err := json.Unmarshal(bankJSON, &words); err != nil {
		return nil, err
	}
	if len(words) < 50 {
		return nil, fmt.Errorf("anagram bank must contain at least 50 words")
	}
	return words, validate(words)
}

func scramble(s string) string {
	letters := []byte(s)
	rand.Shuffle(len(letters), func(i, j int) { letters[i], letters[j] = letters[j], letters[i] })
	if string(letters) == s {
		for i := 1; i < len(letters); i++ {
			if letters[i] != letters[0] {
				letters[i], letters[0] = letters[0], letters[i]
				break
			}
		}
	}
	return strings.ToUpper(string(letters))
}

type Sender interface {
	Connected() bool
	NewID() string
	Send(context.Context, string, string) error
}

type round struct {
	word                 Word
	promptID, solutionID string
	owners               []string
	started, deadline    time.Time
	result               string
	sending              bool
	retryAt              time.Time
}

type Game struct {
	sender Sender
	words  []Word
	now    func() time.Time
	Logf   func(string, ...any)
	mu     sync.Mutex
	active *round
	used   map[int]uint64
	seq    uint64
}

func New(sender Sender, words []Word) (*Game, error) {
	if err := validate(words); err != nil {
		return nil, err
	}
	return &Game{sender: sender, words: append([]Word(nil), words...), now: time.Now, used: make(map[int]uint64)}, nil
}

// choose is called under the mutex. Least recently played words are chosen
// first, uniformly among ties, so each language exhausts all words before repeats.
func (g *Game) choose(language string) int {
	var candidates []int
	var oldest uint64
	for i, w := range g.words {
		if w.Language != language {
			continue
		}
		last := g.used[i]
		if len(candidates) == 0 || last < oldest {
			candidates = []int{i}
			oldest = last
		} else if last == oldest {
			candidates = append(candidates, i)
		}
	}
	if len(candidates) == 0 {
		return -1
	}
	return candidates[rand.IntN(len(candidates))]
}

func (g *Game) Start(ctx context.Context, language string, owners []string) string {
	g.Tick(ctx)
	g.mu.Lock()
	if r := g.active; r != nil {
		message := "⏳ Já existe um Anagramma em andamento. Aguarde o término da rodada."
		if !r.deadline.IsZero() && r.result == "" {
			remaining := r.deadline.Sub(g.now()).Round(time.Second)
			if remaining > 0 {
				message = fmt.Sprintf("⏳ Já existe um Anagramma em andamento. Restam %s.", remaining)
			}
		}
		g.mu.Unlock()
		return message
	}
	i := g.choose(language)
	if i < 0 {
		g.mu.Unlock()
		return "Idioma indisponível. Use !$anagramma pt ou !$anagramma latim."
	}
	w := g.words[i]
	r := &round{word: w, promptID: g.sender.NewID(), solutionID: g.sender.NewID(), owners: append([]string(nil), owners...), sending: true}
	g.active = r
	g.mu.Unlock()

	label := "Português"
	if language == Latin {
		label = "Latim"
	}
	prompt := fmt.Sprintf("📜 *CERTAMEN — ANAGRAMMA*\n\n*Idioma:* %s\n*Palavra:* %s\n*Dica:* %s\n\nDesembaralhe as letras e responda citando esta mensagem. O primeiro acerto vence!\n⏳ Tempo: 2 minutos.", label, strings.Join(strings.Split(scramble(Normalize(w.Word)), ""), " "), w.Hint)
	err := g.sender.Send(ctx, prompt, r.promptID)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil {
		g.active = nil
		return "Não foi possível enviar o Anagramma. Tente novamente mais tarde."
	}
	r.started = g.now()
	r.deadline = r.started.Add(Duration)
	r.sending = false
	g.seq++
	g.used[i] = g.seq
	return ""
}

func (g *Game) AcceptsReply(quote, text string) bool {
	if quote == "" || Normalize(text) == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active != nil && g.active.promptID == quote && g.active.result == ""
}

// Answer is silent for invalid guesses. Only the first correct quoted answer
// can set the result, even when concurrent replies arrive.
func (g *Game) Answer(ctx context.Context, quote, text, name string, received time.Time) bool {
	n := Normalize(text)
	g.mu.Lock()
	r := g.active
	if r == nil || r.promptID != quote || r.started.IsZero() || r.result != "" || n == "" || n != Normalize(r.word.Word) {
		g.mu.Unlock()
		return false
	}
	if received.IsZero() {
		received = g.now()
	}
	if !received.Before(r.deadline) || !g.now().Before(r.deadline) {
		g.mu.Unlock()
		return false
	}
	elapsed := received.Sub(r.started)
	if elapsed < 0 {
		elapsed = 0
	}
	if strings.TrimSpace(name) == "" {
		name = "Membro"
	}
	r.result = fmt.Sprintf("🏆 *ANAGRAMMA — VICTORIA*\n\n*Vencedor:* %s\n*Palavra:* %s\n*Tempo:* %.1fs\n\nParabéns!", name, r.word.Word, elapsed.Seconds())
	g.mu.Unlock()
	g.Tick(ctx)
	return true
}

func (g *Game) Solve(ctx context.Context, ids []string, privileged bool) string {
	g.mu.Lock()
	r := g.active
	if r == nil {
		g.mu.Unlock()
		return "Não há um Anagramma em andamento."
	}
	for _, id := range ids {
		for _, owner := range r.owners {
			if id != "" && id == owner {
				privileged = true
			}
		}
	}
	if !privileged {
		g.mu.Unlock()
		return "🔒 Somente quem iniciou o Anagramma, um administrador ou o Monarca pode revelar a solução."
	}
	if r.started.IsZero() || r.result != "" {
		g.mu.Unlock()
		return "⏳ Aguarde o envio da mensagem da rodada."
	}
	if g.now().Before(r.deadline) {
		r.result = fmt.Sprintf("📜 *ANAGRAMMA — SOLUTIO*\n\nA palavra era: *%s*.", r.word.Word)
	}
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

// Tick expires rounds and retries failed result deliveries using the same
// message ID. Never hold the game mutex during a queued WhatsApp send.
func (g *Game) Tick(ctx context.Context) {
	g.mu.Lock()
	r := g.active
	now := g.now()
	if r == nil || r.started.IsZero() {
		g.mu.Unlock()
		return
	}
	if r.result == "" && !now.Before(r.deadline) {
		r.result = fmt.Sprintf("⌛ *ANAGRAMMA — TEMPUS EXPLETUM*\n\nO tempo acabou! A palavra era: *%s*.", r.word.Word)
	}
	if r.result == "" || r.sending || now.Before(r.retryAt) {
		g.mu.Unlock()
		return
	}
	r.sending = true
	message := r.result
	g.mu.Unlock()

	var err error
	if g.sender.Connected() {
		err = g.sender.Send(ctx, message, r.solutionID)
	} else {
		err = fmt.Errorf("WhatsApp unavailable")
	}
	g.mu.Lock()
	if err == nil {
		g.active = nil
	} else {
		r.sending = false
		r.retryAt = g.now().Add(15 * time.Second)
	}
	g.mu.Unlock()
	if err != nil && g.Logf != nil {
		g.Logf("anagram result delivery deferred: %v", err)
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
