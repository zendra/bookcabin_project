// Package handler is the HTTP layer.
package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/zendra/bookcabin_project/model"
	searchservice "github.com/zendra/bookcabin_project/service/search"
)

// SearchService runs flight searches.
type SearchService interface {
	Search(ctx context.Context, q model.SearchQuery) (searchservice.Result, error)
	SearchMulti(ctx context.Context, queries []model.SearchQuery) ([]searchservice.Result, error)
}

// Handler serves the HTTP API.
type Handler struct {
	search SearchService
	log    *slog.Logger
}

// New creates the handler.
func New(searchService SearchService, log *slog.Logger) *Handler {
	return &Handler{search: searchService, log: log}
}

// Register adds every route to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("POST /api/v1/flights/search", h.searchFlights)
	mux.HandleFunc("POST /api/v1/flights/search/multi", h.searchFlightsMulti)
}

func health(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
