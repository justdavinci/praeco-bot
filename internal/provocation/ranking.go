package provocation

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/ledger"
)

type RankingMember struct {
	IDs  []string
	Name string
	Self bool
}

type RankingEntry struct {
	Position int
	Name     string
	IDs      []string // verified identity aliases, never rendered
	Self     bool
	Stats
}

// Ranking only considers identities verified against the current group roster.
// Resolve all known aliases before querying, so historical PN/LID accounts do
// not earn duplicated points. Ambiguous identities are omitted entirely.
func (g *Game) Ranking(ctx context.Context, members []RankingMember, category string) ([]RankingEntry, error) {
	return g.RankingPeriod(ctx, members, category, Period{})
}

func (g *Game) RankingPeriod(ctx context.Context, members []RankingMember, category string, period Period) ([]RankingEntry, error) {
	if category != "" && ParseCategory(category) != category {
		return nil, errors.New("invalid ranking category")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	type candidate struct {
		member RankingMember
		alias  string
	}
	var candidates []candidate
	for _, m := range members {
		aliases := hashes(m.IDs)
		if len(aliases) == 0 {
			continue
		}
		if _, err = g.resolveMember(ctx, tx, m.IDs); err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate{m, aliases[0]})
	}
	type identified struct {
		member RankingMember
		id     string
	}
	var verified []identified
	counts := map[string]int{}
	for _, c := range candidates {
		var id string
		if err = tx.QueryRowContext(ctx, "SELECT member_id FROM quiz_aliases WHERE scope=? AND alias=?", g.scope(), c.alias).Scan(&id); err != nil {
			return nil, err
		}
		verified = append(verified, identified{c.member, id})
		counts[id]++
	}
	var result []RankingEntry
	for _, v := range verified {
		if counts[v.id] != 1 {
			continue
		}
		stats, e := g.queryStats(ctx, tx, v.id, category, period)
		if e != nil {
			return nil, e
		}
		if stats.Total() == 0 {
			continue
		}
		name := ledger.Clean(v.member.Name, 80)
		if name == "" {
			name = "Membro"
		}
		result = append(result, RankingEntry{Name: name, IDs: append([]string(nil), v.member.IDs...), Self: v.member.Self, Stats: stats})
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Points() != result[j].Points() {
			return result[i].Points() > result[j].Points()
		}
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	for i := range result {
		if i > 0 && result[i].Points() == result[i-1].Points() {
			result[i].Position = result[i-1].Position
		} else {
			result[i].Position = i + 1
		}
	}
	return result, nil
}
