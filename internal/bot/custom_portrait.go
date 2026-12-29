package bot

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"os"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/provocation"
	"github.com/justdavinci/praeco-bot/internal/safety"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"
	xdraw "golang.org/x/image/draw"
)

const maxUploadPortraitBytes = 8 << 20

var errPortraitSize = errors.New("portrait exceeds allowed size")

// Only native, directly attached media from a message with the explicit
// profile command is accepted. Do not retrieve quoted or view-once media.
type portraitMedia interface {
	whatsmeow.DownloadableMessage
	GetFileLength() uint64
	GetMimetype() string
}
type portraitUpload struct {
	media    portraitMedia
	viewOnce bool
}

func portraitMediaFromEvent(e *events.Message) (string, *portraitUpload) {
	if e == nil || e.Message == nil {
		return "", nil
	}
	var caption string
	var media portraitMedia
	viewOnce := e.IsViewOnce || e.IsViewOnceV2 || e.IsViewOnceV2Extension
	if im := e.Message.GetImageMessage(); im != nil {
		caption, media = im.GetCaption(), im
		viewOnce = viewOnce || im.GetViewOnce()
	} else if doc := e.Message.GetDocumentMessage(); doc != nil {
		caption, media = doc.GetCaption(), doc
	}
	if cmd, _ := Command(caption); media != nil && cmd == PortraitCommand {
		return caption, &portraitUpload{media: media, viewOnce: viewOnce}
	}
	return "", nil
}

func supportedPortraitMIME(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "image/jpeg", "image/jpg", "image/png", "image/webp":
		return true
	}
	return false
}

// Enforce the size limit on actual bytes (not only sender-provided metadata)
// while using Whatsmeow's authenticated decryption and integrity validation.
// The unlinked temporary file is removed/closed after processing. Docker's
// /tmp is a tmpfs. Only the normalized JPEG is retained in the local DB.
type boundedPortraitFile struct {
	f     *os.File
	limit int64
}

func (b *boundedPortraitFile) Read(p []byte) (int, error)              { return b.f.Read(p) }
func (b *boundedPortraitFile) ReadAt(p []byte, off int64) (int, error) { return b.f.ReadAt(p, off) }
func (b *boundedPortraitFile) Seek(off int64, whence int) (int64, error) {
	return b.f.Seek(off, whence)
}
func (b *boundedPortraitFile) Stat() (os.FileInfo, error) { return b.f.Stat() }
func (b *boundedPortraitFile) Write(p []byte) (int, error) {
	pos, err := b.f.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	if pos < 0 || pos > b.limit-int64(len(p)) {
		return 0, errPortraitSize
	}
	return b.f.Write(p)
}
func (b *boundedPortraitFile) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off > b.limit-int64(len(p)) {
		return 0, errPortraitSize
	}
	return b.f.WriteAt(p, off)
}
func (b *boundedPortraitFile) Truncate(n int64) error {
	if n < 0 || n > b.limit {
		return errPortraitSize
	}
	return b.f.Truncate(n)
}

func (w *WhatsApp) DownloadPortrait(ctx context.Context, media portraitMedia) ([]byte, error) {
	if !w.transportConnected() {
		return nil, errors.New("not connected")
	}
	if err := w.Guard.Check(ctx, false); err != nil {
		return nil, err
	}
	if media == nil || media.GetFileLength() == 0 || media.GetFileLength() > maxUploadPortraitBytes || !supportedPortraitMIME(media.GetMimetype()) {
		return nil, errors.New("invalid portrait attachment")
	}
	tmp, err := os.CreateTemp("", "praeco-portrait-*")
	if err != nil {
		return nil, err
	}
	defer tmp.Close()
	defer os.Remove(tmp.Name())
	// On Linux the open inode survives unlinking; even an interrupted process
	// leaves no named source file behind.
	_ = os.Remove(tmp.Name())
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	bounded := &boundedPortraitFile{f: tmp, limit: maxUploadPortraitBytes + 32} // CBC padding + MAC
	if err = w.Client.DownloadToFile(c, media, bounded); err != nil {
		if w.restriction(err) {
			return nil, safety.ErrSuspended
		}
		return nil, errors.New("portrait download failed")
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(tmp, maxUploadPortraitBytes+1))
	if err != nil || len(raw) > maxUploadPortraitBytes || uint64(len(raw)) != media.GetFileLength() {
		return nil, errors.New("invalid portrait attachment length")
	}
	if err = w.Guard.Check(ctx, false); err != nil {
		return nil, err
	}
	return raw, nil
}

type portraitUploadAPI interface {
	DownloadPortrait(context.Context, portraitMedia) ([]byte, error)
}

// Decode only a small, bounded image and re-encode a square profile photo,
// discarding EXIF and other original metadata. No image AI/API is involved.
func normalizeCustomPortrait(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > maxUploadPortraitBytes {
		return nil, errPortraitSize
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, errors.New("unsupported or oversized portrait dimensions")
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("invalid portrait")
	}
	src := im.Bounds()
	n := min(src.Dx(), src.Dy())
	if n < 1 {
		return nil, errors.New("empty portrait")
	}
	crop := image.Rect(src.Min.X+(src.Dx()-n)/2, src.Min.Y+(src.Dy()-n)/2, src.Min.X+(src.Dx()-n)/2+n, src.Min.Y+(src.Dy()-n)/2+n)
	target := image.NewRGBA(image.Rect(0, 0, 512, 512))
	draw.Draw(target, target.Bounds(), image.NewUniform(color.RGBA{244, 230, 192, 255}), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(target, target.Bounds(), im, crop, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, target, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	if out.Len() > provocation.MaxCustomPortraitBytes {
		return nil, errPortraitSize
	}
	return out.Bytes(), nil
}

func handlePortrait(ctx context.Context, game *provocation.Game, api any, m Message, args string, actor Participant, reply func(string)) {
	if game == nil {
		reply("Perfis indisponíveis.")
		return
	}
	args = strings.ToLower(strings.TrimSpace(args))
	if upload := m.PortraitUpload; upload != nil {
		if args != "" || len(m.Mentioned) > 0 {
			reply("Envie uma única imagem com a legenda !$imago, sem mencionar outro membro.")
			return
		}
		if upload.viewOnce {
			reply("Envie uma imagem comum, sem visualização única.")
			return
		}
		if upload.media == nil || !supportedPortraitMIME(upload.media.GetMimetype()) || upload.media.GetFileLength() == 0 || upload.media.GetFileLength() > maxUploadPortraitBytes {
			reply("Envie uma imagem JPG, PNG ou WebP de até 8 MB com a legenda !$imago.")
			return
		}
		downloader, ok := api.(portraitUploadAPI)
		if !ok {
			reply("O envio de imagens está indisponível.")
			return
		}
		raw, err := downloader.DownloadPortrait(ctx, upload.media)
		if errors.Is(err, safety.ErrSuspended) {
			return
		}
		if err != nil {
			reply("Não foi possível receber a imagem. Envie novamente como uma foto comum.")
			return
		}
		jpg, err := normalizeCustomPortrait(raw)
		if err != nil {
			reply("Imagem inválida ou muito grande. Use JPG, PNG ou WebP de até 4096 × 4096 pixels e 8 MB.")
			return
		}
		if err := game.SetCustomPortrait(ctx, actor.IDs, jpg); err != nil {
			reply("Não foi possível salvar a imagem. Sua foto anterior foi preservada.")
			return
		}
		reply("🖼️ *IMAGO — NOVA IMAGEM DE PERFIL*\n\nSua imagem foi registrada! Ela aparecerá no seu PERSONA e nos cartões VICTOR e PODIUM.\n\nEnvie outra imagem com !$imago para substituí-la, ou use !$imago delere para removê-la.")
		return
	}
	switch args {
	case "permittere", "autorizar":
		if err := game.SetPortraitConsent(ctx, actor.IDs, true); err != nil {
			reply("Não foi possível registrar sua autorização.")
			return
		}
		reply("🖼️ *IMAGO*\nSua foto do WhatsApp poderá aparecer nos cartões quando você não tiver uma imagem personalizada.")
	case "revocare", "revogar", "delere", "remover":
		if err := game.SetPortraitConsent(ctx, actor.IDs, false); err != nil {
			reply("Não foi possível remover sua imagem.")
			return
		}
		reply("🛡️ *IMAGO — IMAGEM REMOVIDA*\nSua imagem personalizada foi removida e a utilização da foto do WhatsApp foi desativada. Novos cartões usarão o selo. Imagens já enviadas não são recolhidas.")
	case "":
		state, err := game.GetPortrait(ctx, actor.IDs)
		if err != nil {
			reply("Não foi possível consultar sua imagem de perfil.")
			return
		}
		label := "Selo do Collegium"
		if len(state.JPEG) > 0 {
			label = "Imagem personalizada"
		} else if state.WhatsAppAllowed {
			label = "Foto do WhatsApp, quando disponível"
		}
		reply("🖼️ *IMAGO*\nImagem atual: " + label + ".\n\n• Envie uma imagem com a legenda !$imago para definir ou substituir seu retrato no PERSONA, VICTOR e PODIUM dos dois grupos.\n• !$imago delere — remover a imagem.\n• !$imago permittere — permitir a foto do WhatsApp como alternativa.\nVocê também pode enviar a imagem no privado do bot, se for membro do grupo principal.")
	default:
		reply("Envie uma imagem com a legenda !$imago, ou use !$imago delere para remover a sua imagem.")
	}
}
