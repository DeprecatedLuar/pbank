// Package money knows how many decimals each currency uses.
package money

import (
	"fmt"
	"math"
	"strconv"

	"golang.org/x/text/currency"
)

// MaxDecimals is the precision for currencies outside ISO 4217, such as crypto,
// and the precision at which float arithmetic noise is discarded.
const MaxDecimals = 8

const (
	floatBits          = 64
	formatFloatNoExpo  = 'f'
	formatFloatMinPrc  = -1
	errTooManyDecimals = "%s allows at most %d decimals: %s"
)

// Decimals returns the ISO 4217 minor units of code; ok is false for unknown codes.
func Decimals(code string) (decimals int, ok bool) {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return 0, false
	}
	decimals, _ = currency.Standard.Rounding(unit)
	return decimals, true
}

// Round rounds x to the precision of code.
func Round(x float64, code string) float64 {
	return roundTo(x, precision(code))
}

// RoundMax rounds x to MaxDecimals, discarding float arithmetic noise.
func RoundMax(x float64) float64 {
	return roundTo(x, MaxDecimals)
}

// Arg renders x as a command-line amount: no exponent, no trailing zeros.
func Arg(x float64) string {
	return strconv.FormatFloat(x, formatFloatNoExpo, formatFloatMinPrc, floatBits)
}

// Format renders x for display: fixed decimals for ISO currencies, trimmed otherwise.
func Format(x float64, code string) string {
	if decimals, ok := Decimals(code); ok {
		return strconv.FormatFloat(roundTo(x, decimals), formatFloatNoExpo, decimals, floatBits)
	}
	return Arg(RoundMax(x))
}

// Validate rejects amounts with more decimals than an ISO currency allows.
func Validate(x float64, code string) error {
	decimals, ok := Decimals(code)
	if !ok || roundTo(x, decimals) == RoundMax(x) {
		return nil
	}
	return fmt.Errorf(errTooManyDecimals, code, decimals, Arg(x))
}

func precision(code string) int {
	if decimals, ok := Decimals(code); ok {
		return decimals
	}
	return MaxDecimals
}

func roundTo(x float64, decimals int) float64 {
	scale := math.Pow10(decimals)
	rounded := math.Round(x*scale) / scale
	if rounded == 0 {
		return 0 // drops the sign of negative zero so it never prints as "-0.00"
	}
	return rounded
}
