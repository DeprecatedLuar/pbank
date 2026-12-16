package iou

import (
	"database/sql"
	"fmt"
	"math"
	"regexp"

	"github.com/DeprecatedLuar/pbank/internal/money"
)

const zeroRound = 8

var personPattern = regexp.MustCompile(`^[a-z0-9-]+$`)

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// CrossError reports a write that would flip the sign of an IOU balance.
type CrossError struct {
	Person   string
	Currency string
	Balance  float64
}

func (e *CrossError) Error() string {
	return fmt.Sprintf("this would flip the %s balance with %s from %s", e.Currency, e.Person, money.Format(e.Balance, e.Currency))
}

func ValidatePerson(name string) error {
	if !personPattern.MatchString(name) {
		return fmt.Errorf("invalid name '%s': use lowercase letters, digits and '-'", name)
	}
	return nil
}

// Balance is what person owes you in currency: positive when they owe you, negative when you owe them.
func Balance(q Querier, person, currency string) (float64, error) {
	var balance float64
	err := q.QueryRow(`
		SELECT COALESCE(-SUM(t.amount), 0)
		FROM ious i
		JOIN transactions t ON t.id = i.transaction_id
		WHERE i.person = ? AND t.currency = ?
	`, person, currency).Scan(&balance)
	if err != nil {
		return 0, fmt.Errorf("failed to read iou balance: %w", err)
	}
	return balance, nil
}

// Crosses reports whether before and after are strictly opposite in sign.
func Crosses(before, after float64) bool {
	b, a := Round(before), Round(after)
	return (b > 0 && a < 0) || (b < 0 && a > 0)
}

func Link(tx *sql.Tx, person string, txID int) error {
	if _, err := tx.Exec("INSERT INTO ious (person, transaction_id) VALUES (?, ?)", person, txID); err != nil {
		return fmt.Errorf("failed to link transaction to %s: %w", person, err)
	}
	return nil
}

func LinkedPerson(q Querier, txID int) (person string, linked bool, err error) {
	err = q.QueryRow("SELECT person FROM ious WHERE transaction_id = ?", txID).Scan(&person)
	if err == sql.ErrNoRows {
		return "", false, nil
	} else if err != nil {
		return "", false, fmt.Errorf("failed to read iou link: %w", err)
	}
	return person, true, nil
}

// Round rounds x to the precision used for IOU zero tests.
func Round(x float64) float64 {
	scale := math.Pow10(zeroRound)
	return math.Round(x*scale) / scale
}
