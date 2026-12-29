package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
)

// SavePushSubscription saves a browser that wants a profile's alerts. If the
// browser is already there, it's moved to this profile.
func SavePushSubscription(
	ctx context.Context,
	pool *pgxpool.Pool,
	profileID string,
	s push.Subscription,
) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO push_subscriptions (endpoint, profile_id, p256dh, auth)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (endpoint) DO UPDATE
		SET profile_id = EXCLUDED.profile_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth`,
		s.Endpoint, profileID, s.Keys.P256dh, s.Keys.Auth)
	if isForeignKeyViolation(err) {
		return ErrProfileNotFound
	}
	if err != nil {
		return fmt.Errorf("save push subscription: %w", err)
	}
	return nil
}

// DeletePushSubscription does nothing if the subscription isn't there.
func DeletePushSubscription(
	ctx context.Context,
	pool *pgxpool.Pool,
	profileID, endpoint string,
) error {
	_, err := pool.Exec(
		ctx,
		`DELETE FROM push_subscriptions WHERE profile_id = $1 AND endpoint = $2`,
		profileID,
		endpoint,
	)
	if err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}
