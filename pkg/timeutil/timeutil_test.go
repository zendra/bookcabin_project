package timeutil

import (
	"testing"
	"time"
)

func TestParseDateTime(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		wantUnix int64
		wantOff  int // seconds east of UTC
	}{
		{"RFC3339 (Garuda, AirAsia)", "2025-12-15T15:15:00+07:00", 1765786500, 7 * 3600},
		{"RFC3339 +08:00", "2025-12-15T20:35:00+08:00", 1765802100, 8 * 3600},
		{"offset without colon (Batik)", "2025-12-15T07:15:00+0700", 1765757700, 7 * 3600},
		{"offset without colon +0800", "2025-12-15T10:00:00+0800", 1765764000, 8 * 3600},
		{"UTC Z", "2025-12-15T08:15:00Z", 1765786500, 0},
		{"fractional seconds", "2025-12-15T15:15:00.000+07:00", 1765786500, 7 * 3600},
		{"surrounding spaces", "  2025-12-15T15:15:00+07:00 ", 1765786500, 7 * 3600},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDateTime(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got.Unix() != tt.wantUnix {
				t.Errorf("unix = %d, want %d", got.Unix(), tt.wantUnix)
			}
			if _, off := got.Zone(); off != tt.wantOff {
				t.Errorf("offset = %d, want %d", off, tt.wantOff)
			}
		})
	}
}

func TestParseDateTime_Invalid(t *testing.T) {
	for _, in := range []string{
		"",
		"2025-12-15T05:30:00", // no offset: must use ParseLocalDateTime
		"2025-12-15",
		"15/12/2025 05:30",
		"2025-13-15T05:30:00+07:00",
	} {
		if _, err := ParseDateTime(in); err == nil {
			t.Errorf("ParseDateTime(%q): want error", in)
		}
	}
}

func TestParseLocalDateTime(t *testing.T) {
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	makassar, _ := time.LoadLocation("Asia/Makassar")

	// Lion Air JT740: 05:30 Jakarta → 08:15 Makassar = 105 minutes.
	dep, err := ParseLocalDateTime("2025-12-15T05:30:00", jakarta)
	if err != nil {
		t.Fatal(err)
	}
	arr, err := ParseLocalDateTime("2025-12-15T08:15:00", makassar)
	if err != nil {
		t.Fatal(err)
	}
	if got := arr.Sub(dep); got != 105*time.Minute {
		t.Errorf("duration = %s, want 1h45m", got)
	}
	if got := dep.Format(time.RFC3339); got != "2025-12-15T05:30:00+07:00" {
		t.Errorf("departure = %s", got)
	}
}

func TestParseLocalDateTime_Invalid(t *testing.T) {
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	if _, err := ParseLocalDateTime("2025-12-15T05:30:00+07:00", jakarta); err == nil {
		t.Error("a date-time with an offset must be rejected")
	}
	if _, err := ParseLocalDateTime("2025-12-15T05:30:00", nil); err == nil {
		t.Error("a nil location must be rejected")
	}
}

func TestParseHumanDuration(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
	}{
		{"1h 45m", 105 * time.Minute},
		{"3h 5m", 185 * time.Minute},
		{"55m", 55 * time.Minute},
		{"2h", 2 * time.Hour},
		{"2h5m", 125 * time.Minute},
		{" 1H 50M ", 110 * time.Minute},
		{"0h 0m", 0},
	}
	for _, tt := range tests {
		got, err := ParseHumanDuration(tt.in)
		if err != nil {
			t.Errorf("ParseHumanDuration(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseHumanDuration(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
	for _, in := range []string{"", "  ", "1h 45", "abc", "45m 1h", "-1h", "1.5h"} {
		if _, err := ParseHumanDuration(in); err == nil {
			t.Errorf("ParseHumanDuration(%q): want error", in)
		}
	}
}

func TestFromHours(t *testing.T) {
	tests := []struct {
		in   float64
		want time.Duration
	}{
		{1.67, 100 * time.Minute}, // AirAsia QZ520
		{1.75, 105 * time.Minute}, // AirAsia QZ524
		{4.33, 260 * time.Minute}, // AirAsia QZ7250 → expected "4h 20m"
		{0, 0},
	}
	for _, tt := range tests {
		if got := FromHours(tt.in); got != tt.want {
			t.Errorf("FromHours(%g) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		in   time.Duration
		want string
	}{
		{260 * time.Minute, "4h 20m"}, // expected_result.json
		{105 * time.Minute, "1h 45m"},
		{55 * time.Minute, "0h 55m"},
		{2 * time.Hour, "2h 0m"},
		{0, "0h 0m"},
		{90*time.Minute + 29*time.Second, "1h 30m"},
		{90*time.Minute + 30*time.Second, "1h 31m"},
		{-30 * time.Minute, "-0h 30m"},
	}
	for _, tt := range tests {
		if got := FormatDuration(tt.in); got != tt.want {
			t.Errorf("FormatDuration(%s) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestParseClock(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"00:00", 0},
		{"06:00", 360},
		{"12:30", 750},
		{"23:59", 1439},
	}
	for _, tt := range tests {
		got, err := ParseClock(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("ParseClock(%q) = %d, %v; want %d", tt.in, got, err, tt.want)
		}
	}
	for _, in := range []string{"", "24:00", "6:00", "06:60", "0600", "06:00:00"} {
		if _, err := ParseClock(in); err == nil {
			t.Errorf("ParseClock(%q): want error", in)
		}
	}
}
