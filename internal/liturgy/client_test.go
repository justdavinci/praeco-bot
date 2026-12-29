package liturgy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/justdavinci/praeco-bot/internal/scripture"
)

type verseFake struct {
	calls   []scripture.Reference
	missing bool
}

func (b *verseFake) Fetch(_ context.Context, r scripture.Reference) ([]scripture.Verse, error) {
	b.calls = append(b.calls, r)
	if b.missing {
		return nil, errors.New("unavailable")
	}
	var v []scripture.Verse
	for i := r.First; i <= r.Last; i++ {
		v = append(v, scripture.Verse{Number: i, Text: "Texto histórico de teste."})
	}
	return v, nil
}

type dayFake struct{ day Day }

func (s dayFake) Fetch(context.Context, time.Time) (Day, error) { return s.day, nil }
func exampleDay(date time.Time) Day {
	return Day{Date: date.Format("02/01/2006"), Celebrations: []Celebration{
		{Name: "Celebração facultativa", Color: "Vermelho", Principal: false},
		{Name: "Celebração principal", Color: "Branco", Principal: true, Readings: []Reading{
			{Order: 4, Kind: "evangelho", Label: "Evangelho", Options: []Option{{Reference: "Lc 2,22-35"}}},
			{Order: 1, Kind: "leitura", Label: "Primeira Leitura", Options: []Option{{Reference: "1Jo 2,3-11"}}},
			{Order: 2, Kind: "salmo", Label: "Salmo Responsorial", Options: []Option{{Reference: "Sl 95(96)"}}},
		}},
	}}
}
func TestV3DailyLiturgy(t *testing.T) {
	date := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/29-12-2026" {
			t.Errorf("wrong date path: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(exampleDay(date))
	}))
	defer server.Close()
	c := &Client{base: server.URL + "/", http: server.Client()}
	b := &verseFake{}
	s := &Service{Source: c, Bible: b}
	msg, err := s.Message(context.Background(), date)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"29/12/2026", "Celebração principal", "Branco", "1Jo 2,3-11", "Sl 95(96)", "Lc 2,22-35", "Figueiredo", OfficialURL} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(msg, "Celebração facultativa") || strings.Index(msg, "Primeira Leitura") > strings.Index(msg, "*Evangelho:*") {
		t.Fatal("wrong celebration or reading order")
	}
	if len(b.calls) != 2 || b.calls[0].First != 22 || b.calls[0].Last != 31 || b.calls[1].First != 32 || b.calls[1].Last != 35 {
		t.Fatal(b.calls)
	}
	b.missing = true
	if msg, err = s.Message(context.Background(), date); err != nil || strings.Contains(msg, "Figueiredo") || !strings.Contains(msg, OfficialURL) || calls != 1 {
		t.Fatal("cache or Gospel outage handling failed", err, calls)
	}
	day := exampleDay(date)
	day.Celebrations[1].Readings[0].Options[0].Reference = "Lc 2,22a-35"
	b.missing = false
	b.calls = nil
	if msg, err = (&Service{Source: dayFake{day}, Bible: b}).Message(context.Background(), date); err != nil || len(b.calls) != 0 || strings.Contains(msg, "Figueiredo") {
		t.Fatal("partial-verse reading was approximated")
	}
}
func TestWrongDateAndAmbiguousCelebration(t *testing.T) {
	d := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	for _, mutate := range []func(*Day){
		func(day *Day) { day.Date = "28/12/2026" },
		func(day *Day) { day.Celebrations[1].Principal = false },
		func(day *Day) { day.Celebrations[0].Principal = true },
		func(day *Day) { day.Celebrations[1].Readings = nil },
	} {
		day := exampleDay(d)
		mutate(&day)
		if _, err := (&Service{Source: dayFake{day}}).Message(context.Background(), d); err == nil {
			t.Fatal("invalid liturgical data accepted")
		}
	}
}

// Not run in normal CI: the optional check verifies real API compatibility
// without logging copyrighted texts or sending a WhatsApp message.
func TestLiveLiturgy(t *testing.T) {
	if os.Getenv("PRAECO_TEST_LITURGY_LIVE") != "1" {
		t.Skip("live source opt-in")
	}
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(loc)
	s := &Service{Source: NewClient(), Bible: scripture.New()}
	msg, err := s.Message(context.Background(), date)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, date.Format("02/01/2006")) || !strings.Contains(msg, OfficialURL) {
		t.Fatal("invalid live message")
	}
	t.Logf("live liturgical references verified; historical Gospel included: %v", strings.Contains(msg, "Figueiredo"))
}
