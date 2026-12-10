// Package provider turns each airline's response into model.Flight.
package provider

import (
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/airport"
	"github.com/zendra/bookcabin_project/pkg/money"
	"github.com/zendra/bookcabin_project/pkg/timeutil"
)

// Provider display names. They must match expected_result.json.
const (
	NameGarudaIndonesia = "Garuda Indonesia"
	NameLionAir         = "Lion Air"
	NameBatikAir        = "Batik Air"
	NameAirAsia         = "AirAsia"
)

// durationTolerance is how far a reported duration may be off before we warn.
const durationTolerance = 5 * time.Minute

// SearchRequest is what every provider client sends to its API.
type SearchRequest struct {
	Origin        string `json:"origin"`
	Destination   string `json:"destination"`
	DepartureDate string `json:"departureDate"` // YYYY-MM-DD
	Passengers    int    `json:"passengers"`
	CabinClass    string `json:"cabinClass"`
}

func toRequest(q model.SearchQuery) SearchRequest {
	return SearchRequest{
		Origin:        q.Origin,
		Destination:   q.Destination,
		DepartureDate: q.DepartureDate.String(),
		Passengers:    q.Passengers,
		CabinClass:    string(q.CabinClass),
	}
}

// keep logs one converted flight and reports whether to keep it.
func keep(log *slog.Logger, f model.Flight, warnings []string, err error) bool {
	if err != nil {
		log.Warn("provider flight dropped", "error", err)
		return false
	}
	for _, w := range warnings {
		log.Warn("provider data corrected", "flight", f.FlightNumber, "detail", w)
	}
	return true
}

// finalize fills the fields derived from the rest of the flight.
func finalize(f model.Flight) model.Flight {
	f.ID = f.GenerateID()
	f.Duration = f.CountTotalDuration()
	f.Stops = f.CountStops()
	if f.Amenities == nil {
		f.Amenities = []string{}
	}
	return f
}

// endpoint builds a flight endpoint in the airport's time zone.
func endpoint(code, providerCity string, t time.Time) model.Endpoint {
	code = strings.ToUpper(strings.TrimSpace(code))
	city := strings.TrimSpace(providerCity)
	if a, ok := airport.Lookup(code); ok {
		t = t.In(a.Location)
		if city == "" {
			city = a.City
		}
	}
	return model.Endpoint{Airport: code, City: city, Time: t}
}

// point builds a segment end. t may be nil.
func point(code, providerCity string, t *time.Time) model.SegmentPoint {
	if t == nil {
		e := endpoint(code, providerCity, time.Time{})
		return model.SegmentPoint{Airport: e.Airport, City: e.City}
	}
	e := endpoint(code, providerCity, *t)
	return model.SegmentPoint{Airport: e.Airport, City: e.City, Time: &e.Time}
}

// stop is one stop of a through flight.
type stop struct {
	Airport string
	Layover *time.Duration // nil when missing
}

// throughSegments builds the segments of a through flight.
func throughSegments(flightNumber string, dep, arr model.Endpoint, stops []stop) []model.Segment {
	segs := make([]model.Segment, 0, len(stops)+1)
	from := model.SegmentPoint{Airport: dep.Airport, City: dep.City, Time: &dep.Time}
	var layover *time.Duration
	for _, s := range stops {
		at := point(s.Airport, "", nil)
		segs = append(segs, model.Segment{FlightNumber: flightNumber, Departure: from, Arrival: at, Layover: layover})
		from, layover = at, s.Layover
	}
	to := model.SegmentPoint{Airport: arr.Airport, City: arr.City, Time: &arr.Time}
	return append(segs, model.Segment{FlightNumber: flightNumber, Departure: from, Arrival: to, Layover: layover})
}

// resolveStops picks the stop list when a provider gives stops more than one way.
func resolveStops(declared int, list []stop) ([]stop, []string, error) {
	if len(list) == declared {
		return list, nil, nil
	}
	if len(list) == 0 {
		return nil, nil, fmt.Errorf("%d stop(s) declared but no stop airports given", declared)
	}
	return list, []string{fmt.Sprintf("declared %d stop(s) but listed %d; using the list", declared, len(list))}, nil
}

// cabinCodes maps common IATA booking class codes to a cabin.
var cabinCodes = map[string]model.CabinClass{
	"Y": model.CabinEconomy,
	"W": model.CabinPremiumEconomy,
	"C": model.CabinBusiness,
	"J": model.CabinBusiness,
	"F": model.CabinFirst,
}

// parseCabin parses a cabin name or a booking code like "Y".
func parseCabin(s string) (model.CabinClass, error) {
	if c, ok := model.ParseCabinClass(s); ok {
		return c, nil
	}
	if c, ok := cabinCodes[strings.ToUpper(strings.TrimSpace(s))]; ok {
		return c, nil
	}
	return "", fmt.Errorf("unknown cabin class %q", s)
}

// price converts a provider amount to model.Money. Currency defaults to IDR.
func price(amount float64, currency string) model.Money {
	cur := strings.ToUpper(strings.TrimSpace(currency))
	if cur == "" {
		cur = money.IDR
	}
	return model.Money{Amount: int64(math.Round(amount)), Currency: cur}
}

// checkDuration compares a provider's reported duration with the timestamps.
func checkDuration(reported time.Duration, dep, arr time.Time) []string {
	actual := arr.Sub(dep)
	if diff := reported - actual; diff > durationTolerance || diff < -durationTolerance {
		return []string{fmt.Sprintf("reported duration %s disagrees with timestamps (%s); using timestamps",
			timeutil.FormatDuration(reported), timeutil.FormatDuration(actual))}
	}
	return nil
}

// amenities lower-cases the names and never returns nil.
func amenities(in []string) []string {
	out := make([]string, 0, len(in))
	for _, a := range in {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// minutes converts a provider's minute count to a duration pointer.
func minutes(m int) *time.Duration {
	d := time.Duration(m) * time.Minute
	return &d
}

// zones caches time zones by name.
var zones sync.Map // map[string]*time.Location

func loadZone(name string) (*time.Location, error) {
	if loc, ok := zones.Load(name); ok {
		return loc.(*time.Location), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %q: %w", name, err)
	}
	zones.Store(name, loc)
	return loc, nil
}
