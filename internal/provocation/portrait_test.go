package provocation

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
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

func TestCustomPortraitAliasMergeAndRemoval(t *testing.T) {
	g, _, now := fixture(t)
	ctx := context.Background()
	picture := func(col color.Color) []byte {
		t.Helper()
		im := image.NewRGBA(image.Rect(0, 0, 512, 512))
		draw.Draw(im, im.Bounds(), image.NewUniform(col), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, im, nil); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	red, blue := picture(color.RGBA{255, 0, 0, 255}), picture(color.RGBA{0, 0, 255, 255})
	check := func(ids []string, jpg []byte, allowed bool) {
		t.Helper()
		state, err := g.GetPortrait(ctx, ids)
		if err != nil || !bytes.Equal(state.JPEG, jpg) || state.WhatsAppAllowed != allowed {
			t.Fatal("unexpected portrait state", ids, len(state.JPEG), len(jpg), state.WhatsAppAllowed, err)
		}
	}
	check([]string{"pn"}, nil, false)
	if err := g.SetCustomPortrait(ctx, []string{"pn"}, red); err != nil {
		t.Fatal(err)
	}
	check([]string{"pn"}, red, false)
	check([]string{"outsider"}, nil, false)
	*now = now.Add(time.Second)
	if err := g.SetCustomPortrait(ctx, []string{"lid"}, blue); err != nil {
		t.Fatal(err)
	}
	check([]string{"pn", "lid"}, blue, false)
	check([]string{"pn"}, blue, false)
	if err := g.Init(); err != nil {
		t.Fatal(err)
	}
	check([]string{"lid"}, blue, false)
	// Revocation under a previously separate alias must suppress older uploads.
	*now = now.Add(time.Second)
	if err := g.SetPortraitConsent(ctx, []string{"another-alias"}, false); err != nil {
		t.Fatal(err)
	}
	check([]string{"lid", "another-alias"}, nil, false)
	check([]string{"pn"}, nil, false)
	*now = now.Add(time.Second)
	if err := g.SetCustomPortrait(ctx, []string{"pn"}, red); err != nil {
		t.Fatal(err)
	}
	check([]string{"another-alias"}, red, false)
	if err := g.SetPortraitConsent(ctx, []string{"lid"}, true); err != nil {
		t.Fatal(err)
	}
	check([]string{"pn"}, red, true)
	if err := g.SetPortraitConsent(ctx, []string{"pn"}, false); err != nil {
		t.Fatal(err)
	}
	check([]string{"lid"}, nil, false)
	if err := g.SetCustomPortrait(ctx, []string{"pn"}, []byte("bad")); err == nil {
		t.Fatal("invalid JPEG accepted")
	}
}
