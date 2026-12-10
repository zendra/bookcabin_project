package provider

/*
=======================
Airasia
=======================
*/
type AirAsiaSearchResponse struct {
	Status  string          `json:"status"` // "ok" when OK
	Flights []AirAsiaFlight `json:"flights"`
}

type AirAsiaFlight struct {
	FlightCode    string        `json:"flight_code"`
	Airline       string        `json:"airline"`
	FromAirport   string        `json:"from_airport"`
	ToAirport     string        `json:"to_airport"`
	DepartTime    string        `json:"depart_time"`
	ArriveTime    string        `json:"arrive_time"`
	DurationHours float64       `json:"duration_hours"`
	DirectFlight  bool          `json:"direct_flight"`
	Stops         []AirAsiaStop `json:"stops"`
	PriceIDR      float64       `json:"price_idr"`
	Seats         int           `json:"seats"`
	CabinClass    string        `json:"cabin_class"`
	BaggageNote   string        `json:"baggage_note"`
}

type AirAsiaStop struct {
	Airport         string `json:"airport"`
	WaitTimeMinutes int    `json:"wait_time_minutes"`
}

func (a *AirAsiaAdapter) Name() string { return NameAirAsia }

/*
=======================
Batik Air
=======================
*/
type BatikSearchResponse struct {
	Code    int           `json:"code"` // 200 when OK
	Message string        `json:"message"`
	Results []BatikFlight `json:"results"`
}

type BatikFlight struct {
	FlightNumber      string            `json:"flightNumber"`
	AirlineName       string            `json:"airlineName"`
	AirlineIATA       string            `json:"airlineIATA"`
	Origin            string            `json:"origin"`
	Destination       string            `json:"destination"`
	DepartureDateTime string            `json:"departureDateTime"`
	ArrivalDateTime   string            `json:"arrivalDateTime"`
	TravelTime        string            `json:"travelTime"`
	NumberOfStops     int               `json:"numberOfStops"`
	Connections       []BatikConnection `json:"connections"`
	Fare              BatikFare         `json:"fare"`
	SeatsAvailable    int               `json:"seatsAvailable"`
	AircraftModel     *string           `json:"aircraftModel"`
	BaggageInfo       string            `json:"baggageInfo"`
	OnboardServices   []string          `json:"onboardServices"`
}

type BatikConnection struct {
	StopAirport  string `json:"stopAirport"`
	StopDuration string `json:"stopDuration"`
}

type BatikFare struct {
	BasePrice    float64 `json:"basePrice"`
	Taxes        float64 `json:"taxes"`
	TotalPrice   float64 `json:"totalPrice"`
	CurrencyCode string  `json:"currencyCode"`
	Class        string  `json:"class"` // booking code, e.g. "Y"
}

func (a *BatikAdapter) Name() string { return NameBatikAir }

/*
=======================
Garuda Indonesia
=======================
*/
type GarudaSearchResponse struct {
	Status  string         `json:"status"` // "success" when OK
	Flights []GarudaFlight `json:"flights"`
}

type GarudaFlight struct {
	FlightID        string          `json:"flight_id"`
	Airline         string          `json:"airline"`
	AirlineCode     string          `json:"airline_code"`
	Departure       GarudaEndpoint  `json:"departure"`
	Arrival         GarudaEndpoint  `json:"arrival"`
	DurationMinutes int             `json:"duration_minutes"`
	Stops           int             `json:"stops"`
	Aircraft        *string         `json:"aircraft"`
	Price           GarudaPrice     `json:"price"`
	AvailableSeats  int             `json:"available_seats"`
	FareClass       string          `json:"fare_class"`
	Baggage         GarudaBaggage   `json:"baggage"`
	Amenities       []string        `json:"amenities"`
	Segments        []GarudaSegment `json:"segments"`
}

type GarudaEndpoint struct {
	Airport  string `json:"airport"`
	City     string `json:"city"`
	Time     string `json:"time"`
	Terminal string `json:"terminal"`
}

type GarudaPrice struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

type GarudaBaggage struct {
	CarryOn int `json:"carry_on"` // pieces
	Checked int `json:"checked"`  // pieces
}

type GarudaSegment struct {
	FlightNumber    string             `json:"flight_number"`
	Departure       GarudaSegmentPoint `json:"departure"`
	Arrival         GarudaSegmentPoint `json:"arrival"`
	DurationMinutes int                `json:"duration_minutes"`
	LayoverMinutes  *int               `json:"layover_minutes"` // wait before this segment, missing on the first
}

type GarudaSegmentPoint struct {
	Airport string `json:"airport"`
	Time    string `json:"time"`
}

func (a *GarudaAdapter) Name() string { return NameGarudaIndonesia }

/*
=======================
Lion Air
=======================
*/
type LionSearchResponse struct {
	Success bool     `json:"success"`
	Data    LionData `json:"data"`
}

type LionData struct {
	AvailableFlights []LionFlight `json:"available_flights"`
}

type LionFlight struct {
	ID         string        `json:"id"`
	Carrier    LionCarrier   `json:"carrier"`
	Route      LionRoute     `json:"route"`
	Schedule   LionSchedule  `json:"schedule"`
	FlightTime int           `json:"flight_time"` // minutes
	IsDirect   bool          `json:"is_direct"`
	StopCount  *int          `json:"stop_count"`
	Layovers   []LionLayover `json:"layovers"`
	Pricing    LionPricing   `json:"pricing"`
	SeatsLeft  int           `json:"seats_left"`
	PlaneType  *string       `json:"plane_type"`
	Services   LionServices  `json:"services"`
}

type LionCarrier struct {
	Name string `json:"name"`
	IATA string `json:"iata"`
}

type LionRoute struct {
	From LionAirport `json:"from"`
	To   LionAirport `json:"to"`
}

type LionAirport struct {
	Code string `json:"code"`
	Name string `json:"name"`
	City string `json:"city"`
}

type LionSchedule struct {
	Departure         string `json:"departure"`
	DepartureTimezone string `json:"departure_timezone"`
	Arrival           string `json:"arrival"`
	ArrivalTimezone   string `json:"arrival_timezone"`
}

type LionLayover struct {
	Airport         string `json:"airport"`
	DurationMinutes int    `json:"duration_minutes"`
}

type LionPricing struct {
	Total    float64 `json:"total"`
	Currency string  `json:"currency"`
	FareType string  `json:"fare_type"`
}

type LionServices struct {
	WifiAvailable    bool        `json:"wifi_available"`
	MealsIncluded    bool        `json:"meals_included"`
	BaggageAllowance LionBaggage `json:"baggage_allowance"`
}

type LionBaggage struct {
	Cabin string `json:"cabin"`
	Hold  string `json:"hold"`
}

func (a *LionAdapter) Name() string { return NameLionAir }
