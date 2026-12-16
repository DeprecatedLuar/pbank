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
		return fmt.Errorf("unknown iou subcommand: %s", args[0])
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
		found = true
		if person != current {
			if current != "" {
				fmt.Println()
			}
			fmt.Printf("%s:\n", person)
			current = person
		}
		fmt.Printf("  %s: %.2f\n", currency, balance)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		fmt.Println("No open IOUs")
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
	fmt.Fprintln(w, "ID\tDate\tFund\tCurrency\tAmount\tBalance\tTitle")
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
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%.2f\t%.2f\t%s\n", id, date, fund, currency, amount, running[currency], title)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no IOU history with '%s'", person)
	}
	return w.Flush()
}

func iouForgive(db *sql.DB, args []string) error {
	person, currency := args[0], strings.ToUpper(args[1])
	if err := iou.ValidatePerson(person); err != nil {
		return err
	}
	amount, hasAmount, yes, err := parseForgiveArgs(args[2:])
	if err != nil {
		return err
	}

	balance, err := iou.Balance(db, person, currency)
	if err != nil {
		return err
	}
	if iou.Round(balance) == 0 {
		return fmt.Errorf("nothing to forgive: %s", describeIOU(person, currency, balance))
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
			prompt := "Forgive all: " + describeIOU(person, currency, balance) + "?"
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
		return fmt.Sprintf("%s owes you only %.2f %s", person, balance, currency)
	}
	return fmt.Sprintf("you owe %s only %.2f %s", person, -balance, currency)
}

func parseForgiveArgs(args []string) (amount float64, hasAmount, yes bool, err error) {
	for _, arg := range args {
		if arg == constants.FlagYes || arg == constants.FlagYesShort {
			yes = true
			continue
		}
		if hasAmount {
			return 0, false, false, errors.New(usageIOUForgive)
		}
		amount, err = strconv.ParseFloat(arg, 64)
		if err != nil {
			return 0, false, false, fmt.Errorf("invalid amount: %w", err)
		}
		hasAmount = true
	}
	return amount, hasAmount, yes, nil
}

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
		return fmt.Sprintf("  pbank %s %s %s %s '%s' %s %s", verb, fund, currency, formatAmount(x), quoted, constants.FlagIOU, cross.Person)
	}
	return fmt.Errorf("%s: this would flip the balance. Split it:\n%s\n%s\ndrop %s on the second if it is not owed",
		describeIOU(cross.Person, cross.Currency, cross.Balance), line(settle), line(rest), constants.FlagIOU)
}

func formatAmount(x float64) string {
	return strconv.FormatFloat(iou.Round(x), 'f', -1, 64)
}

func positiveFinite(amount float64) bool {
	return amount > 0 && !math.IsNaN(amount) && !math.IsInf(amount, 0)
}
