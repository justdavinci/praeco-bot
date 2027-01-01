package calculus

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

func generateFraction(level Difficulty) problem {
	switch level {
	case Easy:
		d := between(2, 9)
		a := between(1, d-1)
		if rand.IntN(2) == 0 {
			q := between(4, 15)
			return integerProblem(fmt.Sprintf("%d/%d de %d", a, d, d*q), a*q,
				fmt.Sprintf("%d ÷ %d = %d; %d × %d = %d.", d*q, d, q, q, a, a*q))
		}
		b := between(1, d-1)
		return rationalProblem(fmt.Sprintf("%d/%d + %d/%d", a, d, b, d), a+b, d,
			"Os denominadores são iguais: somam-se os numeradores e simplifica-se.")
	case Hard:
		a, b, c, d := between(2, 7), between(3, 9), between(2, 7), between(3, 9)
		if rand.IntN(2) == 0 {
			return rationalProblem(fmt.Sprintf("(%d/%d) × (%d/%d)", a, b, c, d), a*c, b*d,
				"Multiplique os numeradores entre si e os denominadores entre si; simplifique.")
		}
		return rationalProblem(fmt.Sprintf("(%d/%d) ÷ (%d/%d)", a, b, c, d), a*d, b*c,
			"Dividir por uma fração equivale a multiplicar pelo seu inverso.")
	default:
		pairs := [][2]int{{2, 3}, {3, 4}, {3, 5}, {4, 6}, {5, 10}, {4, 8}}
		pair := pairs[rand.IntN(len(pairs))]
		b, d := pair[0], pair[1]
		a, c := between(1, b-1), between(1, d-1)
		if rand.IntN(2) == 0 {
			return rationalProblem(fmt.Sprintf("%d/%d + %d/%d", a, b, c, d), a*d+c*b, b*d,
				"Reduza as parcelas a um denominador comum, some os numeradores e simplifique.")
		}
		return rationalProblem(fmt.Sprintf("%d/%d − %d/%d", a, b, c, d), a*d-c*b, b*d,
			"Reduza as parcelas a um denominador comum, subtraia os numeradores e simplifique.")
	}
}

func sequenceProblem(values []int, explanation string) problem {
	var parts []string
	for _, n := range values[:len(values)-1] {
		parts = append(parts, strconv.Itoa(n))
	}
	return integerProblem(strings.Join(parts, ", ")+", ?", values[len(values)-1], explanation)
}

func generateSequence(level Difficulty) problem {
	// Six visible terms leave enough evidence for familiar, simple patterns.
	values := make([]int, 7)
	values[0] = between(2, 9)
	switch level {
	case Easy:
		step := between(3, 12)
		if rand.IntN(2) == 0 {
			for i := 1; i < len(values); i++ {
				values[i] = values[i-1] + step
			}
			return sequenceProblem(values, fmt.Sprintf("Some %d a cada termo.", step))
		}
		for i := 1; i < len(values); i++ {
			values[i] = values[i-1] * 2
		}
		return sequenceProblem(values, "Multiplique cada termo por 2.")
	case Hard:
		switch rand.IntN(3) {
		case 0:
			step := between(2, 8)
			for i := 1; i < len(values); i++ {
				if i%2 == 1 {
					values[i] = values[i-1] + step
				} else {
					values[i] = values[i-1] * 2
				}
			}
			return sequenceProblem(values, fmt.Sprintf("Alterne entre somar %d e multiplicar por 2.", step))
		case 1:
			values[1] = between(10, 15)
			for i := 2; i < len(values); i++ {
				values[i] = values[i-1] + values[i-2]
			}
			return sequenceProblem(values, "Cada termo é a soma dos dois anteriores.")
		default:
			step, increment := between(2, 5), between(2, 4)
			for i := 1; i < len(values); i++ {
				values[i] = values[i-1] + step + (i-1)*increment
			}
			return sequenceProblem(values, fmt.Sprintf("As diferenças começam em %d e aumentam de %d em %d.", step, increment, increment))
		}
	default:
		switch rand.IntN(3) {
		case 0:
			start := between(2, 5)
			for i := range values {
				n := start + i
				values[i] = n * n
			}
			return sequenceProblem(values, "Quadrados de números inteiros consecutivos.")
		case 1:
			start := between(1, 4)
			for i := range values {
				n := start + i
				values[i] = n * (n+1)
			}
			return sequenceProblem(values, "Produtos de dois inteiros consecutivos: n × (n + 1).")
		default:
			step := between(1, 5)
			for i := 1; i < len(values); i++ {
				values[i] = values[i-1] + step + i - 1
			}
			return sequenceProblem(values, fmt.Sprintf("Some %d, depois %d, %d e assim por diante.", step, step+1, step+2))
		}
	}
}

func generateClassicRiddle(level Difficulty) problem {
	switch level {
	case Easy:
		x, diff := between(4, 15), between(10, 40)
		if rand.IntN(2) == 0 {
			return integerProblem(fmt.Sprintf("Um livro e uma caneta custam juntos R$ %d. O livro custa R$ %d a mais que a caneta. Quanto custa a caneta, em reais?", 2*x+diff, diff), x,
				fmt.Sprintf("Subtraia a diferença do total: %d − %d = %d. Divida por 2.", 2*x+diff, diff, 2*x))
		}
		n, k := between(5, 15), between(3, 8)
		return integerProblem(fmt.Sprintf("Há %d estantes, cada uma com %d livros. Foram retirados %d livros no total. Quantos restaram?", n, k, x), n*k-x,
			fmt.Sprintf("Primeiro calcule %d × %d; depois subtraia %d.", n, k, x))
	case Hard:
		switch rand.IntN(3) {
		case 0:
			small, transferred := between(12, 30), between(3, 10)
			total := 4 * small
			return integerProblem(fmt.Sprintf("Duas estantes têm %d livros juntas. Uma tem o triplo de livros da outra. Transferem-se %d livros da estante maior para a menor. Quantos livros ficam na estante que era maior?", total, transferred), 3*small-transferred,
				fmt.Sprintf("A menor começa com %d livros e a maior com %d. Subtraia %d da quantidade da maior.", small, 3*small, transferred))
		case 1:
			x, diff := between(14, 30), between(3, 12)
			return integerProblem(fmt.Sprintf("Três números inteiros formam uma progressão aritmética de razão %d e somam %d. Qual é o maior deles?", diff, 3*x), x+diff,
				fmt.Sprintf("O termo central é a média: %d ÷ 3 = %d. Some a razão %d.", 3*x, x, diff))
		default:
			q := between(3, 12)
			return integerProblem(fmt.Sprintf("Uma peça custa R$ %d. Recebe um desconto de 20%% e, depois, um aumento de 25%% sobre o preço descontado. Qual é seu preço final em reais?", 25*q), 25*q,
				"Multiplicar por 0,8 e depois por 1,25 equivale a multiplicar por 1; o preço volta ao valor original.")
		}
	default:
		switch rand.IntN(3) {
		case 0:
			chickens, rabbits := between(4, 15), between(3, 12)
			return integerProblem(fmt.Sprintf("Em um cercado há apenas galinhas e coelhos, com %d cabeças e %d patas ao todo. Quantos são os coelhos?", chickens+rabbits, 2*chickens+4*rabbits), rabbits,
				"Conte duas patas por animal; cada coelho tem duas patas adicionais. Divida o excesso de patas por 2.")
		case 1:
			x, diff := between(8, 18), between(12, 25)
			return integerProblem(fmt.Sprintf("A soma das idades de duas pessoas é %d anos. A mais velha tem %d anos a mais. Qual é a idade da mais jovem?", 2*x+diff, diff), x,
				"Subtraia a diferença da soma e divida o resultado por 2.")
		default:
			x := between(6, 25)
			return integerProblem(fmt.Sprintf("Um livro que custava R$ %d recebeu 25%% de desconto. Qual é o novo preço em reais?", 4*x), 3*x,
				"Calcule um quarto do preço e subtraia-o do valor original.")
		}
	}
}
