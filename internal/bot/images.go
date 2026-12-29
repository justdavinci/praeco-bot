package bot

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/safety"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	_ "golang.org/x/image/webp"
	"google.golang.org/protobuf/proto"
)

const maxPortraitBytes = 3 << 20

func allowedPortraitURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "whatsapp.net" || strings.HasSuffix(host, ".whatsapp.net") || host == "fbcdn.net" || strings.HasSuffix(host, ".fbcdn.net") || host == "whatsapp.com" || strings.HasSuffix(host, ".whatsapp.com")
}
func decodePortrait(data []byte) (image.Image, error) {
	if len(data) > maxPortraitBytes {
		return nil, errors.New("portrait too large")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2048 || cfg.Height > 2048 {
		return nil, errors.New("invalid portrait dimensions")
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("invalid portrait image")
	}
	return im, nil
}

// Portrait is called only with a verified participant who has opted in. A
// WhatsApp privacy denial is normal, not grounds for additional requests.
func (w *WhatsApp) Portrait(ctx context.Context, p Participant) (image.Image, error) {
	if !w.transportConnected() {
		return nil, errors.New("not connected")
	}
	if err := w.Guard.Check(ctx, false); err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(p.Primary)
	if err != nil || jid.User == "" || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer) {
		return nil, nil
	}
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	info, err := w.Client.GetProfilePictureInfo(c, jid.ToNonAD(), &whatsmeow.GetProfilePictureParams{CommonGID: w.Group})
	if errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized) || errors.Is(err, whatsmeow.ErrProfilePictureNotSet) {
		return nil, nil
	}
	if err != nil {
		if w.restriction(err) {
			return nil, safety.ErrSuspended
		}
		return nil, errors.New("portrait unavailable")
	}
	if info == nil || info.URL == "" {
		return nil, nil
	}
	u, err := url.Parse(info.URL)
	if err != nil || !allowedPortraitURL(u) {
		return nil, nil
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 2 || !allowedPortraitURL(req.URL) {
			return errors.New("invalid portrait redirect")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(c, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxPortraitBytes {
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPortraitBytes+1))
	if err != nil {
		return nil, nil
	}
	im, err := decodePortrait(raw)
	if err != nil {
		return nil, nil
	}
	return im, nil
}

// ReplyImage reuses the same globally paced queue and emergency guard as text.
func (w *WhatsApp) ReplyImage(ctx context.Context, jpg []byte, caption string) error {
	if len(jpg) > 4<<20 {
		return errors.New("card too large")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return errors.New("invalid card image")
	}
	id := w.NewID()
	return w.enqueueDelivery(ctx, w.Group, id, false, func(c context.Context) error {
		if !w.transportConnected() {
			return errors.New("WhatsApp not connected")
		}
		uploaded, err := w.Client.Upload(c, jpg, whatsmeow.MediaImage)
		if err != nil {
			return err
		}
		if err = w.Guard.Check(c, false); err != nil {
			return err
		}
		msg := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
			Caption: proto.String(caption), Mimetype: proto.String("image/jpeg"),
			URL: &uploaded.URL, DirectPath: &uploaded.DirectPath, MediaKey: uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256, FileSHA256: uploaded.FileSHA256, FileLength: &uploaded.FileLength,
			Width: proto.Uint32(uint32(cfg.Width)), Height: proto.Uint32(uint32(cfg.Height)),
		}}
		_, err = w.Client.SendMessage(c, w.Group, msg, whatsmeow.SendRequestExtra{ID: types.MessageID(id), Timeout: 35 * time.Second, CheckPermissions: true})
		return err
	})
}
