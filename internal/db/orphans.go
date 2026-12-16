package db

import (
	"database/sql"
	"fmt"
)

var fundChildTables = []string{"fund_balances", "transactions", "recurring_transactions"}

// DeleteOrphans removes rows whose fund no longer exists and returns the count removed.
func DeleteOrphans(conn *sql.DB) (int64, error) {
	tx, err := conn.Begin()
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	var total int64
	for _, table := range fundChildTables {
		res, err := tx.Exec(fmt.Sprintf(`DELETE FROM %s WHERE fund_id NOT IN (SELECT id FROM funds)`, table))
		if err != nil {
			return 0, fmt.Errorf("failed to delete orphans from %s: %w", table, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("failed to count orphans in %s: %w", table, err)
		}
		total += n
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit orphan cleanup: %w", err)
	}
	return total, nil
}
