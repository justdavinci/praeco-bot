package provocation

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const statsColumns = `COALESCE(SUM(correct),0), COALESCE(SUM(1-correct),0),COALESCE(SUM(speed_bonus),0),COALESCE(SUM(penalty),0),
COUNT(response_ms),COUNT(CASE WHEN correct=1 THEN response_ms END),
COALESCE(SUM(response_ms),0),COALESCE(SUM(CASE WHEN correct=1 THEN response_ms END),0),
COALESCE(MIN(CASE WHEN correct=1 THEN response_ms END),0)`

func (s *Stats) scanArgs() []any {
	return []any{&s.Correct, &s.Wrong, &s.SpeedBonus, &s.PenaltyPoints, &s.TimedAnswers, &s.TimedCorrect, &s.TotalResponseMS, &s.CorrectResponseMS, &s.BestCorrectMS}
}
func (s Stats) Accuracy() string {
	if s.Total() == 0 {
		return "Sem respostas"
	}
	return strings.ReplaceAll(fmt.Sprintf("%.1f%%", 100*float64(s.Correct)/float64(s.Total())), ".", ",")
}

type AreaStats struct {
	Category string
	Stats
}

func (g *Game) queryStats(ctx context.Context, tx *sql.Tx, member, category string, periods ...Period) (Stats, error) {
	var s Stats
	query := "SELECT " + statsColumns + " FROM quiz_answers WHERE scope=? AND member_id=? AND graded=1"
	args := []any{g.scope(), member}
	if category != "" {
		query += " AND category=?"
		args = append(args, category)
	}
	if len(periods) > 0 && !periods[0].Start.IsZero() {
		query += " AND answered_at>=? AND answered_at<?"
		args = append(args, periods[0].Start.UnixMilli(), periods[0].End.UnixMilli())
	}
	err := tx.QueryRowContext(ctx, query, args...).Scan(s.scanArgs()...)
	return s, err
}

// Profile scores only completed challenges.
func (g *Game) Profile(ctx context.Context, ids []string) (Stats, error) {
	s, _, err := g.ProfileDetails(ctx, ids)
	return s, err
}
func (g *Game) ProfileDetails(ctx context.Context, ids []string) (Stats, []AreaStats, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return Stats{}, nil, err
	}
	defer tx.Rollback()
	member, err := g.resolveMember(ctx, tx, ids)
	if err != nil {
		return Stats{}, nil, err
	}
	total, err := g.queryStats(ctx, tx, member, "")
	if err != nil {
		return Stats{}, nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT category,"+statsColumns+" FROM quiz_answers WHERE scope=? AND member_id=? AND graded=1 GROUP BY category", g.scope(), member)
	if err != nil {
		return Stats{}, nil, err
	}
	var areas []AreaStats
	statsByArea := map[string]Stats{}
	for rows.Next() {
		var a AreaStats
		args := append([]any{&a.Category}, a.Stats.scanArgs()...)
		if err = rows.Scan(args...); err != nil {
			rows.Close()
			return Stats{}, nil, err
		}
		statsByArea[a.Category] = a.Stats
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return Stats{}, nil, err
	}
	for _, c := range append(append([]Category{}, categoryList...), Category{Unclassified, CategoryLabel(Unclassified)}) {
		if s, ok := statsByArea[c.ID]; ok {
			areas = append(areas, AreaStats{Category: c.ID, Stats: s})
		}
	}
	return total, areas, tx.Commit()
}
