package handler

import (
	"strings"
	"time"

	"github.com/zendra/bookcabin_project/model"
)

// maxSearches is the most searches one multi request may hold.
const maxSearches = 5

// searchRequest is the JSON body of a search request.
type searchRequest struct {
	Origin        string          `json:"origin"`
	Destination   string          `json:"destination"`
	DepartureDate string          `json:"departureDate"`
	ReturnDate    *string         `json:"returnDate"` // must be null or empty: one trip only
	Passengers    *int            `json:"passengers"` // missing → 1
	CabinClass    string          `json:"cabinClass"` // missing → economy
	Filters       *filtersRequest `json:"filters"`
	Sort          string          `json:"sort"` // missing → best_value
}

type filtersRequest struct {
	MinPrice           *int64   `json:"minPrice"`
	MaxPrice           *int64   `json:"maxPrice"`
	MaxStops           *int     `json:"maxStops"`
	DepartureTimeFrom  string   `json:"departureTimeFrom"` // "HH:MM", local time at the departure airport
	DepartureTimeTo    string   `json:"departureTimeTo"`
	ArrivalTimeFrom    string   `json:"arrivalTimeFrom"` // "HH:MM", local time at the arrival airport
	ArrivalTimeTo      string   `json:"arrivalTimeTo"`
	Airlines           []string `json:"airlines"` // IATA code or name
	MaxDurationMinutes *int     `json:"maxDurationMinutes"`
}

// toQuery validates the request and converts it into a SearchQuery.
func (r searchRequest) toQuery() (model.SearchQuery, ValidationErrors) {
	var errs ValidationErrors
	q := model.SearchQuery{
		Passengers: 1,
		CabinClass: model.DefaultCabinClass,
		Sort:       model.DefaultSort,
	}

	q.Origin = airportCode(&errs, "origin", r.Origin)
	q.Destination = airportCode(&errs, "destination", r.Destination)
	if q.Origin != "" && q.Origin == q.Destination {
		errs.Add("destination", "must differ from origin")
	}

	if r.DepartureDate == "" {
		errs.Add("departureDate", "is required (YYYY-MM-DD)")
	} else if d, err := model.ParseDate(r.DepartureDate); err != nil {
		errs.Add("departureDate", "%v", err)
	} else {
		q.DepartureDate = d
	}

	if r.ReturnDate != nil && *r.ReturnDate != "" {
		errs.Add("returnDate", "round trips are not supported here; send each flight to POST /api/v1/flights/search/multi")
	}

	if r.Passengers != nil {
		if *r.Passengers < 1 {
			errs.Add("passengers", "must be at least 1")
		} else {
			q.Passengers = *r.Passengers
		}
	}

	if r.CabinClass != "" {
		c, ok := model.ParseCabinClass(r.CabinClass)
		if !ok {
			errs.Add("cabinClass", "unknown cabin class %q: want economy, premium_economy, business or first", r.CabinClass)
		} else {
			q.CabinClass = c
		}
	}

	if r.Sort != "" {
		s := model.SortOption(strings.ToLower(strings.TrimSpace(r.Sort)))
		if !s.Valid() {
			errs.Add("sort", "unknown sort %q: want one of %v", r.Sort, model.SortOptions())
		} else {
			q.Sort = s
		}
	}

	if r.Filters != nil {
		q.Filters = r.Filters.toFilters(&errs)
	}
	return q, errs
}

func (f filtersRequest) toFilters(errs *ValidationErrors) model.Filters {
	out := model.Filters{MinPrice: f.MinPrice, MaxPrice: f.MaxPrice, MaxStops: f.MaxStops}

	if f.MinPrice != nil && *f.MinPrice < 0 {
		errs.Add("filters.minPrice", "must not be negative")
	}
	if f.MaxPrice != nil && *f.MaxPrice < 0 {
		errs.Add("filters.maxPrice", "must not be negative")
	}
	if f.MinPrice != nil && f.MaxPrice != nil && *f.MinPrice > *f.MaxPrice {
		errs.Add("filters.maxPrice", "must not be below minPrice")
	}
	if f.MaxStops != nil && *f.MaxStops < 0 {
		errs.Add("filters.maxStops", "must not be negative")
	}
	if f.MaxDurationMinutes != nil {
		if *f.MaxDurationMinutes < 1 {
			errs.Add("filters.maxDurationMinutes", "must be at least 1")
		} else {
			d := time.Duration(*f.MaxDurationMinutes) * time.Minute
			out.MaxDuration = &d
		}
	}

	out.Departure = timeWindow(errs, "filters.departureTime", f.DepartureTimeFrom, f.DepartureTimeTo)
	out.Arrival = timeWindow(errs, "filters.arrivalTime", f.ArrivalTimeFrom, f.ArrivalTimeTo)

	for _, a := range f.Airlines {
		if a = strings.TrimSpace(a); a != "" {
			out.Airlines = append(out.Airlines, a)
		}
	}
	return out
}

// searchResponse is the JSON body of a search response.
type searchResponse struct {
	SearchCriteria searchCriteria `json:"search_criteria"`
	Metadata       metadata       `json:"metadata"`
	Flights        []flight       `json:"flights"`
}

type searchCriteria struct {
	Origin        string `json:"origin"`
	Destination   string `json:"destination"`
	DepartureDate string `json:"departure_date"`
	Passengers    int    `json:"passengers"`
	CabinClass    string `json:"cabin_class"`
}

type metadata struct {
	TotalResults       int   `json:"total_results"`
	ProvidersQueried   int   `json:"providers_queried"`
	ProvidersSucceeded int   `json:"providers_succeeded"`
	ProvidersFailed    int   `json:"providers_failed"`
	InvalidFlights     int   `json:"invalid_flights"`
	SearchTimeMs       int64 `json:"search_time_ms"`
	CacheHit           bool  `json:"cache_hit"`
}

type flight struct {
	ID             string    `json:"id"`
	Provider       string    `json:"provider"`
	Airline        airline   `json:"airline"`
	FlightNumber   string    `json:"flight_number"`
	Departure      endpoint  `json:"departure"`
	Arrival        endpoint  `json:"arrival"`
	Duration       duration  `json:"duration"`
	Stops          int       `json:"stops"`
	Segments       []segment `json:"segments"`
	Price          price     `json:"price"`
	AvailableSeats int       `json:"available_seats"`
	CabinClass     string    `json:"cabin_class"`
	Aircraft       *string   `json:"aircraft"`
	Amenities      []string  `json:"amenities"`
	Baggage        baggage   `json:"baggage"`
	Offers         []offer   `json:"offers"`
	BestValueScore float64   `json:"best_value_score"`
}

type airline struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

type endpoint struct {
	Airport   string `json:"airport"`
	City      string `json:"city"`
	Datetime  string `json:"datetime"`  // RFC 3339 in the airport's local time
	Timestamp int64  `json:"timestamp"` // Unix seconds
}

type duration struct {
	TotalMinutes int    `json:"total_minutes"`
	Formatted    string `json:"formatted"` // "Xh Ym"
}

type segment struct {
	FlightNumber   string       `json:"flight_number"`
	Departure      segmentPoint `json:"departure"`
	Arrival        segmentPoint `json:"arrival"`
	LayoverMinutes *int         `json:"layover_minutes,omitempty"` // wait before this segment, absent on the first
}

// segmentPoint is one end of a segment. Time is null when unknown.
type segmentPoint struct {
	Airport   string  `json:"airport"`
	City      string  `json:"city"`
	Datetime  *string `json:"datetime"`
	Timestamp *int64  `json:"timestamp"`
}

type price struct {
	Amount         int64  `json:"amount"` // per passenger
	Currency       string `json:"currency"`
	Total          int64  `json:"total"`           // amount × passengers
	Formatted      string `json:"formatted"`       // amount for display, e.g. "Rp 485.000"
	TotalFormatted string `json:"total_formatted"` // total for display, e.g. "Rp 970.000"
}

type baggage struct {
	CarryOn string `json:"carry_on"`
	Checked string `json:"checked"`
}

type offer struct {
	Provider       string `json:"provider"`
	Price          price  `json:"price"`
	AvailableSeats int    `json:"available_seats"`
}
