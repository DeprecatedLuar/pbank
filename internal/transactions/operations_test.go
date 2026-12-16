package transactions_test

import (
	"database/sql"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/DeprecatedLuar/pbank/internal/db"
	"github.com/DeprecatedLuar/pbank/internal/iou"
	"github.com/DeprecatedLuar/pbank/internal/money"
	"github.com/DeprecatedLuar/pbank/internal/transactions"
)

const (
	testDate     = "2026-01-15"
	brl          = "BRL"
	invariantDPS = 1e8
)

// openTestDB returns a fresh database in a temp PBANK_HOME with the given funds created.
func openTestDB(t *testing.T, funds ...string) *sql.DB {
	t.Helper()
	t.Setenv("PBANK_HOME", t.TempDir())
	conn, err := db.OpenDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.EnsureTables(conn); err != nil {
		t.Fatal(err)
	}
	for _, f := range funds {
		if _, err := conn.Exec("INSERT INTO funds (label) VALUES (?)", f); err != nil {
			t.Fatal(err)
		}
	}
	return conn
}

// assertInvariant checks that every cached fund balance equals the sum of its transactions.
func assertInvariant(t *testing.T, conn *sql.DB) {
	t.Helper()
	rows, err := conn.Query(`
		SELECT fb.fund_id, fb.currency, fb.amount,
		       COALESCE((SELECT SUM(t.amount) FROM transactions t
		                 WHERE t.fund_id = fb.fund_id AND t.currency = fb.currency), 0)
		FROM fund_balances fb`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var fundID int
		var currency string
		var cached, sum float64
		if err := rows.Scan(&fundID, &currency, &cached, &sum); err != nil {
			t.Fatal(err)
		}
		if math.Round(cached*invariantDPS) != math.Round(sum*invariantDPS) {
			t.Errorf("fund %d %s: balance %v != sum of transactions %v", fundID, currency, cached, sum)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var unbacked int
	if err := conn.QueryRow(`
		SELECT COUNT(*) FROM transactions t
		WHERE NOT EXISTS (SELECT 1 FROM fund_balances fb WHERE fb.fund_id = t.fund_id AND fb.currency = t.currency)
	`).Scan(&unbacked); err != nil {
		t.Fatal(err)
	}
	if unbacked > 0 {
		t.Errorf("%d transactions have no fund balance row", unbacked)
	}
}

func fundBalance(t *testing.T, conn *sql.DB, fund, currency string) float64 {
	t.Helper()
	var amount float64
	err := conn.QueryRow(`
		SELECT COALESCE((SELECT fb.amount FROM fund_balances fb JOIN funds f ON f.id = fb.fund_id
		                 WHERE f.label = ? AND fb.currency = ?), 0)`, fund, currency).Scan(&amount)
	if err != nil {
		t.Fatal(err)
	}
	return amount
}

func iouBalance(t *testing.T, conn *sql.DB, person string) float64 {
	t.Helper()
	b, err := iou.Balance(conn, person, brl)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func count(t *testing.T, conn *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func txCount(t *testing.T, conn *sql.DB) int {
	return count(t, conn, "SELECT COUNT(*) FROM transactions")
}

func iouCount(t *testing.T, conn *sql.DB) int {
	return count(t, conn, "SELECT COUNT(*) FROM ious")
}

func externalTxCount(t *testing.T, conn *sql.DB) int {
	return count(t, conn, "SELECT COUNT(*) FROM transactions t JOIN funds f ON f.id = t.fund_id WHERE f.label = 'external'")
}

func lastTxID(t *testing.T, conn *sql.DB) int {
	return count(t, conn, "SELECT MAX(id) FROM transactions")
}

func addIOU(t *testing.T, conn *sql.DB, fund string, amount float64, person string) {
	t.Helper()
	if _, _, err := transactions.AddIOU(conn, fund, brl, amount, "t", "", "", testDate, person); err != nil {
		t.Fatalf("AddIOU(%s, %v, %s): %v", fund, amount, person, err)
	}
	assertInvariant(t, conn)
}

func TestAddMoney(t *testing.T) {
	conn := openTestDB(t, "wallet", "old")
	if _, err := conn.Exec("UPDATE funds SET archived = 1 WHERE label = 'old'"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		fund    string
		amount  float64
		wantErr string
		balance float64
	}{
		{"add", "wallet", 100, "", 100},
		{"deduct", "wallet", -30, "", 70},
		{"archived fund", "old", 10, "fund 'old' is archived", 0},
		{"missing fund", "nope", 10, "fund 'nope' not found", 0},
		{"reserved fund", "external", 10, "fund 'external' is reserved", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := txCount(t, conn)
			err := transactions.AddMoney(conn, tt.fund, brl, tt.amount, "t", "", "", testDate)
			assertInvariant(t, conn)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if got := txCount(t, conn); got != before {
					t.Errorf("transactions = %d, want %d (nothing written)", got, before)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := fundBalance(t, conn, tt.fund, brl); got != tt.balance {
				t.Errorf("balance = %v, want %v", got, tt.balance)
			}
		})
	}
}

func TestAddIOU(t *testing.T) {
	conn := openTestDB(t, "wallet")

	addIOU(t, conn, "wallet", -100, "joao")
	if got := iouBalance(t, conn, "joao"); got != 100 {
		t.Fatalf("after lending 100: iou balance = %v, want 100", got)
	}
	if got := fundBalance(t, conn, "wallet", brl); got != -100 {
		t.Fatalf("after lending 100: fund balance = %v, want -100", got)
	}

	addIOU(t, conn, "wallet", 80, "joao")
	if got := iouBalance(t, conn, "joao"); got != 20 {
		t.Fatalf("after repay 80: iou balance = %v, want 20", got)
	}

	before, beforeLinks := txCount(t, conn), iouCount(t, conn)
	_, _, err := transactions.AddIOU(conn, "wallet", brl, 50, "t", "", "", testDate, "joao")
	var cross *iou.CrossError
	if !errors.As(err, &cross) {
		t.Fatalf("flip: err = %v, want *iou.CrossError", err)
	}
	if cross.Balance != 20 || cross.Person != "joao" || cross.Currency != brl {
		t.Errorf("CrossError = %+v, want joao BRL 20", cross)
	}
	if got := txCount(t, conn); got != before {
		t.Errorf("flip wrote transactions: %d, want %d", got, before)
	}
	if got := iouCount(t, conn); got != beforeLinks {
		t.Errorf("flip wrote ious: %d, want %d", got, beforeLinks)
	}
	if got := iouBalance(t, conn, "joao"); got != 20 {
		t.Errorf("after refused flip: iou balance = %v, want 20", got)
	}
	assertInvariant(t, conn)

	addIOU(t, conn, "wallet", 20, "joao")
	if got := iouBalance(t, conn, "joao"); got != 0 {
		t.Errorf("after exact settle: iou balance = %v, want 0", got)
	}

	addIOU(t, conn, "wallet", -0.1, "ana")
	addIOU(t, conn, "wallet", -0.2, "ana")
	addIOU(t, conn, "wallet", 0.3, "ana")
	if got := money.RoundMax(iouBalance(t, conn, "ana")); got != 0 {
		t.Errorf("after 0.1+0.2-0.3: iou balance = %v, want 0", got)
	}
	addIOU(t, conn, "wallet", 5, "ana")

	beforeExternal := externalTxCount(t, conn)
	addIOU(t, conn, "external", -40, "rui")
	if got := externalTxCount(t, conn); got != beforeExternal+1 {
		t.Errorf("external lend: external transactions = %d, want %d", got, beforeExternal+1)
	}
	if got := fundBalance(t, conn, "external", brl); got != -40 {
		t.Errorf("external lend: external balance = %v, want -40", got)
	}
	if got := iouBalance(t, conn, "rui"); got != 40 {
		t.Errorf("external lend: iou balance = %v, want 40", got)
	}
}

func TestUndoAndUpdateAmount(t *testing.T) {
	conn := openTestDB(t, "wallet")

	addIOU(t, conn, "wallet", -100, "joao")
	lend := lastTxID(t, conn)
	addIOU(t, conn, "wallet", 80, "joao")
	repay := lastTxID(t, conn)
	if err := transactions.AddMoney(conn, "wallet", brl, 500, "salary", "", "", testDate); err != nil {
		t.Fatal(err)
	}
	plain := lastTxID(t, conn)

	refused := []struct {
		name string
		op   func() error
	}{
		{"undo early lend after partial repay", func() error { return transactions.Undo(conn, lend) }},
		{"edit repay past the balance", func() error { return transactions.UpdateAmount(conn, repay, 150) }},
		{"edit lend below the repaid amount", func() error { return transactions.UpdateAmount(conn, lend, -50) }},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			before, beforeLinks := txCount(t, conn), iouCount(t, conn)
			err := tt.op()
			if err == nil || !strings.Contains(err.Error(), "would flip") {
				t.Fatalf("err = %v, want flip refusal", err)
			}
			if got := iouBalance(t, conn, "joao"); got != 20 {
				t.Errorf("iou balance = %v, want 20", got)
			}
			if got := fundBalance(t, conn, "wallet", brl); got != 480 {
				t.Errorf("fund balance = %v, want 480", got)
			}
			if got := txCount(t, conn); got != before {
				t.Errorf("transactions = %d, want %d", got, before)
			}
			if got := iouCount(t, conn); got != beforeLinks {
				t.Errorf("ious rows = %d, want %d", got, beforeLinks)
			}
			assertInvariant(t, conn)
		})
	}

	steps := []struct {
		name     string
		op       func() error
		fund     float64
		iouJoao  float64
		iouLinks int
	}{
		{"edit plain amount", func() error { return transactions.UpdateAmount(conn, plain, 300) }, 280, 20, 2},
		{"edit repay to settle", func() error { return transactions.UpdateAmount(conn, repay, 100) }, 300, 0, 2},
		{"undo repay", func() error { return transactions.Undo(conn, repay) }, 200, 100, 1},
		{"undo plain", func() error { return transactions.Undo(conn, plain) }, -100, 100, 1},
		{"undo lend", func() error { return transactions.Undo(conn, lend) }, 0, 0, 0},
	}
	for _, tt := range steps {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.op(); err != nil {
				t.Fatal(err)
			}
			assertInvariant(t, conn)
			if got := fundBalance(t, conn, "wallet", brl); got != tt.fund {
				t.Errorf("fund balance = %v, want %v", got, tt.fund)
			}
			if got := iouBalance(t, conn, "joao"); got != tt.iouJoao {
				t.Errorf("iou balance = %v, want %v", got, tt.iouJoao)
			}
			if got := iouCount(t, conn); got != tt.iouLinks {
				t.Errorf("ious rows = %d, want %d", got, tt.iouLinks)
			}
		})
	}
}
