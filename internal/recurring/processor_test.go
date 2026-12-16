package recurring_test

import (
	"database/sql"
	"math"
	"testing"
	"time"

	"github.com/DeprecatedLuar/pbank/internal/db"
	"github.com/DeprecatedLuar/pbank/internal/recurring"
)

const (
	dateFormat    = "2006-01-02"
	monthsBehind  = 2
	billingDay    = 1
	chargeAmount  = -15.5
	invariantDPS  = 1e8
	recurringName = "Netflix"
)

func openTestDB(t *testing.T) *sql.DB {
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
	return conn
}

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

func TestProcessDueTransactionsCatchesUpMissedCycles(t *testing.T) {
	conn := openTestDB(t)
	now := time.Now()
	thisMonth := time.Date(now.Year(), now.Month(), billingDay, 0, 0, 0, 0, time.UTC)
	var wantDates []string
	for i := monthsBehind; i >= 0; i-- {
		wantDates = append(wantDates, thisMonth.AddDate(0, -i, 0).Format(dateFormat))
	}
	wantNext := thisMonth.AddDate(0, 1, 0).Format(dateFormat)
	wantLast := wantDates[len(wantDates)-1]

	res, err := conn.Exec("INSERT INTO funds (label) VALUES ('wallet')")
	if err != nil {
		t.Fatal(err)
	}
	fundID, _ := res.LastInsertId()
	if _, err := conn.Exec(`
		INSERT INTO recurring_transactions (fund_id, currency, name, amount, billing_day, next_billing)
		VALUES (?, 'BRL', ?, ?, ?, ?)`, fundID, recurringName, chargeAmount, billingDay, wantDates[0]); err != nil {
		t.Fatal(err)
	}

	for run := 1; run <= 2; run++ {
		if err := recurring.ProcessDueTransactions(conn); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		assertInvariant(t, conn)

		rows, err := conn.Query("SELECT date, title, amount FROM transactions ORDER BY date")
		if err != nil {
			t.Fatal(err)
		}
		var dates []string
		for rows.Next() {
			var date, title string
			var amount float64
			if err := rows.Scan(&date, &title, &amount); err != nil {
				t.Fatal(err)
			}
			if title != "[Recurring] "+recurringName || amount != chargeAmount {
				t.Errorf("run %d: transaction %q %v", run, title, amount)
			}
			dates = append(dates, date)
		}
		rows.Close()
		if len(dates) != len(wantDates) {
			t.Fatalf("run %d: transaction dates = %v, want %v", run, dates, wantDates)
		}
		for i := range dates {
			if dates[i] != wantDates[i] {
				t.Errorf("run %d: transaction %d date = %s, want %s", run, i, dates[i], wantDates[i])
			}
		}

		var next, last string
		if err := conn.QueryRow("SELECT next_billing, last_charged FROM recurring_transactions").Scan(&next, &last); err != nil {
			t.Fatal(err)
		}
		if next != wantNext || last != wantLast {
			t.Errorf("run %d: next_billing = %s, last_charged = %s; want %s, %s", run, next, last, wantNext, wantLast)
		}
	}
}
