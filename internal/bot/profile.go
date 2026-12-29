package bot

import (
	"context"
	"fmt"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const ProfileCommand = "!$persona"

// Derive roles from the current private roster, not from self-declared names
// or from an earlier cached title. WhatsApp admin is a separate attribute.
func profileRoles(g governance.Roster, target Participant, ps []Participant) (string, string) {
	var roles []string
	name := ""
	resolved := func(id string) bool {
		if id == "" {
			return false
		}
		m, ok := g.Members[id]
		if !ok {
			return false
		}
		p, ok := match(m.IDs, ps)
		if ok && p.Primary != "" && p.Primary == target.Primary {
			if name == "" {
				name = m.Name
			}
			return true
		}
		return false
	}
	if resolved(g.Monarch) {
		roles = append(roles, "Monarca")
	}
	for _, id := range g.Administrators {
		if resolved(id) {
			roles = append(roles, "Administrador")
			break
		}
	}
	if resolved(g.Director) {
		roles = append(roles, "Diretor")
	}
	for _, id := range g.Editorial {
		if resolved(id) {
			roles = append(roles, "Conselho Editorial")
			break
		}
	}
	if len(roles) == 0 {
		roles = append(roles, "Membro")
		// Ordinary members may have an institutional display name too.
		for id := range g.Members {
			if resolved(id) {
				break
			}
		}
	}
	return strings.Join(roles, " · "), name
}

func (h *Handler) handleProfile(ctx context.Context, m Message, args string, actor Participant, ps []Participant, reply func(string, string), logf func(string, ...any)) {
	if h.Provocation == nil {
		reply("Perfis indisponíveis.", "")
		return
	}
	target := actor
	if args != "" {
		if len(m.Mentioned) != 1 || len(strings.Fields(args)) != 1 || !strings.HasPrefix(args, "@") {
			reply("Uso: !$persona ou !$persona @membro. Use uma menção real.", "")
			return
		}
		var ok bool
		target, ok = match(m.Mentioned, ps)
		if !ok || target.Primary == "" {
			reply("Não foi possível identificar o membro no grupo.", "")
			return
		}
	}
	stats, areas, err := h.Provocation.ProfileDetails(ctx, target.IDs)
	if err != nil {
		logf("profile statistics query failed: %v", err)
		reply("Não foi possível consultar o perfil.", "")
		return
	}
	role := "Indisponível"
	name := target.Name
	if h.Governance != nil {
		g, e := h.Governance.Read(ctx, "")
		if e == nil {
			var officialName string
			role, officialName = profileRoles(g, target, ps)
			if officialName != "" {
				name = officialName
			}
		} else {
			logf("profile governance query failed: %v", e)
		}
	}
	if name == "" && args == "" {
		name = m.PushName
	}
	name = ledger.Clean(name, 80)
	if name == "" {
		name = "Membro"
	}
	admin := "Não"
	if target.Admin {
		admin = "Sim"
	}
	rate := "Sem respostas contabilizadas"
	if stats.Total() > 0 {
		rate = strings.ReplaceAll(fmt.Sprintf("%.1f%%", 100*float64(stats.Correct)/float64(stats.Total())), ".", ",")
	}
	var areaText strings.Builder
	areaText.WriteString("\n\n📚 *Desempenho por área*")
	if len(areas) == 0 {
		areaText.WriteString("\nSem respostas por área.")
	}
	for _, a := range areas {
		fmt.Fprintf(&areaText, "\n• %s: %d/%d (%s) — %d pts", provocation.CategoryLabel(a.Category), a.Correct, a.Total(), a.Accuracy(), a.Points())
	}
	var honorsText strings.Builder
	honorsText.WriteString("\n\n🎖️ *Distinções honoríficas*")
	honors := provocation.Honors(stats, areas)
	if len(honors) == 0 {
		honorsText.WriteString("\nNenhuma distinção conquistada ainda.")
	}
	for _, honor := range honors {
		fmt.Fprintf(&honorsText, "\n• %s", honor)
	}
	text := fmt.Sprintf("🏛️ *PERSONA — %s*\n\n*Cargo institucional:* %s\n*Administrador do WhatsApp:* %s\n\n📚 *Curiositates — desempenho*\nRespostas: %d\nAcertos: %d\nErros: %d\nAproveitamento: %s\n\n🏅 *Pontuação líquida:* %d pts\nPontos por acertos: +%d pts\nBônus de velocidade: +%d pts\nPontos perdidos por erros: %d pts\n\n⏱️ *Tempos de resposta*\nTempo médio: %s\nMédia dos acertos: %s\nAcerto mais rápido: %s\nTempos registrados: %d/%d%s%s\n\n_Apenas desafios encerrados são contabilizados._", name, role, admin, stats.Total(), stats.Correct, stats.Wrong, rate, stats.Points(), stats.BasePoints(), stats.SpeedBonus, -stats.PenaltyPoints, stats.AverageResponse(), stats.AverageCorrect(), stats.BestCorrect(), stats.TimedAnswers, stats.Total(), areaText.String(), honorsText.String())
	if sender, ok := h.API.(imageAPI); ok {
		state, e := h.Provocation.GetPortrait(ctx, target.IDs)
		if e == nil && len(state.JPEG) > 0 {
			parts := updates.Split(text, 900)
			if len(parts) > 0 {
				if e = sender.ReplyImage(ctx, state.JPEG, parts[0]); e != nil {
					logf("profile image delivery failed")
					return
				}
				for _, part := range parts[1:] {
					reply(part, "")
				}
				return
			}
		}
	}
	reply(text, "")
}
