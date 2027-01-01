// Package calculus implements a single-round mental arithmetic game.
package calculus

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
)

type Difficulty string

const (
	Easy   Difficulty = "Fácil"
	Medium Difficulty = "Médio"
	Hard   Difficulty = "Difícil"
)

type Mode string

const (
	Arithmetic Mode = "Aritmética"
	Fractions  Mode = "Frações"
	Sequences  Mode = "Sequências numéricas"
	Riddles    Mode = "Enigmas matemáticos"
)

type problem struct {
	expression  string
	answer      *big.Rat
	explanation string
}

func integerProblem(expression string, answer int, explanation string) problem {
	return problem{expression, big.NewRat(int64(answer), 1), explanation}
}

func rationalProblem(expression string, num, den int, explanation string) problem {
	return problem{expression, big.NewRat(int64(num), int64(den)), explanation}
}

func generateProblem(mode Mode, level Difficulty) problem {
	switch mode {
	case Fractions:
		return generateFraction(level)
	case Sequences:
		return generateSequence(level)
	case Riddles:
		return generateRiddle(level)
	default:
		return generate(level)
	}
}

func between(min, max int) int {
	return min + rand.IntN(max-min+1)
}

// All problems have small, non-negative integer results. Division is
// constructed from a divisor and quotient so there is never a remainder.
func generate(level Difficulty) problem {
	var a, b, quotient int
	kinds := 4
	if level == Hard {
		kinds = 5
	}
	switch rand.IntN(kinds) {
	case 0:
		switch level {
		case Easy:
			a, b = between(10, 49), between(3, 19)
		case Hard:
			a, b = between(120, 499), between(100, 399)
		default:
			a, b = between(25, 99), between(25, 99)
		}
		return integerProblem(fmt.Sprintf("%d + %d", a, b), a + b, "")
	case 1:
		switch level {
		case Easy:
			a, b = between(20, 79), between(3, 19)
		case Hard:
			a, b = between(200, 899), between(100, 199)
		default:
			a, b = between(50, 150), between(20, 49)
		}
		return integerProblem(fmt.Sprintf("%d − %d", a, b), a - b, "")
	case 2:
		switch level {
		case Easy:
			a, b = between(2, 10), between(2, 10)
		case Hard:
			a, b = between(11, 25), between(11, 25)
		default:
			a, b = between(12, 25), between(3, 9)
		}
		return integerProblem(fmt.Sprintf("%d × %d", a, b), a * b, "")
	case 3:
		switch level {
		case Easy:
			b, quotient = between(2, 10), between(2, 10)
		case Hard:
			b, quotient = between(12, 19), between(12, 45)
		default:
			b, quotient = between(5, 12), between(8, 25)
		}
		return integerProblem(fmt.Sprintf("%d ÷ %d", b*quotient, b), quotient, "")
	default:
		a, b = between(12, 25), between(3, 9)
		c := between(15, 79)
		return integerProblem(fmt.Sprintf("(%d × %d) + %d", a, b, c), a*b + c, "")
	}
}

// Accept only a bounded integer, decimal (comma or point), or fraction.
// Never evaluate user-supplied expressions; compare exact rational numbers.
var numericAnswer = regexp.MustCompile(`^-?[0-9]{1,7}([.,][0-9]{1,6})?$`)
var fractionalAnswer = regexp.MustCompile(`^-?[0-9]{1,7}[ \t]*/[ \t]*[0-9]{1,7}$`)

func parseAnswer(text string) (*big.Rat, bool) {
	text = strings.TrimSpace(text)
	if len(text) == 0 || len(text) > 32 {
		return nil, false
	}
	text = strings.ReplaceAll(text, "−", "-")
	if !numericAnswer.MatchString(text) && !fractionalAnswer.MatchString(text) {
		return nil, false
	}
	text = strings.ReplaceAll(text, ",", ".")
	text = strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), "\t", "")
	if a, b, ok := strings.Cut(text, "/"); ok {
		n, e1 := strconv.ParseInt(a, 10, 64)
		d, e2 := strconv.ParseInt(b, 10, 64)
		if e1 != nil || e2 != nil || d == 0 {
			return nil, false
		}
		return big.NewRat(n, d), true
	}
	// The regex bounds decimals and prohibits exponents; normalize explicit
	// leading zeros by parsing the integer and fractional digits in base ten.
	if whole, decimal, ok := strings.Cut(text, "."); ok {
		negative := strings.HasPrefix(whole, "-")
		n, e1 := strconv.ParseInt(strings.TrimPrefix(whole, "-")+decimal, 10, 64)
		if e1 != nil {
			return nil, false
		}
		d := int64(1)
		for range decimal {
			d *= 10
		}
		if negative {
			n = -n
		}
		return big.NewRat(n, d), true
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, false
	}
	return big.NewRat(n, 1), true
}
