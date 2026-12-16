package selfheal

import (
	"database/sql"
	"fmt"
	"os"

	"github.com/DeprecatedLuar/pbank/internal/db"
	"github.com/DeprecatedLuar/pbank/internal/recurring"
)

const orphanNoticeFmt = "Removed %d orphaned rows (balances, transactions, recurring items of deleted funds)\n"

// Run performs startup checks on every binary invocation.
// Returns non-fatal errors (logged but don't block execution).
func Run(conn *sql.DB) error {
	removed, err := db.DeleteOrphans(conn)
	if err != nil {
		return fmt.Errorf("orphan cleanup: %w", err)
	}
	if removed > 0 {
		fmt.Fprintf(os.Stderr, orphanNoticeFmt, removed)
	}

	// Process due recurring transactions
	if err := recurring.ProcessDueTransactions(conn); err != nil {
		return fmt.Errorf("recurring transaction processing: %w", err)
	}

	// Future: Add other self-healing checks here
	// - Currency cache refresh
	// - Data integrity checks

	return nil
}
