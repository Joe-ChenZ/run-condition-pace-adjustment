package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
)

const goodSubscription = `{"endpoint": "https://fcm.googleapis.com/fcm/send/abc", "keys": {"p256dh": "k", "auth": "a"}}`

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

func TestAlerts(t *testing.T) {
	db := testDB(t)
	p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{480})
	require.NoError(t, err)
	alerts := &fakeNotifier{}
	h := Handler(db, fakeForecast{}, alerts)
	count := func() (n int) {
		require.NoError(
			t,
			db.QueryRow(t.Context(), `SELECT count(*) FROM push_subscriptions`).Scan(&n),
		)
		return n
	}

	rec := serve(t, h, "GET", "/push/key", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"key": "public"}`, rec.Body.String())

	rec = serve(t, h, "POST", "/profiles/"+p.ID+"/push", goodSubscription)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(
		t,
		[]string{"https://fcm.googleapis.com/fcm/send/abc"},
		alerts.sent,
	) // the test alert
	assert.Equal(t, 1, count())

	rec = serve(
		t,
		h,
		"DELETE",
		"/profiles/"+p.ID+"/push",
		`{"endpoint": "https://fcm.googleapis.com/fcm/send/abc"}`,
	)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, count())
}

func TestAlertsErrors(t *testing.T) {
	badHost := `{"endpoint": "https://localhost/abc", "keys": {"p256dh": "k", "auth": "a"}}`
	const drop = `DROP TABLE push_subscriptions`
	tests := []struct {
		name       string
		method     string
		id         string // empty means the real profile
		body       string
		sendErr    error
		breakDB    string
		wantStatus int
		wantSent   int
	}{
		{"bad json", "POST", "", `{`, nil, ``, http.StatusBadRequest, 0},
		{"unknown push service", "POST", "", badHost, nil, ``, http.StatusBadRequest, 0},
		{"unknown profile", "POST", "nope", goodSubscription, nil, ``, http.StatusNotFound, 0},
		{
			"test alert fails",
			"POST",
			"",
			goodSubscription,
			errors.New("status 403"),
			``,
			http.StatusBadGateway,
			1,
		},
		{
			"can't read profile",
			"POST",
			"",
			goodSubscription,
			nil,
			`DROP TABLE profiles CASCADE`,
			http.StatusInternalServerError,
			0,
		},
		{"can't save", "POST", "", goodSubscription, nil, drop, http.StatusInternalServerError, 1},
		{"turn off, bad json", "DELETE", "", `{`, nil, ``, http.StatusBadRequest, 0},
		{
			"turn off, database error",
			"DELETE",
			"",
			`{"endpoint": "x"}`,
			nil,
			drop,
			http.StatusInternalServerError,
			0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{480})
			require.NoError(t, err)
			_, err = db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)
			id := tt.id
			if id == "" {
				id = p.ID
			}

			alerts := &fakeNotifier{err: tt.sendErr}
			rec := serve(
				t,
				Handler(db, fakeForecast{}, alerts),
				tt.method,
				"/profiles/"+id+"/push",
				tt.body,
			)
			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Len(t, alerts.sent, tt.wantSent)
			if tt.breakDB == "" {
				var n int
				require.NoError(
					t,
					db.QueryRow(t.Context(), `SELECT count(*) FROM push_subscriptions`).Scan(&n),
				)
				assert.Equal(t, 0, n) // nothing saved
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
