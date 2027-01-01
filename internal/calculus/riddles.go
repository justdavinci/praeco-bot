package calculus

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

// Every family generates original problems with small operands and an exact answer.
// The catalogue assigns difficulty according to the reasoning, not just the operands.
type riddleFamily struct {
	name string
	level Difficulty
	generate func() problem
}

var riddleFamilies = []riddleFamily{
	{"idades", Medium, func() problem { return ageRiddle(between(9, 16), between(4, 10)) }},
	{"proporcionalidade", Easy, func() problem { return proportionRiddle(between(2, 5), between(3, 8), between(2, 4)) }},
	{"combinatória", Medium, func() problem { return handshakeRiddle(between(5, 12)) }},
	{"probabilidade", Hard, func() problem { return diceRiddle(between(3, 11)) }},
	{"geometria", Medium, func() problem { return areaRiddle(10*between(1, 5)) }},
	{"velocidade média", Hard, func() problem { return speedRiddle(15*between(2, 4), 2) }},
	{"trabalho conjunto", Medium, func() problem { k := between(1, 3); return workRiddle(3*k, 6*k) }},
	{"divisibilidade", Hard, func() problem {
		pairs := [][3]int{{2,3,5}, {3,4,5}, {4,5,7}, {2,5,3}, {3,5,7}}
		p := pairs[rand.IntN(len(pairs))]
		return remainderRiddle(p[0], p[1], p[2])
	}},
	{"sistemas", Medium, func() problem { return coinRiddle(between(3, 12), between(3, 12)) }},
	{"princípio das gavetas", Easy, func() problem { return pigeonRiddle(between(2, 4)) }},
	{"crescimento exponencial", Easy, func() problem { return growthRiddle(between(12, 30), between(1, 2)) }},
	{"contagem de algarismos", Hard, func() problem { return digitRiddle(10*between(2, 9)+between(0, 9), between(1, 9)) }},
	{"raciocínio inverso", Easy, func() problem { return inverseRiddle(between(3, 12), between(2, 4), between(2, 6)) }},
	{"ângulos no relógio", Hard, func() problem { return clockRiddle(between(1, 12), 5*between(0, 11)) }},
}

func generateRiddle(level Difficulty) problem {
	var choices []func() problem
	for _, family := range riddleFamilies {
		if family.level == level { choices = append(choices, family.generate) }
	}
	// Keep the existing word problems available, too.
	choices = append(choices, func() problem { return generateClassicRiddle(level) })
	return choices[rand.IntN(len(choices))]()
}

func ageRiddle(y, t int) problem {
	old := 2*y+t
	return integerProblem(fmt.Sprintf("Uma pessoa tem hoje %d anos. Daqui a %d anos, terá exatamente o dobro da idade de outra pessoa. Qual é a idade atual da mais jovem?", old,t), y,
		fmt.Sprintf("Daqui a %d anos, a mais velha terá %d. Divida por 2 e subtraia %d.", t,old+t,t))
}

func proportionRiddle(m, t, k int) problem {
	return integerProblem(fmt.Sprintf("%d máquinas idênticas produzem %d peças em %d minutos. Quanto tempo, em minutos, %d máquinas levarão para produzir %d peças, mantendo o mesmo ritmo?",m,m,t,2*m,2*m*k), t*k,
		fmt.Sprintf("Cada máquina produz uma peça em %d minutos. Cada máquina nova precisa produzir %d peças: multiplique.",t,k))
}

func handshakeRiddle(n int) problem {
	return integerProblem(fmt.Sprintf("Em uma reunião de %d pessoas, cada par de pessoas troca exatamente um aperto de mão. Quantos apertos de mão ocorrem?",n),n*(n-1)/2,
		"Cada pessoa cumprimenta todas as demais; divida por 2 para não contar cada par duas vezes.")
}

func diceRiddle(sum int) problem {
	count := 6
	if sum < 7 { count = sum-1 } else { count = 13-sum }
	return rationalProblem(fmt.Sprintf("Dois dados comuns, justos e independentes, de seis faces numeradas de 1 a 6, são lançados. Qual é a probabilidade de a soma ser %d? Responda como fração.",sum),count,36,
		fmt.Sprintf("Há 36 pares igualmente prováveis, dos quais %d têm essa soma. Simplifique a fração.",count))
}

func areaRiddle(p int) problem {
	return integerProblem(fmt.Sprintf("O lado de um quadrado aumenta %d%%. Em quantos por cento aumenta sua área? Responda apenas com o número, sem o sinal de porcentagem.",p),2*p+p*p/100,
		fmt.Sprintf("A área é proporcional ao quadrado do lado. O aumento percentual vale 2 × %d + %d² ÷ 100.",p,p))
}

func speedRiddle(a, ratio int) problem {
	b := a*ratio
	return rationalProblem(fmt.Sprintf("Um ciclista percorre a ida a %d km/h e a volta a %d km/h, em distâncias iguais e sem paradas. Qual é a velocidade média de todo o percurso, em km/h?",a,b),2*a*b,a+b,
		"Divida a distância total pelo tempo total. Para distâncias iguais, a média é 2 × velocidade da ida × velocidade da volta ÷ soma das velocidades.")
}

func workRiddle(a, b int) problem {
	return rationalProblem(fmt.Sprintf("Um trabalhador conclui sozinho uma tarefa em %d horas, e outro em %d horas. Trabalhando juntos, a ritmos constantes e independentes, em quantas horas concluem a mesma tarefa? Responda com um inteiro ou fração.",a,b),a*b,a+b,
		fmt.Sprintf("Em uma hora fazem juntos 1/%d + 1/%d da tarefa. Inverta essa soma para obter o tempo.",a,b))
}

func remainderRiddle(a,b,c int) problem {
	// The catalogue contains only pairwise coprime positive divisors.
	n := 1
	for n%c != 0 || n%a != 1 || n%b != 1 { n++ }
	return integerProblem(fmt.Sprintf("Qual é o menor inteiro positivo que deixa resto 1 quando dividido por %d ou por %d, e é divisível por %d?",a,b,c),n,
		fmt.Sprintf("Procure números da forma %d × k + 1, começando em k = 0. O primeiro divisível por %d é %d.",a*b,c,n))
}

func coinRiddle(one, half int) problem {
	cents := 100*one+50*half
	return integerProblem(fmt.Sprintf("Uma bolsa contém %d moedas, todas de 50 centavos ou de 1 real, somando R$ %d,%02d. Quantas são as moedas de 1 real?",one+half,cents/100,cents%100),one,
		"Suponha inicialmente que todas valham 50 centavos; cada moeda de 1 real acrescenta 50 centavos. Divida a diferença pelo valor adicional.")
}

func pigeonRiddle(k int) problem {
	return integerProblem(fmt.Sprintf("Quantas pessoas, no mínimo, são necessárias para garantir que pelo menos %d delas façam aniversário no mesmo mês?",k),12*(k-1)+1,
		fmt.Sprintf("Com %d pessoas, ainda podem existir apenas %d por mês. Uma pessoa a mais garante a repetição desejada.",12*(k-1),k-1))
}

func growthRiddle(day, steps int) problem {
	fraction := "metade"
	if steps == 2 { fraction = "um quarto" }
	return integerProblem(fmt.Sprintf("Uma planta aquática dobra a área que ocupa a cada dia. No fim do dia %d, cobre exatamente todo o lago pela primeira vez. Ao fim de qual dia cobria exatamente %s do lago?",day,fraction),day-steps,
		fmt.Sprintf("Volte %d dia(s): a cada dia anterior a área era metade da área seguinte.",steps))
}

func digitRiddle(n,d int) problem {
	count := 0
	for i:=1; i<=n; i++ { count += strings.Count(strconv.Itoa(i),strconv.Itoa(d)) }
	return integerProblem(fmt.Sprintf("Ao escrever todos os números de 1 a %d, inclusive, quantas vezes se escreve o algarismo %d? Conte cada ocorrência separadamente.",n,d),count,
		fmt.Sprintf("Conte separadamente as ocorrências nas dezenas e nas unidades; uma dezena repetida contribui duas vezes se ambas as posições forem %d.",d))
}

func inverseRiddle(x, m, c int) problem {
	return integerProblem(fmt.Sprintf("Pensei em um número, multipliquei por %d, somei %d e obtive %d. Em que número pensei?",m,c,x*m+c),x,
		fmt.Sprintf("Desfaça as operações na ordem inversa: subtraia %d e divida por %d.",c,m))
}

func clockRiddle(h,m int) problem {
	// Twice the angular separation, in half-degree units.
	diff := 60*(h%12)-11*m
	if diff < 0 { diff = -diff }
	diff = min(diff,720-diff)
	return rationalProblem(fmt.Sprintf("Em um relógio analógico ideal, às %02d:%02d, qual é o menor ângulo entre os ponteiros das horas e dos minutos, em graus?",h,m),diff,2,
		"O ponteiro dos minutos gira 6° por minuto; o das horas, 30° por hora mais 0,5° por minuto. Calcule a diferença e use o menor arco.")
}
