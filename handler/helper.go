package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/zendra/bookcabin_project/middleware"
	"github.com/zendra/bookcabin_project/model"
	"github.com/zendra/bookcabin_project/pkg/airport"
	"github.com/zendra/bookcabin_project/pkg/timeutil"
)

// maxBodyBytes is the largest request body we accept.
const maxBodyBytes = 1 << 20 // 1 MiB

// ErrorBody is the JSON body of every error response.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail describes one error.
type ErrorDetail struct {
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	RequestID string       `json:"request_id"`
	Fields    []FieldError `json:"fields,omitempty"` // one entry per invalid field
}

// FieldError is one problem with one request field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationErrors collects every field problem in a request.
type ValidationErrors []FieldError

// Add records a problem with a field.
func (v *ValidationErrors) Add(field, format string, args ...any) {
	*v = append(*v, FieldError{Field: field, Message: fmt.Sprintf(format, args...)})
}

// WriteError writes an error response with the request ID.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code, msg string, fields []FieldError) {
	WriteJSON(w, status, ErrorBody{Error: ErrorDetail{
		Code:      code,
		Message:   msg,
		RequestID: middleware.RequestIDFrom(r.Context()),
		Fields:    fields,
	}})
}

// WriteJSON writes body as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // the client may be gone, nothing to do
}

// DecodeJSON reads one JSON object into dst. Unknown fields are rejected.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.Is(err, io.EOF):
			return errors.New("request body is empty")
		case errors.As(err, &tooBig):
			return errors.New("request body is too large")
		default:
			return errors.New("invalid JSON: " + err.Error())
		}
	}
	if dec.More() {
		return errors.New("invalid JSON: request body must hold a single object")
	}
	return nil
}

// timeWindow parses an "HH:MM" range. A missing bound is open.
func timeWindow(errs *ValidationErrors, field, from, to string) *model.TimeWindow {
	if from == "" && to == "" {
		return nil
	}
	w := model.TimeWindow{From: 0, To: 23*60 + 59}
	ok := true
	if from != "" {
		m, err := timeutil.ParseClock(from)
		if err != nil {
			errs.Add(field+"From", "%v", err)
			ok = false
		}
		w.From = m
	}
	if to != "" {
		m, err := timeutil.ParseClock(to)
		if err != nil {
			errs.Add(field+"To", "%v", err)
			ok = false
		}
		w.To = m
	}
	if ok && w.From > w.To {
		errs.Add(field+"To", "must not be before %sFrom", field)
	}
	return &w
}

// airportCode normalizes and checks an IATA airport code.
func airportCode(errs *ValidationErrors, field, code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	switch {
	case code == "":
		errs.Add(field, "is required (IATA airport code, e.g. CGK)")
	case len(code) != 3:
		errs.Add(field, "must be a 3-letter IATA airport code, got %q", code)
	case !airport.Known(code):
		errs.Add(field, "unknown airport %q", code)
	}
	return code
}
