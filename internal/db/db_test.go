package db

import (
	"database/sql"
	"testing"

	"github.com/DeprecatedLuar/pbank/internal/constants"
)

// legacySchema is the schema before the ious table and the reserved external fund existed.
const legacySchema = `
CREATE TABLE funds (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	label TEXT NOT NULL UNIQUE,
	archived INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE fund_balances (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fund_id INTEGER NOT NULL,
	currency TEXT NOT NULL,
	amount REAL NOT NULL DEFAULT 0,
	UNIQUE(fund_id, currency),
	FOREIGN KEY (fund_id) REFERENCES funds(id) ON DELETE CASCADE
);
CREATE TABLE transactions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fund_id INTEGER NOT NULL,
	currency TEXT NOT NULL,
	date TEXT NOT NULL,
	title TEXT NOT NULL,
	amount REAL NOT NULL,
	category TEXT,
	notes TEXT,
	FOREIGN KEY (fund_id) REFERENCES funds(id) ON DELETE CASCADE
);
CREATE TABLE recurring_transactions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fund_id INTEGER NOT NULL,
	currency TEXT NOT NULL,
	name TEXT NOT NULL,
	amount REAL NOT NULL,
	billing_day INTEGER NOT NULL,
	last_charged TEXT,
	next_billing TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'active',
	category TEXT,
	notes TEXT,
	FOREIGN KEY (fund_id) REFERENCES funds(id) ON DELETE CASCADE
);
`

const legacyAmount = 50.0

func openTemp(t *testing.T) *sql.DB {
	t.Helper()
	t.Setenv("PBANK_HOME", t.TempDir())
	conn, err := OpenDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func scanInt(t *testing.T, conn *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestEnsureTablesIdempotent(t *testing.T) {
	conn := openTemp(t)
	for i := 0; i < 2; i++ {
		if err := EnsureTables(conn); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	for _, table := range []string{"funds", "fund_balances", "transactions", "recurring_transactions", "ious"} {
		if ok, err := tableExists(conn, table); err != nil || !ok {
			t.Errorf("table %s exists = %v, %v", table, ok, err)
		}
	}
	if n := scanInt(t, conn, "SELECT COUNT(*) FROM funds WHERE label = ?", constants.ExternalFund); n != 1 {
		t.Errorf("%s funds = %d, want 1", constants.ExternalFund, n)
	}
}

func TestEnsureTablesRenamesLegacyExternalFund(t *testing.T) {
	tests := []struct {
		name      string
		taken     []string
		renamedTo string
	}{
		{"first free label", nil, "external-1"},
		{"skips taken label", []string{"external-1"}, "external-2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := openTemp(t)
			if _, err := conn.Exec(legacySchema); err != nil {
				t.Fatal(err)
			}
			res, err := conn.Exec("INSERT INTO funds (label) VALUES (?)", constants.ExternalFund)
			if err != nil {
				t.Fatal(err)
			}
			userFundID, _ := res.LastInsertId()
			for _, label := range tt.taken {
				if _, err := conn.Exec("INSERT INTO funds (label) VALUES (?)", label); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := conn.Exec("INSERT INTO fund_balances (fund_id, currency, amount) VALUES (?, 'BRL', ?)", userFundID, legacyAmount); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Exec("INSERT INTO transactions (fund_id, currency, date, title, amount) VALUES (?, 'BRL', '2025-01-01', 'seed', ?)", userFundID, legacyAmount); err != nil {
				t.Fatal(err)
			}

			for i := 0; i < 2; i++ {
				if err := EnsureTables(conn); err != nil {
					t.Fatalf("run %d: %v", i+1, err)
				}
			}

			var label string
			if err := conn.QueryRow("SELECT label FROM funds WHERE id = ?", userFundID).Scan(&label); err != nil {
				t.Fatal(err)
			}
			if label != tt.renamedTo {
				t.Errorf("user fund label = %q, want %q", label, tt.renamedTo)
			}
			var balance, txSum float64
			if err := conn.QueryRow("SELECT amount FROM fund_balances WHERE fund_id = ?", userFundID).Scan(&balance); err != nil {
				t.Fatal(err)
			}
			if err := conn.QueryRow("SELECT SUM(amount) FROM transactions WHERE fund_id = ?", userFundID).Scan(&txSum); err != nil {
				t.Fatal(err)
			}
			if balance != legacyAmount || txSum != legacyAmount {
				t.Errorf("renamed fund balance = %v, transactions = %v, want %v", balance, txSum, legacyAmount)
			}

			var stubID int
			if err := conn.QueryRow("SELECT id FROM funds WHERE label = ?", constants.ExternalFund).Scan(&stubID); err != nil {
				t.Fatalf("%s stub missing: %v", constants.ExternalFund, err)
			}
			if int64(stubID) == userFundID {
				t.Errorf("stub reuses the user fund id %d", stubID)
			}
			if n := scanInt(t, conn, "SELECT COUNT(*) FROM transactions WHERE fund_id = ?", stubID); n != 0 {
				t.Errorf("stub has %d transactions, want 0", n)
			}
			if n := scanInt(t, conn, "SELECT COUNT(*) FROM funds WHERE label LIKE 'external-%'"); n != len(tt.taken)+1 {
				t.Errorf("external-N funds = %d, want %d (renamed once)", n, len(tt.taken)+1)
			}
			if ok, err := tableExists(conn, "ious"); err != nil || !ok {
				t.Errorf("ious table exists = %v, %v", ok, err)
			}
		})
	}
}
