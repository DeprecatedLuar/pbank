package transactions

import (
	"database/sql"
	"fmt"

	"github.com/DeprecatedLuar/pbank/internal/constants"
	"github.com/DeprecatedLuar/pbank/internal/iou"
	"github.com/DeprecatedLuar/pbank/internal/money"
)

const (
	dateFormat     = "2006-01-02"
	initialBalance = 0
)

const (
	errTxArchivedFund = "transaction %d belongs to archived fund '%s'"
	errIOUFlip        = "transaction %d is linked to %s: this would flip the %s balance from %s to %s, undo or edit their later transactions first"
)

const (
	fieldTitle    = "title"
	fieldCategory = "category"
	fieldNotes    = "notes"
	fieldDate     = "date"
)

func AddMoney(db *sql.DB, fundLabel, currency string, amount float64, title, category, notes, date string) error {
	if fundLabel == constants.ExternalFund {
		return fmt.Errorf(constants.ErrFundReserved, fundLabel)
	}
	fundID, err := lookupFund(db, fundLabel)
	if err != nil {
		return err
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := insert(tx, fundID, currency, amount, title, category, notes, date); err != nil {
		return err
	}
	newBalance, err := readBalance(tx, fundID, currency)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	fmt.Println(FundLine(amount, currency, fundLabel, newBalance))
	return nil
}

// AddIOU records a transaction linked to person, refusing writes that flip the IOU balance.
func AddIOU(db *sql.DB, fundLabel, currency string, amount float64, title, category, notes, date, person string) (fundBalance, iouBalance float64, err error) {
	fundID, err := lookupFund(db, fundLabel)
	if err != nil {
		return 0, 0, err
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	before, err := iou.Balance(tx, person, currency)
	if err != nil {
		return 0, 0, err
	}
	after := before - amount
	if iou.Crosses(before, after) {
		return 0, 0, &iou.CrossError{Person: person, Currency: currency, Balance: before}
	}

	txID, err := insert(tx, fundID, currency, amount, title, category, notes, date)
	if err != nil {
		return 0, 0, err
	}
	if err := iou.Link(tx, person, txID); err != nil {
		return 0, 0, err
	}
	fundBalance, err = readBalance(tx, fundID, currency)
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return fundBalance, after, nil
}

// FundLine describes a money movement on a fund and its resulting balance.
func FundLine(amount float64, currency, fund string, balance float64) string {
	if amount > 0 {
		return fmt.Sprintf("Added %s %s to %s (balance: %s %s)",
			money.Format(amount, currency), currency, fund, money.Format(balance, currency), currency)
	}
	return fmt.Sprintf("Deducted %s %s from %s (balance: %s %s)",
		money.Format(-amount, currency), currency, fund, money.Format(balance, currency), currency)
}

func lookupFund(db *sql.DB, label string) (int, error) {
	var fundID int
	var archived bool
	err := db.QueryRow("SELECT id, archived FROM funds WHERE label = ?", label).Scan(&fundID, &archived)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("fund '%s' not found", label)
	} else if err != nil {
		return 0, err
	}
	if archived {
		return 0, fmt.Errorf("fund '%s' is archived", label)
	}
	return fundID, nil
}

// insert records a transaction and applies it to the fund balance.
func insert(tx *sql.Tx, fundID int, currency string, amount float64, title, category, notes, date string) (int, error) {
	_, err := tx.Exec(`
		INSERT INTO fund_balances (fund_id, currency, amount)
		VALUES (?, ?, ?)
		ON CONFLICT(fund_id, currency) DO NOTHING
	`, fundID, currency, initialBalance)
	if err != nil {
		return 0, err
	}

	res, err := tx.Exec(`
		INSERT INTO transactions (fund_id, currency, date, title, amount, category, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, fundID, currency, date, title, amount, category, notes)
	if err != nil {
		return 0, fmt.Errorf("failed to create transaction: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to read transaction id: %w", err)
	}

	_, err = tx.Exec(`
		UPDATE fund_balances
		SET amount = amount + ?
		WHERE fund_id = ? AND currency = ?
	`, amount, fundID, currency)
	if err != nil {
		return 0, fmt.Errorf("failed to update balance: %w", err)
	}
	return int(id), nil
}

func readBalance(tx *sql.Tx, fundID int, currency string) (float64, error) {
	var balance float64
	err := tx.QueryRow("SELECT amount FROM fund_balances WHERE fund_id = ? AND currency = ?", fundID, currency).Scan(&balance)
	if err != nil {
		return 0, fmt.Errorf("failed to read balance: %w", err)
	}
	return balance, nil
}

// guardIOUFlip refuses a change to an IOU-linked transaction that would flip the person's balance.
func guardIOUFlip(tx *sql.Tx, txID int, currency string, after func(before float64) float64) error {
	person, linked, err := iou.LinkedPerson(tx, txID)
	if err != nil {
		return err
	}
	if !linked {
		return nil
	}
	before, err := iou.Balance(tx, person, currency)
	if err != nil {
		return err
	}
	if next := after(before); iou.Crosses(before, next) {
		return fmt.Errorf(errIOUFlip, txID, person, currency, money.Format(before, currency), money.Format(next, currency))
	}
	return nil
}

// Currency returns the currency of transaction txID.
func Currency(db *sql.DB, txID int) (string, error) {
	var currency string
	err := db.QueryRow("SELECT currency FROM transactions WHERE id = ?", txID).Scan(&currency)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("transaction %d not found", txID)
	} else if err != nil {
		return "", err
	}
	return currency, nil
}

func UpdateAmount(db *sql.DB, txID int, newAmount float64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var oldAmount float64
	var fundID int
	var currency, fundLabel string
	var archived bool
	err = tx.QueryRow(`
		SELECT t.amount, t.fund_id, t.currency, f.label, f.archived
		FROM transactions t
		JOIN funds f ON t.fund_id = f.id
		WHERE t.id = ?
	`, txID).Scan(&oldAmount, &fundID, &currency, &fundLabel, &archived)
	if err == sql.ErrNoRows {
		return fmt.Errorf("transaction %d not found", txID)
	} else if err != nil {
		return err
	}
	if archived {
		return fmt.Errorf(errTxArchivedFund, txID, fundLabel)
	}

	diff := newAmount - oldAmount

	if err := guardIOUFlip(tx, txID, currency, func(before float64) float64 { return before - diff }); err != nil {
		return err
	}

	_, err = tx.Exec("UPDATE transactions SET amount = ? WHERE id = ?", newAmount, txID)
	if err != nil {
		return fmt.Errorf("failed to update transaction: %w", err)
	}

	_, err = tx.Exec(`
		UPDATE fund_balances
		SET amount = amount + ?
		WHERE fund_id = ? AND currency = ?
	`, diff, fundID, currency)
	if err != nil {
		return fmt.Errorf("failed to update balance: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	fmt.Printf("Updated transaction %d: amount %s → %s (balance adjusted by %s %s)\n", txID,
		money.Format(oldAmount, currency), money.Format(newAmount, currency), money.Format(diff, currency), currency)
	return nil
}

func UpdateField(db *sql.DB, txID int, field, value string) error {
	var exists bool
	err := db.QueryRow("SELECT 1 FROM transactions WHERE id = ?", txID).Scan(&exists)
	if err == sql.ErrNoRows {
		return fmt.Errorf("transaction %d not found", txID)
	} else if err != nil {
		return err
	}

	updateQueries := map[string]string{
		fieldTitle:    "UPDATE transactions SET title = ? WHERE id = ?",
		fieldCategory: "UPDATE transactions SET category = ? WHERE id = ?",
		fieldNotes:    "UPDATE transactions SET notes = ? WHERE id = ?",
		fieldDate:     "UPDATE transactions SET date = ? WHERE id = ?",
	}
	query, ok := updateQueries[field]
	if !ok {
		return fmt.Errorf("invalid field '%s'", field)
	}

	_, err = db.Exec(query, value, txID)
	if err != nil {
		return fmt.Errorf("failed to update %s: %w", field, err)
	}

	fmt.Printf("Updated transaction %d: %s = %s\n", txID, field, value)
	return nil
}

func Undo(db *sql.DB, txID int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var amount float64
	var fundID int
	var currency, title, fundLabel string
	var archived bool
	err = tx.QueryRow(`
		SELECT t.amount, t.fund_id, t.currency, t.title, f.label, f.archived
		FROM transactions t
		JOIN funds f ON t.fund_id = f.id
		WHERE t.id = ?
	`, txID).Scan(&amount, &fundID, &currency, &title, &fundLabel, &archived)
	if err == sql.ErrNoRows {
		return fmt.Errorf("transaction %d not found", txID)
	} else if err != nil {
		return err
	}
	if archived {
		return fmt.Errorf(errTxArchivedFund, txID, fundLabel)
	}

	if err := guardIOUFlip(tx, txID, currency, func(before float64) float64 { return before + amount }); err != nil {
		return err
	}

	_, err = tx.Exec("DELETE FROM transactions WHERE id = ?", txID)
	if err != nil {
		return fmt.Errorf("failed to delete transaction: %w", err)
	}

	_, err = tx.Exec(`
		UPDATE fund_balances
		SET amount = amount - ?
		WHERE fund_id = ? AND currency = ?
	`, amount, fundID, currency)
	if err != nil {
		return fmt.Errorf("failed to update balance: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	var newBalance float64
	db.QueryRow("SELECT amount FROM fund_balances WHERE fund_id = ? AND currency = ?", fundID, currency).Scan(&newBalance)

	fmt.Printf("Undid transaction %d: '%s' (%s %s reverted, new balance: %s %s)\n", txID, title,
		money.Format(amount, currency), currency, money.Format(newBalance, currency), currency)
	return nil
}
