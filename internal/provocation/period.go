package provocation

import (
	"strings"
	"time"
)

type Period struct {
	Start, End time.Time // inclusive start, exclusive end
	Label      string
}

// Calendar weeks begin on Monday; calendar months use the configured location
// rather than UTC or rolling seven/thirty-day windows.
func ParsePeriod(raw string, now time.Time, loc *time.Location) (Period, bool) {
	if loc == nil {
		loc = time.UTC
	}
	now = now.In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	switch normalize(strings.TrimSpace(raw)) {
	case "historicus", "historico", "total":
		return Period{Label: "Histórico"}, true
	case "hebdomadalis", "semana", "semanal":
		return Period{monday, monday.AddDate(0, 0, 7), "Semanal"}, true
	case "hebdomadalis-praeterita", "semana-anterior":
		return Period{monday.AddDate(0, 0, -7), monday, "Semana anterior"}, true
	case "menstruus", "mes", "mensal":
		return Period{month, month.AddDate(0, 1, 0), "Mensal"}, true
	case "menstruus-praeteritus", "mes-anterior":
		return Period{month.AddDate(0, -1, 0), month, "Mês anterior"}, true
	default:
		return Period{}, false
	}
}

func (p Period) Display() string {
	if p.Start.IsZero() {
		return "Histórico"
	}
	return p.Label + " · " + p.Start.Format("02/01/2006") + " a " + p.End.AddDate(0, 0, -1).Format("02/01/2006")
}
