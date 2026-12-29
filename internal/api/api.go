// Package api serves the HTTP routes.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	files := http.FileServerFS(web.Files())
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { // the web page
		w.Header().Set("Cache-Control", "no-cache") // always check for a newer version
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /cities", a.searchCities)
	mux.HandleFunc("GET /paces", a.getPaces)
	mux.HandleFunc("POST /profiles", a.createProfile)
	mux.HandleFunc("GET /profiles/{id}", a.getProfile)
	mux.HandleFunc("DELETE /profiles/{id}", a.deleteProfile)
	mux.HandleFunc("PUT /profiles/{id}", a.updateProfile)
	mux.HandleFunc("PUT /profiles/{id}/notify", a.updateNotificationTime)
	if alerts != nil {
		mux.HandleFunc("GET /push/key", a.pushKey)
		mux.HandleFunc("POST /profiles/{id}/push", a.turnOnAlerts)
		mux.HandleFunc("DELETE /profiles/{id}/push", a.turnOffAlerts)
	}
	return mux
}

const defaultNotifyAt = "06:00" // not used until notifications exist

type profileRequest struct {
	CityID    int   `json:"city_id"`
	PacesSecs []int `json:"paces_secs"`
}

func (r profileRequest) validate() error {
	if r.CityID <= 0 {
		return errors.New("city_id is missing")
	}
	if len(r.PacesSecs) == 0 || len(r.PacesSecs) > 5 {
		return errors.New("paces_secs needs 1 to 5 paces")
	}
	for _, p := range r.PacesSecs {
		if p < 180 || p > 1800 {
			return errors.New("each pace must be between 3:00 and 30:00 per mile")
		}
	}
	return nil
}

type notifyRequest struct {
	NotifyAt string `json:"notify_at"`
	Timezone string `json:"timezone"`
}

func (r notifyRequest) validate() error {
	if _, err := time.Parse("15:04", r.NotifyAt); err != nil {
		return errors.New("notify_at must be a time such as 20:00")
	}
	// LoadLocation accepts "" (UTC) and "Local" (the server's own time zone),
	// but neither says where the person is.
	if _, err := time.LoadLocation(r.Timezone); err != nil || r.Timezone == "" || r.Timezone == "Local" {
		return errors.New("timezone must be a name such as America/Chicago")
	}
	return nil
}

type profileResponse struct {
	ID        string `json:"id"`
	CityID    int    `json:"city_id"`
	PacesSecs []int  `json:"paces_secs"`

	City        string         `json:"city"`
	Adjustments []adjustedPace `json:"adjustments"`
	ForecastAt  *time.Time     `json:"forecast_at"` // null if there is no forecast yet
	NotifyAt    string         `json:"notify_at"`
	Timezone    string         `json:"timezone"` // the person's, not the city's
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
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"` // the start of the last hour
	FastSecs int       `json:"fast_secs"`
	SlowSecs int       `json:"slow_secs"`
	TooHot   bool      `json:"too_hot"`
	Warm     bool      `json:"warm"` // false when the slowdown is only a few seconds
}

type cityResponse struct {
	ID    int    `json:"id"`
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
		resp = append(resp, cityResponse{c.ID, c.Name, c.State})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Error("write response", "error", err)
	}
}

func (a *app) createProfile(w http.ResponseWriter, r *http.Request) {
	var req profileRequest
	body := http.MaxBytesReader(w, r.Body, 10_000) // at most 10 KB
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if err := req.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	p, err := store.CreateProfile(r.Context(), a.pool, req.CityID, defaultNotifyAt, req.PacesSecs)
	if errors.Is(err, store.ErrUnknownCity) {
		http.Error(w, "unknown city", http.StatusBadRequest)
		return
	}
	if err != nil {
		slog.Error("create profile", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	a.ensureForecast(r.Context(), req.CityID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(map[string]string{"id": p.ID}); err != nil {
		slog.Error("write response", "error", err)
	}
}

// ensureForecast gets the forecast for a city that was just picked, if the saved
// one is missing or old. A failure is only logged: the profile is already saved, and the
// hourly job tries again.
func (a *app) ensureForecast(ctx context.Context, cityID int) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // the user is waiting
	defer cancel()
	city, err := store.GetCity(ctx, a.pool, cityID)
	if err == nil {
		err = store.EnsureForecast(ctx, a.pool, a.client, city)
	}
	if err != nil {
		slog.Error("ensure forecast", "error", err)
	}
}

func (a *app) getProfile(w http.ResponseWriter, r *http.Request) {
	p, err := store.GetProfile(r.Context(), a.pool, r.PathValue("id"))
	if errors.Is(err, store.ErrProfileNotFound) {
		http.Error(w, "profile not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("get profile", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}

	resp, err := a.withAdjustments(r.Context(), p)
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

// withAdjustments adds the adjusted paces for the next 24 hours to a profile.
func (a *app) withAdjustments(ctx context.Context, p store.Profile) (profileResponse, error) {
	city, err := store.GetCity(ctx, a.pool, p.CityID)
	if err != nil {
		return profileResponse{}, err
	}
	loc, err := time.LoadLocation(city.Timezone)
	if err != nil {
		return profileResponse{}, fmt.Errorf("time zone of %s: %w", city, err)
	}
	from := time.Now().Truncate(time.Hour)
	hours, err := store.LoadForecasts(ctx, a.pool, p.CityID, from, from.Add(24*time.Hour))
	if err != nil {
		return profileResponse{}, err
	}

	resp := profileResponse{
		ID: p.ID, CityID: p.CityID, City: city.String(), PacesSecs: p.PacesSecs,
		NotifyAt: p.NotifyAt, Timezone: p.Timezone}

	// if there is a forecast, we add it
	if city.ForecastAt != nil {
		at := city.ForecastAt.In(loc) // in the city's time zone
		resp.ForecastAt = &at
	}
	for _, secs := range p.PacesSecs {
		adjusted, err := adjust(secs, hours, loc)
		if err != nil {
			return profileResponse{}, err
		}
		resp.Adjustments = append(resp.Adjustments, adjusted)
	}
	return resp, nil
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
	a.ensureForecast(r.Context(), city.ID)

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
			Start:    b.Start.In(loc),
			End:      b.End.In(loc),
			FastSecs: int(b.Pace.Fast.Round(time.Second).Seconds()),
			SlowSecs: int(b.Pace.Slow.Round(time.Second).Seconds()),
			TooHot:   b.TooHot,
			Warm:     b.Warm,
		})
	}
	return out, nil
}

func (a *app) deleteProfile(w http.ResponseWriter, r *http.Request) {
	err := store.DeleteProfile(r.Context(), a.pool, r.PathValue("id"))
	if errors.Is(err, store.ErrProfileNotFound) {
		http.Error(w, "profile not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("delete profile", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func (a *app) updateProfile(w http.ResponseWriter, r *http.Request) {
	var req profileRequest
	body := http.MaxBytesReader(w, r.Body, 10_000) // at most 10 KB
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if err := req.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	err := store.UpdateProfile(r.Context(), a.pool, r.PathValue("id"), req.CityID, req.PacesSecs)
	if errors.Is(err, store.ErrProfileNotFound) {
		http.Error(w, "profile not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, store.ErrUnknownCity) {
		http.Error(w, "unknown city", http.StatusBadRequest)
		return
	}
	if err != nil {
		slog.Error("update profile", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	a.ensureForecast(r.Context(), req.CityID)

	w.WriteHeader(http.StatusOK)
}

func (a *app) updateNotificationTime(w http.ResponseWriter, r *http.Request) {
	var req notifyRequest
	body := http.MaxBytesReader(w, r.Body, 10_000) // at most 10 KB
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if err := req.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	err := store.UpdateNotificationTime(r.Context(), a.pool, r.PathValue("id"), req.NotifyAt, req.Timezone)
	if errors.Is(err, store.ErrProfileNotFound) {
		http.Error(w, "profile not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("update notification time/timezone", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}
