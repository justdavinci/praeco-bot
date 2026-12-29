package heraldry

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderCards(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 100, 150))
	for y := 0; y < 150; y++ {
		for x := 0; x < 100; x++ {
			photo.Set(x, y, color.RGBA{uint8(70 + x), uint8(80 + y), 125, 255})
		}
	}
	members := []Member{
		{Name: "Emília de Almeida", Position: 1, Points: 1250, Correct: 12, Answers: 17, Accuracy: "70,6%", Honors: []string{"Tiro — 10 acertos", "Peritus — Filosofia (20 acertos)", "Peritissimus — Línguas e etimologia (50 acertos)", "Peritus — História (20 acertos)", "Peritus — Astronomia (20 acertos)", "Peritus — Matemática (20 acertos)"}, Portrait: photo},
		{Name: "Victor", Position: 2, Points: 1050, Correct: 11, Answers: 13, Accuracy: "84,6%", Honors: []string{"Tiro — 10 acertos"}},
		{Name: strings.Repeat("Longo Nome ", 8), Position: 3, Points: 800, Correct: 9, Answers: 12, Accuracy: "75,0%"},
	}
	for _, n := range []int{1, 2, 3} {
		c := Card{Champion: n == 1, Heading: "PODIUM", Period: "Semanal · 28/12/2026 a 03/01/2027", Area: "Línguas e etimologia", Footer: "Classificação atual", Members: members[:n]}
		if n == 1 {
			c.Heading = "VICTOR"
		}
		jpg, err := Render(c)
		if err != nil {
			t.Fatal(err)
		}
		im, err := jpeg.Decode(bytes.NewReader(jpg))
		if err != nil || im.Bounds().Dx() != 1080 || im.Bounds().Dy() < 1000 || len(jpg) > 4<<20 {
			t.Fatal(n, err, len(jpg))
		}
		if path := os.Getenv("PRAECO_TEST_CARD_DIR"); path != "" {
			if err = os.WriteFile(filepath.Join(path, c.Heading+".jpg"), jpg, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
