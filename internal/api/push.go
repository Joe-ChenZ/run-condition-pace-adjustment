package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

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

// turnOnAlerts sends a test alert to a browser, and saves the browser if that
// worked. The body is the subscription, as the browser writes it.
func (a *app) turnOnAlerts(w http.ResponseWriter, r *http.Request) {
	var sub push.Subscription
	body := http.MaxBytesReader(w, r.Body, 10_000) // at most 10 KB
	if err := json.NewDecoder(body).Decode(&sub); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if err := push.Validate(sub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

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

	if err := sendTestAlert(r.Context(), a.alerts, sub, time.Second); err != nil {
		slog.Error("send test alert", "error", err)
		http.Error(w, "The test alert couldn't be sent. Try again later.", http.StatusBadGateway)
		return
	}
	if err := store.SavePushSubscription(r.Context(), a.pool, p.ID, sub); err != nil {
		slog.Error("turn on alerts", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// sendTestAlert tries up to 4 times, because Google can take a second to
// activate a new subscription and says it's gone until then.
func sendTestAlert(
	ctx context.Context,
	alerts Notifier,
	sub push.Subscription,
	wait time.Duration,
) error {
	test := push.Message{
		Title: "Alerts are on",
		Body:  "This is a test. Heat alerts will look like this.",
	}
	err := alerts.Send(ctx, sub, test)
	for try := 2; try <= 4 && errors.Is(err, push.ErrGone); try++ {
		select {
		case <-time.After(wait):
		case <-ctx.Done(): // the person closed the page
			return ctx.Err()
		}
		err = alerts.Send(ctx, sub, test)
	}
	return err
}

func (a *app) turnOffAlerts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	body := http.MaxBytesReader(w, r.Body, 10_000) // at most 10 KB
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if err := store.DeletePushSubscription(r.Context(), a.pool, r.PathValue("id"), req.Endpoint); err != nil {
		slog.Error("turn off alerts", "error", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}
