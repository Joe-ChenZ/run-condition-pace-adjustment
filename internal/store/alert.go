package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
)

// Alert is one browser that gets the daily heat alert for a city.
type Alert struct {
	Subscription push.Subscription
	CityID       int
	NotifyAt     string // such as 06:00, in Timezone
	Timezone     string // the person's, such as America/Chicago, not the city's
}

// ErrAlertNotFound means that alerts are off for this browser.
var ErrAlertNotFound = errors.New("alert not found")

// SaveAlert turns on alerts for a browser. If they're already on, it replaces
// the settings. The first alert is due at next.
func SaveAlert(ctx context.Context, pool *pgxpool.Pool, a Alert, next time.Time) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO alerts (endpoint, p256dh, auth, city_id, notify_at, timezone, next_notify_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (endpoint) DO UPDATE
		SET p256dh = excluded.p256dh, auth = excluded.auth, city_id = excluded.city_id,
			notify_at = excluded.notify_at, timezone = excluded.timezone, next_notify_at = excluded.next_notify_at`,
		a.Subscription.Endpoint, a.Subscription.Keys.P256dh, a.Subscription.Keys.Auth,
		a.CityID, a.NotifyAt, a.Timezone, next)
	if err != nil {
		return fmt.Errorf("save alert: %w", err)
	}
	return nil
}

// UpdateAlert changes the city and time of a browser that already gets alerts.
// Only the endpoint of the subscription is needed.
func UpdateAlert(ctx context.Context, pool *pgxpool.Pool, a Alert, next time.Time) error {
	result, err := pool.Exec(ctx, `
		UPDATE alerts SET city_id = $2, notify_at = $3, timezone = $4, next_notify_at = $5
		WHERE endpoint = $1`,
		a.Subscription.Endpoint, a.CityID, a.NotifyAt, a.Timezone, next)
	if err != nil {
		return fmt.Errorf("update alert: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrAlertNotFound
	}
	return nil
}

// DeleteAlert turns off alerts for a browser. It does nothing if they're off.
func DeleteAlert(ctx context.Context, pool *pgxpool.Pool, endpoint string) error {
	if _, err := pool.Exec(ctx, `DELETE FROM alerts WHERE endpoint = $1`, endpoint); err != nil {
		return fmt.Errorf("delete alert: %w", err)
	}
	return nil
}

// ClaimDue returns up to 100 alerts that should go out now, and reserves them
// for 5 minutes. If the server crashes before SetNextNotify, they're due again.
func ClaimDue(ctx context.Context, pool *pgxpool.Pool) ([]Alert, error) {
	rows, err := pool.Query(ctx, `
		UPDATE alerts SET next_notify_at = now() + interval '5 minutes'
		WHERE endpoint IN (
			SELECT endpoint FROM alerts WHERE next_notify_at <= now()
			ORDER BY next_notify_at LIMIT 100
			FOR UPDATE SKIP LOCKED
		)
		RETURNING endpoint, p256dh, auth, city_id, to_char(notify_at, 'HH24:MI'), timezone`)
	if err != nil {
		return nil, fmt.Errorf("claim due alerts: %w", err)
	}
	due, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Alert, error) {
		var a Alert
		s := &a.Subscription
		err := row.Scan(&s.Endpoint, &s.Keys.P256dh, &s.Keys.Auth, &a.CityID, &a.NotifyAt, &a.Timezone)
		return a, err
	})
	if err != nil {
		return nil, fmt.Errorf("claim due alerts: %w", err)
	}
	return due, nil
}

// SetNextNotify saves when a browser's next alert is due.
func SetNextNotify(ctx context.Context, pool *pgxpool.Pool, endpoint string, next time.Time) error {
	_, err := pool.Exec(ctx, `UPDATE alerts SET next_notify_at = $1 WHERE endpoint = $2`, next, endpoint)
	if err != nil {
		return fmt.Errorf("set next alert: %w", err)
	}
	return nil
}
