package provocation

import "fmt"

// Distinctions are calculated from completed answers, not appointments.
// Cumulative correct-answer thresholds remain earned as new mistakes occur.
func Honors(total Stats, areas []AreaStats) []string {
	var out []string
	switch {
	case total.Correct >= 150:
		out = append(out, "Magister Certaminis — 150 acertos")
	case total.Correct >= 50:
		out = append(out, "Studiosus — 50 acertos")
	case total.Correct >= 10:
		out = append(out, "Tiro — 10 acertos")
	}
	for _, a := range areas {
		if a.Category == Unclassified || CategoryLabel(a.Category) == "" {
			continue
		}
		if a.Correct >= 50 {
			out = append(out, fmt.Sprintf("Peritissimus — %s (50 acertos)", CategoryLabel(a.Category)))
		} else if a.Correct >= 20 {
			out = append(out, fmt.Sprintf("Peritus — %s (20 acertos)", CategoryLabel(a.Category)))
		}
	}
	return out
}

const HonorsHelp = "🎖️ *HONORES CERTAMINIS*\n\n*Distinções gerais*\n• Tiro — 10 acertos\n• Studiosus — 50 acertos\n• Magister Certaminis — 150 acertos\n\n*Distinções por área*\n• Peritus — 20 acertos na área\n• Peritissimus — 50 acertos na área\n\nO perfil exibe o título mais elevado de cada série. Os títulos são calculados com os acertos de desafios encerrados e são exclusivamente honoríficos. Não conferem cargos ou prerrogativas institucionais. Use !$persona para consultar suas distinções."
