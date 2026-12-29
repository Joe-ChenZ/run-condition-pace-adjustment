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
func Run(ctx context.Context, pool *pgxpool.Pool, sender Sender) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := sendDue(ctx, pool, sender); err != nil {
			slog.Error("send due alerts", "error", err)
		}

		select {
		case <-ticker.C: // a minute passed, go around again
		case <-ctx.Done(): // the server is stopping
			return
		}
	}
}

func sendDue(ctx context.Context, pool *pgxpool.Pool, sender Sender) error {
	dues, err := store.ClaimDue(ctx, pool)
	if err != nil {
		return err
	}
	if len(dues) == 0 {
		return nil
	}

	profileIDs := make([]string, 0, len(dues))
	for _, due := range dues {
		profileIDs = append(profileIDs, due.ProfileID)
	}

	subs, err := store.LoadPushSubscriptions(ctx, pool, profileIDs)
	if err != nil {
		return err
	}

	for _, due := range dues {
		if err := sendTo(ctx, pool, sender, due, subs[due.ProfileID]); err != nil {
			slog.Error("send alert", "error", err)
			continue // not planned, so this person is due again in 5 minutes
		}

		if err := planNext(ctx, pool, due); err != nil {
			slog.Error("plan next alert", "error", err)
		}
	}
	return nil
}

// sendTo sends one person's alert to each of their devices.
func sendTo(
	ctx context.Context, pool *pgxpool.Pool, sender Sender, due store.DueProfile, subs []push.Subscription,
) error {

	from := time.Now().Truncate(time.Hour)
	hours, err := store.LoadForecasts(ctx, pool, due.CityID, from, from.Add(24*time.Hour))
	if err != nil {
		return err
	}
	if !pace.AnyWarm(hours) {
		return nil // cool enough, or no forecast yet
	}
	city, err := store.GetCity(ctx, pool, due.CityID)
	if err != nil {
		return err
	}
	message := push.Message{
		Title: "Heat in " + city.String(), // "Heat in Houston, TX"
		Body:  "Your paces are slower in the next 24 hours. Tap to see them.",
	}

	var errs []error
	sent := 0
	for _, sub := range subs {
		err := sender.Send(ctx, sub, message)
		if errors.Is(err, push.ErrGone) { // alerts were turned off on this device
			err = store.DeletePushSubscription(ctx, pool, due.ProfileID, sub.Endpoint)
		} else if err == nil {
			sent++
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("send to a device: %w", err))
		}
	}
	err = errors.Join(errs...)
	if err != nil && sent > 0 {
		slog.Error("send alert to some devices", "error", err)
		return nil // trying again would alert the others twice
	}
	return err
}

// planNext saves when this person's next alert is due.
func planNext(ctx context.Context, pool *pgxpool.Pool, due store.DueProfile) error {
	at, err := time.Parse("15:04", due.NotifyAt) // such as 06:00
	if err != nil {
		return fmt.Errorf("notification time: %w", err)
	}
	loc, err := time.LoadLocation(due.Timezone) // such as America/Chicago
	if err != nil {
		return fmt.Errorf("time zone: %w", err)
	}
	next := nextNotify(time.Now(), at.Hour(), at.Minute(), loc)
	return store.SetNextNotify(ctx, pool, due.ProfileID, next)
}

// calculate the next time this user should receive a notification
// nextNotify returns the next time the clock in loc shows hour:minute: later
// today, or tomorrow if that has already passed.
func nextNotify(now time.Time, hour, minute int, loc *time.Location) time.Time {
	local := now.In(loc) // the person's date, which can differ from the server's
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !next.After(now) {
		// Not 24 hours later, because days are 23 or 25 hours long when the clocks change.
		next = time.Date(local.Year(), local.Month(), local.Day()+1, hour, minute, 0, 0, loc)
	}
	return next
}
