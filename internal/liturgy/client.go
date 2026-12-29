package liturgy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/scripture"
)

const BaseURL = "https://liturgia.up.railway.app/v3/"
const OfficialURL = "https://liturgiadiaria.edicoescnbb.com.br/app/user/user/UserView.php"

var ErrUnavailable = errors.New("daily liturgy unavailable")

type Option struct {
	Reference string `json:"referencia"`
}
type Reading struct {
	Order   int      `json:"ordem"`
	Kind    string   `json:"tipo"`
	Label   string   `json:"rotulo"`
	Options []Option `json:"opcoes"`
}
type Celebration struct {
	Name      string    `json:"liturgia"`
	Color     string    `json:"cor"`
	Principal bool      `json:"principal"`
	Readings  []Reading `json:"leituras"`
}
type Day struct {
	Date         string        `json:"data"`
	Celebrations []Celebration `json:"celebracoes"`
}
type Client struct {
	base    string
	http    *http.Client
	mu      sync.Mutex
	date    string
	cached  Day
	expires time.Time
	err     error
}

func NewClient() *Client {
	return &Client{base: BaseURL, http: &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 2 || req.URL.Scheme != "https" || req.URL.Host != "liturgia.up.railway.app" {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}}
}

func (c *Client) Fetch(ctx context.Context, date time.Time) (Day, error) {
	key := date.Format("02/01/2006")
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.date == key && time.Now().Before(c.expires) {
		return c.cached, c.err
	}
	day, err := c.fetch(ctx, date)
	c.date, c.cached, c.err = key, day, err
	ttl := time.Hour
	if err != nil {
		ttl = time.Minute
	}
	c.expires = time.Now().Add(ttl)
	return day, err
}

func (c *Client) fetch(ctx context.Context, date time.Time) (Day, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+date.Format("02-01-2006"), nil)
	if err != nil {
		return Day{}, ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Praeco/Liturgia (institutional study bot)")
	resp, err := c.http.Do(req)
	if err != nil {
		return Day{}, ErrUnavailable
	}
	defer resp.Body.Close()
	const maxBody = 1 << 20
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxBody {
		return Day{}, ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return Day{}, ErrUnavailable
	}
	var day Day
	if json.Unmarshal(raw, &day) != nil || day.Date != date.Format("02/01/2006") || len(day.Celebrations) == 0 || len(day.Celebrations) > 20 {
		return Day{}, ErrUnavailable
	}
	if _, err := principal(day); err != nil {
		return Day{}, err
	}
	return day, nil
}

func plain(s string, max int) string {
	s = ledger.Clean(s, max)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune("*_~`@<>", r) {
			return -1
		}
		return r
	}, s)
}

func principal(day Day) (Celebration, error) {
	var result Celebration
	n := 0
	for _, c := range day.Celebrations {
		if c.Principal {
			result = c
			n++
		}
	}
	if n == 0 && len(day.Celebrations) == 1 {
		result = day.Celebrations[0]
		n = 1
	}
	if n != 1 || plain(result.Name, 160) == "" || plain(result.Color, 40) == "" || len(result.Readings) == 0 || len(result.Readings) > 30 {
		return Celebration{}, ErrUnavailable
	}
	return result, nil
}

type Fetcher interface {
	Fetch(context.Context, time.Time) (Day, error)
}
type Bible interface {
	Fetch(context.Context, scripture.Reference) ([]scripture.Verse, error)
}
type Service struct {
	Source Fetcher
	Bible  Bible
}

// Only complete, contiguous Gospel references are eligible for the historic
// Bible edition. Never approximate partial verses or non-contiguous passages.
var gospelPattern = regexp.MustCompile(`(?i)^(Mt|Mc|Lc|Jo)\s+(\d{1,2})\s*[, :]\s*(\d{1,3})(?:\s*[-–]\s*(\d{1,3}))?$`)

func (s *Service) gospel(ctx context.Context, ref string) string {
	if s.Bible == nil {
		return ""
	}
	m := gospelPattern.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return ""
	}
	book, ok := scripture.Lookup(m[1])
	if !ok {
		return ""
	}
	ch, _ := strconv.Atoi(m[2])
	first, _ := strconv.Atoi(m[3])
	last := first
	if m[4] != "" {
		last, _ = strconv.Atoi(m[4])
	}
	if ch < 1 || ch > book.Chapters || first < 1 || last < first || last-first > 79 {
		return ""
	}
	var out []string
	for start := first; start <= last; start += 10 {
		end := min(start+9, last)
		vs, err := s.Bible.Fetch(ctx, scripture.Reference{Book: book, Chapter: ch, First: start, Last: end})
		if err != nil || len(vs) != end-start+1 {
			return ""
		}
		for i, v := range vs {
			text := strings.TrimSpace(v.Text)
			if v.Number != start+i || text == "" {
				return ""
			}
			out = append(out, text)
		}
	}
	body := strings.Join(out, " ")
	if utf8.RuneCountInString(body) > 2200 {
		return ""
	}
	return body
}

// The source supplies lectionary references. We do not republish its modern
// translation, prayers or refrains. The optional Gospel comes from the
// independently sourced historical Bible and is explicitly labeled.
func (s *Service) Message(ctx context.Context, date time.Time) (string, error) {
	if s == nil || s.Source == nil {
		return "", ErrUnavailable
	}
	day, err := s.Source.Fetch(ctx, date)
	if err != nil || day.Date != date.Format("02/01/2006") {
		return "", ErrUnavailable
	}
	c, err := principal(day)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "✠ *LITURGIA DIURNA*\n_%s_\n\n*%s*\nCor litúrgica: %s\n\n📖 *Leituras do dia*\n", day.Date, plain(c.Name, 160), plain(c.Color, 40))
	readings := append([]Reading(nil), c.Readings...)
	sort.SliceStable(readings, func(i, j int) bool { return readings[i].Order < readings[j].Order })
	gospelRef := ""
	count := 0
	for _, r := range readings {
		label := plain(r.Label, 60)
		if label == "" || len(r.Options) > 12 {
			continue
		}
		var refs []string
		for _, o := range r.Options {
			if ref := plain(o.Reference, 100); ref != "" {
				refs = append(refs, ref)
			}
		}
		if len(refs) == 0 {
			continue
		}
		fmt.Fprintf(&out, "• *%s:* %s\n", label, strings.Join(refs, " ou "))
		if r.Kind == "evangelho" && len(refs) == 1 {
			gospelRef = refs[0]
		}
		count++
	}
	if count == 0 || utf8.RuneCountInString(out.String()) > 2100 {
		return "", ErrUnavailable
	}
	if len(day.Celebrations) > 1 {
		out.WriteString("\n_Celebração principal; há outras opções litúrgicas nesta data._\n")
	}
	if gospelRef != "" {
		if gospel := s.gospel(ctx, gospelRef); gospel != "" && utf8.RuneCountInString(out.String()+gospel) < 3400 {
			fmt.Fprintf(&out, "\n✠ *Evangelho — %s*\n%s\n\n_Tradução histórica de Pe. Antônio Pereira de Figueiredo (Vulgata), via Emendatio; não é a tradução litúrgica oficial._\n", gospelRef, gospel)
		}
	}
	out.WriteString("\nLiturgia completa (Edições CNBB): " + OfficialURL + "\nReferências: Liturgia Diária — Dancrf.")
	return strings.TrimSpace(out.String()), nil
}
