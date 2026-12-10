package search

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/airport"
)

// validate drops invalid flights and returns how many were dropped.
func validate(log *slog.Logger, flights []model.Flight) (valid []model.Flight, invalid int) {
	valid = make([]model.Flight, 0, len(flights))
	for _, f := range flights {
		if err := checkFlight(f); err != nil {
			log.Warn("invalid flight dropped", "flight", f.ID, "error", err)
			invalid++
			continue
		}
		valid = append(valid, f)
	}
	return valid, invalid
}

// checkFlight returns why f is invalid, or nil when it is valid.
func checkFlight(f model.Flight) error {
	switch {
	case !f.Arrival.Time.After(f.Departure.Time):
		return errors.New("arrival is not after departure")
	case f.Price.Amount <= 0:
		return fmt.Errorf("price %d is not positive", f.Price.Amount)
	case f.AvailableSeats < 0:
		return fmt.Errorf("available seats %d is negative", f.AvailableSeats)
	case f.Departure.Airport == f.Arrival.Airport:
		return errors.New("origin and destination are the same")
	case !airport.Known(f.Departure.Airport):
		return fmt.Errorf("unknown airport %q", f.Departure.Airport)
	case !airport.Known(f.Arrival.Airport):
		return fmt.Errorf("unknown airport %q", f.Arrival.Airport)
	}
	return checkSegments(f)
}

// checkSegments checks that the segments connect and times move forward.
func checkSegments(f model.Flight) error {
	segs := f.Segments
	if len(segs) == 0 {
		return errors.New("no segments")
	}
	if segs[0].Departure.Airport != f.Departure.Airport {
		return fmt.Errorf("first segment leaves from %s, not %s", segs[0].Departure.Airport, f.Departure.Airport)
	}
	if last := segs[len(segs)-1]; last.Arrival.Airport != f.Arrival.Airport {
		return fmt.Errorf("last segment arrives at %s, not %s", last.Arrival.Airport, f.Arrival.Airport)
	}

	var prev *model.SegmentPoint // last point with a known time
	for i, s := range segs {
		if i > 0 && segs[i-1].Arrival.Airport != s.Departure.Airport {
			return fmt.Errorf("segment %d arrives at %s but segment %d leaves from %s",
				i, segs[i-1].Arrival.Airport, i+1, s.Departure.Airport)
		}
		for _, p := range []model.SegmentPoint{s.Departure, s.Arrival} {
			if p.Time == nil {
				continue
			}
			if prev != nil && p.Time.Before(*prev.Time) {
				return fmt.Errorf("segment times go backwards at %s", p.Airport)
			}
			p := p
			prev = &p
		}
	}
	return nil
}
