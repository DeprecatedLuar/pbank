package commands

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

const (
	answerYes     = "y"
	answerYesLong = "yes"
	promptSuffix  = " [y/N]: "
	msgAborted    = "Aborted"
)

// confirm asks prompt on the terminal; it returns refusal as an error when no answer can be given.
func confirm(prompt, refusal string) (bool, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false, errors.New(refusal)
	}
	fmt.Print(prompt + promptSuffix)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("failed to read confirmation: %w", err)
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	if err != nil && answer == "" {
		return false, errors.New(refusal)
	}
	switch answer {
	case answerYes, answerYesLong:
		return true, nil
	}
	return false, nil
}
