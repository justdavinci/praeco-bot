// Package calculus implements a single-round mental arithmetic game.
package calculus

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

type Difficulty string

const (
	Easy   Difficulty = "Fácil"
	Medium Difficulty = "Médio"
	Hard   Difficulty = "Difícil"
)

type problem struct {
	expression string
	answer     int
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
		return problem{fmt.Sprintf("%d + %d", a, b), a + b}
	case 1:
		switch level {
		case Easy:
			a, b = between(20, 79), between(3, 19)
		case Hard:
			a, b = between(200, 899), between(100, 199)
		default:
			a, b = between(50, 150), between(20, 49)
		}
		return problem{fmt.Sprintf("%d − %d", a, b), a - b}
	case 2:
		switch level {
		case Easy:
			a, b = between(2, 10), between(2, 10)
		case Hard:
			a, b = between(11, 25), between(11, 25)
		default:
			a, b = between(12, 25), between(3, 9)
		}
		return problem{fmt.Sprintf("%d × %d", a, b), a * b}
	case 3:
		switch level {
		case Easy:
			b, quotient = between(2, 10), between(2, 10)
		case Hard:
			b, quotient = between(12, 19), between(12, 45)
		default:
			b, quotient = between(5, 12), between(8, 25)
		}
		return problem{fmt.Sprintf("%d ÷ %d", b*quotient, b), quotient}
	default:
		a, b = between(12, 25), between(3, 9)
		c := between(15, 79)
		return problem{fmt.Sprintf("(%d × %d) + %d", a, b, c), a*b + c}
	}
}

// parseAnswer accepts only a short unsigned decimal integer, never an
// expression, URL, multiple values, or a pasted question/answer pair.
func parseAnswer(text string) (int, bool) {
	text = strings.TrimSpace(text)
	if len(text) == 0 || len(text) > 5 {
		return 0, false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(text)
	return n, err == nil
}
