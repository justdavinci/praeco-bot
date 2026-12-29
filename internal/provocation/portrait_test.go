package provocation

import (
	"context"
	"testing"
	"time"
)

func TestPortraitConsentDefaultRevocationAndAliases(t *testing.T) {
	g, _, now := fixture(t)
	ctx := context.Background()
	check := func(ids []string, want bool) {
		t.Helper()
		got, err := g.PortraitAllowed(ctx, ids)
		if err != nil || got != want {
			t.Fatal(ids, got, want, err)
		}
	}
	check([]string{"pn"}, false)
	if err := g.SetPortraitConsent(ctx, []string{"pn"}, true); err != nil {
		t.Fatal(err)
	}
	check([]string{"pn"}, true)
	check([]string{"unrelated"}, false)
	check([]string{"lid"}, false)
	*now = now.Add(time.Second)
	if err := g.SetPortraitConsent(ctx, []string{"lid"}, false); err != nil {
		t.Fatal(err)
	}
	// Linking aliases later retains the latest explicit decision.
	check([]string{"pn", "lid"}, false)
	check([]string{"pn"}, false)
	if err := g.SetPortraitConsent(ctx, []string{"pn", "lid"}, true); err != nil {
		t.Fatal(err)
	}
	check([]string{"lid"}, true)
	if err := g.Init(); err != nil {
		t.Fatal(err)
	}
	check([]string{"lid"}, true)
	if err := g.SetPortraitConsent(ctx, []string{"lid"}, false); err != nil {
		t.Fatal(err)
	}
	check([]string{"pn"}, false)
}
