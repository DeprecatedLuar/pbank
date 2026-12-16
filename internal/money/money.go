// Package money knows how many decimals each currency uses.
package money

import (
	"fmt"
	"math"
	"strconv"

	"golang.org/x/text/currency"
)

// maxDecimals is the precision for currencies outside ISO 4217, such as crypto.
const maxDecimals = 8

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

// Format renders x for display: fixed decimals for ISO currencies, trimmed otherwise.
func Format(x float64, code string) string {
	if decimals, ok := Decimals(code); ok {
		return strconv.FormatFloat(roundTo(x, decimals), formatFloatNoExpo, decimals, floatBits)
	}
	return strconv.FormatFloat(roundTo(x, maxDecimals), formatFloatNoExpo, formatFloatMinPrc, floatBits)
}

// Validate rejects amounts with more decimals than an ISO currency allows.
func Validate(x float64, code string) error {
	decimals, ok := Decimals(code)
	if !ok || roundTo(x, decimals) == roundTo(x, maxDecimals) {
		return nil
	}
	return fmt.Errorf(errTooManyDecimals, code, decimals,
		strconv.FormatFloat(x, formatFloatNoExpo, formatFloatMinPrc, floatBits))
}

func precision(code string) int {
	if decimals, ok := Decimals(code); ok {
		return decimals
	}
	return maxDecimals
}

func roundTo(x float64, decimals int) float64 {
	scale := math.Pow10(decimals)
	rounded := math.Round(x*scale) / scale
	if rounded == 0 {
		return 0 // drops the sign of negative zero so it never prints as "-0.00"
	}
	return rounded
}
