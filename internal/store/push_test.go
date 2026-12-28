package store

import (
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
)

func subscription(endpoint, auth string) push.Subscription {
	return push.Subscription{Endpoint: endpoint, Keys: webpush.Keys{P256dh: "key", Auth: auth}}
}

// savedSubscriptions returns "profile endpoint key auth" for each row.
func savedSubscriptions(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	rows, err := db.Query(t.Context(), `
		SELECT concat_ws(' ', profile_id, endpoint, p256dh, auth) FROM push_subscriptions ORDER BY endpoint`)
	require.NoError(t, err)
	saved, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return saved
}

func TestPushSubscriptions(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	first, err := CreateProfile(ctx, db, 1, "06:00", []int{480})
	require.NoError(t, err)
	second, err := CreateProfile(ctx, db, 2, "06:00", []int{480})
	require.NoError(t, err)

	// One profile can have several browsers.
	require.NoError(t, SavePushSubscription(ctx, db, first.ID, subscription("laptop", "a")))
	require.NoError(t, SavePushSubscription(ctx, db, first.ID, subscription("phone", "b")))
	assert.Equal(
		t,
		[]string{first.ID + " laptop key a", first.ID + " phone key b"},
		savedSubscriptions(t, db),
	)

	// Saving one again moves it.
	require.NoError(t, SavePushSubscription(ctx, db, second.ID, subscription("phone", "c")))
	assert.Equal(
		t,
		[]string{first.ID + " laptop key a", second.ID + " phone key c"},
		savedSubscriptions(t, db),
	)

	// Another profile can't turn it off.
	require.NoError(t, DeletePushSubscription(ctx, db, first.ID, "phone"))
	assert.Len(t, savedSubscriptions(t, db), 2)
	require.NoError(t, DeletePushSubscription(ctx, db, second.ID, "phone"))
	assert.Equal(t, []string{first.ID + " laptop key a"}, savedSubscriptions(t, db))

	// Deleting the profile takes its subscriptions along.
	require.NoError(t, DeleteProfile(ctx, db, first.ID))
	assert.Empty(t, savedSubscriptions(t, db))
}

func TestPushSubscriptionErrors(t *testing.T) {
	db := testDB(t)
	err := SavePushSubscription(t.Context(), db, "nope", subscription("phone", "a"))
	assert.ErrorIs(t, err, ErrProfileNotFound)

	_, err = db.Exec(t.Context(), `DROP TABLE push_subscriptions`)
	require.NoError(t, err)
	err = SavePushSubscription(t.Context(), db, "nope", subscription("phone", "a"))
	assert.ErrorContains(t, err, "save push subscription")
	err = DeletePushSubscription(t.Context(), db, "nope", "phone")
	assert.ErrorContains(t, err, "delete push subscription")
}
