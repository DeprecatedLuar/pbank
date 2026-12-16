package commands

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/DeprecatedLuar/pbank/internal/constants"
	"github.com/DeprecatedLuar/pbank/internal/transactions"
)

const minArgsDeduct = 4

func HandleDeduct(db *sql.DB, args []string) error {
	if len(args) < minArgsDeduct {
		return fmt.Errorf("usage: pbank deduct <fund> <currency> <amount> <title> [%s X] [%s \"...\"] [--recurring <day>] [%s <person>]", constants.FlagCategory, constants.FlagNotes, constants.FlagIOU)
	}

	fund := args[0]
	currency := strings.ToUpper(args[1])
	amount, err := strconv.ParseFloat(args[2], 64)
	if err != nil {
		return fmt.Errorf("invalid amount: %w", err)
	}
	title := args[3]

	var category, notes string
	var recurringDay int
	hasRecurring := false
	var person string
	hasIOU := false

	for i := 4; i < len(args); i++ {
		if args[i] == constants.FlagCategory && i+1 < len(args) {
			category = args[i+1]
			i++
		} else if args[i] == constants.FlagNotes && i+1 < len(args) {
			notes = args[i+1]
			i++
		} else if args[i] == constants.FlagIOU {
			if hasIOU {
				return fmt.Errorf(errIOURepeated, constants.FlagIOU)
			}
			if i+1 >= len(args) {
				return fmt.Errorf(errIOUPerson, constants.FlagIOU)
			}
			person = args[i+1]
			hasIOU = true
			i++
		} else if args[i] == "--recurring" && i+1 < len(args) {
			day, err := strconv.Atoi(args[i+1])
			if err != nil || day < 1 || day > 31 {
				return fmt.Errorf("--recurring day must be between 1 and 31")
			}
			recurringDay = day
			hasRecurring = true
			i++
		}
	}

	if hasIOU && hasRecurring {
		return fmt.Errorf(errIOURecurring, constants.FlagIOU)
	}
	if hasIOU {
		return addWithIOU(db, verbDeduct, fund, currency, amount, title, category, notes, person)
	}

	// If --recurring flag present, create recurring transaction + charge today
	if hasRecurring {
		// Build args for RecurringDeductWithCharge
		recurringArgs := []string{
			fund, currency, strconv.FormatFloat(amount, 'f', -1, 64),
			title, strconv.Itoa(recurringDay),
		}
		if category != "" {
			recurringArgs = append(recurringArgs, constants.FlagCategory, category)
		}
		if notes != "" {
			recurringArgs = append(recurringArgs, constants.FlagNotes, notes)
		}

		return RecurringDeductWithCharge(db, recurringArgs)
	}

	// Standard deduct (no recurring)
	date := time.Now().Format("2006-01-02")
	return transactions.AddMoney(db, fund, currency, -amount, title, category, notes, date)
}
