package bot

import (
	"context"
	"fmt"

	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/ledger"
)

func ProtectMonarch(g *governance.Store, api GroupAPI) func(context.Context, string, ledger.Member) error {
	return func(ctx context.Context, head string, target ledger.Member) error {
		roster, e := g.Read(ctx, head)
		if e != nil || len(roster.MonarchIDs()) == 0 {
			return ledger.ErrGovernance
		}
		ps, e := api.Participants(ctx)
		if e != nil {
			return ledger.ErrGovernance
		}
		monarch, ok := match(roster.MonarchIDs(), ps)
		if !ok {
			return ledger.ErrGovernance
		}
		protected := ledger.NewMember(monarch.IDs, monarch.Name)
		if len(protected.Aliases) == 0 {
			return fmt.Errorf("%w: identity unavailable", ledger.ErrGovernance)
		}
		if ledger.Same(protected, target) {
			return ledger.ErrProtected
		}
		// Recheck the target is still identifiable in the current group.
		found := 0
		for _, p := range ps {
			if ledger.Same(ledger.NewMember(p.IDs, p.Name), target) {
				found++
			}
		}
		if found != 1 {
			return ledger.ErrGovernance
		}
		return nil
	}
}
