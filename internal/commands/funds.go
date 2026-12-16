package commands

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/DeprecatedLuar/pbank/internal/constants"
	"golang.org/x/term"
)

// Fund command constants
const (
	minArgsFundAdd     = 2
	minArgsFundRm      = 2
	minArgsFundArchive = 2
	zeroBalanceRound   = 8
	flagForce          = "--force"
	flagForceShort     = "-f"
	flagYes            = "--yes"
	flagYesShort       = "-y"
	flagForceYes       = "-fy"
	flagYesForce       = "-yf"
	tabWriterPad       = 2
	answerYes          = "y"
	answerYesLong      = "yes"
)

func rejectReserved(label string) error {
	if label == constants.ExternalFund {
		return fmt.Errorf("fund '%s' is reserved", label)
	}
	return nil
}

func HandleFund(db *sql.DB, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: pbank fund <add|rm|archive|unarchive|list>")
	}

	subcmd := args[0]
	switch subcmd {
	case "add":
		if len(args) < minArgsFundAdd {
			return fmt.Errorf("usage: pbank fund add <label>")
		}
		return fundAdd(db, args[1])
	case "rm":
		if len(args) < minArgsFundRm {
			return fmt.Errorf("usage: pbank fund rm <label> [%s] [%s]", flagForce, flagYes)
		}
		force, yes, err := parseRmFlags(args[2:])
		if err != nil {
			return err
		}
		return fundRm(db, args[1], force, yes)
	case "archive":
		if len(args) < minArgsFundArchive {
			return fmt.Errorf("usage: pbank fund archive <label>")
		}
		return fundArchive(db, args[1])
	case "unarchive":
		if len(args) < minArgsFundArchive {
			return fmt.Errorf("usage: pbank fund unarchive <label>")
		}
		return fundUnarchive(db, args[1])
	case "list", "ls":
		return fundList(db, slices.Contains(args[1:], constants.FlagArchived))
	default:
		return fmt.Errorf("unknown subcommand: %s", subcmd)
	}
}

func fundAdd(db *sql.DB, label string) error {
	if err := rejectReserved(label); err != nil {
		return err
	}
	var archived bool
	err := db.QueryRow("SELECT archived FROM funds WHERE label = ?", label).Scan(&archived)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil && archived {
		return fmt.Errorf("fund '%s' is archived: use 'pbank fund unarchive %s'", label, label)
	}

	_, err = db.Exec("INSERT INTO funds (label) VALUES (?)", label)
	if err != nil {
		return fmt.Errorf("failed to add fund: %w", err)
	}
	fmt.Printf("Fund '%s' added\n", label)
	return nil
}

func parseRmFlags(args []string) (force, yes bool, err error) {
	for _, arg := range args {
		switch arg {
		case flagForce, flagForceShort:
			force = true
		case flagYes, flagYesShort:
			yes = true
		case flagForceYes, flagYesForce:
			force, yes = true, true
		default:
			return false, false, fmt.Errorf("unknown flag: %s", arg)
		}
	}
	return force, yes, nil
}

func confirmErase(label string, txCount, recurringCount int) (bool, error) {
	fmt.Printf("Erase fund '%s' and its %d transactions, %d recurring items and balances? [y/N]: ", label, txCount, recurringCount)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("failed to read confirmation: %w", err)
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	if err != nil && answer == "" {
		return false, fmt.Errorf("refusing to erase fund '%s' without confirmation: add %s", label, flagYes)
	}
	switch answer {
	case answerYes, answerYesLong:
		return true, nil
	}
	return false, nil
}

func rejectIOULinked(db *sql.DB, label string, fundID int) error {
	rows, err := db.Query(`
		SELECT DISTINCT i.person
		FROM ious i
		JOIN transactions t ON t.id = i.transaction_id
		WHERE t.fund_id = ?
		ORDER BY i.person
	`, fundID)
	if err != nil {
		return err
	}
	defer rows.Close()

	var people []string
	for rows.Next() {
		var person string
		if err := rows.Scan(&person); err != nil {
			return err
		}
		people = append(people, person)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(people) > 0 {
		return fmt.Errorf("fund '%s' has transactions linked to IOUs (%s): erasing it would change those balances", label, strings.Join(people, ", "))
	}
	return nil
}

func fundRm(db *sql.DB, label string, force, yes bool) error {
	if err := rejectReserved(label); err != nil {
		return err
	}
	var fundID int
	var archived bool
	err := db.QueryRow("SELECT id, archived FROM funds WHERE label = ?", label).Scan(&fundID, &archived)
	if err == sql.ErrNoRows {
		return fmt.Errorf("fund '%s' not found", label)
	} else if err != nil {
		return err
	}

	var txCount, recurringCount int
	err = db.QueryRow("SELECT COUNT(*) FROM transactions WHERE fund_id = ?", fundID).Scan(&txCount)
	if err != nil {
		return err
	}
	err = db.QueryRow("SELECT COUNT(*) FROM recurring_transactions WHERE fund_id = ?", fundID).Scan(&recurringCount)
	if err != nil {
		return err
	}

	if force {
		if err := rejectIOULinked(db, label, fundID); err != nil {
			return err
		}
	}

	if !force {
		if txCount > 0 || recurringCount > 0 {
			switch {
			case archived:
				return fmt.Errorf("fund '%s' is archived and has %d transactions and %d recurring items. Use %s to erase it", label, txCount, recurringCount, flagForce)
			case recurringCount > 0:
				return fmt.Errorf("fund '%s' has %d transactions and %d recurring items. Remove the recurring items with 'pbank recurring rm <id>' before archiving, or use %s to erase it", label, txCount, recurringCount, flagForce)
			default:
				return fmt.Errorf("fund '%s' has %d transactions and %d recurring items. Use 'pbank fund archive %s' to hide it, or %s to erase it", label, txCount, recurringCount, label, flagForce)
			}
		}
	} else if !yes {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("refusing to erase fund '%s' without confirmation: add %s", label, flagYes)
		}
		confirmed, err := confirmErase(label, txCount, recurringCount)
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Println("Aborted")
			return nil
		}
	}

	_, err = db.Exec("DELETE FROM funds WHERE id = ?", fundID)
	if err != nil {
		return fmt.Errorf("failed to delete fund: %w", err)
	}

	if force {
		fmt.Printf("Fund '%s' erased (with all balances, transactions and recurring items)\n", label)
	} else {
		fmt.Printf("Fund '%s' deleted\n", label)
	}
	return nil
}

func fundArchive(db *sql.DB, label string) error {
	if err := rejectReserved(label); err != nil {
		return err
	}
	var fundID int
	var archived bool
	err := db.QueryRow("SELECT id, archived FROM funds WHERE label = ?", label).Scan(&fundID, &archived)
	if err == sql.ErrNoRows {
		return fmt.Errorf("fund '%s' not found", label)
	} else if err != nil {
		return err
	}
	if archived {
		return fmt.Errorf("fund '%s' is already archived", label)
	}

	var nonZero, recurringCount int
	err = db.QueryRow("SELECT COUNT(*) FROM fund_balances WHERE fund_id = ? AND ROUND(amount, ?) != 0", fundID, zeroBalanceRound).Scan(&nonZero)
	if err != nil {
		return err
	}
	if nonZero > 0 {
		return fmt.Errorf("fund '%s' has non-zero balances: archive requires all balances at zero", label)
	}
	err = db.QueryRow("SELECT COUNT(*) FROM recurring_transactions WHERE fund_id = ?", fundID).Scan(&recurringCount)
	if err != nil {
		return err
	}
	if recurringCount > 0 {
		return fmt.Errorf("fund '%s' has %d recurring items: remove them with 'pbank recurring rm <id>' first", label, recurringCount)
	}

	_, err = db.Exec("UPDATE funds SET archived = 1 WHERE id = ?", fundID)
	if err != nil {
		return fmt.Errorf("failed to archive fund: %w", err)
	}
	fmt.Printf("Fund '%s' archived\n", label)
	return nil
}

func fundUnarchive(db *sql.DB, label string) error {
	if err := rejectReserved(label); err != nil {
		return err
	}
	var fundID int
	var archived bool
	err := db.QueryRow("SELECT id, archived FROM funds WHERE label = ?", label).Scan(&fundID, &archived)
	if err == sql.ErrNoRows {
		return fmt.Errorf("fund '%s' not found", label)
	} else if err != nil {
		return err
	}
	if !archived {
		return fmt.Errorf("fund '%s' is not archived", label)
	}

	_, err = db.Exec("UPDATE funds SET archived = 0 WHERE id = ?", fundID)
	if err != nil {
		return fmt.Errorf("failed to unarchive fund: %w", err)
	}
	fmt.Printf("Fund '%s' restored\n", label)
	return nil
}

func fundList(db *sql.DB, archived bool) error {
	rows, err := db.Query(`
		SELECT f.id, f.label,
		       COUNT(DISTINCT fb.currency) as currencies,
		       COALESCE(SUM(CASE WHEN fb.amount != 0 THEN 1 ELSE 0 END), 0) as active_balances
		FROM funds f
		LEFT JOIN fund_balances fb ON f.id = fb.fund_id
		WHERE f.archived = ? AND f.label != ?
		GROUP BY f.id, f.label
		ORDER BY f.label
	`, archived, constants.ExternalFund)
	if err != nil {
		return err
	}
	defer rows.Close()

	w := tabwriter.NewWriter(os.Stdout, 0, 0, tabWriterPad, ' ', 0)
	fmt.Fprintln(w, "ID\tFund\tCurrencies\tActive Balances")
	fmt.Fprintln(w, "--\t----\t----------\t---------------")

	count := 0
	for rows.Next() {
		var id, currencies, activeBalances int
		var label string
		if err := rows.Scan(&id, &label, &currencies, &activeBalances); err != nil {
			return err
		}
		fmt.Fprintf(w, "%d\t%s\t%d\t%d\n", id, label, currencies, activeBalances)
		count++
	}
	w.Flush()

	if count == 0 {
		if archived {
			fmt.Println("No archived funds")
		} else {
			fmt.Println("No funds found")
		}
	}
	return nil
}
