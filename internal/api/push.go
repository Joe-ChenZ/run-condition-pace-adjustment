package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/alerts"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
)

// Notifier is what the routes need to send alerts. push.Client has these methods.
type Notifier interface {
	PublicKey() string
	Send(ctx context.Context, s push.Subscription, m push.Message) error
}

// pushKey returns the key a browser needs to subscribe.
func (a *app) pushKey(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{"key": a.alerts.PublicKey()}); err != nil {
		slog.Error("write response", "error", err)
	}
}

// alertRequest is what a browser's alert is for, and when it's sent.
type alertRequest struct {
	City     string `json:"city"`      // such as Houston, TX
	NotifyAt string `json:"notify_at"` // such as 06:00
	Timezone string `json:"timezone"`  // the person's, such as America/Chicago
}

// newAlert checks a request and returns the alert to save, with the time it's
// due first. If something is wrong, it writes the error to the response and
// returns false.
func (a *app) newAlert(
	w http.ResponseWriter, r *http.Request, req alertRequest, sub push.Subscription,
) (store.Alert, time.Time, bool) {
	next, err := alerts.NextNotify(time.Now(), req.NotifyAt, req.Timezone)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return store.Alert{}, time.Time{}, false
	}
	city, ok := a.findCity(w, r, req.City)
	if !ok {
		return store.Alert{}, time.Time{}, false
	}
	alert := store.Alert{Subscription: sub, CityID: city.ID, NotifyAt: req.NotifyAt, Timezone: req.Timezone}
	return alert, next, true
}

// readJSON reads the body into v. If it isn't JSON, it writes the error to the
// response and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	body := http.MaxBytesReader(w, r.Body, 10_000) // at most 10 KB
	if err := json.NewDecoder(body).Decode(v); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return false
	}
	return true
}

// turnOnAlerts sends a test alert to a browser, and saves the browser if that
// worked.
func (a *app) turnOnAlerts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		alertRequest
		Subscription push.Subscription `json:"subscription"` // as the browser writes it
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := push.Validate(req.Subscription); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	alert, next, ok := a.newAlert(w, r, req.alertRequest, req.Subscription)
	if !ok {
		return
	}

	if err := sendTestAlert(r.Context(), a.alerts, req.Subscription, time.Second); err != nil {
		slog.Error("send test alert", "error", err)
		http.Error(w, "The test alert couldn't be sent. Try again later.", http.StatusBadGateway)
		return
	}
	if err := store.SaveAlert(r.Context(), a.pool, alert, next); err != nil {
		slog.Error("turn on alerts", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// changeAlerts changes the city and time for a browser that has alerts on. The
// endpoint is private to that browser, so it also shows who is asking.
func (a *app) changeAlerts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		alertRequest
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	alert, next, ok := a.newAlert(w, r, req.alertRequest, push.Subscription{Endpoint: req.Endpoint})
	if !ok {
		return
	}
	err := store.UpdateAlert(r.Context(), a.pool, alert, next)
	if errors.Is(err, store.ErrAlertNotFound) {
		http.Error(w, "alerts are off for this browser", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("change alerts", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// sendTestAlert tries up to 4 times, because Google can take a second to
// activate a new subscription and says it's gone until then.
func sendTestAlert(
	ctx context.Context,
	notifier Notifier,
	sub push.Subscription,
	wait time.Duration,
) error {
	test := push.Message{
		Title: "Alerts are on",
		Body:  "This is a test. Heat alerts will look like this.",
	}
	err := notifier.Send(ctx, sub, test)
	for try := 2; try <= 4 && errors.Is(err, push.ErrGone); try++ {
		select {
		case <-time.After(wait):
		case <-ctx.Done(): // the person closed the page
			return ctx.Err()
		}
		err = notifier.Send(ctx, sub, test)
	}
	return err
}

func (a *app) turnOffAlerts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := store.DeleteAlert(r.Context(), a.pool, req.Endpoint); err != nil {
		slog.Error("turn off alerts", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}
