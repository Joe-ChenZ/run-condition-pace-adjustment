// Package api serves the HTTP routes.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/web"
)

type app struct {
	pool   *pgxpool.Pool
	client store.Forecaster
	alerts Notifier
}

// Handler returns every route of the program. Without alerts (nil), the routes
// for them are left out.
func Handler(pool *pgxpool.Pool, client store.Forecaster, alerts Notifier) http.Handler {
	a := &app{pool: pool, client: client, alerts: alerts}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", getPage) // {$} means only "/", not everything below it
	files := http.FileServerFS(web.Files())
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { // the files of the web page
		w.Header().Set("Cache-Control", "no-cache") // always check for a newer version
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /cities", a.searchCities)
	mux.HandleFunc("GET /paces", a.getPaces)
	if alerts != nil {
		mux.HandleFunc("GET /push/key", a.pushKey)
		mux.HandleFunc("POST /alerts", a.turnOnAlerts)
		mux.HandleFunc("PUT /alerts", a.changeAlerts)
		mux.HandleFunc("DELETE /alerts", a.turnOffAlerts)
	}
	return mux
}

func getPage(w http.ResponseWriter, _ *http.Request) {
	page, err := web.Index()
	if err != nil {
		slog.Error("read page", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache") // always check for a newer version
	if _, err := w.Write(page); err != nil {
		slog.Error("write response", "error", err)
	}
}

type pacesResponse struct {
	City        string         `json:"city"`        // such as Houston, TX
	ForecastAt  *time.Time     `json:"forecast_at"` // null if there is no forecast yet
	Adjustments []adjustedPace `json:"adjustments"`
}

// adjustedPace is one target pace and what it becomes over the next 24 hours.
type adjustedPace struct {
	TargetSecs int         `json:"target_secs"`
	Blocks     []paceBlock `json:"blocks"`
}

// paceBlock is a run of hours with the same adjusted pace.
type paceBlock struct {
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"` // the start of the last hour
	FastSecs     int       `json:"fast_secs"`
	SlowSecs     int       `json:"slow_secs"`
	TooHot       bool      `json:"too_hot"`
	Warm         bool      `json:"warm"` // false when the slowdown is only a few seconds
	TempLow      int       `json:"temp_low"`
	TempHigh     int       `json:"temp_high"`
	DewPointLow  int       `json:"dew_point_low"`
	DewPointHigh int       `json:"dew_point_high"`
}

type cityResponse struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

func (a *app) searchCities(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("q")) // the part after ?q=
	if text == "" {
		http.Error(w, "q is missing", http.StatusBadRequest)
		return
	}
	cities, err := store.SearchCities(r.Context(), a.pool, text)
	if err != nil {
		slog.Error("search cities", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}

	resp := []cityResponse{} // [] and not null in the JSON
	for _, c := range cities {
		resp = append(resp, cityResponse{c.Name, c.State})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Error("write response", "error", err)
	}
}

// getPaces returns the adjusted paces for the next 24 hours. The city and the
// target paces are in the address, such as ?city=Houston,TX&paces=8:00,10:00,
// so nothing is saved and anyone can share the link.
func (a *app) getPaces(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	targets, err := parsePaces(query.Get("paces"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	city, ok := a.findCity(w, r, query.Get("city"))
	if !ok {
		return
	}
	a.ensureForecast(r.Context(), city)

	resp, err := a.adjustPaces(r.Context(), city.ID, targets)
	if err != nil {
		slog.Error("adjust paces", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Error("write response", "error", err)
	}
}

// paceFormat is minutes and seconds, such as 8:30.
var paceFormat = regexp.MustCompile(`^(\d{1,2}):([0-5]\d)$`)

// parsePaces reads 1 to 5 paces per mile, such as "8:00,10:00", as seconds.
// The errors are written for the user.
func parsePaces(text string) ([]int, error) {
	parts := strings.Split(text, ",")
	if text == "" || len(parts) > 5 {
		return nil, errors.New("use 1 to 5 paces, such as 8:00,10:00")
	}
	var paces []int
	for _, part := range parts {
		m := paceFormat.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return nil, errors.New("write each pace as minutes and seconds, such as 8:30")
		}
		minutes, _ := strconv.Atoi(m[1]) // paceFormat only allows digits
		seconds, _ := strconv.Atoi(m[2])
		secs := minutes*60 + seconds
		if secs < 180 || secs > 1800 {
			return nil, errors.New("each pace must be between 3:00 and 30:00 per mile")
		}
		paces = append(paces, secs)
	}
	return paces, nil
}

// findCity returns a city by its name, such as "Houston, TX". If that fails, it
// writes the error to the response and returns false.
func (a *app) findCity(w http.ResponseWriter, r *http.Request, name string) (store.City, bool) {
	city, err := store.FindCity(r.Context(), a.pool, name)
	if errors.Is(err, store.ErrUnknownCity) {
		http.Error(w, "unknown city", http.StatusBadRequest)
		return store.City{}, false
	}
	if err != nil {
		slog.Error("find city", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return store.City{}, false
	}
	return city, true
}

// ensureForecast gets the city's forecast if the saved one is missing or old.
// A failure is only logged: an older forecast is better than none, and the page
// shows when it was updated.
func (a *app) ensureForecast(ctx context.Context, city store.City) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // the user is waiting
	defer cancel()
	if err := store.EnsureForecast(ctx, a.pool, a.client, city); err != nil {
		slog.Error("ensure forecast", "error", err)
	}
}

// adjustPaces adjusts each target pace for the next 24 hours in a city.
func (a *app) adjustPaces(ctx context.Context, cityID int, targets []int) (pacesResponse, error) {
	city, err := store.GetCity(ctx, a.pool, cityID) // again, because the forecast may be new
	if err != nil {
		return pacesResponse{}, err
	}
	loc, err := time.LoadLocation(city.Timezone)
	if err != nil {
		return pacesResponse{}, fmt.Errorf("time zone of %s: %w", city, err)
	}
	from := time.Now().Truncate(time.Hour)
	hours, err := store.LoadForecasts(ctx, a.pool, cityID, from, from.Add(24*time.Hour))
	if err != nil {
		return pacesResponse{}, err
	}

	resp := pacesResponse{City: city.String()}
	if city.ForecastAt != nil {
		at := city.ForecastAt.In(loc) // in the city's time zone
		resp.ForecastAt = &at
	}
	for _, secs := range targets {
		adjusted, err := adjust(secs, hours, loc)
		if err != nil {
			return pacesResponse{}, err
		}
		resp.Adjustments = append(resp.Adjustments, adjusted)
	}
	return resp, nil
}

func adjust(targetSecs int, hours []pace.ForecastHour, loc *time.Location) (adjustedPace, error) {
	target := time.Duration(targetSecs) * time.Second
	blocks, err := pace.Group(pace.Range{Fast: target, Slow: target}, hours)
	if err != nil {
		return adjustedPace{}, err
	}
	out := adjustedPace{
		TargetSecs: targetSecs,
		Blocks:     []paceBlock{},
	} // [] and not null in the JSON
	for _, b := range blocks {
		out.Blocks = append(out.Blocks, paceBlock{
			Start:        b.Start.In(loc),
			End:          b.End.In(loc),
			FastSecs:     int(b.Pace.Fast.Round(time.Second).Seconds()),
			SlowSecs:     int(b.Pace.Slow.Round(time.Second).Seconds()),
			TooHot:       b.TooHot,
			Warm:         b.Warm,
			TempLow:      int(math.Round(b.Low.TempF)),
			TempHigh:     int(math.Round(b.High.TempF)),
			DewPointLow:  int(math.Round(b.Low.DewPointF)),
			DewPointHigh: int(math.Round(b.High.DewPointF)),
		})
	}
	return out, nil
}
