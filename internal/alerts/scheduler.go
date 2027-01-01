// Package alerts sends the daily heat alerts.
package alerts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Sender sends one message to one device. push.Client does this.
type Sender interface {
	Send(ctx context.Context, s push.Subscription, m push.Message) error
}

// Run sends the alerts that are due, every minute, until ctx is canceled.
func Run(ctx context.Context, pool *pgxpool.Pool, client store.Forecaster, sender Sender) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := sendDue(ctx, pool, client, sender); err != nil {
			slog.Error("send due alerts", "error", err)
		}

		select {
		case <-ticker.C: // a minute passed, go around again
		case <-ctx.Done(): // the server is stopping
			return
		}
	}
}

func sendDue(ctx context.Context, pool *pgxpool.Pool, client store.Forecaster, sender Sender) error {
	due, err := store.ClaimDue(ctx, pool)
	if err != nil {
		return err
	}
	refreshForecasts(ctx, pool, client, due)
	for _, a := range due {
		if err := sendIfWarm(ctx, pool, sender, a); err != nil {
			slog.Error("send alert", "error", err)
			continue // not planned, so this alert is due again in 5 minutes
		}
		if err := planNext(ctx, pool, a); err != nil {
			slog.Error("plan next alert", "error", err)
		}
	}
	return nil
}

// refreshForecasts gets a new forecast for the city of each alert, once per city.
// Failures are only logged, because the saved forecast covers the next days too.
func refreshForecasts(ctx context.Context, pool *pgxpool.Pool, client store.Forecaster, due []store.Alert) {
	// Leaves time to send the alerts: after 5 minutes, they're due again.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	done := map[int]bool{} // city IDs
	for _, a := range due {
		if done[a.CityID] {
			continue
		}
		done[a.CityID] = true
		city, err := store.GetCity(ctx, pool, a.CityID)
		if err == nil {
			err = store.EnsureForecast(ctx, pool, client, city)
		}
		if err != nil {
			slog.Error("refresh forecast", "error", err)
		}
	}
}

// sendIfWarm sends an alert if any of the next 24 hours is warm in its city.
func sendIfWarm(ctx context.Context, pool *pgxpool.Pool, sender Sender, a store.Alert) error {
	from := time.Now().Truncate(time.Hour)
	hours, err := store.LoadForecasts(ctx, pool, a.CityID, from, from.Add(24*time.Hour))
	if err != nil {
		return err
	}
	if len(hours) == 0 {
		return fmt.Errorf("no forecast for city %d", a.CityID)
	}
	if !pace.AnyWarm(hours) {
		slog.Info("alert skipped: not warm", "city_id", a.CityID, "hours", len(hours))
		return nil
	}
	city, err := store.GetCity(ctx, pool, a.CityID)
	if err != nil {
		return err
	}
	err = sender.Send(ctx, a.Subscription, push.Message{
		Title: "Heat in " + city.String(), // "Heat in Houston, TX"
		Body:  "Your paces are slower in the next 24 hours. Tap to see them.",
	})
	if errors.Is(err, push.ErrGone) { // alerts were turned off in the browser
		slog.Info("alert deleted: turned off in the browser", "city", city.String())
		return store.DeleteAlert(ctx, pool, a.Subscription.Endpoint)
	}
	if err != nil {
		return err
	}
	slog.Info("alert sent", "city", city.String(), "service", push.Service(a.Subscription))
	return nil
}

// planNext saves when this alert is due again.
func planNext(ctx context.Context, pool *pgxpool.Pool, a store.Alert) error {
	next, err := NextNotify(time.Now(), a.NotifyAt, a.Timezone)
	if err != nil {
		return err
	}
	return store.SetNextNotify(ctx, pool, a.Subscription.Endpoint, next)
}

// NextNotify returns the next time the clock in a time zone shows notifyAt,
// such as 06:00 in America/Chicago: later today, or tomorrow if that has
// already passed. The errors are written for the user.
func NextNotify(now time.Time, notifyAt, timezone string) (time.Time, error) {
	at, err := time.Parse("15:04", notifyAt)
	if err != nil {
		return time.Time{}, errors.New("notify_at must be a time such as 20:00")
	}
	// LoadLocation accepts "" (UTC) and "Local" (the server's own time zone),
	// but neither says where the person is.
	loc, err := time.LoadLocation(timezone)
	if err != nil || timezone == "" || timezone == "Local" {
		return time.Time{}, errors.New("timezone must be a name such as America/Chicago")
	}

	local := now.In(loc) // the person's date, which can differ from the server's
	next := time.Date(local.Year(), local.Month(), local.Day(), at.Hour(), at.Minute(), 0, 0, loc)
	if !next.After(now) {
		// Not 24 hours later, because days are 23 or 25 hours long when the clocks change.
		next = time.Date(local.Year(), local.Month(), local.Day()+1, at.Hour(), at.Minute(), 0, 0, loc)
	}
	return next, nil
}
