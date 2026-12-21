// Package fracindex implements fractional indexing: generating string keys
// that sort lexicographically between two existing keys, so sibling order
// (pages.position, specs/database.md §3.1) can be changed without rewriting
// neighbours. The algorithm follows David Greenspan's "Implementing Fractional
// Indexing" and is byte-compatible with rocicorp/fractional-indexing (the Go
// reference is rocicorp/fracdex, CC0-1.0); this package is a port of it.
//
// Keys have a variable-length integer part whose first character ("head")
// encodes the part's length, plus an optional fractional part in base 62
// (0-9A-Za-z). Empty a means "smallest possible key"; empty b means "largest
// possible key".
package fracindex

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// base62Digits is the digit alphabet, in ascending byte order so plain
// string comparison orders keys correctly.
const base62Digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// smallestInt is the most negative integer part representable; it is
// reserved and can never be stored as a key.
const smallestInt = "A00000000000000000000000000"

// zero is the midpoint key: the first key generated from ("", "").
const zero = "a0"

// KeyBetween returns a key that sorts lexicographically between a and b.
// Either can be empty: empty a is the smallest key, empty b the largest.
// b must be empty or strictly greater than a.
func KeyBetween(a, b string) (string, error) {
	if a != "" {
		if err := validateOrderKey(a); err != nil {
			return "", err
		}
	}
	if b != "" {
		if err := validateOrderKey(b); err != nil {
			return "", err
		}
	}
	if a != "" && b != "" && a >= b {
		return "", fmt.Errorf("%s >= %s", a, b)
	}

	switch {
	case a == "" && b == "":
		return zero, nil

	case a == "":
		// Prepend before b.
		ib, err := getIntPart(b)
		if err != nil {
			return "", err
		}
		fb := b[len(ib):]
		if ib == smallestInt {
			return ib + midpoint("", fb), nil
		}
		if ib < b {
			// b has a fractional part: the integer part alone is
			// already below b, so it can stand in for the key.
			return ib, nil
		}
		res, err := decrementInt(ib)
		if err != nil {
			return "", err
		}
		if res == "" {
			return "", errors.New("range underflow")
		}
		return res, nil

	case b == "":
		// Append after a.
		ia, err := getIntPart(a)
		if err != nil {
			return "", err
		}
		fa := a[len(ia):]
		i, err := incrementInt(ia)
		if err != nil {
			return "", err
		}
		if i == "" {
			// Integer part overflowed: stay in this part and push
			// the fractional part out.
			return ia + midpoint(fa, ""), nil
		}
		return i, nil

	default:
		ia, err := getIntPart(a)
		if err != nil {
			return "", err
		}
		fa := a[len(ia):]
		ib, err := getIntPart(b)
		if err != nil {
			return "", err
		}
		fb := b[len(ib):]
		if ia == ib {
			return ia + midpoint(fa, fb), nil
		}
		i, err := incrementInt(ia)
		if err != nil {
			return "", err
		}
		if i == "" {
			return "", errors.New("range overflow")
		}
		if i < b {
			return i, nil
		}
		return ia + midpoint(fa, ""), nil
	}
}

// midpoint returns a key strictly between a and b lexicographically
// (b == "" means "after everything"). It finds the first differing digit,
// averages it when the gap allows, and otherwise descends one digit.
func midpoint(a, b string) string {
	if b != "" {
		// Strip the longest common prefix, padding a with '0'.
		i := 0
		for ; i < len(b); i++ {
			c := byte('0')
			if len(a) > i {
				c = a[i]
			}
			if c != b[i] {
				break
			}
		}
		if i > 0 {
			if i > len(a) {
				return b[0:i] + midpoint("", b[i:])
			}
			return b[0:i] + midpoint(a[i:], b[i:])
		}
	}

	// First digits differ (or one side is exhausted).
	digitA := 0
	if a != "" {
		digitA = digitValue(a[0])
	}
	digitB := len(base62Digits)
	if b != "" {
		digitB = digitValue(b[0])
	}
	if digitB-digitA > 1 {
		mid := int(math.Round(0.5 * float64(digitA+digitB)))
		return string(base62Digits[mid])
	}

	// Consecutive digits: take b's first digit and recurse into the
	// remainder, e.g. midpoint("49", "5") -> '4' + midpoint("9", "").
	if len(b) > 1 {
		return b[0:1]
	}
	sa := ""
	if len(a) > 0 {
		sa = a[1:]
	}
	return string(base62Digits[digitA]) + midpoint(sa, "")
}

func digitValue(c byte) int {
	i := strings.IndexByte(base62Digits, c)
	if i < 0 {
		return 0
	}
	return i
}

// validateOrderKey rejects reserved and malformed keys: bad head, wrong
// integer-part length, characters outside the base-62 alphabet, and
// fractional parts ending in '0' (trailing zeros are not canonical).
func validateOrderKey(key string) error {
	if key == smallestInt {
		return fmt.Errorf("invalid order key: %s", key)
	}
	i, err := getIntPart(key)
	if err != nil {
		return err
	}
	// The reference implementation only checks the head and trailing zeros
	// here; keys like "Z{" then corrupt the digit arithmetic below. Reject
	// any non-alphabet character so the ordering invariant always holds.
	if strings.IndexFunc(key, func(r rune) bool {
		return !strings.ContainsRune(base62Digits, r)
	}) >= 0 {
		return fmt.Errorf("invalid order key: %s", key)
	}
	if strings.HasSuffix(key[len(i):], "0") {
		return fmt.Errorf("invalid order key: %s", key)
	}
	return nil
}

// getIntLen maps a head character to its integer-part length: lowercase
// heads grow with the alphabet (a -> 2), uppercase heads shrink ('Z' -> 2),
// so smaller integers sort first.
func getIntLen(head byte) (int, error) {
	switch {
	case head >= 'a' && head <= 'z':
		return int(head-'a') + 2, nil
	case head >= 'A' && head <= 'Z':
		return int('Z'-head) + 2, nil
	default:
		return 0, fmt.Errorf("invalid order key head: %s", string(head))
	}
}

func getIntPart(key string) (string, error) {
	l, err := getIntLen(key[0])
	if err != nil {
		return "", err
	}
	if l > len(key) {
		return "", fmt.Errorf("invalid order key: %s", key)
	}
	return key[:l], nil
}

func validateInt(i string) error {
	exp, err := getIntLen(i[0])
	if err != nil {
		return err
	}
	if len(i) != exp {
		return fmt.Errorf("invalid integer part of order key: %s", i)
	}
	return nil
}

// incrementInt returns the next integer part after x, or "" when the range
// is exhausted (head 'z').
func incrementInt(x string) (string, error) {
	if err := validateInt(x); err != nil {
		return "", err
	}
	digs := strings.Split(x, "")
	head := digs[0]
	digs = digs[1:]
	carry := true
	for i := len(digs) - 1; carry && i >= 0; i-- {
		d := digitValue(digs[i][0]) + 1
		if d == len(base62Digits) {
			digs[i] = "0"
		} else {
			digs[i] = string(base62Digits[d])
			carry = false
		}
	}
	if carry {
		switch head {
		case "Z":
			return "a0", nil
		case "z":
			return "", nil
		}
		h := string(head[0] + 1)
		if h > "a" {
			digs = append(digs, "0")
		} else {
			digs = digs[1:]
		}
		return h + strings.Join(digs, ""), nil
	}
	return head + strings.Join(digs, ""), nil
}

// decrementInt returns the previous integer part before x, or "" when the
// range is exhausted (head 'A').
func decrementInt(x string) (string, error) {
	if err := validateInt(x); err != nil {
		return "", err
	}
	digs := strings.Split(x, "")
	head := digs[0]
	digs = digs[1:]
	borrow := true
	for i := len(digs) - 1; borrow && i >= 0; i-- {
		d := digitValue(digs[i][0]) - 1
		if d == -1 {
			digs[i] = string(base62Digits[len(base62Digits)-1])
		} else {
			digs[i] = string(base62Digits[d])
			borrow = false
		}
	}
	if borrow {
		switch head {
		case "a":
			return "Z" + string(base62Digits[len(base62Digits)-1]), nil
		case "A":
			return "", nil
		}
		h := head[0] - 1
		if h < 'Z' {
			digs = append(digs, string(base62Digits[len(base62Digits)-1]))
		} else {
			digs = digs[1:]
		}
		return string(h) + strings.Join(digs, ""), nil
	}
	return head + strings.Join(digs, ""), nil
}

// NKeysBetween returns n keys strictly between a and b, in order. Same
// empty-string semantics as KeyBetween. Generating a batch at once spaces
// the keys evenly and keeps them shorter than repeated KeyBetween calls.
func NKeysBetween(a, b string, n int) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	if n == 1 {
		c, err := KeyBetween(a, b)
		if err != nil {
			return nil, err
		}
		return []string{c}, nil
	}
	if b == "" {
		// Append: walk forward from a.
		c, err := KeyBetween(a, b)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, n)
		out = append(out, c)
		for range n - 1 {
			c, err = KeyBetween(c, b)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, nil
	}
	if a == "" {
		// Prepend: walk backward from b, then reverse.
		c, err := KeyBetween(a, b)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, n)
		out = append(out, c)
		for range n - 1 {
			c, err = KeyBetween(a, c)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		reverse(out)
		return out, nil
	}
	// Split in halves around the midpoint (binary refinement).
	mid := n / 2
	c, err := KeyBetween(a, b)
	if err != nil {
		return nil, err
	}
	lower, err := NKeysBetween(a, c, mid)
	if err != nil {
		return nil, err
	}
	upper, err := NKeysBetween(c, b, n-mid-1)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	out = append(out, lower...)
	out = append(out, c)
	out = append(out, upper...)
	return out, nil
}

func reverse(v []string) {
	for i, j := 0, len(v)-1; i < j; i, j = i+1, j-1 {
		v[i], v[j] = v[j], v[i]
	}
}
