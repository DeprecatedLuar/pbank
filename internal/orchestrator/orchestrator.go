package orchestrator

import (
	"fmt"
	"os"

	"github.com/DeprecatedLuar/pbank/internal/commands"
	"github.com/DeprecatedLuar/pbank/internal/db"
	"github.com/DeprecatedLuar/pbank/internal/selfheal"
)

// Exit codes
const (
	exitSuccess = 0
	exitError   = 1
)

// Argument indices
const (
	minArgs    = 2
	cmdArgIdx  = 1
	argsOffset = 2
)

// Command names
const (
	cmdHelp      = "help"
	cmdFund      = "fund"
	cmdAdd       = "add"
	cmdDeduct    = "deduct"
	cmdList      = "history"
	cmdEdit      = "edit"
	cmdBalance   = "balance"
	cmdNetworth  = "networth"
	cmdRecurring = "recurring"
	cmdIOU       = "iou"
)

// Help flags
const (
	flagHelp      = "--help"
	flagHelpShort = "-h"
)

// showHelp prints a help page and returns the exit code; errors go to stderr.
func showHelp(args []string) int {
	if err := commands.HandleHelp(args); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return exitError
	}
	return exitSuccess
}

// showUsage prints a help page for a failed invocation and always returns exitError.
func showUsage(args []string) int {
	_ = showHelp(args) // exit code is always exitError for a failed invocation
	return exitError
}

// Run orchestrates the application flow and returns an exit code.
// It sequences calls to handlers without containing business logic.
func Run(args []string) int {
	if len(args) < minArgs {
		return showUsage([]string{})
	}

	cmd := args[cmdArgIdx]

	if cmd == cmdHelp || cmd == flagHelp || cmd == flagHelpShort {
		return showHelp(args[cmdArgIdx:])
	}

	database, err := db.OpenDB()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return exitError
	}
	defer database.Close()

	if err := db.EnsureTables(database); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return exitError
	}

	// Self-healing: process recurring transactions
	if err := selfheal.Run(database); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: self-heal failed: %v\n", err)
		// Non-fatal - continue to command execution
	}

	switch cmd {
	case cmdFund:
		if len(args) < minArgs+1 {
			return showUsage([]string{cmdHelp, cmdFund})
		}
		if err := commands.HandleFund(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdIOU:
		if len(args) < minArgs+1 {
			return showUsage([]string{cmdHelp, cmdIOU})
		}
		if err := commands.HandleIOU(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdAdd:
		if err := commands.HandleAdd(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdDeduct:
		if err := commands.HandleDeduct(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdList:
		if err := commands.HandleHistory(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdEdit:
		if err := commands.HandleEdit(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdBalance:
		if err := commands.HandleBalance(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdNetworth:
		if err := commands.HandleNetworth(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	case cmdRecurring:
		if len(args) < minArgs+1 {
			return showUsage([]string{cmdHelp, cmdRecurring})
		}
		if err := commands.HandleRecurring(database, args[argsOffset:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return exitError
		}
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", cmd)
		return showUsage([]string{})
	}

	return exitSuccess
}
