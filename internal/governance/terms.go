package governance

import (
	"errors"
	"time"
)

const dateLayout = "2006-01-02"

// Temporary offices have a three-calendar-month term. Existing appointments
// without a recorded term are not retroactively assigned dates.
func (r Role) Temporary() bool { return r == Editorial || r == Organizer }

func localDate(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	return t.In(loc).Format(dateLayout)
}

// Calendar-month arithmetic clamps the day to the last valid day of the
// destination month (e.g. 30 November -> 28 or 29 February).
func addThreeMonths(start string) (string, error) {
	t, err := time.Parse(dateLayout, start)
	if err != nil || t.Format(dateLayout) != start {
		return "", ErrTermDate
	}
	y, m, d := t.Date()
	last := time.Date(y, m+4, 0, 0, 0, 0, 0, time.UTC).Day()
	if d > last {
		d = last
	}
	return time.Date(y, m+3, d, 0, 0, 0, 0, time.UTC).Format(dateLayout), nil
}

func validateTermDecision(d Decision) error {
	if d.TermStart == "" && d.TermEnd == "" {
		if d.Action == "formalizacao" || d.Action == "renovacao" {
			return errors.New("term dates required for formalization or renewal")
		}
		return nil // legacy events, permanent offices and removals
	}
	if !d.Role.Temporary() || d.Action == "exoneracao" {
		return errors.New("term not applicable to this decision")
	}
	end, err := addThreeMonths(d.TermStart)
	if err != nil || end != d.TermEnd {
		return errors.New("invalid governance term dates")
	}
	return nil
}

func (g Roster) LastRoleDecision(role Role, member string) (Decision, bool) {
	for i := len(g.Decisions) - 1; i >= 0; i-- {
		d := g.Decisions[i]
		if d.Role == role && d.Member == member {
			return d, true
		}
	}
	return Decision{}, false
}

// FormatTermDate is deliberately date-only: it must not shift with time zones.
func FormatTermDate(value string) string {
	t, err := time.Parse(dateLayout, value)
	if err != nil {
		return "—"
	}
	return t.Format("02/01/2006")
}

// TermSuffix is a public-safe status description. An expired term is not an
// automatic disciplinary action, and does not invent an exoneration event.
func (g Roster) TermSuffix(role Role, member string, now time.Time, loc *time.Location) string {
	if !role.Temporary() {
		return ""
	}
	d, ok := g.LastRoleDecision(role, member)
	if !ok || d.TermEnd == "" {
		return " — vigência ainda não registrada"
	}
	if localDate(now, loc) >= d.TermEnd {
		return " — vigência encerrada em " + FormatTermDate(d.TermEnd)
	}
	return " — vigência até " + FormatTermDate(d.TermEnd)
}
