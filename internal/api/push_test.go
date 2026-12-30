package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
)

const (
	endpoint     = "https://fcm.googleapis.com/fcm/send/abc"
	subscription = `"subscription": {"endpoint": "` + endpoint + `", "keys": {"p256dh": "k", "auth": "a"}}`
	houstonAt6   = `"city": "Houston, TX", "notify_at": "06:00", "timezone": "America/Chicago"`
	turnOn       = `{` + subscription + `, ` + houstonAt6 + `}`
)

// fakeNotifier remembers the endpoints it sent to. The first sends say the
// subscription is gone, as many times as gone says.
type fakeNotifier struct {
	gone int
	err  error
	sent []string
}

func (f *fakeNotifier) PublicKey() string { return "public" }

func (f *fakeNotifier) Send(_ context.Context, s push.Subscription, _ push.Message) error {
	f.sent = append(f.sent, s.Endpoint)
	if len(f.sent) <= f.gone {
		return push.ErrGone
	}
	return f.err
}

// savedAlerts returns "city_id notify_at timezone next" for each alert, where
// next is when it's due in that time zone.
func savedAlerts(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	rows, err := db.Query(t.Context(), `
		SELECT concat_ws(' ', city_id, to_char(notify_at, 'HH24:MI'), timezone,
			to_char(next_notify_at AT TIME ZONE timezone, 'HH24:MI')) FROM alerts`)
	require.NoError(t, err)
	saved, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return saved
}

func TestAlerts(t *testing.T) {
	db := testDB(t)
	notifier := &fakeNotifier{}
	h := Handler(db, fakeForecast{}, notifier)

	rec := serve(t, h, "GET", "/push/key", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"key": "public"}`, rec.Body.String())

	rec = serve(t, h, "POST", "/alerts", turnOn)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{endpoint}, notifier.sent) // the test alert
	assert.Equal(t, []string{"1 06:00 America/Chicago 06:00"}, savedAlerts(t, db))

	rec = serve(t, h, "PUT", "/alerts",
		`{"endpoint": "`+endpoint+`", "city": "Austin, TX", "notify_at": "20:30", "timezone": "Asia/Tokyo"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, notifier.sent, 1) // no second test alert
	assert.Equal(t, []string{"2 20:30 Asia/Tokyo 20:30"}, savedAlerts(t, db))

	rec = serve(t, h, "DELETE", "/alerts", `{"endpoint": "`+endpoint+`"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, savedAlerts(t, db))
}

func TestAlertsErrors(t *testing.T) {
	const (
		drop       = `DROP TABLE alerts`
		dropCities = `DROP TABLE cities CASCADE`
		change     = `{"endpoint": "x", ` + houstonAt6 + `}`
		badTime    = `"city": "Houston, TX", "notify_at": "25:00", "timezone": "America/Chicago"}`
		badCity    = `"city": "Nowhere, TX", "notify_at": "06:00", "timezone": "America/Chicago"}`
		badHost    = `{"subscription": {"endpoint": "https://localhost/abc", "keys": {"p256dh": "k", "auth": "a"}}, `
	)
	tests := []struct {
		name       string
		method     string
		body       string
		sendErr    error
		breakDB    string
		wantStatus int
		wantSent   int
	}{
		{"turn on, bad json", "POST", `{`, nil, ``, http.StatusBadRequest, 0},
		{"turn on, unknown push service", "POST", badHost + houstonAt6 + `}`, nil, ``, http.StatusBadRequest, 0},
		{"turn on, bad time", "POST", `{` + subscription + `, ` + badTime, nil, ``, http.StatusBadRequest, 0},
		{"turn on, unknown city", "POST", `{` + subscription + `, ` + badCity, nil, ``, http.StatusBadRequest, 0},
		{"turn on, can't read cities", "POST", turnOn, nil, dropCities, http.StatusInternalServerError, 0},
		{"turn on, test alert fails", "POST", turnOn, errors.New("status 403"), ``, http.StatusBadGateway, 1},
		{"turn on, can't save", "POST", turnOn, nil, drop, http.StatusInternalServerError, 1},

		{"change, bad json", "PUT", `{`, nil, ``, http.StatusBadRequest, 0},
		{"change, bad time", "PUT", `{"endpoint": "x", ` + badTime, nil, ``, http.StatusBadRequest, 0},
		{"change, alerts are off", "PUT", change, nil, ``, http.StatusNotFound, 0},
		{"change, can't save", "PUT", change, nil, drop, http.StatusInternalServerError, 0},

		{"turn off, bad json", "DELETE", `{`, nil, ``, http.StatusBadRequest, 0},
		{"turn off, can't delete", "DELETE", `{"endpoint": "x"}`, nil, drop, http.StatusInternalServerError, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			_, err := db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)

			notifier := &fakeNotifier{err: tt.sendErr}
			rec := serve(t, Handler(db, fakeForecast{}, notifier), tt.method, "/alerts", tt.body)
			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Len(t, notifier.sent, tt.wantSent)
			if tt.breakDB == "" {
				assert.Empty(t, savedAlerts(t, db)) // nothing saved
			}
		})
	}
}

func TestSendTestAlertRetries(t *testing.T) {
	tests := []struct {
		name     string
		alerts   fakeNotifier
		wantSent int
		wantErr  error
	}{
		{"works at once", fakeNotifier{}, 1, nil},
		{"active after two tries", fakeNotifier{gone: 2}, 3, nil},
		{"never active", fakeNotifier{gone: 100}, 4, push.ErrGone},
		{
			"other errors aren't tried again",
			fakeNotifier{err: http.ErrHandlerTimeout},
			1,
			http.ErrHandlerTimeout,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := sendTestAlert(t.Context(), &tt.alerts, push.Subscription{}, time.Millisecond)
			assert.ErrorIs(t, err, tt.wantErr)
			assert.Len(t, tt.alerts.sent, tt.wantSent)
		})
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := sendTestAlert(ctx, &fakeNotifier{gone: 100}, push.Subscription{}, time.Hour)
	assert.ErrorIs(t, err, context.Canceled)
}

// Without keys, the server runs without alerts, and the page hides the button.
func TestAlertsOff(t *testing.T) {
	rec := send(t, testDB(t), "GET", "/push/key", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}
