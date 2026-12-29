package fabula

// Each opening is original and deliberately leaves the plot unresolved.
var openings = map[string][]string{
	"medieval": {
		"Ao cair da noite, um copista encontrou, nas margens de um manuscrito, uma mensagem escrita com a sua própria caligrafia.",
		"Os sinos da abadia tocaram à meia-noite, embora ninguém estivesse na torre.",
		"Um cavaleiro regressou ao castelo trazendo uma carta que só poderia ser aberta por alguém que nunca tivesse mentido.",
		"Na feira do reino, um peregrino oferecia mapas de lugares que ainda não existiam.",
		"Um jovem aprendiz recebeu do mestre a tarefa de encontrar um livro que ninguém jamais havia escrito.",
		"Quando a ponte levadiça se abriu, o mensageiro revelou que trazia notícias de um reino desaparecido havia cem anos.",
	},
	"absurda": {
		"Naquela manhã, todas as portas da cidade passaram a exigir uma resposta correta a um silogismo antes de se abrirem.",
		"Um pato de cartola assumiu a cátedra de lógica e exigiu que todos os alunos lhe chamassem professor.",
		"O calendário declarou independência e decidiu que os domingos seriam governados por uma assembleia de relógios.",
		"Um homem comprou um espelho que refletia apenas acontecimentos do dia seguinte, mas detestava segundas-feiras.",
		"A biblioteca acordou convencida de que os livros deviam ler as pessoas, e não o contrário.",
		"O prefeito descobriu que a lua lhe havia enviado uma cobrança por excesso de contemplação.",
	},
	"humoristica": {
		"O monarca marcou uma reunião solene para decidir quem havia comido o último pão de queijo.",
		"Um estudante tentou impressionar o professor com uma citação em latim, até perceber que estava recitando uma receita de sopa.",
		"Na disputa de retórica do reino, o favorito esqueceu o discurso e começou a defender uma opinião que não era sua.",
		"Um bibliotecário encontrou três filósofos discutindo havia horas sobre quem deveria fechar a janela.",
		"O mensageiro entrou na sala do trono com uma expressão grave: a carta do inimigo estava escrita em letra ilegível.",
		"Um aprendiz de escriba descobriu que sua pena tinha a péssima mania de corrigir a gramática do rei em público.",
	},
	"filosofica": {
		"Um viajante chegou a uma aldeia onde ninguém pronunciava a palavra 'verdade', embora todos afirmassem conhecê-la.",
		"À entrada da academia havia uma inscrição: só poderia entrar quem fosse capaz de reconhecer aquilo que ignorava.",
		"Um filósofo encontrou duas cartas de conselhos absolutamente contraditórios, ambas assinadas pelo mesmo mestre.",
		"Em certa cidade, cada pessoa recebia ao nascer uma única pergunta, à qual deveria dedicar a vida inteira.",
		"Um velho artesão perguntou ao discípulo se a beleza existiria mesmo que ninguém fosse capaz de contemplá-la.",
		"Dois amigos juraram buscar juntos a sabedoria; no primeiro dia, descobriram que discordavam sobre o que ela era.",
	},
}

var genres = []string{"medieval", "absurda", "humoristica", "filosofica"}

func label(genre string) string {
	switch genre {
	case "medieval":
		return "Medieval"
	case "absurda":
		return "Absurda"
	case "humoristica":
		return "Humorística"
	case "filosofica":
		return "Filosófica"
	}
	return ""
}
