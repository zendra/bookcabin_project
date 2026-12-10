package airport

import (
	"testing"
	"time"
)

func TestLookup_SampleAirports(t *testing.T) {
	tests := []struct {
		code, city, zone string
		offsetHours      int
	}{
		{"CGK", "Jakarta", "Asia/Jakarta", 7},
		{"DPS", "Denpasar", "Asia/Makassar", 8},
		{"SUB", "Surabaya", "Asia/Jakarta", 7},
		{"UPG", "Makassar", "Asia/Makassar", 8},
		{"SOC", "Solo", "Asia/Jakarta", 7},
	}
	at := time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC)
	for _, tt := range tests {
		a, ok := Lookup(tt.code)
		if !ok {
			t.Errorf("%s: not found", tt.code)
			continue
		}
		if a.City != tt.city || a.Location.String() != tt.zone {
			t.Errorf("%s = {%s %s}, want {%s %s}", tt.code, a.City, a.Location, tt.city, tt.zone)
		}
		loc, ok := Location(tt.code)
		if !ok {
			t.Errorf("%s: no location", tt.code)
			continue
		}
		if _, off := at.In(loc).Zone(); off != tt.offsetHours*3600 {
			t.Errorf("%s offset = %d, want +%dh", tt.code, off, tt.offsetHours)
		}
	}
}

func TestLookup_CaseAndSpace(t *testing.T) {
	if a, ok := Lookup(" cgk "); !ok || a.City != "Jakarta" {
		t.Errorf("Lookup(\" cgk \") = %v, %v", a, ok)
	}
	if loc, ok := Location(" dps "); !ok || loc.String() != "Asia/Makassar" {
		t.Errorf("Location(\" dps \") = %v, %v", loc, ok)
	}
}

func TestLookup_Unknown(t *testing.T) {
	if _, ok := Lookup("XXX"); ok {
		t.Error("XXX must be unknown")
	}
	if Known("XXX") {
		t.Error("Known(XXX) must be false")
	}
	if _, ok := Location("XXX"); ok {
		t.Error("Location(XXX) must be false")
	}
}

// Every entry must have a city and a time zone.
func TestTable_EveryEntryComplete(t *testing.T) {
	for code, a := range byCode {
		if a.City == "" {
			t.Errorf("%s: city is required", code)
		}
		if a.Location == nil {
			t.Errorf("%s: time zone is required", code)
		}
	}
}
