package store

import (
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
)

func testAlert(endpoint string, cityID int) Alert {
	return Alert{
		Subscription: push.Subscription{Endpoint: endpoint, Keys: webpush.Keys{P256dh: "key", Auth: "auth"}},
		CityID:       cityID,
		NotifyAt:     "06:00",
		Timezone:     "America/Chicago",
	}
}

// savedAlerts returns "endpoint auth city_id notify_at timezone next" for each
// alert, where next is the time it's due in UTC.
func savedAlerts(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	rows, err := db.Query(t.Context(), `
		SELECT concat_ws(' ', endpoint, auth, city_id, to_char(notify_at, 'HH24:MI'), timezone,
			to_char(next_notify_at AT TIME ZONE 'UTC', 'HH24:MI')) FROM alerts ORDER BY endpoint`)
	require.NoError(t, err)
	saved, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return saved
}

func TestAlerts(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	const laptop = "laptop auth 1 06:00 America/Chicago 05:00" // never changes
	require.NoError(t, SaveAlert(ctx, db, testAlert("laptop", 1), fakeTime))
	require.NoError(t, SaveAlert(ctx, db, testAlert("phone", 1), fakeTime))
	assert.Equal(t, []string{laptop, "phone auth 1 06:00 America/Chicago 05:00"}, savedAlerts(t, db))

	// Turning them on again replaces everything.
	again := testAlert("phone", 2)
	again.Subscription.Keys.Auth = "new"
	require.NoError(t, SaveAlert(ctx, db, again, fakeTime.Add(time.Hour)))
	assert.Equal(t, []string{laptop, "phone new 2 06:00 America/Chicago 06:00"}, savedAlerts(t, db))

	// A change keeps the browser's keys.
	change := Alert{CityID: 1, NotifyAt: "20:30", Timezone: "Asia/Tokyo"}
	change.Subscription.Endpoint = "phone"
	require.NoError(t, UpdateAlert(ctx, db, change, fakeTime.Add(2*time.Hour)))
	assert.Equal(t, []string{laptop, "phone new 1 20:30 Asia/Tokyo 07:00"}, savedAlerts(t, db))

	require.NoError(t, SetNextNotify(ctx, db, "phone", fakeTime.Add(3*time.Hour)))
	assert.Equal(t, []string{laptop, "phone new 1 20:30 Asia/Tokyo 08:00"}, savedAlerts(t, db))

	require.NoError(t, DeleteAlert(ctx, db, "phone"))
	assert.Equal(t, []string{laptop}, savedAlerts(t, db))
	require.NoError(t, DeleteAlert(ctx, db, "phone")) // already off
	assert.ErrorIs(t, UpdateAlert(ctx, db, change, fakeTime), ErrAlertNotFound)
}

func TestClaimDue(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	now := time.Now()
	require.NoError(t, SaveAlert(ctx, db, testAlert("due", 2), now.Add(-time.Second)))
	require.NoError(t, SaveAlert(ctx, db, testAlert("later", 1), now.Add(time.Hour)))

	due, err := ClaimDue(ctx, db)
	require.NoError(t, err)
	assert.Equal(t, []Alert{testAlert("due", 2)}, due)

	// Reserved for 5 minutes, so nobody else gets it.
	due, err = ClaimDue(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, due)
	var next time.Time
	require.NoError(t, db.QueryRow(ctx, `SELECT next_notify_at FROM alerts WHERE endpoint = 'due'`).Scan(&next))
	assert.WithinDuration(t, now.Add(5*time.Minute), next, 30*time.Second)
}

func TestAlertDatabaseErrors(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	assert.ErrorContains(t, SaveAlert(ctx, db, testAlert("phone", 999), fakeTime), "save alert") // no such city

	_, err := db.Exec(ctx, `DROP TABLE alerts`)
	require.NoError(t, err)
	assert.ErrorContains(t, UpdateAlert(ctx, db, testAlert("phone", 1), fakeTime), "update alert")
	assert.ErrorContains(t, DeleteAlert(ctx, db, "phone"), "delete alert")
	assert.ErrorContains(t, SetNextNotify(ctx, db, "phone", fakeTime), "set next alert")
	_, err = ClaimDue(ctx, db)
	assert.ErrorContains(t, err, "claim due alerts")
}
