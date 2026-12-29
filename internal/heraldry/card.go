// Package heraldry renders original, offline Certamen cards. No external
// image service or persistent member portrait storage is used.
package heraldry

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type Member struct {
	Name, Accuracy                     string
	Position, Points, Correct, Answers int
	Honors                             []string
	Portrait                           image.Image
}

type Card struct {
	Champion                      bool
	Heading, Period, Area, Footer string
	Members                       []Member
}

var (
	oxblood   = color.RGBA{73, 20, 25, 255}
	wine      = color.RGBA{103, 35, 38, 255}
	ink       = color.RGBA{57, 28, 22, 255}
	parchment = color.RGBA{244, 230, 192, 255}
	pale      = color.RGBA{255, 244, 213, 255}
	gold      = color.RGBA{203, 158, 75, 255}
	bronze    = color.RGBA{151, 99, 57, 255}
	muted     = color.RGBA{118, 78, 53, 255}
	silver    = color.RGBA{171, 178, 170, 255}
)
var fontOnce sync.Once
var serif, serifBold *opentype.Font

func fonts() {
	fontOnce.Do(func() {
		// Debian's DejaVu Serif is installed in the production container.
		// Standalone installs can still render with bundled Go fonts.
		load := func(path string, fallback []byte) *opentype.Font {
			if data, err := os.ReadFile(path); err == nil {
				if f, err := opentype.Parse(data); err == nil {
					return f
				}
			}
			f, _ := opentype.Parse(fallback)
			return f
		}
		serif = load("/usr/share/fonts/truetype/dejavu/DejaVuSerif.ttf", goregular.TTF)
		serifBold = load("/usr/share/fonts/truetype/dejavu/DejaVuSerif-Bold.ttf", gobold.TTF)
	})
}

type faceKey struct {
	size int
	bold bool
}
type canvas struct {
	*image.RGBA
	faces map[faceKey]font.Face
}

func (c *canvas) face(size int, bold bool) font.Face {
	k := faceKey{size, bold}
	if f := c.faces[k]; f != nil {
		return f
	}
	base := serif
	if bold {
		base = serifBold
	}
	f, err := opentype.NewFace(base, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	c.faces[k] = f
	return f
}
func (c *canvas) rect(x, y, w, h int, col color.Color) {
	if w > 0 && h > 0 {
		draw.Draw(c.RGBA, image.Rect(x, y, x+w, y+h), image.NewUniform(col), image.Point{}, draw.Src)
	}
}
func (c *canvas) frame(x, y, w, h, t int, col color.Color) {
	c.rect(x, y, w, t, col)
	c.rect(x, y+h-t, w, t, col)
	c.rect(x, y, t, h, col)
	c.rect(x+w-t, y, t, h, col)
}
func (c *canvas) line(x0, y0, x1, y1, t int, col color.Color) {
	dx, dy := x1-x0, y1-y0
	steps := max(abs(dx), abs(dy))
	if steps == 0 {
		c.rect(x0, y0, t, t, col)
		return
	}
	for i := 0; i <= steps; i++ {
		c.rect(x0+dx*i/steps-t/2, y0+dy*i/steps-t/2, t, t, col)
	}
}
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
func (c *canvas) disc(x, y, r int, col color.Color) {
	for yy := -r; yy <= r; yy++ {
		d := int(math.Sqrt(float64(r*r - yy*yy)))
		c.rect(x-d, y+yy, 2*d+1, 1, col)
	}
}
func (c *canvas) diamond(x, y, r int, col color.Color) {
	for yy := -r; yy <= r; yy++ {
		w := r - abs(yy)
		c.rect(x-w, y+yy, 2*w+1, 1, col)
	}
}
func (c *canvas) cross(x, y, r int, col color.Color) {
	c.diamond(x, y, r, col)
	c.diamond(x, y, r-5, oxblood)
	c.rect(x-3, y-r+9, 6, 2*r-18, col)
	c.rect(x-r+9, y-3, 2*r-18, 6, col)
}

// text fits by reducing type size, then ellipsizing only if needed.
func (c *canvas) text(s string, x, y, maxWidth, size, minSize int, bold bool, col color.Color) {
	s = strings.Join(strings.Fields(s), " ")
	f := c.face(size, bold)
	if f == nil {
		return
	}
	for size > minSize && font.MeasureString(f, s).Ceil() > maxWidth {
		size--
		f = c.face(size, bold)
		if f == nil {
			return
		}
	}
	r := []rune(s)
	for len(r) > 1 && font.MeasureString(f, s).Ceil() > maxWidth {
		r = r[:len(r)-1]
		s = string(r) + "…"
	}
	width := font.MeasureString(f, s).Ceil()
	d := font.Drawer{Dst: c.RGBA, Src: image.NewUniform(col), Face: f, Dot: fixed.P(x-width/2, y+f.Metrics().Ascent.Ceil())}
	d.DrawString(s)
}
func (c *canvas) rule(y int) {
	c.rect(130, y, 360, 2, gold)
	c.rect(590, y, 360, 2, gold)
	c.diamond(540, y+1, 13, gold)
	c.diamond(540, y+1, 6, oxblood)
}
func (c *canvas) panel(x, y, w, h int, accent color.Color) {
	c.rect(x+6, y+8, w, h, ink)
	c.rect(x, y, w, h, parchment)
	c.frame(x, y, w, h, 4, accent)
	c.frame(x+12, y+12, w-24, h-24, 2, bronze)
	for _, p := range [][2]int{{x + 18, y + 18}, {x + w - 18, y + 18}, {x + 18, y + h - 18}, {x + w - 18, y + h - 18}} {
		c.diamond(p[0], p[1], 8, accent)
	}
}
func rankColor(rank int) color.RGBA {
	switch rank {
	case 1:
		return gold
	case 2:
		return silver
	default:
		return bronze
	}
}
func rankRoman(rank int) string {
	switch rank {
	case 1:
		return "I"
	case 2:
		return "II"
	case 3:
		return "III"
	default:
		return fmt.Sprint(rank)
	}
}
func (c *canvas) portrait(m Member, x, y, r int) {
	col := rankColor(m.Position)
	for i := 0; i < 16; i++ {
		a := float64(i) * math.Pi / 8
		x1 := x + int(float64(r+8)*math.Cos(a))
		y1 := y + int(float64(r+8)*math.Sin(a))
		x2 := x + int(float64(r+23)*math.Cos(a))
		y2 := y + int(float64(r+23)*math.Sin(a))
		c.line(x1, y1, x2, y2, 3, col)
	}
	c.disc(x, y, r+10, ink)
	c.disc(x, y, r+7, col)
	c.disc(x, y, r+2, oxblood)
	if m.Portrait != nil && !m.Portrait.Bounds().Empty() {
		src := m.Portrait.Bounds()
		n := min(src.Dx(), src.Dy())
		crop := image.Rect(src.Min.X+(src.Dx()-n)/2, src.Min.Y+(src.Dy()-n)/2, src.Min.X+(src.Dx()-n)/2+n, src.Min.Y+(src.Dy()-n)/2+n)
		target := image.NewRGBA(image.Rect(0, 0, 2*r, 2*r))
		draw.Draw(target, target.Bounds(), image.NewUniform(oxblood), image.Point{}, draw.Src)
		xdraw.CatmullRom.Scale(target, target.Bounds(), m.Portrait, crop, draw.Over, nil)
		for yy := 0; yy < 2*r; yy++ {
			for xx := 0; xx < 2*r; xx++ {
				dx, dy := xx-r, yy-r
				if dx*dx+dy*dy <= r*r {
					c.Set(x-r+xx, y-r+yy, target.At(xx, yy))
				}
			}
		}
	} else {
		// Institutional book seal, not a fabricated portrait.
		c.disc(x, y, r, oxblood)
		w := r * 7 / 10
		h := r / 2
		c.rect(x-w, y-h/2, w-4, h, pale)
		c.rect(x+4, y-h/2, w-4, h, pale)
		c.frame(x-w, y-h/2, w-4, h, 3, gold)
		c.frame(x+4, y-h/2, w-4, h, 3, gold)
		for i := 1; i < 4; i++ {
			yy := y - h/2 + i*h/4
			c.rect(x-w+9, yy, w-22, 2, muted)
			c.rect(x+12, yy, w-22, 2, muted)
		}
		c.diamond(x, y-h/2-20, 12, gold)
	}
	c.disc(x+r*3/4, y+r*3/4, 38, ink)
	c.disc(x+r*3/4, y+r*3/4, 34, col)
	c.text(rankRoman(m.Position), x+r*3/4, y+r*3/4-24, 60, 32, 24, true, ink)
}
func honorLabel(s string) string {
	if i := strings.LastIndex(s, " ("); i >= 0 {
		return s[:i]
	}
	if i := strings.LastIndex(s, " — "); i >= 0 && strings.HasSuffix(s, "acertos") {
		return s[:i]
	}
	return s
}
func (c *canvas) honors(m Member, x, y, width, maxLines, size int) {
	if len(m.Honors) == 0 {
		c.text("Sem distinções conquistadas", x, y, width, size, size-4, false, muted)
		return
	}
	n := min(maxLines, len(m.Honors))
	for i := 0; i < n; i++ {
		c.text(honorLabel(m.Honors[i]), x, y+i*(size+11), width, size, size-6, false, ink)
	}
	if extra := len(m.Honors) - n; extra > 0 {
		label := fmt.Sprintf("+ %d distinções no perfil", extra)
		if extra == 1 {
			label = "+ 1 distinção no perfil"
		}
		c.text(label, x, y+n*(size+11), width, size-3, size-6, false, muted)
	}
}

func Render(card Card) ([]byte, error) {
	if len(card.Members) == 0 || len(card.Members) > 3 {
		return nil, fmt.Errorf("invalid member count")
	}
	fonts()
	w, h := 1080, 1450
	single := len(card.Members) == 1
	if !single {
		h = 300 + len(card.Members)*400 + 112
	}
	c := &canvas{RGBA: image.NewRGBA(image.Rect(0, 0, w, h)), faces: map[faceKey]font.Face{}}
	defer func() {
		for _, f := range c.faces {
			f.Close()
		}
	}()
	c.rect(0, 0, w, h, oxblood)
	c.frame(19, 19, w-38, h-38, 4, gold)
	c.frame(33, 33, w-66, h-66, 2, gold)
	for _, p := range [][2]int{{52, 52}, {w - 52, 52}, {52, h - 52}, {w - 52, h - 52}} {
		c.cross(p[0], p[1], 24, gold)
	}
	c.text("COLLEGIUM VERITATIS", 540, 50, 890, 31, 25, true, gold)
	c.text(card.Heading, 540, 90, 910, 79, 44, true, pale)
	c.text(card.Period, 540, 188, 900, 29, 23, false, pale)
	c.text(card.Area, 540, 224, 900, 28, 22, true, gold)
	c.rule(270)
	if single {
		m := card.Members[0]
		c.panel(90, 308, 900, 1040, rankColor(m.Position))
		c.portrait(m, 540, 565, 192)
		c.text(m.Name, 540, 788, 820, 60, 36, true, ink)
		c.text(fmt.Sprintf("%d pts", m.Points), 540, 865, 810, 73, 47, true, wine)
		c.text(fmt.Sprintf("%d/%d acertos · %s", m.Correct, m.Answers, m.Accuracy), 540, 958, 810, 29, 24, false, muted)
		c.rect(190, 1012, 700, 2, bronze)
		c.text("DISTINÇÕES HONORÍFICAS", 540, 1030, 810, 28, 24, true, wine)
		c.honors(m, 540, 1075, 800, 5, 29)
	} else {
		for i, m := range card.Members {
			y := 302 + i*400
			c.panel(72, y, 936, 376, rankColor(m.Position))
			c.portrait(m, 270, y+188, 127)
			c.text(m.Name, 697, y+38, 510, 41, 27, true, ink)
			c.text(fmt.Sprintf("%d pts", m.Points), 697, y+101, 510, 54, 35, true, wine)
			c.text(fmt.Sprintf("%d/%d acertos · %s", m.Correct, m.Answers, m.Accuracy), 697, y+171, 510, 27, 23, false, muted)
			c.rect(470, y+221, 454, 2, bronze)
			c.honors(m, 697, y+242, 500, 2, 24)
		}
	}
	c.text(card.Footer, 540, h-75, 930, 26, 20, false, pale)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, c.RGBA, &jpeg.Options{Quality: 91}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
