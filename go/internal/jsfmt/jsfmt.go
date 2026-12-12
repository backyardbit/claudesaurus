// Package jsfmt formats and cuts text the way JavaScript does, so that what the Go port writes
// (JSON on a socket or on stdout, clipped titles, trimmed replies) matches the TypeScript app
// byte for byte.
package jsfmt

import (
	"math"
	"strconv"
	"strings"
)

const hex = "0123456789abcdef"

// Quote encodes text as JSON.stringify does: only the quote, the backslash and control
// characters are escaped. encoding/json would also escape U+2028, U+2029 and, by default, the
// characters <, > and &.
func Quote(text string) string {
	var b strings.Builder
	b.Grow(len(text) + 2)
	b.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hex[r>>4])
				b.WriteByte(hex[r&0xf])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Number formats a number as JavaScript's Number.prototype.toString does, which is also how
// JSON.stringify writes it.
func Number(value float64) string {
	switch {
	case math.IsNaN(value) || math.IsInf(value, 0):
		return "null"
	case value == 0:
		return "0"
	case value < 0:
		return "-" + Number(-value)
	}
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(value, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	e, _ := strconv.Atoi(exponent)
	k, n := len(digits), e+1
	switch {
	case k <= n && n <= 21:
		return digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return "0." + strings.Repeat("0", -n) + digits
	}
	sign := "+"
	if n-1 < 0 {
		sign = "-"
	}
	tail := "e" + sign + strconv.Itoa(abs(n-1))
	if k == 1 {
		return digits + tail
	}
	return digits[:1] + "." + digits[1:] + tail
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// IsSpace reports whether JavaScript counts the rune as white space or a line terminator, the
// set that String.prototype.trim removes and \s matches.
func IsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000,
		0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// Trim is String.prototype.trim.
func Trim(text string) string {
	return strings.TrimFunc(text, IsSpace)
}

// CollapseSpace is text.replace(/\s+/g, " ").
func CollapseSpace(text string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range text {
		if IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func units(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// Len is the length JavaScript reports for the text: its count of UTF-16 code units.
func Len(text string) int {
	n := 0
	for _, r := range text {
		n += units(r)
	}
	return n
}

// Slice is text.slice(0, max), counted in UTF-16 code units. Where that cuts a character outside
// the basic plane in half, the half that is left becomes U+FFFD, which is what Node writes for a
// lone surrogate too.
func Slice(text string, max int) string {
	n := 0
	for i, r := range text {
		n += units(r)
		if n > max {
			if units(r) == 2 && n-1 == max {
				return text[:i] + "\uFFFD"
			}
			return text[:i]
		}
	}
	return text
}

// Clip is the TypeScript clip(): text longer than max is cut to max-1 units and an ellipsis.
func Clip(text string, max int) string {
	if Len(text) > max {
		return Slice(text, max-1) + "…"
	}
	return text
}

// SafeName is text.replace(/[^\w-]/g, "_"): what is left can be a file name.
func SafeName(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		default:
			b.WriteString(strings.Repeat("_", units(r)))
		}
	}
	return b.String()
}
