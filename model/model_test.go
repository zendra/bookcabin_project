package model

import (
	"testing"
	"time"
)

var (
	wib  = time.FixedZone("WIB", 7*3600)
	wita = time.FixedZone("WITA", 8*3600)
)

func TestFlight_GenerateID(t *testing.T) {
	f := Flight{Provider: "AirAsia", FlightNumber: "QZ7250"}
	if got := f.GenerateID(); got != "QZ7250_AirAsia" {
		t.Errorf("GenerateID = %q, want %q", got, "QZ7250_AirAsia")
	}
}

func TestFlight_CountTotalDuration(t *testing.T) {
	tests := []struct {
		name     string
		dep, arr time.Time
		want     time.Duration
	}{
		{
			// AirAsia QZ7250: CGK 15:15 (+07) → DPS 20:35 (+08), layover at SOC included.
			// The wall clocks differ by 5h20m; the real elapsed time is 4h20m.
			name: "crosses a time zone",
			dep:  time.Date(2025, 12, 15, 15, 15, 0, 0, wib),
			arr:  time.Date(2025, 12, 15, 20, 35, 0, 0, wita),
			want: 260 * time.Minute,
		},
		{
			// Garuda GA315: CGK 14:00 (+07) → DPS 18:45 (+08) via SUB.
			name: "connection",
			dep:  time.Date(2025, 12, 15, 14, 0, 0, 0, wib),
			arr:  time.Date(2025, 12, 15, 18, 45, 0, 0, wita),
			want: 225 * time.Minute,
		},
		{
			name: "same zone",
			dep:  time.Date(2025, 12, 15, 14, 0, 0, 0, wib),
			arr:  time.Date(2025, 12, 15, 15, 30, 0, 0, wib),
			want: 90 * time.Minute,
		},
		{
			// Not valid data, but the function must report it honestly so validation can drop it.
			name: "arrival before departure",
			dep:  time.Date(2025, 12, 15, 10, 0, 0, 0, wib),
			arr:  time.Date(2025, 12, 15, 9, 0, 0, 0, wib),
			want: -time.Hour,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := Flight{Departure: Endpoint{Time: tt.dep}, Arrival: Endpoint{Time: tt.arr}}
			if got := f.CountTotalDuration(); got != tt.want {
				t.Errorf("CountTotalDuration = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestFlight_CountStops(t *testing.T) {
	tests := []struct {
		name     string
		segments int
		want     int
	}{
		{"no segments (invalid, must not go negative)", 0, 0},
		{"direct", 1, 0},
		{"one stop", 2, 1},
		{"two stops", 3, 2},
	}
	for _, tt := range tests {
		f := Flight{Segments: make([]Segment, tt.segments)}
		if got := f.CountStops(); got != tt.want {
			t.Errorf("%s: CountStops = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestMoney_Total(t *testing.T) {
	got := Money{Amount: 485000, Currency: "IDR"}.Total(3)
	if got.Amount != 1455000 || got.Currency != "IDR" {
		t.Errorf("Total = %+v", got)
	}
}

func TestParseCabinClass(t *testing.T) {
	tests := []struct {
		in   string
		want CabinClass
		ok   bool
	}{
		{"economy", CabinEconomy, true},
		{"ECONOMY", CabinEconomy, true}, // Lion Air
		{" Business ", CabinBusiness, true},
		{"Premium Economy", CabinPremiumEconomy, true},
		{"premium-economy", CabinPremiumEconomy, true},
		{"first", CabinFirst, true},
		{"Y", "", false}, // booking codes are the adapter's job
		{"", "", false},
	}
	for _, tt := range tests {
		got, ok := ParseCabinClass(tt.in)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("ParseCabinClass(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
	if !DefaultCabinClass.Valid() || DefaultCabinClass != CabinEconomy {
		t.Error("default cabin class must be economy")
	}
}

func TestSortOption_Valid(t *testing.T) {
	if len(SortOptions()) != 9 {
		t.Errorf("want 9 sort options, got %d", len(SortOptions()))
	}
	for _, o := range SortOptions() {
		if !o.Valid() {
			t.Errorf("%s must be valid", o)
		}
	}
	if SortOption("cheapest").Valid() {
		t.Error("unknown option must be invalid")
	}
	if !DefaultSort.Valid() || DefaultSort != SortBestValue {
		t.Error("default sort must be best_value")
	}
}

func TestDate(t *testing.T) {
	d, err := ParseDate("2025-12-15")
	if err != nil {
		t.Fatal(err)
	}
	if d.String() != "2025-12-15" {
		t.Errorf("String = %q", d.String())
	}

	// Matches compares the LOCAL date of the time.
	// 2025-12-15 00:30 WITA is still 2025-12-14 in UTC.
	justAfterMidnight := time.Date(2025, 12, 15, 0, 30, 0, 0, wita)
	if !d.Matches(justAfterMidnight) {
		t.Error("00:30 local on the 15th must match")
	}
	if d.Matches(justAfterMidnight.UTC()) {
		t.Error("the same instant in UTC is the 14th and must not match")
	}

	for _, in := range []string{"", "2025-12-32", "15-12-2025", "2025-12-15T00:00:00Z"} {
		if _, err := ParseDate(in); err == nil {
			t.Errorf("ParseDate(%q): want error", in)
		}
	}
}

func TestTimeWindow_Contains(t *testing.T) {
	w := TimeWindow{From: 6 * 60, To: 12 * 60} // 06:00–12:00 inclusive
	tests := []struct {
		hh, mm int
		want   bool
	}{
		{5, 59, false},
		{6, 0, true},
		{9, 30, true},
		{12, 0, true},
		{12, 1, false},
	}
	for _, tt := range tests {
		at := time.Date(2025, 12, 15, tt.hh, tt.mm, 0, 0, wib)
		if got := w.Contains(at); got != tt.want {
			t.Errorf("Contains(%02d:%02d) = %v, want %v", tt.hh, tt.mm, got, tt.want)
		}
	}
}
