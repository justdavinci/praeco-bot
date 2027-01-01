package bot

import (
	"fmt"
	"strings"
)

type commandSection string

const (
	generalCommands       commandSection = "Geral"
	institutionalCommands commandSection = "Instituição"
	scriptureCommands     commandSection = "Escrituras"
	certamenCommands      commandSection = "Certamen"
	adminCommands         commandSection = "Administradores"
	monarchCommands       commandSection = "" // intentionally omitted from public help
)

type groupCommand struct {
	name, args, description string
	section                 commandSection
}

// The group command inventory is shared by dispatch recognition, Certamen
// isolation, and public help. New commands must declare their visibility here.
// Private DM commands and emergency controls are registered separately.
var groupCommands = []groupCommand{
	{HelpCommand, "", "Exibir comandos.", generalCommands},
	{HierarchyCommand, "", "Consultar hierarquia institucional.", institutionalCommands},
	{AdministrationCommand, "[categoria |] mensagem", "Enviar mensagem à Administração; também no privado do bot.", institutionalCommands},
	{ListCommand, "", "Consultar advertências vigentes.", institutionalCommands},
	{CalendarCommand, "", "Consultar próximas atividades.", institutionalCommands},
	{AgendaCommand, "", "Consultar atividades restantes de hoje.", institutionalCommands},
	{NextCommand, "", "Consultar a próxima atividade.", institutionalCommands},
	{LiturgyCommand, "", "Consultar a liturgia diária.", scriptureCommands},
	{ScriptureCommand, "", "Guia dos livros bíblicos e abreviações.", scriptureCommands},
	{VerbumCommand, "Jo 3,16", "Consultar versículo ou intervalo bíblico.", scriptureCommands},
	{ProvocationCommand, "[disciplina] [dificuldade] [tempo]", "Desafio intelectual.", certamenCommands},
	{CurCommand, "[área] [dificuldade] [tempo]", "Desafio de curiosidades.", certamenCommands},
	{CalculusCommand, "[arit|frac|seq|enigma] [dificuldade|solutio|perfil|ranking|conquistas|ajuda]", "Cálculo mental; acertos, erros e ranking de velocidade ao final.", certamenCommands},
	{AenigmaCommand, "[logica|verdade|silogismos|parentesco|atencao] [dificuldade|perfil|ranking|conquistas|ajuda]", "Enigmas com alternativas e classificação própria.", certamenCommands},
	{AnagramCommand, "[pt|latim|solutio|ajuda]", "Desembaralhar uma palavra; responda citando o desafio.", certamenCommands},
	{FabulaCommand, "[estilo|iungere|incipere|status|omittere|finis|ajuda]", "Criar uma história envolvendo vários membros.", certamenCommands},
	{DuellumCommand, "[@membro disciplina|ajuda]", "Duelo intelectual individual e ranking Elo.", certamenCommands},
	{SolutionCommand, "", "Revelar solução (solicitante, administrador ou Monarca).", certamenCommands},
	{ResolutionCommand, "", "Atalho para !$solutio.", certamenCommands},
	{CurSolutionCommand, "", "Encerrar somente as curiosidades.", certamenCommands},
	{AenigmaSolutionCommand, "", "Encerrar o Aenigma e mostrar os resultados.", certamenCommands},
	{CalculusSolutionCommand, "", "Encerrar o Calculus e mostrar os resultados.", certamenCommands},
	{ProvocationStatusCommand, "", "Consultar desafio ativo.", certamenCommands},
	{ProfileCommand, "[@membro]", "Consultar perfil e desempenho.", certamenCommands},
	{RankingCommand, "[período] [área]", "Ranking histórico, semanal ou mensal.", certamenCommands},
	{HonorsCommand, "", "Consultar distinções honoríficas.", certamenCommands},
	{VictorCommand, "[período] [área]", "Campeão ilustrado.", certamenCommands},
	{PodiumCommand, "[período] [área]", "Pódio ilustrado.", certamenCommands},
	{PortraitCommand, "[delere|permittere]", "Definir sua foto enviando uma imagem com a legenda !$imago; também no privado do bot.", certamenCommands},
	{WarnCommand, "@membro motivo", "Emitir advertência (use uma menção real).", adminCommands},
	{RevokeCommand, "M-ID [motivo]", "Revogar uma advertência por ID.", adminCommands},
	{AppointCommand, "", "", monarchCommands},
	{RemoveRoleCommand, "", "", monarchCommands},
	{FormalizeRoleCommand, "", "", monarchCommands},
	{RenewRoleCommand, "", "", monarchCommands},
}

func Known(cmd string) bool {
	for _, entry := range groupCommands {
		if entry.name == cmd {
			return true
		}
	}
	return false
}

func certamenCommand(cmd string) bool {
	for _, entry := range groupCommands {
		if entry.name == cmd {
			return entry.section == generalCommands || entry.section == certamenCommands
		}
	}
	return false
}

func (h *Handler) publicHelp() string {
	var out strings.Builder
	if h.CertamenOnly {
		out.WriteString("⚔️ *CERTAMEN — COMANDOS*\n")
	} else {
		fmt.Fprintf(&out, "🏛️ *%s — COMANDOS*\n", h.Name)
	}

	var section commandSection
	for _, entry := range groupCommands {
		if entry.section == monarchCommands || (h.CertamenOnly && !certamenCommand(entry.name)) {
			continue
		}
		if section != entry.section {
			section = entry.section
			fmt.Fprintf(&out, "\n*%s*\n", section)
		}
		fmt.Fprintf(&out, "*%s*", entry.name)
		if entry.args != "" {
			fmt.Fprintf(&out, " %s", entry.args)
		}
		fmt.Fprintf(&out, " — %s\n", entry.description)
	}
	out.WriteString("\nFiltros: !$classificatio ajuda. Atalho: !$cur ranking.\n")
	if h.RedirectChallenges && !h.CertamenOnly {
		out.WriteString("⚔️ Desafios e resoluções acontecem exclusivamente no grupo Certamen. Use !$cur ajuda lá para ver as modalidades.\n")
	} else {
		out.WriteString("Use !$cur ajuda para áreas e dificuldades; tempo de 1 a 20 min.\n")
	}
	if !h.CertamenOnly {
		fmt.Fprintf(&out, "\nLimite: %d advertências vigentes. O bot não bane membros automaticamente.", h.MaxWarnings)
	}
	return strings.TrimSpace(out.String())
}
