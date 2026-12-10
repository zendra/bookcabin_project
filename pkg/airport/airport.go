// Package airport maps IATA airport codes to their city and time zone.
package airport

import (
	"strings"
	"time"
)

// Airport is one airport.
type Airport struct {
	City     string         // e.g. "Jakarta"
	Location *time.Location // the airport's time zone
}

// Indonesia's three time zones.
var (
	wib  = initLoadLocation("Asia/Jakarta")  // WIB, UTC+7
	wita = initLoadLocation("Asia/Makassar") // WITA, UTC+8
	wit  = initLoadLocation("Asia/Jayapura") // WIT, UTC+9
)

// initLoadLocation loads a time zone and panics if it can't.
func initLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic("airport: load time zone " + name + ": " + err.Error())
	}
	return loc
}

// byCode holds every known airport by IATA code.
var byCode = map[string]Airport{
	// In the sample data.
	"CGK": {City: "Jakarta", Location: wib},
	"DPS": {City: "Denpasar", Location: wita},
	"SUB": {City: "Surabaya", Location: wib},
	"UPG": {City: "Makassar", Location: wita},
	"SOC": {City: "Solo", Location: wib},
	// Other main domestic airports.
	"HLP": {City: "Jakarta", Location: wib},
	"KNO": {City: "Medan", Location: wib},
	"YIA": {City: "Yogyakarta", Location: wib},
	"SRG": {City: "Semarang", Location: wib},
	"BDO": {City: "Bandung", Location: wib},
	"PLM": {City: "Palembang", Location: wib},
	"PDG": {City: "Padang", Location: wib},
	"PKU": {City: "Pekanbaru", Location: wib},
	"BTH": {City: "Batam", Location: wib},
	"PNK": {City: "Pontianak", Location: wib},
	"BPN": {City: "Balikpapan", Location: wita},
	"BDJ": {City: "Banjarmasin", Location: wita},
	"LOP": {City: "Lombok", Location: wita},
	"MDC": {City: "Manado", Location: wita},
	"KOE": {City: "Kupang", Location: wita},
	"LBJ": {City: "Labuan Bajo", Location: wita},
	"DJJ": {City: "Jayapura", Location: wit},
	"AMQ": {City: "Ambon", Location: wit},
	"TIM": {City: "Timika", Location: wit},
}

// Lookup returns the airport for an IATA code (case-insensitive).
func Lookup(code string) (Airport, bool) {
	a, ok := byCode[strings.ToUpper(strings.TrimSpace(code))]
	return a, ok
}

// Location returns the time zone of an airport.
func Location(code string) (*time.Location, bool) {
	a, ok := Lookup(code)
	if !ok {
		return nil, false
	}
	return a.Location, true
}

// Known reports whether the IATA code is in the table.
func Known(code string) bool {
	_, ok := Lookup(code)
	return ok
}
