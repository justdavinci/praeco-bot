package governance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestThreeCalendarMonths(t *testing.T) {
	for _, tc := range []struct{ start, end string }{
		{"2026-12-30", "2027-03-30"},
		{"2026-11-30", "2027-02-28"},
		{"2027-11-30", "2028-02-29"},
		{"2027-01-31", "2027-04-30"},
	} {
		got, err := addThreeMonths(tc.start)
		if err != nil || got != tc.end {
			t.Fatalf("%s: got %q, want %q (%v)", tc.start, got, tc.end, err)
		}
	}
	if _, err := addThreeMonths("2026-02-30"); err == nil { t.Fatal("accepted invalid date") }
}

func TestFormalizationRenewalAndOrganizer(t *testing.T) {
	ctx := context.Background()
	legacy := `{"version":1,"monarca":"m","administradores":[],"diretor":"","conselho_editorial":["e"],"membros":{"m":{"nome":"Monarca","whatsapp_ids":["123@lid"]},"e":{"nome":"Editor","whatsapp_ids":["789@lid"]}}}`
	repo := &roleRepo{raw:legacy, private:true}
	s := &Store{API:repo, Repo:"private", Branch:"main", Path:"GOVERNANCA.json"}
	loc := time.FixedZone("BRT", -3*3600)
	resolve := func(context.Context, Roster) (Member, Member, error) {
		return Member{IDs:[]string{"123@lid"}}, Member{IDs:[]string{"789@lid"}}, nil
	}
	req := Change{Formalize:true, Role:Editorial, EffectiveDate:"2026-12-30", Event:strings.Repeat("a",64), At:time.Date(2026,12,30,18,0,0,0,time.UTC), Location:loc}
	r, err := s.Change(ctx, req, resolve)
	if err != nil || r.Decision.TermStart != "2026-12-30" || r.Decision.TermEnd != "2027-03-30" || r.Decision.Action != "formalizacao" { t.Fatal("formalization failed", err) }
	req.Event = strings.Repeat("b",64)
	if _, err = s.Change(ctx, req, resolve); !errors.Is(err, ErrTermRecorded) { t.Fatal("duplicate formalization accepted",err) }
	renew := Change{Renew:true, Role:Editorial, Event:strings.Repeat("c",64), At:time.Date(2027,3,29,23,0,0,0,time.UTC), Location:loc}
	if _, err = s.Change(ctx, renew, resolve); !errors.Is(err, ErrTermActive) { t.Fatal("early renewal accepted",err) }
	g, err := s.Read(ctx, "")
	if err != nil { t.Fatal(err) }
	expired := time.Date(2027,3,30,3,0,0,0,time.UTC)
	a, b := PublicDocumentsAt(g, loc, expired)
	if !strings.Contains(a, "vigência encerrada em 30/03/2027") || !strings.Contains(b, "Formalização") || !strings.Contains(b, "30/12/2026 | 30/03/2027") {
		t.Fatal("public term information missing", a, b)
	}
	renew.At = expired
	r, err = s.Change(ctx, renew, resolve)
	if err != nil || r.Decision.TermStart != "2027-03-30" || r.Decision.TermEnd != "2027-06-30" || r.Decision.Action != "renovacao" { t.Fatal("renewal failed", err) }
	q := Change{Appoint:true, Role:Organizer, Event:strings.Repeat("d",64), At:expired, Location:loc}
	if r, err = s.Change(ctx, q, resolve); err != nil || r.Decision.TermEnd != "2027-06-30" { t.Fatal("organizer appointment failed",err) }
	q.Appoint = false
	q.Event = strings.Repeat("e",64)
	if _, err = s.Change(ctx,q,resolve); err != nil { t.Fatal("organizer removal failed",err) }
	g, err = s.Read(ctx,"")
	if err != nil || len(g.Organizers) != 0 || len(g.Editorial) != 1 || len(g.Decisions) != 4 { t.Fatal("unrelated office or history changed",err) }
}

func TestLegacyAndInvalidTerms(t *testing.T) {
	if _, err := Parse([]byte(baseRoster)); err != nil { t.Fatal("legacy roster incompatible", err) }
	for _, d := range []Decision{
		{Action:"formalizacao", Role:Editorial},
		{Action:"nomeacao", Role:Administrator, TermStart:"2026-12-30",TermEnd:"2027-03-30"},
		{Action:"nomeacao", Role:Organizer, TermStart:"2026-12-30",TermEnd:"2027-03-31"},
	} {
		if validateTermDecision(d) == nil { t.Fatal("invalid term accepted",d) }
	}
}
