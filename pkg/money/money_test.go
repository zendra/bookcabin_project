package money

import "testing"

func TestFormat(t *testing.T) {
	tests := []struct {
		amount   int64
		currency string
		want     string
	}{
		{0, IDR, "Rp 0"},
		{999, IDR, "Rp 999"},
		{1000, IDR, "Rp 1.000"},
		{485000, IDR, "Rp 485.000"},
		{1250000, IDR, "Rp 1.250.000"},
		{12345678901, IDR, "Rp 12.345.678.901"},
		{-1500, IDR, "-Rp 1.500"},
		{1500, "USD", "USD 1.500"}, // no symbol, so the code is shown
	}
	for _, tt := range tests {
		if got := Format(tt.amount, tt.currency); got != tt.want {
			t.Errorf("Format(%d, %q) = %q, want %q", tt.amount, tt.currency, got, tt.want)
		}
	}
}
