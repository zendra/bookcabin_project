package handler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/zendra/bookcabin_project/middleware"
	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/money"
	"github.com/zendra/bookcabin_project/pkg/timeutil"
	searchservice "github.com/zendra/bookcabin_project/service/search"
)

func (h *Handler) searchFlights(w http.ResponseWriter, r *http.Request) {
	var req searchRequest
	if err := DecodeJSON(w, r, &req); err != nil {
		WriteError(w, r, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	q, errs := req.toQuery()
	if len(errs) > 0 {
		WriteError(w, r, http.StatusBadRequest, "invalid_request", "the request has invalid fields", errs)
		return
	}

	res, err := h.search.Search(r.Context(), q)
	if err != nil {
		h.writeSearchError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, constructResponse(q, res))
}

// searchFlightsMulti runs several one-trip searches (round trip, multi-city) and answers in the same order.
func (h *Handler) searchFlightsMulti(w http.ResponseWriter, r *http.Request) {
	var reqs []searchRequest
	if err := DecodeJSON(w, r, &reqs); err != nil {
		WriteError(w, r, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	if len(reqs) < 1 || len(reqs) > maxSearches {
		msg := fmt.Sprintf("must have 1 to %d searches, got %d", maxSearches, len(reqs))
		WriteError(w, r, http.StatusBadRequest, "invalid_request", msg, nil)
		return
	}

	var errs ValidationErrors
	queries := make([]model.SearchQuery, 0, len(reqs))
	for i, req := range reqs {
		q, qErrs := req.toQuery()
		for _, e := range qErrs {
			e.Field = fmt.Sprintf("[%d].%s", i, e.Field) // e.g. "[1].departureDate"
			errs = append(errs, e)
		}
		queries = append(queries, q)
	}
	if len(errs) > 0 {
		WriteError(w, r, http.StatusBadRequest, "invalid_request", "the request has invalid fields", errs)
		return
	}

	results, err := h.search.SearchMulti(r.Context(), queries)
	if err != nil {
		h.writeSearchError(w, r, err)
		return
	}
	resp := make([]searchResponse, 0, len(results))
	for i, res := range results {
		resp = append(resp, constructResponse(queries[i], res))
	}
	WriteJSON(w, http.StatusOK, resp)
}

// writeSearchError maps a search error to a status code.
func (h *Handler) writeSearchError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, searchservice.ErrAllProvidersFailed):
		WriteError(w, r, http.StatusServiceUnavailable, "providers_unavailable", "no flight provider answered; please try again", nil)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		WriteError(w, r, http.StatusGatewayTimeout, "timeout", "the search took too long", nil)
	default:
		h.log.Error("search failed", "error", err, "request_id", middleware.RequestIDFrom(r.Context()))
		WriteError(w, r, http.StatusInternalServerError, "internal_error", "internal server error", nil)
	}
}

func constructResponse(q model.SearchQuery, res searchservice.Result) searchResponse {
	return searchResponse{
		SearchCriteria: searchCriteria{
			Origin:        q.Origin,
			Destination:   q.Destination,
			DepartureDate: q.DepartureDate.String(),
			Passengers:    q.Passengers,
			CabinClass:    string(q.CabinClass),
		},
		Metadata: constructResponseMetadata(res.Metadata),
		Flights:  constructResponseFlights(res.Flights, q.Passengers),
	}
}

func constructResponseMetadata(m searchservice.Metadata) metadata {
	return metadata{
		TotalResults:       m.TotalResults,
		ProvidersQueried:   m.ProvidersQueried,
		ProvidersSucceeded: m.ProvidersSucceeded,
		ProvidersFailed:    m.ProvidersFailed,
		InvalidFlights:     m.InvalidFlights,
		SearchTimeMs:       m.SearchTime.Milliseconds(),
		CacheHit:           m.CacheHit,
	}
}

func constructResponseFlights(fs []model.Flight, passengers int) []flight {
	flights := make([]flight, 0, len(fs))
	for _, f := range fs {
		flights = append(flights, constructResponseFlight(f, passengers))
	}
	return flights
}

func constructResponseFlight(f model.Flight, passengers int) flight {
	segments := make([]segment, 0, len(f.Segments))
	for _, s := range f.Segments {
		segments = append(segments, constructResponseSegment(s))
	}
	offers := make([]offer, 0, len(f.Offers))
	for _, o := range f.Offers {
		offers = append(offers, offer{Provider: o.Provider, Price: constructResponsePrice(o.Price, passengers), AvailableSeats: o.AvailableSeats})
	}
	amenities := f.Amenities
	if amenities == nil {
		amenities = []string{}
	}

	return flight{
		ID:             f.ID,
		Provider:       f.Provider,
		Airline:        airline{Name: f.Airline.Name, Code: f.Airline.Code},
		FlightNumber:   f.FlightNumber,
		Departure:      constructResponseEndpoint(f.Departure),
		Arrival:        constructResponseEndpoint(f.Arrival),
		Duration:       duration{TotalMinutes: int(f.Duration.Round(time.Minute).Minutes()), Formatted: timeutil.FormatDuration(f.Duration)},
		Stops:          f.Stops,
		Segments:       segments,
		Price:          constructResponsePrice(f.Price, passengers),
		AvailableSeats: f.AvailableSeats,
		CabinClass:     string(f.CabinClass),
		Aircraft:       f.Aircraft,
		Amenities:      amenities,
		Baggage:        baggage{CarryOn: f.Baggage.CarryOn, Checked: f.Baggage.Checked},
		Offers:         offers,
		BestValueScore: math.Round(f.Score*100) / 100, // 2 decimals
	}
}

func constructResponseEndpoint(e model.Endpoint) endpoint {
	return endpoint{Airport: e.Airport, City: e.City, Datetime: e.Time.Format(time.RFC3339), Timestamp: e.Time.Unix()}
}

func constructResponseSegment(s model.Segment) segment {
	result := segment{FlightNumber: s.FlightNumber, Departure: constructResponseSegmentPoint(s.Departure), Arrival: constructResponseSegmentPoint(s.Arrival)}
	if s.Layover != nil {
		m := int(s.Layover.Round(time.Minute).Minutes())
		result.LayoverMinutes = &m
	}
	return result
}

func constructResponseSegmentPoint(p model.SegmentPoint) segmentPoint {
	result := segmentPoint{Airport: p.Airport, City: p.City}
	if p.Time != nil {
		dt, ts := p.Time.Format(time.RFC3339), p.Time.Unix()
		result.Datetime, result.Timestamp = &dt, &ts
	}
	return result
}

func constructResponsePrice(m model.Money, passengers int) price {
	total := m.Total(passengers)
	return price{
		Amount:         m.Amount,
		Currency:       m.Currency,
		Total:          total.Amount,
		Formatted:      money.Format(m.Amount, m.Currency),
		TotalFormatted: money.Format(total.Amount, total.Currency),
	}
}
