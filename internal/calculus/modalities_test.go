package calculus

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func ints(text string) []int {
	words := regexp.MustCompile(`[0-9]+`).FindAllString(text, -1)
	out := make([]int, len(words))
	for i, word := range words {
		out[i], _ = strconv.Atoi(word)
	}
	return out
}

func TestGeneratedFractions(t *testing.T) {
	for _, level := range []Difficulty{Easy, Medium, Hard} {
		for i := 0; i < 200; i++ {
			p := generateProblem(Fractions, level)
			n := ints(p.expression)
			a := big.NewRat(int64(n[0]), int64(n[1]))
			var expected *big.Rat
			if strings.Contains(p.expression, " de ") {
				expected = a.Mul(a, big.NewRat(int64(n[2]), 1))
			} else {
				b := big.NewRat(int64(n[2]), int64(n[3]))
				switch {
				case strings.Contains(p.expression, "+"):
					expected = a.Add(a, b)
				case strings.Contains(p.expression, "−"):
					expected = a.Sub(a, b)
				case strings.Contains(p.expression, "×"):
					expected = a.Mul(a, b)
				case strings.Contains(p.expression, "÷"):
					expected = a.Quo(a, b)
				default:
					t.Fatal("unsupported expression", p.expression)
				}
			}
			if expected.Cmp(p.answer) != 0 || p.explanation == "" {
				t.Fatal("invalid fraction", p)
			}
		}
	}
}

func TestGeneratedSequences(t *testing.T) {
	for _, level := range []Difficulty{Easy, Medium, Hard} {
		for i := 0; i < 200; i++ {
			p := generateProblem(Sequences, level)
			n := ints(p.expression)
			if len(n) != 6 || !p.answer.IsInt() || !strings.HasSuffix(p.expression, ", ?") {
				t.Fatal("invalid sequence", p)
			}
			explanation := p.explanation
			var next int
			switch {
			case strings.HasPrefix(explanation, "Alterne"):
				// Six given terms; next operation is multiplication by 2.
				next = 2*n[5]
			case strings.HasPrefix(explanation, "Cada termo"):
				next = n[5]+n[4]
			case strings.HasPrefix(explanation, "Multiplique"):
				next = 2*n[5]
			case strings.HasPrefix(explanation, "Quadrados"):
				// The next difference between squares grows by 2.
				next = 2*n[5]-n[4]+2
			case strings.HasPrefix(explanation, "Produtos"):
				next = 2*n[5]-n[4]+2
			case strings.HasPrefix(explanation, "As diferenças"):
				inc := n[5]-2*n[4]+n[3]
				next = 2*n[5]-n[4]+inc
			case strings.Contains(explanation, "depois"):
				next = 2*n[5]-n[4]+1
			case strings.HasPrefix(explanation, "Some"):
				next = 2*n[5]-n[4]
			default:
				t.Fatal("missing rule", p)
			}
			if int64(next) != p.answer.Num().Int64() {
				t.Fatal("incorrect sequence", p, next)
			}
		}
	}
}

func TestGeneratedRiddles(t *testing.T) {
	for _, level := range []Difficulty{Easy, Medium, Hard} {
		for i := 0; i < 200; i++ {
			p := generateProblem(Riddles, level)
			n := ints(p.expression)
			var expected int
			switch {
			case strings.Contains(p.expression, "caneta"):
				expected = (n[0]-n[1])/2
			case strings.Contains(p.expression, "estantes"):
				expected = n[0]*n[1]-n[2]
			case strings.Contains(p.expression, "coelhos"):
				expected = (n[1]-2*n[0])/2
			case strings.Contains(p.expression, "idades"):
				expected = (n[0]-n[1])/2
			case strings.Contains(p.expression, "recebeu 25%"):
				expected = n[0]*3/4
			case strings.Contains(p.expression, "domingo"):
				// The printed fraction is 1/d. Half the original books
				// remain, and then (d-1)/d of that half remain.
				if len(n) != 3 || n[1] != 1 || n[2] < 2 {
					t.Fatalf("invalid donation puzzle operands: %v", n)
				}
				total, divisor := n[0], n[2]
				half := total / 2
				expected = half * (divisor - 1) / divisor
			case strings.Contains(p.expression, "progressão"):
				expected = n[1]/3+n[0]
			case strings.Contains(p.expression, "aumento de 25%"):
				expected = n[0]
			default:
				t.Fatal("unknown riddle", p.expression)
			}
			if p.answer.Cmp(big.NewRat(int64(expected), 1)) != 0 || p.explanation == "" || expected < 0 {
				t.Fatalf("invalid riddle %q: generated %s, independently calculated %d (operands %v)", p.expression, p.answer.RatString(), expected, n)
			}
		}
	}
}
