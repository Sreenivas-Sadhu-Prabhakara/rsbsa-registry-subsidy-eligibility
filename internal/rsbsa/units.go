// Package rsbsa is the pure logic of the RSBSA registry and subsidy
// eligibility tool: the member register (RSBSA numbers, farm parcels, crops),
// the benefit programmes and their eligibility rules, the per-season
// entitlement arithmetic and the claim ledger.
//
// Nothing in here does I/O. Areas are whole square metres and money is whole
// centavos, so every sum is exact integer arithmetic; text is parsed into those
// units at the boundary and never through a binary float.
package rsbsa

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SqmPerHectare is the exact conversion used everywhere an area is shown or
// multiplied by a per-hectare rate.
const SqmPerHectare = 10_000

// ParseHectares reads an area typed in hectares ("1.25", "0.5", "2") into
// whole square metres. Up to four decimal places are accepted, which is one
// square metre; more precision than that is refused rather than rounded so a
// typing slip is noticed.
func ParseHectares(text string) (int64, error) {
	return parseFixed(text, 4, "area in hectares")
}

// FormatHectares shows square metres as hectares with four decimals trimmed
// of trailing zeros ("12500" -> "1.25").
func FormatHectares(sqm int64) string { return formatFixed(sqm, 4, false) }

// ParsePesos reads an amount in pesos ("5000", "1,250.50") into centavos.
func ParsePesos(text string) (int64, error) {
	return parseFixed(strings.ReplaceAll(text, ",", ""), 2, "amount in pesos")
}

// FormatPesos shows centavos as pesos with two decimals ("500050" -> "5000.50").
func FormatPesos(centavos int64) string { return formatFixed(centavos, 2, true) }

func parseFixed(text string, places int, what string) (int64, error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, fmt.Errorf("%s is empty", what)
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%s %q cannot be negative", what, text)
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > places {
		return 0, fmt.Errorf("%s %q has more than %d decimal places", what, text, places)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%s %q is not a number", what, text)
			}
		}
	}
	if len(whole) > 12 {
		return 0, fmt.Errorf("%s %q is too large", what, text)
	}
	frac += strings.Repeat("0", places-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s %q: %w", what, text, err)
	}
	return n, nil
}

func formatFixed(n int64, places int, keepZeros bool) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	scale := int64(1)
	for i := 0; i < places; i++ {
		scale *= 10
	}
	frac := fmt.Sprintf("%0*d", places, n%scale)
	if !keepZeros {
		frac = strings.TrimRight(frac, "0")
	}
	if frac == "" {
		return fmt.Sprintf("%s%d", sign, n/scale)
	}
	return fmt.Sprintf("%s%d.%s", sign, n/scale, frac)
}

// mulDiv returns a*b/c rounded down, refusing a result that would overflow.
// Areas and rates here are small enough that this never trips in practice; the
// check is so a nonsense rate gives an error instead of a wrapped number.
func mulDiv(a, b, c int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	if a > (1<<62)/b {
		return 0, errors.New("amount too large to compute")
	}
	return a * b / c, nil
}

// ceilDiv is a/b rounded up for non-negative a and positive b.
func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

// DateLayout is the only date format the tool reads or writes.
const DateLayout = "2006-01-02"

// ValidDate reports whether s is empty or a real calendar date in DateLayout.
func ValidDate(s string) error {
	if s == "" {
		return nil
	}
	if _, err := time.Parse(DateLayout, s); err != nil {
		return fmt.Errorf("date %q is not a real YYYY-MM-DD date", s)
	}
	return nil
}
