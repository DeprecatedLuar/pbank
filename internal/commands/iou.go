package commands

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/DeprecatedLuar/pbank/internal/constants"
	"github.com/DeprecatedLuar/pbank/internal/iou"
	"github.com/DeprecatedLuar/pbank/internal/money"
	"github.com/DeprecatedLuar/pbank/internal/transactions"
)

const (
	verbAdd         = "add"
	verbDeduct      = "deduct"
	errIOURecurring = "%s cannot be combined with --recurring"
	errIOUPerson    = "%s requires a person"
	errIOUAmount    = "amount must be positive with %s"
	errIOURepeated  = "%s given more than once"
	shellQuote      = "'"
	shellQuoteEsc   = `'\''`

	subLs             = "ls"
	subGet            = "get"
	subForgive        = "forgive"
	minArgsIOUGet     = 2
	minArgsIOUForgive = 3
	maxArgsIOUForgive = 5
	titleForgave      = "Forgave %s"
	titleForgiven     = "Forgiven by %s"
	forgiveRefusal    = "refusing to forgive the full balance without confirmation: add " + constants.FlagYes + " or pass an amount"
	usageIOU          = "usage: pbank iou <ls|get|forgive>"
	usageIOUGet       = "usage: pbank iou get <person>"
	usageIOUForgive   = "usage: pbank iou forgive <person> <currency> [amount] [" + constants.FlagYes + "]"

	errIOUUnknownSub   = "unknown iou subcommand: %s"
	errIOUNothing      = "nothing to forgive: %s"
	errIOUNoHistory    = "no IOU history with '%s'"
	errAmountInvalid   = "invalid amount: %w"
	errAmountNotFinite = "invalid amount: must be finite"

	msgNoOpenIOUs     = "No open IOUs"
	promptForgiveAll  = "Forgive all: %s?"
	fmtPersonHeader   = "%s:\n"
	fmtBalanceLine    = "  %s: %s\n"
	headerIOUGet      = "ID\tDate\tFund\tCurrency\tAmount\tBalance\tTitle"
	fmtIOUGetRow      = "%d\t%s\t%s\t%s\t%s\t%s\t%s\n"
	fmtOwesYou        = "%s owes you %s %s"
	fmtYouOwe         = "you owe %s %s %s"
	fmtSettled        = "%s is settled in %s"
	fmtOwesYouOnly    = "%s owes you only %s %s"
	fmtYouOweOnly     = "you owe %s only %s %s"
	fmtSplitError     = "%s: this would flip the balance. Split it:\n%s\n%s\ndrop %s on the second if it is not owed"
	fmtSplitLine      = "  pbank %s %s %s %s '%s' %s %s"
	floatBits         = 64
	formatFloatNoExpo = 'f'
	formatFloatMinPrc = -1
)

// HandleIOU dispatches the iou subcommands.
func HandleIOU(db *sql.DB, args []string) error {
	if len(args) == 0 {
		return errors.New(usageIOU)
	}
	switch args[0] {
	case subLs:
		return iouLs(db)
	case subGet:
		if len(args) != minArgsIOUGet {
			return errors.New(usageIOUGet)
		}
		return iouGet(db, args[1])
	case subForgive:
		if len(args) < minArgsIOUForgive || len(args) > maxArgsIOUForgive {
			return errors.New(usageIOUForgive)
		}
		return iouForgive(db, args[1:])
	default:
		return fmt.Errorf(errIOUUnknownSub, args[0])
	}
}

func iouLs(db *sql.DB) error {
	rows, err := db.Query(`
		SELECT i.person, t.currency, -SUM(t.amount) AS bal
		FROM ious i
		JOIN transactions t ON t.id = i.transaction_id
		GROUP BY i.person, t.currency
		HAVING ROUND(bal, 8) != 0
		ORDER BY i.person, t.currency`)
	if err != nil {
		return err
	}
	defer rows.Close()

	current := ""
	found := false
	for rows.Next() {
		var person, currency string
		var balance float64
		if err := rows.Scan(&person, &currency, &balance); err != nil {
			return err
		}
		if money.Round(balance, currency) == 0 {
			continue
		}
		found = true
		if person != current {
			if current != "" {
				fmt.Println()
			}
			fmt.Printf(fmtPersonHeader, person)
			current = person
		}
		fmt.Printf(fmtBalanceLine, currency, money.Format(balance, currency))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		fmt.Println(msgNoOpenIOUs)
	}
	return nil
}

func iouGet(db *sql.DB, person string) error {
	if err := iou.ValidatePerson(person); err != nil {
		return err
	}
	rows, err := db.Query(`
		SELECT t.id, t.date, f.label, t.currency, -t.amount, t.title
		FROM ious i
		JOIN transactions t ON t.id = i.transaction_id
		JOIN funds f ON f.id = t.fund_id
		WHERE i.person = ?
		ORDER BY t.date, t.id`, person)
	if err != nil {
		return err
	}
	defer rows.Close()

	w := tabwriter.NewWriter(os.Stdout, 0, 0, tabWriterPad, ' ', 0)
	fmt.Fprintln(w, headerIOUGet)
	running := map[string]float64{}
	found := false
	for rows.Next() {
		var id int
		var date, fund, currency, title string
		var amount float64
		if err := rows.Scan(&id, &date, &fund, &currency, &amount, &title); err != nil {
			return err
		}
		found = true
		running[currency] += amount
		fmt.Fprintf(w, fmtIOUGetRow, id, date, fund, currency,
			money.Format(amount, currency), money.Format(running[currency], currency), title)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		return fmt.Errorf(errIOUNoHistory, person)
	}
	return w.Flush()
}

func iouForgive(db *sql.DB, args []string) error {
	person, currency := args[0], strings.ToUpper(args[1])
	if err := iou.ValidatePerson(person); err != nil {
		return err
	}
	amount, hasAmount, yes, err := parseForgiveArgs(args[2:], currency)
	if err != nil {
		return err
	}

	balance, err := iou.Balance(db, person, currency)
	if err != nil {
		return err
	}
	if money.Round(balance, currency) == 0 {
		return fmt.Errorf(errIOUNothing, describeIOU(person, currency, balance))
	}

	owed := math.Abs(balance)
	if hasAmount {
		if !positiveFinite(amount) {
			return fmt.Errorf(errIOUAmount, subForgive)
		}
		if iou.Round(amount) > iou.Round(owed) {
			return errors.New(describeOnly(person, currency, balance))
		}
	} else {
		amount = owed
		if !yes {
			prompt := fmt.Sprintf(promptForgiveAll, describeIOU(person, currency, balance))
			confirmed, err := confirm(prompt, forgiveRefusal)
			if err != nil {
				return err
			}
			if !confirmed {
				fmt.Println(msgAborted)
				return nil
			}
		}
	}

	signed, title := amount, fmt.Sprintf(titleForgave, person)
	if balance < 0 {
		signed, title = -amount, fmt.Sprintf(titleForgiven, person)
	}
	date := time.Now().Format(dateFormat)
	_, after, err := transactions.AddIOU(db, constants.ExternalFund, currency, signed, title, "", "", date, person)
	if err != nil {
		return err
	}
	fmt.Println(describeIOU(person, currency, after))
	return nil
}

func describeOnly(person, currency string, balance float64) string {
	if balance > 0 {
		return fmt.Sprintf(fmtOwesYouOnly, person, money.Format(balance, currency), currency)
	}
	return fmt.Sprintf(fmtYouOweOnly, person, money.Format(-balance, currency), currency)
}

func parseForgiveArgs(args []string, currency string) (amount float64, hasAmount, yes bool, err error) {
	for _, arg := range args {
		if arg == constants.FlagYes || arg == constants.FlagYesShort {
			yes = true
			continue
		}
		if hasAmount {
			return 0, false, false, errors.New(usageIOUForgive)
		}
		amount, err = parseAmount(arg, currency)
		if err != nil {
			return 0, false, false, err
		}
		hasAmount = true
	}
	return amount, hasAmount, yes, nil
}

func describeIOU(person, currency string, balance float64) string {
	switch rounded := money.Round(balance, currency); {
	case rounded > 0:
		return fmt.Sprintf(fmtOwesYou, person, money.Format(balance, currency), currency)
	case rounded < 0:
		return fmt.Sprintf(fmtYouOwe, person, money.Format(-balance, currency), currency)
	default:
		return fmt.Sprintf(fmtSettled, person, currency)
	}
}

// addWithIOU records a fund movement linked to person; verb is add or deduct and amount is unsigned.
func addWithIOU(db *sql.DB, verb, fund, currency string, amount float64, title, category, notes, person string) error {
	if err := iou.ValidatePerson(person); err != nil {
		return err
	}
	if !positiveFinite(amount) {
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
		return fmt.Sprintf(fmtSplitLine, verb, fund, currency, formatAmount(x, currency), quoted, constants.FlagIOU, cross.Person)
	}
	return fmt.Errorf(fmtSplitError,
		describeIOU(cross.Person, cross.Currency, cross.Balance), line(settle), line(rest), constants.FlagIOU)
}

func formatAmount(x float64, currency string) string {
	return strconv.FormatFloat(money.Round(x, currency), formatFloatNoExpo, formatFloatMinPrc, floatBits)
}

func positiveFinite(amount float64) bool {
	return amount > 0 && !math.IsNaN(amount) && !math.IsInf(amount, 0)
}

// parseAmount parses a finite amount within the decimals currency allows.
func parseAmount(s, currency string) (float64, error) {
	amount, err := strconv.ParseFloat(s, floatBits)
	if err != nil {
		return 0, fmt.Errorf(errAmountInvalid, err)
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, errors.New(errAmountNotFinite)
	}
	if err := money.Validate(amount, currency); err != nil {
		return 0, err
	}
	return amount, nil
}

// parseIOUFlag reads the person following --iou at args[i]; seen is true when --iou already appeared.
func parseIOUFlag(args []string, i int, seen bool) (string, error) {
	if seen {
		return "", fmt.Errorf(errIOURepeated, constants.FlagIOU)
	}
	if i+1 >= len(args) {
		return "", fmt.Errorf(errIOUPerson, constants.FlagIOU)
	}
	return args[i+1], nil
}

// rejectIOURecurring refuses --iou combined with --recurring.
func rejectIOURecurring(hasIOU, hasRecurring bool) error {
	if hasIOU && hasRecurring {
		return fmt.Errorf(errIOURecurring, constants.FlagIOU)
	}
	return nil
}
