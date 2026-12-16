package money

import "testing"

func TestDecimals(t *testing.T) {
	tests := []struct {
		code string
		want int
		ok   bool
	}{
		{"BRL", 2, true},
		{"JPY", 0, true},
		{"KWD", 3, true},
		{"BTC", 0, false},
		{"AAPL", 0, false},
	}
	for _, tt := range tests {
		got, ok := Decimals(tt.code)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Decimals(%s) = %d, %v; want %d, %v", tt.code, got, ok, tt.want, tt.ok)
		}
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		x    float64
		code string
		want string
	}{
		{-70, "BRL", "-70.00"},
		{0.1 + 0.2, "BRL", "0.30"},
		{-0.003, "BRL", "0.00"},
		{1500, "JPY", "1500"},
		{0.00012345, "BTC", "0.00012345"},
		{0.1 + 0.2, "BTC", "0.3"},
		{2, "BTC", "2"},
	}
	for _, tt := range tests {
		if got := Format(tt.x, tt.code); got != tt.want {
			t.Errorf("Format(%v, %s) = %s, want %s", tt.x, tt.code, got, tt.want)
		}
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		x     float64
		code  string
		valid bool
	}{
		{0.29, "BRL", true},
		{33.33, "BRL", true},
		{33.333, "BRL", false},
		{1500, "JPY", true},
		{1.5, "JPY", false},
		{1.234, "KWD", true},
		{0.123456789, "BTC", true},
	}
	for _, tt := range tests {
		if err := Validate(tt.x, tt.code); (err == nil) != tt.valid {
			t.Errorf("Validate(%v, %s) = %v, want valid=%v", tt.x, tt.code, err, tt.valid)
		}
	}
}

func TestRoundMax(t *testing.T) {
	tests := []struct {
		in, want float64
	}{
		{0.1 + 0.2, 0.3},
		{0.1 + 0.2 - 0.3, 0},
		{1e-9, 0},
		{-1e-9, 0},
		{1.123456789, 1.12345679},
		{-2.5, -2.5},
		{100, 100},
	}
	for _, tt := range tests {
		if got := RoundMax(tt.in); got != tt.want {
			t.Errorf("RoundMax(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestArg(t *testing.T) {
	if got := Arg(-20); got != "-20" {
		t.Errorf("Arg(-20) = %s, want -20", got)
	}
	if got := Arg(0.00012345); got != "0.00012345" {
		t.Errorf("Arg(0.00012345) = %s, want 0.00012345", got)
	}
}

func TestRound(t *testing.T) {
	if got := Round(0.003, "BRL"); got != 0 {
		t.Errorf("Round(0.003, BRL) = %v, want 0", got)
	}
	if got := Round(0.003, "BTC"); got != 0.003 {
		t.Errorf("Round(0.003, BTC) = %v, want 0.003", got)
	}
}
