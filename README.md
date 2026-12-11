# Flight Search & Aggregation Service

A Go service that searches four airline APIs at the same time and returns one combined, ranked list of flights.

Each airline answers in its own format. The service converts every answer into one flight model, drops invalid flights, merges the same flight sold by more than one airline, applies the request's filters, ranks the flights by "best value", and returns them in the format of `sample_response/expected_result.json`. `POST /api/v1/flights/search` is the brief's one-trip search; `POST /api/v1/flights/search/multi` runs several of them at once for round trips and multi-city. The airline APIs are mocked with the sample responses from the brief (`requirement/requirement`), including their delays and failure rates.

**Contents**

1. [Architecture](#1-architecture)
2. [Design choices](#2-design-choices)
3. [Request flow](#3-request-flow)
4. [Unified model](#4-unified-model)
5. [Configuration](#5-configuration)
6. [Error handling](#6-error-handling)
7. [Performance](#7-performance)
8. [Assumptions](#8-assumptions)
9. [Setup and run](#9-setup-and-run)
10. [API](#10-api)

Want to try it first? Jump to [§9 Setup and run](#9-setup-and-run) and [§10 API](#10-api).

---

## 1. Architecture

The service has three layers: **handler → service → resource**. The service layer owns the interfaces it depends on, and the resource layer implements them, so the service never imports a resource package. `init.go` is the only place where concrete types are created and wired together; `main.go` just calls it.

```
HTTP ──► middleware ──► handler ──► search.Service
                                     │
                                     └─► aggregator ──┬─► Cache (interface) ◄──────── resource/cache (Redis; none when not configured)
                                                      │
                                                      └─► FlightProvider × 4  (service/provider adapters)
                                                              │
                                                              └─► <Airline>Client (interface) ◄── resource/http
                                                                                                    │
                                                                                                    └─ mock (payload from config)
```

### Folder layout

```
.
├── main.go                    # loads config, starts the server, shuts down gracefully
├── init.go                    # wires dependencies: providers, cache, search service, handler, middleware
├── main_test.go               # end-to-end tests: real wiring and config.yaml, through HTTP
├── config/
│   ├── config.go              # YAML structs and Load() (strict decoding, no value validation)
│   └── config.yaml            # default config
├── middleware/middleware.go   # request ID, access log, panic recovery, Chain()
├── handler/                   # HTTP layer (one package)
│   ├── handler.go             # routes and the services they need: SearchService interface, Handler, New, Register, /health
│   ├── helper.go              # shared by every route: DecodeJSON, WriteJSON, WriteError, ErrorBody, ValidationErrors, timeWindow, airportCode
│   ├── types.go               # request and response types; request validation → model.SearchQuery (toQuery, toFilters)
│   └── search.go              # POST /api/v1/flights/search: the handler, search errors → status codes, constructResponse*
├── model/                     # Flight, Segment, SearchQuery, Filters, SortOption (imports nothing internal)
├── service/
│   ├── search/                # the search use case (one folder per feature; a booking/ folder would sit next to it)
│   │   ├── search.go          # Service: aggregator → validate → search match → dedup → filters → score → sort, plus metadata
│   │   ├── validation.go      # drops flights that make no sense on their own (counted in the metadata)
│   │   ├── dedup.go           # cross-provider price comparison (same flight sold twice → one result with offers)
│   │   ├── filter.go          # request filters, plus the implicit route/date/cabin/seats match (pure functions)
│   │   ├── sort.go            # 9 sort options with a deterministic tie-break (pure functions)
│   │   └── ranking.go         # best-value scoring (pure functions)
│   ├── provider/              # one adapter per provider: provider response → model.Flight
│   │   ├── provider.go        # provider names, SearchRequest, shared helpers (endpoints, through-flight segments, cabin codes, price, duration check)
│   │   ├── types.go           # the 4 provider response structs (GarudaSearchResponse, LionSearchResponse, BatikSearchResponse, AirAsiaSearchResponse)
│   │   ├── garuda_indonesia.go    # GarudaClient interface + adapter
│   │   ├── lion_air.go            # LionClient interface + adapter
│   │   ├── batik_air.go           # BatikClient interface + adapter
│   │   └── airasia.go             # AirAsiaClient interface + adapter
│   └── aggregator/
│       ├── aggregator.go      # parallel fan-out, per-provider timeout, partial results
│       ├── cache.go           # Cache interface (owned here) and the per-provider cache step (fail-open)
│       ├── provider.go        # FlightProvider interface (owned here)
│       └── types.go           # Source, ProviderResult, Result (with provider counts and cache_hit), Aggregator
├── resource/
│   ├── http/                  # third-party API layer (package name: httpclient)
│   │   ├── client.go          # shared caller: fetch() with rate limit + retry, runs the mock (the real HTTP call goes here), decode, errors
│   │   ├── garuda_indonesia.go    # Garuda call: implements provider.GarudaClient, decodes into provider.GarudaSearchResponse
│   │   ├── lion_air.go            # Lion Air call (implements provider.LionClient)
│   │   ├── batik_air.go           # Batik Air call (implements provider.BatikClient)
│   │   ├── airasia.go             # AirAsia call (implements provider.AirAsiaClient)
│   │   └── mock.go            # the mock used when use_mock is true: payload, delay, failure rate
│   ├── cache/redis.go         # Redis cache (github.com/redis/go-redis/v9), the only cache backend
│   └── database/postgre.go    # empty placeholder (package line only, not wired): where persistence would plug in
├── pkg/
│   ├── airport/               # IATA code → city and time zone
│   ├── timeutil/              # date-time parsing in several formats, duration formatting
│   └── money/                 # currency code (IDR), display format ("Rp 1.250.000")
├── requirement/               # the original brief (unchanged)
└── sample_response/           # the brief's sample responses (unchanged); copied into config.yaml as mock payloads
```

### Where to make a change

| You want to… | Change | Notes |
|---|---|---|
| Add a request field or filter | `handler/types.go` (request and validation), `model/search.go` (`SearchQuery` / `Filters`), `service/search/filter.go` | Nothing to change in the providers or the aggregator |
| Add a sort option | `model/sort.go`, `service/search/sort.go` | Nothing to change outside `model` and `service/search` |
| Change the ranking | `service/search/ranking.go`, weights in `config/config.yaml` | Nothing to change outside `service/search` and the config |
| Change the response format | `handler/types.go` (response types), `handler/search.go` (`constructResponse*`) | Nothing to change in `service/...` |
| Add a provider (e.g. Citilink) | 1. `service/provider/types.go`: add its response struct<br>2. `service/provider/citilink.go`: add the `CitilinkClient` interface and an adapter to `model.Flight`<br>3. `resource/http/citilink.go`: add the client that implements `CitilinkClient`<br>4. `config/config.go`, `config/config.yaml`: add the provider key and settings<br>5. `init.go`: add a `case` in `buildSources` | Nothing to change in `service/search` or `service/aggregator` |

---

## 2. Design choices

### 2.1 Layered architecture with dependency inversion

**What it is.** Three layers, handler → service → resource. Dependencies point inward, through interfaces that the service owns (the dependency inversion rule from Clean Architecture). `init.go` is the only place that knows the concrete types.

**Why it fits.** The brief asks for *"clear separation of concerns (providers, aggregation, filtering, caching)"*, and each of those maps to one place:

| Concern in the brief | Lives in |
|---|---|
| providers | `resource/http` (calls) + `service/provider` (adapters) |
| aggregation | `service/aggregator` |
| filtering / sorting / ranking | `service/search/` (`filter.go`, `sort.go`, `ranking.go`) |
| caching | `resource/cache`, behind the aggregator's `Cache` interface |

Because the service depends only on interfaces, you can swap a mock for a real API, Redis for no cache, or a real provider for a fake one in tests, without touching the business logic.

**Trade-offs.**

| 👍 Gains | 👎 Costs |
|---|---|
| Each layer can be tested alone, with fakes | More files, interfaces and mapping code than a flat design |
| Infrastructure (HTTP, Redis) can change without touching business rules | One feature can touch several layers (handler request → model → adapter) |
| Familiar to most backend developers, so easy to pick up | |

**Alternatives considered.**

| Alternative | Good at | Why not here |
|---|---|---|
| **Flat / single package** | Least code, fastest to write | Doesn't give the separation of concerns the brief asks for. Hard to test the providers and the logic separately. |
| **Full Clean / Hexagonal** (explicit ports, one use-case object per action, entity layer) | Large domains with many use cases | There is **one** use case (search). This design is already a light hexagonal one (service-owned interfaces are the ports, `resource/` holds the adapters), without the extra ceremony. |

### 2.2 Canonical data model

**What it is.** Each provider's response is converted into one `model.Flight` (with `Segments`) at the edge, in that provider's adapter. Everything after the adapters (validation, dedup, filter, sort, ranking, cache, handler) knows only `model.Flight`.

**Why.** The four providers describe the same thing (a flight with times, price, seats and stops), but with different field names, time formats and units. Without a canonical model, every piece of logic would need a branch per provider (N providers × M features). With it, each provider needs **one** adapter (N mappings), and the logic is written **once**. Adding a fifth provider means one adapter and one HTTP client, with no change to filter, sort or rank.

**Trade-offs.**

| 👍 Gains | 👎 Costs |
|---|---|
| Downstream code is simple and provider-agnostic | **Lowest common denominator:** provider data that isn't in the model is lost (Garuda terminals, Batik's base/tax split, fare families) unless optional fields are added |
| Provider quirks live only in the adapters, so they are easy to test against the sample payloads | A change to the model affects every adapter and every consumer |
| One model also gives one cache format and one response format | Converting costs a little CPU and memory per flight (O(n)) |

---

## 3. Request flow

```
request → middleware → handler → search service → handler → response
                                         │
                                         └─ aggregator → validate → match → dedup → filter → score → sort
```

| # | Step | What it does |
|---|---|---|
| 1 | middleware | Request ID, panic recovery, access log |
| 2 | handler | Decodes and validates the body into a `model.SearchQuery`. A bad request gets a 400 listing every invalid field |
| 3 | aggregator | Asks every provider at the same time, each within its own timeout (800 ms) and a global one (2 s). Each provider is read from the cache first (optional Redis, 2-minute TTL); a real call waits for that provider's rate limit and retries "unavailable" up to 3 times with backoff. A failed provider is counted in `providers_failed`, not fatal |
| 4 | validate | Drops invalid flights, counted in `invalid_flights` |
| 5 | match | Keeps flights that fit the search: route, local date, cabin, enough seats. Runs before dedup, so an offer that doesn't fit can't hide one that does |
| 6 | dedup | Same airline, flight number and departure time from several providers → keeps the cheapest, lists the others in `offers` |
| 7 | filter | Applies the request's filters: price, stops, departure/arrival time (airport's local time), airlines, duration |
| 8 | score | Best-value score 0–100: price 0.8, duration 0.15, stops 0.05, each normalized among the remaining flights |
| 9 | sort | Applies the requested sort; ties are broken by price, departure, then ID |
| 10 | handler | Builds the response with its `metadata` |

* `/search/multi` runs steps 3–9 once per entry, all at the same time (`SearchMulti`).
* The cache holds the raw provider flights, so one cache entry serves every filter and sort.

---

## 4. Unified model

### 4.1 `model.Flight`

Every provider's flight is converted into this one type. Examples are from Lion Air's JT650 (CGK → SUB → DPS).

```go
type Flight struct {
    ID             string        // "<flight_number>_<provider>", unique in one search, e.g. "JT650_Lion Air"
    Provider       string        // the API it came from, e.g. "Lion Air", "AirAsia"
    Airline        Airline       // operating airline: Name "Lion Air", Code (IATA) "JT"
    FlightNumber   string        // airline code + number, e.g. "JT650"
    Departure      Endpoint      // Airport (IATA) "CGK", City "Jakarta", Time 2025-12-15 16:20 +07:00 (airport's local time)
    Arrival        Endpoint      // Airport "DPS", City "Denpasar", Time 2025-12-15 21:10 +08:00
    Duration       time.Duration // arrival − departure, layovers included, e.g. 3h50m
    Stops          int           // len(Segments) − 1; 0 = direct, e.g. 1 (via SUB)
    Segments       []Segment     // the legs flown, at least 1 (see §4.2)
    Price          Money         // per passenger: Amount 780000, Currency "IDR"
    AvailableSeats int           // seats left, e.g. 52
    CabinClass     CabinClass    // "economy", "premium_economy", "business" or "first"
    Aircraft       *string       // e.g. "Boeing 737-800"; nil when the provider doesn't say (JSON null)
    Amenities      []string      // e.g. ["meal", "beverage"]; empty, never nil (JSON [])
    Baggage        Baggage       // text as the provider gives it: CarryOn "7 kg", Checked "20 kg"
    Offers         []Offer       // other providers selling the same flight: Provider, Price, AvailableSeats
    Score          float64       // best-value score 0–100, higher is better, e.g. 65.52
}
```

The types used inside `Flight` (`Segment` is in §4.2):

```go
type Airline struct {
    Name string                  // airline name, e.g. "Lion Air"
    Code string                  // 2-letter IATA airline code, e.g. "JT"
}

type Endpoint struct {           // where a flight departs or arrives
    Airport string               // 3-letter IATA airport code, e.g. "CGK"
    City    string               // e.g. "Jakarta"
    Time    time.Time            // in the airport's local time zone, e.g. 2025-12-15 16:20 +07:00 (WIB)
}

type Money struct {
    Amount   int64               // whole currency units, no decimals, e.g. 780000
    Currency string              // ISO 4217 code, e.g. "IDR"
}                                // Total(passengers) gives the price for everyone, e.g. 2 → 1560000

type Baggage struct {            // free text, as the provider gives it
    CarryOn string               // e.g. "7 kg", "Cabin baggage only"
    Checked string               // e.g. "20 kg", "Additional fee"
}

type Offer struct {              // another provider selling the same flight (set by dedup)
    Provider       string        // the other provider's name
    Price          Money         // that provider's price per passenger, e.g. 800000 IDR
    AvailableSeats int           // seats left at that provider, e.g. 3
}

type CabinClass string           // "economy", "premium_economy", "business" or "first"
```

`ID`, `Duration` and `Stops` are filled once by the adapter, with `GenerateID()`, `CountTotalDuration()` and `CountStops()`.

`model` has no JSON tags: the provider response structs in `service/provider` own the input formats, and the handler response types own the output format.

### 4.2 Segments: one shape for every provider | For both direct and non-direct flight

Every provider's data is converted to Garuda's `segments` shape. **The layover lives inside the segment**: each segment after the first carries the wait at its departure airport. With 3 or more segments, each layover stays next to the legs it connects, so nothing has to be matched up.

| Case | Example | Segments |
|---|---|---|
| Direct flight | GA400, JT740, ID6514, QZ520 | **1 segment**: origin → destination, with full times and no layover |
| Connection with real segment data | GA315 (GA315 + GA332) | Taken directly from the provider, with every time known. Segment 2 has a 105-minute layover (from `layover_minutes`). |
| **Same flight number with a stop** (through flight) | JT650 via SUB, ID7042 via UPG, QZ7250 via SOC | **2 segments with the same flight number**: CGK → SUB and SUB → DPS. The provider gives only the stop airport and the layover length, not the times at the stop. So **the arrival time at SUB (segment 1) and the departure time from SUB (segment 2) are `null`**. Segment 2 has the layover length. |

```go
type Segment struct {
    FlightNumber string
    Departure    SegmentPoint   // {Airport, City, Time *time.Time}: nil when the provider doesn't give it
    Arrival      SegmentPoint
    Layover      *time.Duration // wait at this segment's departure airport; nil on the first segment
}                               // (the response shows it as layover_minutes)
```

Response for JT650 (other fields left out):

```json
"stops": 1,
"segments": [
  { "flight_number": "JT650",
    "departure": { "airport": "CGK", "city": "Jakarta",  "datetime": "2025-12-15T16:20:00+07:00", "timestamp": 1765790400 },
    "arrival":   { "airport": "SUB", "city": "Surabaya", "datetime": null, "timestamp": null } },
  { "flight_number": "JT650",
    "departure": { "airport": "SUB", "city": "Surabaya", "datetime": null, "timestamp": null },
    "arrival":   { "airport": "DPS", "city": "Denpasar", "datetime": "2025-12-15T21:10:00+08:00", "timestamp": 1765804200 },
    "layover_minutes": 75 }
]
```

Each flight in the response follows `expected_result.json` for every field that file shows, and adds `segments`, `price.total`, `price.formatted`, `price.total_formatted`, `offers` and `best_value_score`.

---

## 5. Configuration

The service uses **cold config**: one YAML file, `config/config.yaml`, read **once at startup**. To change a value, edit the file and restart.

* **Strict:** an unknown key or a wrong type stops the service at startup, so a typo can't go unnoticed.
* **Not validated:** keep values sensible (timeouts above 0, ranking weights that add up to 1).
* **Secrets** come from environment variables, never the file. Today only `REDIS_PASSWORD`.
* **Durations** are integers in milliseconds; their keys end in `_ms`.

```yaml
server:
  addr: ":8080"
search:
  global_timeout_ms: 2000          # budget for asking all providers
  ranking_weights: { price: 0.8, duration: 0.15, stops: 0.05 }
cache:
  ttl_ms: 120000
  redis:
    addr: ""                       # empty → no cache (default), e.g. "localhost:6379"
providers:
  garuda_indonesia:                # same keys for lion_air, batik_air, airasia
    timeout_ms: 800                # per provider call
    rate_limit: { requests_per_second: 10, burst: 5 }
    retry: { max_attempts: 3, initial_backoff_ms: 50, max_backoff_ms: 200 }
    use_mock: true                 # answer with the payload below instead of a real API
    mock: { delay_min_ms: 50, delay_max_ms: 100, fail_rate: 0.0, payload: "..." }
```

The full file has a few more keys, each with a comment.

**Mock mode** (`use_mock: true`, the default): the provider call waits a random delay in the configured range, fails with probability `fail_rate`, and otherwise returns `payload`. Everything above the call runs the same code it would with a real API.

---

## 6. Error handling

| Layer | Behavior |
|---|---|
| resource/http | Every failure is an error that starts with the provider name (e.g. `AirAsia: service temporarily unavailable (simulated)`): a mock failure, a canceled or timed-out request (still matching `errors.Is(err, context.DeadlineExceeded)`), JSON that can't be decoded, or an unsuccessful response envelope (`success: false`, `code != 200`, `status` not `ok`/`success`). |
| aggregator | Calls each provider within its own timeout. Inside that timeout, `resource/http` retries a "service unavailable" failure with backoff; when it still fails, the provider counts as failed for this search. A panic inside a provider becomes that provider's error (`callSafely`), because the HTTP panic middleware can't catch a panic in another goroutine. Partial results are fine. |
| search | All providers failed → `search.ErrAllProvidersFailed`. A bad flight is dropped and counted, never fatal. |
| handler | Invalid request → 400 · all providers failed → 503 · canceled or timed out → 504 · anything else → 500. Every error body has the shape `{"error":{"code","message","request_id","fields"}}`, where `fields` appears only on a 400 (see §10). |

---

## 7. Performance

* The fan-out takes about as long as the **slowest** provider (~400 ms, Batik Air), not the sum of all of them. The global timeout caps the worst case.
* With n flights, converting, validating, dedup, filtering and scoring are O(n), sorting is O(n log n), and memory is O(n).
* A cache hit skips the provider calls entirely.
* Airport lookups in `pkg/airport` are O(1) map reads, and the 3 Indonesian time zones are loaded once at startup.

---

## 8. Assumptions

1. **One cabin class per search, `economy` by default.** Results are filtered by the requested `cabinClass`, and a search never mixes cabin classes. A provider's records for other cabins are dropped by the cabin match, so each flight appears at most once per provider. This keeps the `<flight_number>_<provider>` ID unique.
2. **Price is per passenger.** Every provider returns one fare. `price.amount` is that fare, and `price.total` is amount × passengers. Price filters use the per-passenger amount.
3. **A stop with the same flight number is a through flight.** It is shown as 2 segments with the same flight number, and the times at the stop airport are `null` (§4.2).
4. **Timestamps beat reported durations.** When a provider's duration disagrees with its departure and arrival times, the duration is arrival − departure.
5. **All prices are in IDR.** There is no currency conversion.
6. **The sample payloads are the whole dataset**, plus a few flights added for round trips and multi-city: DPS → CGK on 2025-12-20, DPS → UPG on 2025-12-18 and UPG → CGK on 2025-12-22. Each mock provider returns its full payload for every request, and the search filters it (route, date, cabin, seats).
7. **Every provider API takes the same search request.** The brief gives only the providers' responses, not their request formats. So every provider client gets the same request, built from the brief's request fields (`provider.SearchRequest`). Once real calls exist, it would be sent as a JSON `POST` to the provider's `base_url`:

   ```json
   { "origin": "CGK", "destination": "DPS", "departureDate": "2025-12-15", "passengers": 1, "cabinClass": "economy" }
   ```

   If a real provider needs a different format (other field names, query parameters, a booking code instead of `economy`), only that provider's file in `resource/http` changes.
8. **Search results are indicative.** Seats and prices can be up to one cache TTL old (2 minutes by default). As on real booking sites, the final price and seats would be confirmed at booking, which is out of scope.

---

## 9. Setup and run

### 9.1 Prerequisites

| Tool | Version | Needed for |
|---|---|---|
| Go | 1.22 or newer (developed on 1.26.6) | building and running |
| Redis | 3.2 or newer | **optional**: only for the cache |
| C compiler (gcc) | any | **optional**: only for `go test -race` (it needs cgo) |

### 9.2 Get the code and dependencies

The project is a Go module, so it can live in any folder.

```bash
cd bookcabin_project   # the project folder
go mod download
```

### 9.3 Configure

1. **Settings:** edit `config/config.yaml` (§5). The defaults run all four providers in mock mode, with the delays and failure rates from the brief, and **no cache**. Nothing needs to change for a first run.
2. **Cache (optional):** start Redis (`redis-server`), then set `cache.redis.addr: "localhost:6379"` in `config/config.yaml`. Keep `protocol: 2` for Redis older than 6.
3. **Secrets (optional):** set them as environment variables. Today the only one is `REDIS_PASSWORD`, needed only when Redis has a password (`export REDIS_PASSWORD=...`, or `$env:REDIS_PASSWORD="..."` in PowerShell).
4. **Mock data (optional):** to test with other flight data, change the provider's `mock` block in `config/config.yaml`: `payload` is the JSON the provider returns, `delay_min_ms` / `delay_max_ms` set how long it takes, and `fail_rate` sets how often it fails (0 to 1). A broken `payload` lets you test how the service handles bad provider data. The tests check that the payloads start with the `sample_response/` flights, so `go test` fails if you change them. To keep the tests passing, edit a copy and run it with `-config` (§9.4).

If the config file is missing, isn't valid YAML, or has an unknown key, the service exits with code 1.

### 9.4 Run

```bash
go run .                                          # uses config/config.yaml
go run . -config path/to/config.yaml              # uses another config file

go build -o bin/flight-search . && ./bin/flight-search   # or build a binary
```

The service logs JSON to stdout and listens on `server.addr` (`:8080` by default). Stop it with Ctrl+C: it finishes the requests in progress (for up to `server.shutdown_timeout_ms`) and then exits.

### 9.5 Test

```bash
go test ./...                 # all tests; no Redis or network needed
go test -cover ./...          # with coverage
go test -race ./...           # race detector; needs CGO_ENABLED=1 and gcc
go vet ./...
```

The tests sit next to the code they test (`*_test.go`). `main_test.go` runs end-to-end tests against the real wiring, and the provider tests check each adapter against the sample payloads in `sample_response/`.
---

## 10. API

### 10.1 API list

| Method | Path | What it does |
|---|---|---|
| `GET` | `/health` | Tells whether the service is up |
| `POST` | `/api/v1/flights/search` | Searches one trip (the brief's API) |
| `POST` | `/api/v1/flights/search/multi` | Runs several one-trip searches at once: one trip, round trip or multi-city |

* Every response has an `X-Request-ID` header. Error bodies include the same ID, so it can be used to find the matching log lines.
* The samples use `curl` against a local run (§9.4). Each request is given twice: on one line, to copy and run (bash and Windows `cmd`; in PowerShell call `curl.exe`), and formatted, to read (bash only).

### 10.2 `GET /health`

Returns `200 OK` while the service is running. It doesn't call any provider, so it can be used as a liveness check.

**Request**

```bash
curl -i localhost:8080/health
```

**Response** `200 OK`

```json
{"status": "ok"}
```

### 10.3 `POST /api/v1/flights/search`

Searches flights for **one trip**: one route on one date. It asks every provider, combines their flights, applies the filters, and returns them ranked or sorted. The request and response follow the brief (`expected_result.json`).

**Request fields**

| Field | Type | Required | Default | Notes |
|---|---|---|---|---|
| `origin` | string | yes | | 3-letter IATA airport code, e.g. `CGK` |
| `destination` | string | yes | | 3-letter IATA airport code, e.g. `DPS` |
| `departureDate` | string | yes | | `YYYY-MM-DD` |
| `returnDate` | string | no | `null` | must be `null`, `""` or left out: one trip only. For a round trip, use `/search/multi` |
| `passengers` | int | no | `1` | at least 1 |
| `cabinClass` | string | no | `economy` | `economy`, `premium_economy`, `business`, `first` |
| `filters` | object | no | | see the table below |
| `sort` | string | no | `best_value` | `best_value`, `price_asc`, `price_desc`, `duration_asc`, `duration_desc`, `departure_asc`, `departure_desc`, `arrival_asc`, `arrival_desc` |

**Filters** (all optional; bounds are inclusive)

| Field | Type | Notes |
|---|---|---|
| `minPrice`, `maxPrice` | int | price per passenger, in IDR |
| `maxStops` | int | `0` means direct flights only |
| `departureTimeFrom`, `departureTimeTo` | string | `HH:MM`, local time at the departure airport |
| `arrivalTimeFrom`, `arrivalTimeTo` | string | `HH:MM`, local time at the arrival airport |
| `airlines` | string[] | IATA code or name, e.g. `["QZ", "Lion Air"]` |
| `maxDurationMinutes` | int | total trip time, layovers included |

**Request: minimal** (the brief's request)

One line (bash and Windows `cmd`):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search -H "Content-Type: application/json" -d "{\"origin\":\"CGK\",\"destination\":\"DPS\",\"departureDate\":\"2025-12-15\",\"returnDate\":null,\"passengers\":1,\"cabinClass\":\"economy\"}"
```

The same request, formatted for reading (bash):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search \
  -H 'Content-Type: application/json' \
  -d '{
    "origin": "CGK",
    "destination": "DPS",
    "departureDate": "2025-12-15",
    "returnDate": null,
    "passengers": 1,
    "cabinClass": "economy"
  }'
```

**Request: with filters and sort**

One line (bash and Windows `cmd`):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search -H "Content-Type: application/json" -d "{\"origin\":\"CGK\",\"destination\":\"DPS\",\"departureDate\":\"2025-12-15\",\"returnDate\":null,\"passengers\":2,\"cabinClass\":\"economy\",\"filters\":{\"minPrice\":400000,\"maxPrice\":600000,\"maxStops\":1,\"departureTimeFrom\":\"06:00\",\"departureTimeTo\":\"20:00\",\"arrivalTimeFrom\":\"12:00\",\"arrivalTimeTo\":\"23:59\",\"airlines\":[\"QZ\",\"Lion Air\"],\"maxDurationMinutes\":300},\"sort\":\"price_asc\"}"
```

The same request, formatted for reading (bash):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search \
  -H 'Content-Type: application/json' \
  -d '{
    "origin": "CGK",
    "destination": "DPS",
    "departureDate": "2025-12-15",
    "returnDate": null,
    "passengers": 2,
    "cabinClass": "economy",
    "filters": {
      "minPrice": 400000,
      "maxPrice": 600000,
      "maxStops": 1,
      "departureTimeFrom": "06:00",
      "departureTimeTo": "20:00",
      "arrivalTimeFrom": "12:00",
      "arrivalTimeTo": "23:59",
      "airlines": ["QZ", "Lion Air"],
      "maxDurationMinutes": 300
    },
    "sort": "price_asc"
  }'
```

**Response** `200 OK` (for the request above; the second flight is shortened to its `id`)

```json
{
  "search_criteria": { "origin": "CGK", "destination": "DPS", "departure_date": "2025-12-15", "passengers": 2, "cabin_class": "economy" },
  "metadata": {
    "total_results": 2, "providers_queried": 4, "providers_succeeded": 4, "providers_failed": 0,
    "invalid_flights": 0, "search_time_ms": 322, "cache_hit": false
  },
  "flights": [
    {
      "id": "QZ7250_AirAsia",
      "provider": "AirAsia",
      "airline": { "name": "AirAsia", "code": "QZ" },
      "flight_number": "QZ7250",
      "departure": { "airport": "CGK", "city": "Jakarta", "datetime": "2025-12-15T15:15:00+07:00", "timestamp": 1765786500 },
      "arrival": { "airport": "DPS", "city": "Denpasar", "datetime": "2025-12-15T20:35:00+08:00", "timestamp": 1765802100 },
      "duration": { "total_minutes": 260, "formatted": "4h 20m" },
      "stops": 1,
      "segments": [
        { "flight_number": "QZ7250",
          "departure": { "airport": "CGK", "city": "Jakarta", "datetime": "2025-12-15T15:15:00+07:00", "timestamp": 1765786500 },
          "arrival": { "airport": "SOC", "city": "Solo", "datetime": null, "timestamp": null } },
        { "flight_number": "QZ7250",
          "departure": { "airport": "SOC", "city": "Solo", "datetime": null, "timestamp": null },
          "arrival": { "airport": "DPS", "city": "Denpasar", "datetime": "2025-12-15T20:35:00+08:00", "timestamp": 1765802100 },
          "layover_minutes": 95 }
      ],
      "price": { "amount": 485000, "currency": "IDR", "total": 970000, "formatted": "Rp 485.000", "total_formatted": "Rp 970.000" },
      "available_seats": 88,
      "cabin_class": "economy",
      "aircraft": null,
      "amenities": [],
      "baggage": { "carry_on": "Cabin baggage only", "checked": "Additional fee" },
      "offers": [],
      "best_value_score": 80
    },
    { "id": "QZ532_AirAsia", ... }
  ]
}
```

Notes on the response:

* The layout is the one in `expected_result.json`: `search_criteria`, `metadata`, `flights`. Each flight adds `segments`, `price.total`, `price.formatted`, `price.total_formatted`, `offers` and `best_value_score`.
* `price.amount` is per passenger, and `price.total` is `amount × passengers`. `formatted` and `total_formatted` are the same two numbers ready to display, e.g. `Rp 1.250.000`.
* `datetime` is in the airport's local time zone. `timestamp` is in Unix seconds.
* `duration` is the whole trip, layovers included.
* A through flight (one flight number with a stop, like `QZ7250` above) has 2 segments. The times at the stop are `null`, because the provider doesn't give them. `layover_minutes` is the wait at the stop.
* `offers` lists other providers selling the same flight. It is empty when only one provider sells it.
* `best_value_score` is 0–100, and higher is better.
* `metadata.providers_failed` counts providers that failed or timed out. Their flights are missing, but the search still succeeds. AirAsia's mock fails about 10% of the time; a failed call is retried up to 2 more times, so AirAsia's flights are missing only when all 3 attempts fail (about 0.1% of searches).

### 10.4 `POST /api/v1/flights/search/multi`

Runs several one-trip searches in one call, for round trips and multi-city trips. It takes a **plain array** of 1 to 5 search requests, each exactly like the `/search` request above, and answers with an **array** of `/search` responses in the same order. Each entry is its own one-trip search with its own `passengers`, `cabinClass`, `filters` and `sort`; the service doesn't check that they match (the client can).

* One trip: 1 entry (same result as `/search`).
* Round trip: 2 entries; the client builds the return entry by swapping `origin` and `destination` and using the return date as `departureDate`.
* Multi-city: 2 to 5 entries, one per flight.

All entries are searched at the same time, so the call takes about as long as its slowest search. A trip needs every flight: if every provider fails on any entry, the whole call returns 503. An entry with no matching flights has `"flights": []`.

**Request: round trip** CGK → DPS on Dec 15, back on Dec 20

One line (bash and Windows `cmd`):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search/multi -H "Content-Type: application/json" -d "[{\"origin\":\"CGK\",\"destination\":\"DPS\",\"departureDate\":\"2025-12-15\",\"returnDate\":null,\"passengers\":1,\"cabinClass\":\"economy\",\"filters\":{\"maxPrice\":600000},\"sort\":\"price_asc\"},{\"origin\":\"DPS\",\"destination\":\"CGK\",\"departureDate\":\"2025-12-20\",\"returnDate\":null,\"passengers\":1,\"cabinClass\":\"economy\",\"filters\":{\"maxPrice\":600000},\"sort\":\"price_asc\"}]"
```

The same request, formatted for reading (bash):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search/multi \
  -H 'Content-Type: application/json' \
  -d '[
    { "origin": "CGK", "destination": "DPS", "departureDate": "2025-12-15", "returnDate": null,
      "passengers": 1, "cabinClass": "economy", "filters": { "maxPrice": 600000 }, "sort": "price_asc" },
    { "origin": "DPS", "destination": "CGK", "departureDate": "2025-12-20", "returnDate": null,
      "passengers": 1, "cabinClass": "economy", "filters": { "maxPrice": 600000 }, "sort": "price_asc" }
  ]'
```

**Response** `200 OK` (each flight shortened to `id`; the full flight is the same as above)

```json
[
  {
    "search_criteria": { "origin": "CGK", "destination": "DPS", "departure_date": "2025-12-15", "passengers": 1, "cabin_class": "economy" },
    "metadata": { "total_results": 2, "providers_queried": 4, "providers_succeeded": 4, "providers_failed": 0,
                  "invalid_flights": 0, "search_time_ms": 306, "cache_hit": false },
    "flights": [ { "id": "QZ7250_AirAsia", ... }, { "id": "QZ532_AirAsia", ... } ]
  },
  {
    "search_criteria": { "origin": "DPS", "destination": "CGK", "departure_date": "2025-12-20", "passengers": 1, "cabin_class": "economy" },
    "metadata": { "total_results": 2, "providers_queried": 4, "providers_succeeded": 4, "providers_failed": 0,
                  "invalid_flights": 0, "search_time_ms": 279, "cache_hit": false },
    "flights": [ { "id": "QZ7251_AirAsia", ... }, { "id": "QZ533_AirAsia", ... } ]
  }
]
```

**Request: multi-city** CGK → DPS → UPG → CGK

One line (bash and Windows `cmd`):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search/multi -H "Content-Type: application/json" -d "[{\"origin\":\"CGK\",\"destination\":\"DPS\",\"departureDate\":\"2025-12-15\",\"passengers\":1,\"filters\":{\"maxPrice\":800000,\"maxStops\":0},\"sort\":\"price_asc\"},{\"origin\":\"DPS\",\"destination\":\"UPG\",\"departureDate\":\"2025-12-18\",\"passengers\":1,\"filters\":{\"maxPrice\":800000,\"maxStops\":0},\"sort\":\"price_asc\"},{\"origin\":\"UPG\",\"destination\":\"CGK\",\"departureDate\":\"2025-12-22\",\"passengers\":1,\"filters\":{\"maxPrice\":800000,\"maxStops\":0},\"sort\":\"price_asc\"}]"
```

The same request, formatted for reading (bash):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search/multi \
  -H 'Content-Type: application/json' \
  -d '[
    { "origin": "CGK", "destination": "DPS", "departureDate": "2025-12-15", "passengers": 1,
      "filters": { "maxPrice": 800000, "maxStops": 0 }, "sort": "price_asc" },
    { "origin": "DPS", "destination": "UPG", "departureDate": "2025-12-18", "passengers": 1,
      "filters": { "maxPrice": 800000, "maxStops": 0 }, "sort": "price_asc" },
    { "origin": "UPG", "destination": "CGK", "departureDate": "2025-12-22", "passengers": 1,
      "filters": { "maxPrice": 800000, "maxStops": 0 }, "sort": "price_asc" }
  ]'
```

**Response** `200 OK` (each flight shortened to `id`)

```json
[
  {
    "search_criteria": { "origin": "CGK", "destination": "DPS", "departure_date": "2025-12-15", "passengers": 1, "cabin_class": "economy" },
    "metadata": { "total_results": 3, "providers_queried": 4, "providers_succeeded": 4, "providers_failed": 0,
                  "invalid_flights": 0, "search_time_ms": 232, "cache_hit": false },
    "flights": [ { "id": "QZ532_AirAsia", ... }, { "id": "QZ520_AirAsia", ... }, { "id": "QZ524_AirAsia", ... } ]
  },
  {
    "search_criteria": { "origin": "DPS", "destination": "UPG", "departure_date": "2025-12-18", "passengers": 1, "cabin_class": "economy" },
    "metadata": { "total_results": 1, "providers_queried": 4, "providers_succeeded": 4, "providers_failed": 0,
                  "invalid_flights": 0, "search_time_ms": 219, "cache_hit": false },
    "flights": [ { "id": "JT980_Lion Air", ... } ]
  },
  {
    "search_criteria": { "origin": "UPG", "destination": "CGK", "departure_date": "2025-12-22", "passengers": 1, "cabin_class": "economy" },
    "metadata": { "total_results": 1, "providers_queried": 4, "providers_succeeded": 4, "providers_failed": 0,
                  "invalid_flights": 0, "search_time_ms": 339, "cache_hit": false },
    "flights": [ { "id": "QZ7703_AirAsia", ... } ]
  }
]
```

### 10.5 Errors

Both search endpoints answer errors in one shape: `{"error": {"code", "message", "request_id", "fields"}}`. `fields` appears only on a 400 with invalid values, one entry per field.

| Status | `error.code` | When |
|---|---|---|
| 400 | `invalid_request` | bad JSON, an unknown field, or invalid values (`fields` lists them) |
| 405 | – | wrong method (e.g. `GET` on the search); plain-text body |
| 503 | `providers_unavailable` | no provider answered (on `/search/multi`: for any entry) |
| 504 | `timeout` | the search ran out of time, or the client went away |
| 500 | `internal_error` | anything unexpected (details only in the log, found by `request_id`) |

**Request** with invalid values

One line (bash and Windows `cmd`):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search -H "Content-Type: application/json" -d "{\"origin\":\"CG\",\"destination\":\"DPS\",\"departureDate\":\"15-12-2025\",\"passengers\":0,\"filters\":{\"minPrice\":800000,\"maxPrice\":500000}}"
```

The same request, formatted for reading (bash):

```bash
curl -s -X POST localhost:8080/api/v1/flights/search \
  -H 'Content-Type: application/json' \
  -d '{
    "origin": "CG",
    "destination": "DPS",
    "departureDate": "15-12-2025",
    "passengers": 0,
    "filters": { "minPrice": 800000, "maxPrice": 500000 }
  }'
```

**Response** `400 Bad Request`: every problem is listed at once.

```json
{
  "error": {
    "code": "invalid_request",
    "message": "the request has invalid fields",
    "request_id": "075a96729067e242",
    "fields": [
      {"field": "origin", "message": "must be a 3-letter IATA airport code, got \"CG\""},
      {"field": "departureDate", "message": "invalid date \"15-12-2025\": want YYYY-MM-DD"},
      {"field": "passengers", "message": "must be at least 1"},
      {"field": "filters.maxPrice", "message": "must not be below minPrice"}
    ]
  }
}
```


