package bot

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/provocation"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type customPhotoFake struct {
	illustratedFake
	raw       []byte
	downloads int
}

func (f *customPhotoFake) DownloadPortrait(_ context.Context, _ portraitMedia) ([]byte, error) {
	f.downloads++
	return f.raw, nil
}

type privatePhotoFake struct {
	privateFake
	raw       []byte
	downloads int
}

func (f *privatePhotoFake) DownloadPortrait(_ context.Context, _ portraitMedia) ([]byte, error) {
	f.downloads++
	return f.raw, nil
}

func portraitPNG(t *testing.T, col color.Color, w, h int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(im, im.Bounds(), image.NewUniform(col), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func uploadFor(size int, caption string) *portraitUpload {
	return &portraitUpload{media: &waE2E.ImageMessage{Caption: proto.String(caption), Mimetype: proto.String("image/png"), FileLength: proto.Uint64(uint64(size))}}
}

func TestProfileAttachmentEvent(t *testing.T) {
	makeEvent := func(caption string, once bool) *events.Message {
		return &events.Message{IsViewOnce: once, Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String(caption)}}}
	}
	for _, tc := range []struct {
		caption    string
		once, want bool
	}{
		{"!$imago", false, true}, {" !$IMAGO ", false, true}, {"!$imago @outra", false, true}, {"!$imago", true, true}, {"!$victor", false, false}, {"foto normal", false, false},
	} {
		text, p := portraitMediaFromEvent(makeEvent(tc.caption, tc.once))
		if (p != nil) != tc.want || (p != nil && (text != tc.caption || p.viewOnce != tc.once)) {
			t.Fatalf("unexpected attachment for %q: %q, %#v", tc.caption, text, p)
		}
	}
	doc := &events.Message{Message: &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{Caption: proto.String("!$imago"), Mimetype: proto.String("image/png")}}}
	if _, p := portraitMediaFromEvent(doc); p == nil {
		t.Fatal("image sent as document was not recognized")
	}
	quoted := &events.Message{Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("!$imago"), ContextInfo: &waE2E.ContextInfo{QuotedMessage: makeEvent("foto", false).Message}}}}
	if _, p := portraitMediaFromEvent(quoted); p != nil {
		t.Fatal("quoted photo must not be retrieved")
	}
	im := makeEvent("!$imago", false)
	im.Message.ImageMessage.ViewOnce = proto.Bool(true)
	if _, p := portraitMediaFromEvent(im); p == nil || !p.viewOnce {
		t.Fatal("view-once image flag was lost")
	}
}

func TestNormalizeAndBoundPortraitUpload(t *testing.T) {
	raw := portraitPNG(t, color.RGBA{220, 20, 20, 255}, 1200, 800)
	jpg, err := normalizeCustomPortrait(raw)
	if err != nil || len(jpg) > provocation.MaxCustomPortraitBytes {
		t.Fatal(len(jpg), err)
	}
	im, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil || im.Bounds().Dx() != 512 || im.Bounds().Dy() != 512 {
		t.Fatal(err)
	}
	for _, data := range [][]byte{nil, []byte("not an image"), make([]byte, maxUploadPortraitBytes+1), portraitPNG(t, color.Black, 4097, 1)} {
		if _, err := normalizeCustomPortrait(data); err == nil {
			t.Fatal("invalid image was accepted")
		}
	}
	f, err := os.CreateTemp(t.TempDir(), "portrait")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b := &boundedPortraitFile{f: f, limit: 8}
	if _, e := io.Copy(b, io.LimitReader(strings.NewReader("0123456789"), 10)); e == nil {
		t.Fatal("actual bytes exceeded limit")
	}
	if _, e := b.WriteAt([]byte("x"), 8); e == nil {
		t.Fatal("out-of-bounds write accepted")
	}
	if e := b.Truncate(9); e == nil {
		t.Fatal("out-of-bounds truncate accepted")
	}
}

func TestCustomPortraitProfilePodiumAndPrivateUpload(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", t.TempDir()+"/state.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	f := &quizTransport{}
	game := &provocation.Game{DB: db, Source: profileBank{{ID: "C", Discipline: "curiositates", Category: "historia", Difficulty: "elementaris", Prompt: "Question?\n\nA - 1\nB - 2\nC - 3\nD - 4\nE - 5", Answer: "Alternativa B.\n\nTwo."}}, Sender: f, Group: "cert@g.us", StorageGroup: "main@g.us"}
	if err := game.Init(); err != nil {
		t.Fatal(err)
	}
	p := []Participant{{Primary: "a@lid", IDs: []string{"a@lid", "a@s.whatsapp.net"}, Name: "Alice"}, {Primary: "b@lid", IDs: []string{"b@lid"}, Name: "Bob"}}
	red := portraitPNG(t, color.RGBA{225, 20, 20, 255}, 128, 256)
	blue := portraitPNG(t, color.RGBA{20, 40, 225, 255}, 128, 256)
	api := &customPhotoFake{illustratedFake: illustratedFake{groupFake: groupFake{ps: p}}, raw: red}
	main := &customPhotoFake{illustratedFake: illustratedFake{groupFake: groupFake{ps: p}}}
	h := &Handler{API: api, Group: "cert@g.us", Provocation: game, CertamenOnly: true}
	hMain := &Handler{API: main, Group: "main@g.us", Provocation: game, RankingAPI: api, RedirectChallenges: true}
	upload := func(actor, caption, group string, up *portraitUpload) {
		h.Handle(ctx, Message{Group: group, ID: "upload", SenderIDs: []string{actor}, Text: caption, PortraitUpload: up})
	}
	up := uploadFor(len(red), "!$imago")
	upload("outsider@lid", "!$imago", h.Group, up)
	upload("a@lid", "!$imago", "other@g.us", up)
	upload("a@lid", "!$imago @Bob", h.Group, up)
	once := uploadFor(len(red), "!$imago")
	once.viewOnce = true
	upload("a@lid", "!$imago", h.Group, once)
	upload("a@lid", "!$imago", h.Group, uploadFor(maxUploadPortraitBytes+1, "!$imago"))
	if api.downloads != 0 {
		t.Fatal("unauthorized/invalid image downloaded")
	}
	upload("a@s.whatsapp.net", "!$imago", h.Group, up)
	state, err := game.GetPortrait(ctx, p[0].IDs)
	if err != nil || len(state.JPEG) == 0 || state.WhatsAppAllowed || api.downloads != 1 {
		t.Fatal("custom portrait not registered independently of WhatsApp consent", err)
	}
	if other, _ := game.GetPortrait(ctx, p[1].IDs); len(other.JPEG) != 0 {
		t.Fatal("other member's profile changed")
	}
	original := append([]byte(nil), state.JPEG...)
	api.raw = []byte("bad")
	upload("a@lid", "!$imago", h.Group, up)
	state, _ = game.GetPortrait(ctx, p[0].IDs)
	if !bytes.Equal(original, state.JPEG) {
		t.Fatal("invalid replacement destroyed existing photo")
	}
	// The public profile in the other configured group uses the exact same
	// uploaded image; no WhatsApp profile-photo fetch is needed.
	hMain.Handle(ctx, Message{Group: hMain.Group, ID: "persona", SenderIDs: p[1].IDs, Text: "!$persona @Alice", Mentioned: []string{"a@lid"}})
	if len(main.cards) != 1 || !bytes.Equal(main.cards[0], original) || !strings.Contains(main.captions[0], "PERSONA — Alice") {
		t.Fatal("profile did not display the custom photo")
	}
	game.Start(ctx, "curiosidades historia", p[0].IDs, "Alice")
	if ok, e := game.RecordAnswer(ctx, f.ids[0], "B", p[0].IDs, "Alice"); !ok || e != nil {
		t.Fatal(ok, e)
	}
	game.Solve(ctx, p[0].IDs, false)
	sendVictor := func(cmd string) {
		hMain.Handle(ctx, Message{Group: hMain.Group, ID: "victor", SenderIDs: p[1].IDs, Text: cmd})
	}
	sendVictor("!$victor")
	if len(main.cards) != 2 || len(api.fetches) != 0 || strings.Contains(main.captions[1], "Retratos somente") {
		t.Fatal("champion card did not use custom image or retained obsolete notice")
	}
	assertColor := func(data []byte, redDominant bool) {
		t.Helper()
		im, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		r, _, b, _ := im.At(540, 565).RGBA()
		if (redDominant && r < b*2) || (!redDominant && b < r*2) {
			t.Fatal("unexpected portrait color", r, b)
		}
	}
	assertColor(main.cards[1], true)
	// Replacement through a verified direct message. A spoofed chat cannot
	// replace the portrait, and the non-admin can change their own profile.
	dm := &privatePhotoFake{privateFake: privateFake{ps: p}, raw: blue}
	ph := &PrivateHandler{API: dm, Provocation: game}
	ph.Handle(ctx, Message{Private: true, Chat: "b@lid", ID: "spoof", SenderIDs: p[0].IDs, Text: "!$imago", PortraitUpload: uploadFor(len(blue), "!$imago")})
	ph.Handle(ctx, Message{Private: true, Chat: "a@s.whatsapp.net", ID: "dm", SenderIDs: p[0].IDs, Text: "!$imago", PortraitUpload: uploadFor(len(blue), "!$imago")})
	if dm.downloads != 1 || dm.chat != "a@s.whatsapp.net" {
		t.Fatal("private profile authorization failed")
	}
	sendVictor("!$podium")
	if len(main.cards) != 3 || len(api.fetches) != 0 {
		t.Fatal("replacement didn't reach podium")
	}
	assertColor(main.cards[2], false)
	ph.Handle(ctx, Message{Private: true, Chat: "a@lid", ID: "remove", SenderIDs: p[0].IDs, Text: "!$imago delere"})
	if s, e := game.GetPortrait(ctx, p[0].IDs); e != nil || len(s.JPEG) > 0 || s.WhatsAppAllowed {
		t.Fatal("image not removed", e)
	}
	hMain.Handle(ctx, Message{Group: hMain.Group, ID: "persona2", SenderIDs: p[0].IDs, Text: "!$persona"})
	if len(main.cards) != 3 || !strings.Contains(main.replies[len(main.replies)-1], "PERSONA — Alice") {
		t.Fatal("removed photo still displayed")
	}
}
