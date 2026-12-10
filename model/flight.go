// Package model holds the types every layer shares.
package model

import (
	"strings"
	"time"
)

// Flight is one flight offer from one provider.
type Flight struct {
	ID             string // <flight_number>_<provider_name>
	Provider       string // e.g. "AirAsia"
	Airline        Airline
	FlightNumber   string // e.g. "QZ7250"
	Departure      Endpoint
	Arrival        Endpoint
	Duration       time.Duration
	Stops          int       // set by CountStops
	Segments       []Segment // at least 1
	Price          Money     // per passenger
	AvailableSeats int
	CabinClass     CabinClass
	Aircraft       *string  // nil when unknown
	Amenities      []string // never nil
	Baggage        Baggage
	Offers         []Offer // other providers selling the same flight
	Score          float64 // best-value score 0–100
}

// GenerateID returns the flight ID, e.g. "QZ7250_AirAsia".
func (f Flight) GenerateID() string { return f.FlightNumber + "_" + f.Provider }

// CountTotalDuration returns the time from departure to arrival.
func (f Flight) CountTotalDuration() time.Duration { return f.Arrival.Time.Sub(f.Departure.Time) }

// CountStops returns the number of stops.
func (f Flight) CountStops() int {
	if len(f.Segments) == 0 {
		return 0
	}
	return len(f.Segments) - 1
}

// Airline is the operating airline.
type Airline struct {
	Name string // e.g. "Garuda Indonesia"
	Code string // IATA code, e.g. "GA"
}

// Endpoint is where a flight departs or arrives.
type Endpoint struct {
	Airport string    // IATA code
	City    string    // e.g. "Jakarta"
	Time    time.Time // in the airport's time zone
}

// Segment is one leg of a flight. Times at a through flight's stop are nil.
type Segment struct {
	FlightNumber string
	Departure    SegmentPoint
	Arrival      SegmentPoint
	Layover      *time.Duration // wait before this segment, nil on the first
}

// SegmentPoint is one end of a segment. Time is nil when unknown.
type SegmentPoint struct {
	Airport string
	City    string
	Time    *time.Time
}

// Money is an amount in whole currency units.
type Money struct {
	Amount   int64
	Currency string // ISO 4217, e.g. "IDR"
}

// Total returns the price for all passengers.
func (m Money) Total(passengers int) Money {
	return Money{Amount: m.Amount * int64(passengers), Currency: m.Currency}
}

// Baggage is the baggage allowance as text.
type Baggage struct {
	CarryOn string
	Checked string
}

// Offer is another provider selling the same flight.
type Offer struct {
	Provider       string
	Price          Money
	AvailableSeats int
}

// CabinClass is the normalized cabin class.
type CabinClass string

const (
	CabinEconomy        CabinClass = "economy"
	CabinPremiumEconomy CabinClass = "premium_economy"
	CabinBusiness       CabinClass = "business"
	CabinFirst          CabinClass = "first"

	// DefaultCabinClass is used when a search request doesn't name one.
	DefaultCabinClass = CabinEconomy
)

// Valid reports whether c is one of the known cabin classes.
func (c CabinClass) Valid() bool {
	switch c {
	case CabinEconomy, CabinPremiumEconomy, CabinBusiness, CabinFirst:
		return true
	}
	return false
}

// ParseCabinClass parses a cabin class name, e.g. "Premium Economy".
func ParseCabinClass(s string) (CabinClass, bool) {
	norm := strings.ToLower(strings.TrimSpace(s))
	norm = strings.NewReplacer(" ", "_", "-", "_").Replace(norm)
	c := CabinClass(norm)
	return c, c.Valid()
}
