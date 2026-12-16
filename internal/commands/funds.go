package commands

import (
	"bufio"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
)

// Fund command constants
const (
	minArgsFundAdd  = 2
	minArgsFundRm   = 2
	flagForce       = "--force"
	flagForceShort  = "-f"
	flagYes         = "--yes"
	flagYesShort    = "-y"
	flagForceYes    = "-fy"
	flagYesForce    = "-yf"
	tabWriterPad    = 2
	nullDevicePath  = "/dev/null"
)

func HandleFund(db *sql.DB, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: pbank fund <add|rm|list>")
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
	case "list", "ls":
		return fundList(db)
	default:
		return fmt.Errorf("unknown subcommand: %s", subcmd)
	}
}

func fundAdd(db *sql.DB, label string) error {
	_, err := db.Exec("INSERT INTO funds (label) VALUES (?)", label)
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

func stdinIsTerminal() (bool, error) {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false, fmt.Errorf("failed to inspect stdin: %w", err)
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return false, nil
	}
	devNull, err := os.Stat(nullDevicePath)
	if err != nil {
		return false, fmt.Errorf("failed to inspect %s: %w", nullDevicePath, err)
	}
	return !os.SameFile(info, devNull), nil
}

func confirmErase(label string, txCount int) (bool, error) {
	fmt.Printf("Erase fund '%s' and its %d transactions, balances and recurring items? [y/N]: ", label, txCount)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && answer == "" {
		return false, fmt.Errorf("failed to read confirmation: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

func fundRm(db *sql.DB, label string, force, yes bool) error {
	var fundID int
	err := db.QueryRow("SELECT id FROM funds WHERE label = ?", label).Scan(&fundID)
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

	if !force {
		if txCount > 0 || recurringCount > 0 {
			return fmt.Errorf("fund '%s' has %d transactions and %d recurring items. Use 'pbank fund archive %s' to hide it, or %s to erase it", label, txCount, recurringCount, label, flagForce)
		}
	} else if !yes {
		isTerminal, err := stdinIsTerminal()
		if err != nil {
			return err
		}
		if !isTerminal {
			return fmt.Errorf("refusing to erase fund '%s' without confirmation: add %s", label, flagYes)
		}
		confirmed, err := confirmErase(label, txCount)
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
		return fmt.Errorf("failed to erase fund: %w", err)
	}

	if force {
		fmt.Printf("Fund '%s' erased (with all balances, transactions and recurring items)\n", label)
	} else {
		fmt.Printf("Fund '%s' erased\n", label)
	}
	return nil
}

func fundList(db *sql.DB) error {
	rows, err := db.Query(`
		SELECT f.id, f.label,
		       COUNT(DISTINCT fb.currency) as currencies,
		       COALESCE(SUM(CASE WHEN fb.amount != 0 THEN 1 ELSE 0 END), 0) as active_balances
		FROM funds f
		LEFT JOIN fund_balances fb ON f.id = fb.fund_id
		GROUP BY f.id, f.label
		ORDER BY f.label
	`)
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
		fmt.Println("No funds found")
	}
	return nil
}
