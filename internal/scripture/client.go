package scripture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const BaseURL = "https://emendatio.reverdin.eu/api/v1/bibles/pt-figueiredo-1791"
const Edition = "pt-figueiredo-1791"

var (
	ErrReference   = errors.New("invalid Scripture reference")
	ErrNotFound    = errors.New("Scripture passage not found")
	ErrUnavailable = errors.New("Scripture provider unavailable")
	ErrMerged      = errors.New("verse text is combined with the preceding verse in this edition")
)

type Reference struct {
	Book                 Book
	Chapter, First, Last int
}

var refPattern = regexp.MustCompile(`^(.+?)\s+([0-9]{1,3})\s*[,:]\s*([0-9]{1,3})(?:\s*[-–]\s*([0-9]{1,3}))?$`)

func Parse(s string) (Reference, error) {
	// Require a chapter and verse. Cap ranges to avoid flooding the group.
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if len(s) > 160 {
		return Reference{}, ErrReference
	}
	m := refPattern.FindStringSubmatch(s)
	if m == nil {
		return Reference{}, ErrReference
	}
	b, ok := Lookup(m[1])
	if !ok {
		return Reference{}, ErrReference
	}
	chapter, _ := strconv.Atoi(m[2])
	first, _ := strconv.Atoi(m[3])
	last := first
	if m[4] != "" {
		last, _ = strconv.Atoi(m[4])
	}
	if chapter < 1 || chapter > b.Chapters || first < 1 || last < first || last-first > 9 {
		return Reference{}, ErrReference
	}
	return Reference{b, chapter, first, last}, nil
}
func (r Reference) String() string {
	result := fmt.Sprintf("%s %d,%d", r.Book.Name, r.Chapter, r.First)
	if r.Last != r.First {
		result += fmt.Sprintf("-%d", r.Last)
	}
	return result
}

type Verse struct {
	Number int    `json:"n"`
	Text   string `json:"text"`
}
type chapter struct {
	Work    string  `json:"work"`
	Book    string  `json:"book"`
	Chapter int     `json:"chapter"`
	Verses  []Verse `json:"verses"`
}
type cachedChapter struct {
	data   chapter
	stored time.Time
}
type Client struct {
	base  string
	http  *http.Client
	mu    sync.Mutex
	cache map[string]cachedChapter
}

func New() *Client {
	return &Client{base: BaseURL, http: &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 2 || req.URL.Scheme != "https" || req.URL.Host != "emendatio.reverdin.eu" {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}, cache: map[string]cachedChapter{}}
}
func (c *Client) Fetch(ctx context.Context, r Reference) ([]Verse, error) {
	// Only known catalog IDs and bounded chapter/verse numbers can reach the network.
	b, ok := Lookup(r.Book.Code)
	if !ok || b.Code != r.Book.Code || r.Chapter < 1 || r.Chapter > b.Chapters || r.First < 1 || r.Last < r.First || r.Last-r.First > 9 {
		return nil, ErrReference
	}
	key := fmt.Sprintf("%s/%d", b.Code, r.Chapter)
	c.mu.Lock()
	entry, ok := c.cache[key]
	if ok && time.Since(entry.stored) > 24*time.Hour {
		ok = false
	}
	c.mu.Unlock()
	data := entry.data
	if !ok {
		u := fmt.Sprintf("%s/%s/%d.json", c.base, b.Code, r.Chapter)
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if e != nil {
			return nil, ErrUnavailable
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Praeco/Scriptura (institutional study bot)")
		res, e := c.http.Do(req)
		if e != nil {
			return nil, ErrUnavailable
		}
		defer res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, ErrNotFound
		}
		if res.StatusCode != http.StatusOK {
			return nil, ErrUnavailable
		}
		raw, e := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
		if e != nil || len(raw) > 2<<20 || json.Unmarshal(raw, &data) != nil {
			return nil, ErrUnavailable
		}
		if data.Work != Edition || data.Book != b.Code || data.Chapter != r.Chapter || len(data.Verses) == 0 || len(data.Verses) > 300 {
			return nil, ErrUnavailable
		}
		seen := map[int]bool{}
		for _, v := range data.Verses {
			if v.Number < 1 || v.Number > 999 || seen[v.Number] || len([]rune(v.Text)) > 5000 {
				return nil, ErrUnavailable
			}
			seen[v.Number] = true
		}
		c.mu.Lock()
		if len(c.cache) >= 128 {
			var oldest string
			var when time.Time
			for k, v := range c.cache {
				if oldest == "" || v.stored.Before(when) {
					oldest = k
					when = v.stored
				}
			}
			delete(c.cache, oldest)
		}
		c.cache[key] = cachedChapter{data: data, stored: time.Now()}
		c.mu.Unlock()
	}
	var result []Verse
	for n := r.First; n <= r.Last; n++ {
		var found *Verse
		for i := range data.Verses {
			if data.Verses[i].Number == n {
				found = &data.Verses[i]
				break
			}
		}
		if found == nil {
			return nil, ErrNotFound
		}
		if strings.TrimSpace(found.Text) == "" {
			return nil, fmt.Errorf("%w: %d", ErrMerged, n)
		}
		result = append(result, *found)
	}
	return result, nil
}
