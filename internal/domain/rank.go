package domain

import (
	"errors"
	"strings"
)

// Ranks order siblings: opaque strings compared byte by byte, which is how
// the schema collates them. A new rank is always found between two others
// without renumbering anything, by fractional indexing over a base-62
// alphabet in byte order. No rank ends in the smallest digit, so there is
// always room below one.
const rankDigits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var errRankOrder = errors.New("domain: rank bounds out of order")

// rankBetween returns a rank strictly between a and b, where an empty a is
// below every rank and an empty b above every rank.
func rankBetween(a, b string) (string, error) {
	if b != "" && a >= b {
		return "", errRankOrder
	}
	return midpoint(a, b), nil
}

func midpoint(a, b string) string {
	if b != "" {
		// Skip the common prefix, reading a missing digit of a as the
		// smallest.
		n := 0
		for n < len(b) && digitAt(a, n) == b[n] {
			n++
		}
		if n > 0 {
			return b[:n] + midpoint(suffix(a, n), b[n:])
		}
	}
	da := 0
	if a != "" {
		da = strings.IndexByte(rankDigits, a[0])
	}
	db := len(rankDigits)
	if b != "" {
		db = strings.IndexByte(rankDigits, b[0])
	}
	if db-da > 1 {
		return string(rankDigits[(da+db+1)/2])
	}
	if len(b) > 1 {
		return b[:1]
	}
	return string(rankDigits[da]) + midpoint(suffix(a, 1), "")
}

func digitAt(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return rankDigits[0]
}

func suffix(s string, n int) string {
	if n >= len(s) {
		return ""
	}
	return s[n:]
}
