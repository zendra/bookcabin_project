package model

// SortOption is a sort order for search results.
type SortOption string

const (
	SortBestValue     SortOption = "best_value"
	SortPriceAsc      SortOption = "price_asc"
	SortPriceDesc     SortOption = "price_desc"
	SortDurationAsc   SortOption = "duration_asc"
	SortDurationDesc  SortOption = "duration_desc"
	SortDepartureAsc  SortOption = "departure_asc"
	SortDepartureDesc SortOption = "departure_desc"
	SortArrivalAsc    SortOption = "arrival_asc"
	SortArrivalDesc   SortOption = "arrival_desc"

	// DefaultSort is used when a search request doesn't name one.
	DefaultSort = SortBestValue
)

// SortOptions lists every supported sort option.
func SortOptions() []SortOption {
	return []SortOption{
		SortBestValue,
		SortPriceAsc, SortPriceDesc,
		SortDurationAsc, SortDurationDesc,
		SortDepartureAsc, SortDepartureDesc,
		SortArrivalAsc, SortArrivalDesc,
	}
}

// Valid reports whether s is a supported sort option.
func (s SortOption) Valid() bool {
	for _, o := range SortOptions() {
		if s == o {
			return true
		}
	}
	return false
}
