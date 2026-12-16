package commands

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/DeprecatedLuar/pbank/internal/constants"
	"github.com/DeprecatedLuar/pbank/internal/iou"
	"github.com/DeprecatedLuar/pbank/internal/transactions"
)

const (
	verbAdd         = "add"
	verbDeduct      = "deduct"
	errIOURecurring = "%s cannot be combined with --recurring"
	errIOUPerson    = "%s requires a person"
	errIOUAmount    = "amount must be positive with %s"
	shellQuote      = "'"
	shellQuoteEsc   = `'\''`
)

func describeIOU(person, currency string, balance float64) string {
	rounded := iou.Round(balance)
	switch {
	case rounded > 0:
		return fmt.Sprintf("%s owes you %.2f %s", person, balance, currency)
	case rounded < 0:
		return fmt.Sprintf("you owe %s %.2f %s", person, -balance, currency)
	default:
		return fmt.Sprintf("%s is settled in %s", person, currency)
	}
}

// addWithIOU records a fund movement linked to person; verb is add or deduct and amount is unsigned.
func addWithIOU(db *sql.DB, verb, fund, currency string, amount float64, title, category, notes, person string) error {
	if err := iou.ValidatePerson(person); err != nil {
		return err
	}
	if amount <= 0 {
		return fmt.Errorf(errIOUAmount, constants.FlagIOU)
	}
	signed := amount
	if verb == verbDeduct {
		signed = -amount
	}

	date := time.Now().Format(dateFormat)
	fundBalance, iouBalance, err := transactions.AddIOU(db, fund, currency, signed, title, category, notes, date, person)
	var cross *iou.CrossError
	if errors.As(err, &cross) {
		return splitError(verb, fund, currency, amount, title, cross)
	} else if err != nil {
		return err
	}

	if fund != constants.ExternalFund {
		fmt.Println(transactions.FundLine(signed, currency, fund, fundBalance))
	}
	fmt.Println(describeIOU(person, currency, iouBalance))
	return nil
}

func splitError(verb, fund, currency string, amount float64, title string, cross *iou.CrossError) error {
	settle := math.Abs(cross.Balance)
	rest := amount - settle
	quoted := strings.ReplaceAll(title, shellQuote, shellQuoteEsc)
	line := func(x float64) string {
		return fmt.Sprintf("  pbank %s %s %s %s '%s' %s %s", verb, fund, currency, formatAmount(x), quoted, constants.FlagIOU, cross.Person)
	}
	return fmt.Errorf("%s: this would flip the balance. Split it:\n%s\n%s\ndrop %s on the second if it is not owed",
		describeIOU(cross.Person, cross.Currency, cross.Balance), line(settle), line(rest), constants.FlagIOU)
}

func formatAmount(x float64) string {
	return strconv.FormatFloat(iou.Round(x), 'f', -1, 64)
}
