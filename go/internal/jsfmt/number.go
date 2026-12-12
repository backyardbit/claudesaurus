package jsfmt

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var jsDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*(?:[eE][+-]?[0-9]+)?|\.[0-9]+(?:[eE][+-]?[0-9]+)?)$`)

// ParseNumber is JavaScript's Number(text): NaN for what is not a numeric literal.
func ParseNumber(text string) float64 {
	text = Trim(text)
	switch text {
	case "":
		return 0
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(text) > 2 && text[0] == '0' {
		base := 0
		switch text[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			digits := text[2:]
			if strings.ContainsAny(digits, "+-_") {
				return math.NaN()
			}
			if value, err := strconv.ParseUint(digits, base, 64); err == nil {
				return float64(value)
			}
			return math.NaN()
		}
	}
	if !jsDecimal.MatchString(text) {
		return math.NaN()
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(value, 0) {
		return math.NaN()
	}
	return value
}
