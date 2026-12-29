package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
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

// LoadPushSubscriptions returns the devices of several profiles, by profile ID.
func LoadPushSubscriptions(
	ctx context.Context, pool *pgxpool.Pool, profileIDs []string,
) (map[string][]push.Subscription, error) {
	rows, err := pool.Query(ctx, `
                SELECT profile_id, endpoint, p256dh, auth FROM push_subscriptions
                WHERE profile_id = ANY($1)`, profileIDs)
	if err != nil {
		return nil, fmt.Errorf("load push subscriptions: %w", err)
	}
	subs := map[string][]push.Subscription{}
	var id string
	var s push.Subscription
	_, err = pgx.ForEachRow(rows, []any{&id, &s.Endpoint, &s.Keys.P256dh, &s.Keys.Auth}, func() error {
		subs[id] = append(subs[id], s)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read push subscriptions: %w", err)
	}
	return subs, nil
}
