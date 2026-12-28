package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/scripture"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const ScriptureCommand = "!$scriptura"
const VerbumCommand = "!$verbum"

type ScriptureAPI interface {
	Fetch(context.Context, scripture.Reference) ([]scripture.Verse, error)
}

func (h *Handler) handleScripture(ctx context.Context, cmd, args string, reply func(string, string)) {
	if cmd == ScriptureCommand {
		if args != "" {
			reply("Uso: !$scriptura — ver os livros e suas abreviações.", "")
			return
		}
		for _, guide := range scripture.Guide() {
			for _, part := range updates.Split(guide, 2800) {
				reply(part, "")
			}
		}
		return
	}
	ref, e := scripture.Parse(args)
	if e != nil {
		reply("📖 Referência inválida. Use *!$verbum Jo 3,16* ou um intervalo de até dez versículos. Consulte *!$scriptura* para ver os livros e suas abreviações.", "")
		return
	}
	if h.Scripture == nil {
		reply("A consulta das Escrituras está temporariamente indisponível.", "")
		return
	}
	verses, e := h.Scripture.Fetch(ctx, ref)
	if e != nil {
		switch {
		case errors.Is(e, scripture.ErrNotFound):
			reply("📖 O versículo solicitado não foi encontrado nesta edição. Confira a referência e a numeração da Vulgata.", "")
		case errors.Is(e, scripture.ErrMerged):
			reply("📖 Nesta edição, um dos versículos solicitados está unido ao versículo anterior. Consulte também o versículo anterior.", "")
		default:
			reply("📖 Não foi possível consultar as Escrituras neste momento. Tente novamente mais tarde.", "")
		}
		return
	}
	var body strings.Builder
	for i, v := range verses {
		if i > 0 {
			body.WriteString("\n\n")
		}
		if len(verses) > 1 {
			fmt.Fprintf(&body, "*%d.* ", v.Number)
		}
		body.WriteString(strings.TrimSpace(v.Text))
	}
	parts := updates.Split(body.String(), 2600)
	for i, p := range parts {
		header := "📖 *VERBUM DOMINI*\n\n*" + ref.String() + "*"
		if len(parts) > 1 {
			header += fmt.Sprintf(" — %d/%d", i+1, len(parts))
		}
		reply(header+"\n\n"+p+"\n\n_Padre Antônio Pereira de Figueiredo — Bíblia Sagrada (Vulgata)._\nFonte: Emendatio (CC0).", "")
	}
}
