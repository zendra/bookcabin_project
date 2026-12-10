package model

import (
	"fmt"
	"time"
)

// SearchQuery is a validated search request.
type SearchQuery struct {
	Origin        string // IATA code
	Destination   string // IATA code
	DepartureDate Date
	Passengers    int // >= 1
	CabinClass    CabinClass
	Filters       Filters
	Sort          SortOption
}

// Filters are the optional search filters. nil means no filter.
type Filters struct {
	MinPrice    *int64 // per passenger
	MaxPrice    *int64 // per passenger
	MaxStops    *int
	Departure   *TimeWindow // local time at the departure airport
	Arrival     *TimeWindow // local time at the arrival airport
	Airlines    []string    // IATA code or name, empty means all
	MaxDuration *time.Duration
}

// TimeWindow is a time-of-day range in minutes since midnight.
type TimeWindow struct {
	From int
	To   int
}

// Contains reports whether t's local time of day is inside the window.
func (w TimeWindow) Contains(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	return m >= w.From && m <= w.To
}

// Date is a calendar date without a time zone.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

const dateLayout = "2006-01-02"

// ParseDate parses "YYYY-MM-DD".
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return Date{}, fmt.Errorf("invalid date %q: want YYYY-MM-DD", s)
	}
	y, m, d := t.Date()
	return Date{Year: y, Month: m, Day: d}, nil
}

// String formats the date as "YYYY-MM-DD".
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// Matches reports whether t falls on this date in t's own time zone.
func (d Date) Matches(t time.Time) bool {
	y, m, day := t.Date()
	return y == d.Year && m == d.Month && day == d.Day
}
