package db

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/DeprecatedLuar/pbank/internal/constants"
	_ "modernc.org/sqlite"
)

// Database configuration
const (
	dbFile            = "finances.db"
	dataDir           = "pbank"
	defaultDataSubdir = ".local/share"
	dataDirPerm       = 0755
	dsnPragmas        = "?_pragma=foreign_keys(1)"
	reservedNotice    = "notice: fund '%s' is now reserved; renamed your fund to '%s'\n"
	renamedLabelFmt   = "%s-%d"
)

// Environment variables
const (
	envPbankHome   = "PBANK_HOME"
	envXDGDataHome = "XDG_DATA_HOME"
)

func getDBPath() string {
	// Override via env var
	if home := os.Getenv(envPbankHome); home != "" {
		return filepath.Join(home, dbFile)
	}
	// XDG data home
	if xdg := os.Getenv(envXDGDataHome); xdg != "" {
		return filepath.Join(xdg, dataDir, dbFile)
	}
	// Default: ~/.local/share/pbank/
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, defaultDataSubdir, dataDir, dbFile)
	}
	// Fallback if home dir lookup fails
	return filepath.Join(defaultDataSubdir, dataDir, dbFile)
}

func OpenDB() (*sql.DB, error) {
	dbPath := getDBPath()
	// Ensure directory exists
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, dataDirPerm); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath+dsnPragmas)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	return db, nil
}

func EnsureTables(db *sql.DB) error {
	// Check if old subscriptions table exists (for migration)
	var tableName string
	err := db.QueryRow(`
		SELECT name FROM sqlite_master
		WHERE type='table' AND name='subscriptions'
	`).Scan(&tableName)

	if err == nil {
		// Old table exists, migrate it
		_, err = db.Exec(`ALTER TABLE subscriptions RENAME TO recurring_transactions`)
		if err != nil {
			return fmt.Errorf("failed to rename subscriptions table: %w", err)
		}

		// Add missing columns (ignore errors if they already exist)
		db.Exec(`ALTER TABLE recurring_transactions ADD COLUMN category TEXT`)
		db.Exec(`ALTER TABLE recurring_transactions ADD COLUMN notes TEXT`)
	}

	hasIOUs, err := tableExists(db, "ious")
	if err != nil {
		return err
	}
	hasFunds, err := tableExists(db, "funds")
	if err != nil {
		return err
	}
	migrateReserved := hasFunds && !hasIOUs

	// Create tables (with CREATE TABLE IF NOT EXISTS)
	schema := `
	CREATE TABLE IF NOT EXISTS funds (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		label TEXT NOT NULL UNIQUE,
		archived INTEGER NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS fund_balances (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		fund_id INTEGER NOT NULL,
		currency TEXT NOT NULL,
		amount REAL NOT NULL DEFAULT 0,
		UNIQUE(fund_id, currency),
		FOREIGN KEY (fund_id) REFERENCES funds(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS transactions (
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

	CREATE TABLE IF NOT EXISTS recurring_transactions (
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

	CREATE TABLE IF NOT EXISTS ious (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		person TEXT NOT NULL,
		transaction_id INTEGER NOT NULL UNIQUE,
		FOREIGN KEY (transaction_id) REFERENCES transactions(id) ON DELETE CASCADE
	);
	`

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin schema transaction: %w", err)
	}
	defer tx.Rollback()

	renamedTo := ""
	if migrateReserved {
		if renamedTo, err = renameReservedFund(tx); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(schema); err != nil {
		return fmt.Errorf("failed to create tables: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit schema: %w", err)
	}
	if renamedTo != "" {
		fmt.Fprintf(os.Stderr, reservedNotice, constants.ExternalFund, renamedTo)
	}

	var archivedCols int
	err = db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('funds') WHERE name = 'archived'`).Scan(&archivedCols)
	if err != nil {
		return fmt.Errorf("failed to inspect funds table: %w", err)
	}
	if archivedCols == 0 {
		_, err = db.Exec(`ALTER TABLE funds ADD COLUMN archived INTEGER NOT NULL DEFAULT 0`)
		if err != nil {
			return fmt.Errorf("failed to add funds.archived column: %w", err)
		}
	}

	if _, err = db.Exec(`INSERT OR IGNORE INTO funds (label) VALUES (?)`, constants.ExternalFund); err != nil {
		return fmt.Errorf("failed to ensure %s fund: %w", constants.ExternalFund, err)
	}
	return nil
}

func tableExists(db *sql.DB, name string) (bool, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name = ?`, name).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("failed to inspect %s table: %w", name, err)
	}
	return count > 0, nil
}

// renameReservedFund renames a user fund holding the reserved label to the first free numbered label.
func renameReservedFund(tx *sql.Tx) (string, error) {
	var id int
	err := tx.QueryRow(`SELECT id FROM funds WHERE label = ?`, constants.ExternalFund).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to look up %s fund: %w", constants.ExternalFund, err)
	}
	for n := 1; ; n++ {
		label := fmt.Sprintf(renamedLabelFmt, constants.ExternalFund, n)
		var taken int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM funds WHERE label = ?`, label).Scan(&taken); err != nil {
			return "", fmt.Errorf("failed to check fund label %s: %w", label, err)
		}
		if taken > 0 {
			continue
		}
		if _, err := tx.Exec(`UPDATE funds SET label = ? WHERE id = ?`, label, id); err != nil {
			return "", fmt.Errorf("failed to rename %s fund: %w", constants.ExternalFund, err)
		}
		return label, nil
	}
}
