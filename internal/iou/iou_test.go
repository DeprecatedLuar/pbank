package iou

import "testing"

func TestCrosses(t *testing.T) {
	residue := 0.1 + 0.2 - 0.3
	tests := []struct {
		name          string
		before, after float64
		want          bool
	}{
		{"positive to negative", 100, -20, true},
		{"negative to positive", -30, 10, true},
		{"positive to zero", 20, 0, false},
		{"negative to zero", -20, 0, false},
		{"zero to positive", 0, 50, false},
		{"zero to negative", 0, -50, false},
		{"positive stays positive", 50, 20, false},
		{"negative stays negative", -50, -20, false},
		{"float residue after settle", 0.1 + 0.2, residue, false},
		{"float residue before", residue, -5, false},
		{"tiny positive before", 1e-9, -5, false},
		{"tiny negative after", 100, -1e-10, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Crosses(tt.before, tt.after); got != tt.want {
				t.Errorf("Crosses(%v, %v) = %v, want %v", tt.before, tt.after, got, tt.want)
			}
		})
	}
}

func TestRound(t *testing.T) {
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
		if got := Round(tt.in); got != tt.want {
			t.Errorf("Round(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestValidatePerson(t *testing.T) {
	tests := []struct {
		name    string
		wantErr bool
	}{
		{"joao", false},
		{"joao-silva", false},
		{"a1", false},
		{"Joao", true},
		{"joão", true},
		{"", true},
		{"a b", true},
		{"a_b", true},
	}
	for _, tt := range tests {
		err := ValidatePerson(tt.name)
		if (err != nil) != tt.wantErr {
			t.Errorf("ValidatePerson(%q) error = %v, wantErr %v", tt.name, err, tt.wantErr)
		}
	}
}
