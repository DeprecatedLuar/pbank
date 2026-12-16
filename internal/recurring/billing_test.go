package recurring

import (
	"testing"
	"time"
)

func TestCalculateNextBilling(t *testing.T) {
	tests := []struct {
		name       string
		current    string
		billingDay int
		want       string
	}{
		{"day 31 clamps to Feb non-leap", "2026-01-31", 31, "2026-02-28"},
		{"day 31 returns after Feb non-leap", "2026-02-28", 31, "2026-03-31"},
		{"day 31 clamps to Feb leap", "2028-01-31", 31, "2028-02-29"},
		{"day 31 returns after Feb leap", "2028-02-29", 31, "2028-03-31"},
		{"day 31 clamps to 30-day month", "2026-03-31", 31, "2026-04-30"},
		{"day 31 returns after 30-day month", "2026-04-30", 31, "2026-05-31"},
		{"day 30 clamps to Feb", "2026-01-30", 30, "2026-02-28"},
		{"day 30 returns after Feb", "2026-02-28", 30, "2026-03-30"},
		{"day 29 in century non-leap", "2100-01-29", 29, "2100-02-28"},
		{"normal day", "2026-01-15", 15, "2026-02-15"},
		{"first of month", "2026-06-01", 1, "2026-07-01"},
		{"year rollover", "2026-12-15", 15, "2027-01-15"},
		{"year rollover day 31", "2026-12-31", 31, "2027-01-31"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			current, err := time.Parse(dateFormat, tt.current)
			if err != nil {
				t.Fatal(err)
			}
			if got := CalculateNextBilling(current, tt.billingDay); got != tt.want {
				t.Errorf("CalculateNextBilling(%s, %d) = %s, want %s", tt.current, tt.billingDay, got, tt.want)
			}
		})
	}
}
