package orchestrator_test

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/DeprecatedLuar/pbank/internal/orchestrator"
)

const binary = "pbank"

type step struct {
	args   []string
	code   int
	stdout string   // exact stdout when set
	out    []string // stdout substrings
	errOut []string // stderr substrings
	absent []string // must not appear in stdout
	silent bool     // stdout must be empty
}

// run executes pbank with args, stdin on /dev/null, and returns exit code, stdout and stderr.
func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	stdin, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	origIn, origOut, origErr := os.Stdin, os.Stdout, os.Stderr
	restore := func() { os.Stdin, os.Stdout, os.Stderr = origIn, origOut, origErr }
	t.Cleanup(restore)
	os.Stdin, os.Stdout, os.Stderr = stdin, outW, errW

	outC, errC := drain(outR), drain(errR)
	code := orchestrator.Run(append([]string{binary}, args...))
	outW.Close()
	errW.Close()
	restore()
	return code, <-outC, <-errC
}

func drain(r *os.File) <-chan string {
	c := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		r.Close()
		c <- string(b)
	}()
	return c
}

func runSteps(t *testing.T, steps []step) {
	t.Helper()
	t.Setenv("PBANK_HOME", t.TempDir())
	for _, s := range steps {
		code, out, errOut := run(t, s.args...)
		cmd := strings.Join(s.args, " ")
		if code != s.code {
			t.Errorf("%s: exit %d, want %d\nstdout: %s\nstderr: %s", cmd, code, s.code, out, errOut)
		}
		if s.stdout != "" && out != s.stdout {
			t.Errorf("%s: stdout =\n%q\nwant\n%q", cmd, out, s.stdout)
		}
		for _, want := range s.out {
			if !strings.Contains(out, want) {
				t.Errorf("%s: stdout missing %q\ngot: %s", cmd, want, out)
			}
		}
		for _, want := range s.errOut {
			if !strings.Contains(errOut, want) {
				t.Errorf("%s: stderr missing %q\ngot: %s", cmd, want, errOut)
			}
		}
		if s.silent && out != "" {
			t.Errorf("%s: stdout = %q, want empty", cmd, out)
		}
		for _, bad := range s.absent {
			if strings.Contains(out, bad) {
				t.Errorf("%s: stdout contains %q\ngot: %s", cmd, bad, out)
			}
		}
	}
}

func args(s ...string) []string { return s }

func ok(a []string, out ...string) step { return step{args: a, out: out} }

func fail(a []string, errOut ...string) step {
	return step{args: a, code: 1, errOut: errOut, silent: true}
}

func TestCLI(t *testing.T) {
	addWallet := ok(args("fund", "add", "wallet"), "Fund 'wallet' added")

	scenarios := []struct {
		name  string
		steps []step
	}{
		{"iou lifecycle", []step{
			addWallet,
			{args: args("deduct", "wallet", "BRL", "100", "Lunch", "--iou", "joao"),
				stdout: "Deducted 100.00 BRL from wallet (balance: -100.00 BRL)\njoao owes you 100.00 BRL\n"},
			{args: args("add", "wallet", "BRL", "80", "Repay", "--iou", "joao"),
				stdout: "Added 80.00 BRL to wallet (balance: -20.00 BRL)\njoao owes you 20.00 BRL\n"},
			fail(args("add", "wallet", "BRL", "50", "Joe's", "--iou", "joao"),
				"Error: joao owes you 20.00 BRL: this would flip the balance. Split it:\n"+
					`  pbank add wallet BRL 20 'Joe'\''s' --iou joao`+"\n"+
					`  pbank add wallet BRL 30 'Joe'\''s' --iou joao`+"\n"+
					"drop --iou on the second if it is not owed"),
			ok(args("add", "wallet", "BRL", "20", "Settle", "--iou", "joao"), "joao is settled in BRL"),
			ok(args("add", "wallet", "BRL", "30", "Borrow", "--iou", "rui"), "you owe rui 30.00 BRL"),
		}},
		{"deduct external prints only the iou line", []step{
			{args: args("deduct", "external", "BRL", "40", "Dinner", "--iou", "ana"),
				stdout: "ana owes you 40.00 BRL\n"},
		}},
		{"plain add and deduct", []step{
			addWallet,
			{args: args("add", "wallet", "BRL", "5", "Coffee"),
				stdout: "Added 5.00 BRL to wallet (balance: 5.00 BRL)\n"},
			{args: args("deduct", "wallet", "BRL", "2.5", "Snack"),
				stdout: "Deducted 2.50 BRL from wallet (balance: 2.50 BRL)\n"},
		}},
		{"input errors write nothing", []step{
			addWallet,
			fail(args("deduct", "wallet", "BRL", "-5", "x", "--iou", "joao"), "amount must be positive with --iou"),
			fail(args("add", "wallet", "BRL", "0", "x", "--iou", "joao"), "amount must be positive with --iou"),
			fail(args("add", "wallet", "BRL", "NaN", "x"), "invalid amount: must be finite"),
			fail(args("add", "wallet", "BRL", "Inf", "x", "--iou", "joao"), "invalid amount: must be finite"),
			fail(args("deduct", "wallet", "BRL", "-Inf", "x"), "invalid amount: must be finite"),
			fail(args("add", "wallet", "BRL", "5", "x", "--iou"), "--iou requires a person"),
			fail(args("add", "wallet", "BRL", "5", "x", "--iou", "joao", "--iou", "rui"), "--iou given more than once"),
			fail(args("add", "wallet", "BRL", "5", "x", "--iou", "Joao"), "invalid name 'Joao'"),
			fail(args("add", "wallet", "BRL", "5", "x", "--iou", "joao", "--recurring", "5"), "--iou cannot be combined with --recurring"),
			fail(args("deduct", "wallet", "BRL", "5", "x", "--recurring", "5", "--iou", "joao"), "--iou cannot be combined with --recurring"),
			ok(args("history"), "No transactions found"),
			ok(args("recurring", "list"), "No recurring transactions found"),
			ok(args("iou", "ls"), "No open IOUs"),
		}},
		{"reserved external refused", []step{
			fail(args("fund", "add", "external"), "fund 'external' is reserved"),
			fail(args("fund", "rm", "external", "-fy"), "fund 'external' is reserved"),
			fail(args("fund", "archive", "external"), "fund 'external' is reserved"),
			fail(args("fund", "unarchive", "external"), "fund 'external' is reserved"),
			fail(args("add", "external", "BRL", "5", "x"), "fund 'external' is reserved"),
			fail(args("deduct", "external", "BRL", "5", "x"), "fund 'external' is reserved"),
			fail(args("balance", "--fund", "external"), "fund 'external' is reserved"),
			fail(args("history", "--fund", "external"), "fund 'external' is reserved"),
			fail(args("recurring", "add", "external", "BRL", "5", "x", "1"), "fund 'external' is reserved"),
			fail(args("recurring", "list", "--fund", "external"), "fund 'external' is reserved"),
		}},
		{"external hidden from listings", []step{
			addWallet,
			ok(args("add", "wallet", "BRL", "10", "Coffee")),
			ok(args("deduct", "external", "BRL", "40", "Dinner", "--iou", "ana")),
			{args: args("balance"), out: []string{"wallet:"}, absent: []string{"external"}},
			{args: args("fund", "list"), out: []string{"wallet"}, absent: []string{"external"}},
			{args: args("fund", "list", "--archived"), out: []string{"No archived funds"}, absent: []string{"external"}},
			{args: args("history"), out: []string{"Coffee"}, absent: []string{"external", "Dinner"}},
			{args: args("history", "--archived"), out: []string{"No transactions found"}, absent: []string{"external"}},
		}},
		{"iou ls get forgive", []step{
			addWallet,
			ok(args("deduct", "wallet", "BRL", "100", "Lunch", "--iou", "joao")),
			ok(args("add", "wallet", "BRL", "30", "Loan", "--iou", "rui")),
			{args: args("iou", "ls"), stdout: "joao:\n  BRL: 100.00\n\nrui:\n  BRL: -30.00\n"},
			ok(args("iou", "get", "joao"), "Balance", "wallet", "Lunch", "100.00"),
			fail(args("iou", "get", "nobody"), "no IOU history with 'nobody'"),
			fail(args("iou", "get", "Joao"), "invalid name 'Joao'"),
			{args: args("iou", "forgive", "joao", "BRL", "20"), stdout: "joao owes you 80.00 BRL\n"},
			fail(args("iou", "forgive", "joao", "BRL", "500"), "Error: joao owes you only 80.00 BRL"),
			fail(args("iou", "forgive", "rui", "brl", "100"), "Error: you owe rui only 30.00 BRL"),
			fail(args("iou", "forgive", "joao", "BRL", "-5"), "amount must be positive with forgive"),
			fail(args("iou", "forgive", "joao", "BRL"), "refusing to forgive the full balance without confirmation"),
			{args: args("iou", "forgive", "joao", "BRL", "-y"), stdout: "joao is settled in BRL\n"},
			fail(args("iou", "forgive", "joao", "BRL", "-y"), "nothing to forgive: joao is settled in BRL"),
			fail(args("iou", "forgive", "joao", "USD", "--yes"), "nothing to forgive: joao is settled in USD"),
			{args: args("iou", "forgive", "rui", "BRL", "--yes"), stdout: "rui is settled in BRL\n"},
			{args: args("iou", "ls"), stdout: "No open IOUs\n"},
			{args: args("balance"), stdout: "wallet:\n  BRL: -70.00\n"},
		}},
		{"iou without subcommand", []step{
			{args: args("iou"), code: 1},
			fail(args("iou", "nope"), "unknown iou subcommand: nope"),
		}},
		{"fund rm blocked by open iou links", []step{
			ok(args("fund", "add", "temp")),
			ok(args("deduct", "temp", "BRL", "50", "Lend", "--iou", "joao")),
			fail(args("fund", "rm", "temp", "-fy"), "fund 'temp' has transactions linked to IOUs (joao)"),
			ok(args("iou", "ls"), "joao:", "BRL: 50.00"),
		}},
		{"fund rm allowed when iou links net to zero", []step{
			ok(args("fund", "add", "temp")),
			ok(args("deduct", "temp", "BRL", "50", "Lend", "--iou", "joao")),
			ok(args("add", "temp", "BRL", "50", "Repay", "--iou", "joao")),
			fail(args("fund", "rm", "temp", "-f"), "refusing to erase fund 'temp' without confirmation"),
			ok(args("fund", "rm", "temp", "-fy"), "Fund 'temp' erased"),
			ok(args("iou", "ls"), "No open IOUs"),
			ok(args("fund", "list"), "No funds found"),
		}},
		{"currency decimals", []step{
			addWallet,
			fail(args("add", "wallet", "BRL", "33.333", "Dinner"), "BRL allows at most 2 decimals: 33.333"),
			fail(args("deduct", "wallet", "JPY", "1.5", "Snack"), "JPY allows at most 0 decimals: 1.5"),
			ok(args("add", "wallet", "BRL", "33.33", "Dinner"), "Added 33.33 BRL"),
			fail(args("edit", "1", "amount", "1.234"), "BRL allows at most 2 decimals: 1.234"),
			ok(args("add", "wallet", "BTC", "0.00012345", "Sats"), "Added 0.00012345 BTC"),
			{args: args("balance"), stdout: "wallet:\n  BRL: 33.33\n  BTC: 0.00012345\n"},
			ok(args("history"), "33.33", "0.00012345"),
		}},
		{"help", []step{
			fail(args("help", "fnd"), `unknown topic "fnd"`),
			ok(args("help", "iou"), "iou", "forgive"),
		}},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) { runSteps(t, sc.steps) })
	}
}
