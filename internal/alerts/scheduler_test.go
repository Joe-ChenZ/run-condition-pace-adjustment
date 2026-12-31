package alerts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/testdb"
)

// fakeSender remembers the devices it sent to. The endpoint decides what
// happens: "gone..." and "broken..." fail, anything else works.
type fakeSender struct {
	endpoints []string
	messages  []push.Message
}

func (f *fakeSender) Send(_ context.Context, s push.Subscription, m push.Message) error {
	f.endpoints = append(f.endpoints, s.Endpoint)
	f.messages = append(f.messages, m)
	switch {
	case strings.HasPrefix(s.Endpoint, "gone"):
		return push.ErrGone
	case strings.HasPrefix(s.Endpoint, "broken"):
		return errors.New("status 500")
	}
	return nil
}

// fakeForecaster returns one hour with this temperature and a dew point of 60,
// or an error if it's 0. It counts the calls.
type fakeForecaster struct {
	tempF float64
	calls int
}

func (f *fakeForecaster) GetForecast(context.Context, float64, float64) ([]pace.ForecastHour, error) {
	f.calls++
	if f.tempF == 0 {
		return nil, errors.New("status 500")
	}
	return []pace.ForecastHour{{
		Start:      time.Now().Truncate(time.Hour).Add(3 * time.Hour),
		Conditions: pace.Conditions{TempF: f.tempF, DewPointF: 60},
	}}, nil
}

func TestSendDue(t *testing.T) {
	const (
		tomorrow = "tomorrow"
		retry    = "in 5 minutes"
		deleted  = "deleted"
	)
	tests := []struct {
		name     string
		saved    float64 // the temperature of an old forecast, or 0 for none
		tempF    float64 // the temperature of the new forecast, or 0 if fetching it fails
		endpoint string
		wantSent []string
		wantNext string
	}{
		{"warm", 0, 80, "phone", []string{"phone"}, tomorrow},
		{"cool", 0, 60, "phone", nil, tomorrow},
		{"not warm anymore", 80, 60, "phone", nil, tomorrow},
		{"fetching fails, but there's an old forecast", 80, 0, "phone", []string{"phone"}, tomorrow},
		{"no forecast at all", 0, 0, "phone", nil, retry},
		{"sending fails", 0, 80, "broken", []string{"broken"}, retry},
		{"alerts turned off in the browser", 0, 80, "gone", []string{"gone"}, deleted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testdb.New(t)
			require.NoError(t, store.CreateTables(t.Context(), db))
			exec := func(sql string, args ...any) {
				_, err := db.Exec(t.Context(), sql, args...)
				require.NoError(t, err)
			}
			exec(`INSERT INTO cities (name, state, lat, lon, timezone)
				VALUES ('Houston', 'TX', 29.76, -95.37, 'America/Chicago')`)
			if tt.saved > 0 {
				exec(`INSERT INTO hourly_forecasts (city_id, start_time, temp_f, dew_point_f)
					VALUES (1, date_trunc('hour', now()) + interval '3 hours', $1, 60)`, tt.saved)
			}
			exec(`INSERT INTO alerts VALUES
				($1, 'k', 'a', 1, '06:00', 'America/Chicago', now()),
				('not due yet', 'k', 'a', 1, '06:00', 'America/Chicago', now() + interval '1 hour')`, tt.endpoint)

			sender, client := &fakeSender{}, &fakeForecaster{tempF: tt.tempF}
			require.NoError(t, sendDue(t.Context(), db, client, sender))

			assert.Equal(t, tt.wantSent, sender.endpoints)
			for _, m := range sender.messages {
				assert.Equal(t, "Heat in Houston, TX", m.Title)
			}

			var next time.Time
			err := db.QueryRow(t.Context(),
				`SELECT next_notify_at FROM alerts WHERE endpoint = $1`, tt.endpoint).Scan(&next)
			switch tt.wantNext {
			case deleted:
				require.ErrorIs(t, err, pgx.ErrNoRows)
			case retry:
				require.NoError(t, err)
				assert.WithinDuration(t, time.Now().Add(5*time.Minute), next, 30*time.Second)
			default:
				require.NoError(t, err)
				chicago, err := time.LoadLocation("America/Chicago")
				require.NoError(t, err)
				assert.Equal(t, "06:00", next.In(chicago).Format("15:04"))
				assert.True(t, next.After(time.Now()))
			}

			// Nobody is due anymore, so the next minute sends nothing.
			again := &fakeSender{}
			require.NoError(t, sendDue(t.Context(), db, client, again))
			assert.Empty(t, again.endpoints)
		})
	}
}

// Two people in one city share a forecast, even if fetching it fails.
func TestSendDueOneCallPerCity(t *testing.T) {
	db := testdb.New(t)
	require.NoError(t, store.CreateTables(t.Context(), db))
	_, err := db.Exec(t.Context(), `
		INSERT INTO cities (name, state, lat, lon, timezone) VALUES
			('Houston', 'TX', 29.76, -95.37, 'America/Chicago'),
			('Austin', 'TX', 30.27, -97.74, 'America/Chicago');
		INSERT INTO alerts VALUES
			('phone 1', 'k', 'a', 1, '06:00', 'America/Chicago', now()),
			('phone 2', 'k', 'a', 1, '06:00', 'America/Chicago', now()),
			('phone 3', 'k', 'a', 2, '06:00', 'America/Chicago', now())`)
	require.NoError(t, err)

	client := &fakeForecaster{}
	require.NoError(t, sendDue(t.Context(), db, client, &fakeSender{}))
	assert.Equal(t, 2, client.calls)
}

func TestNextNotify(t *testing.T) {
	tests := []struct {
		name string
		zone string
		now  string // in UTC
		at   string
		want string // in the person's time zone
	}{
		{"later today", "America/Chicago", "2026-12-29T21:00:00Z", "20:00", "2026-12-29T20:00:00-06:00"},
		{"already passed", "America/Chicago", "2026-12-29T21:00:00Z", "06:30", "2026-12-30T06:30:00-06:00"},
		{"right now", "America/Chicago", "2026-12-29T12:00:00Z", "06:00", "2026-12-30T06:00:00-06:00"},
		{"sent 10 minutes late", "America/Chicago", "2026-12-29T12:10:00Z", "06:00", "2026-12-30T06:00:00-06:00"},
		{"last day of the year", "America/Chicago", "2026-12-31T21:00:00Z", "06:00", "2027-01-01T06:00:00-06:00"},
		{"already tomorrow there", "Asia/Tokyo", "2026-12-29T16:00:00Z", "06:00", "2026-12-30T06:00:00+09:00"},
		{"clocks go forward", "America/Chicago", "2027-03-13T12:00:00Z", "06:00", "2027-03-14T06:00:00-05:00"},
		{"clocks go back", "America/Chicago", "2027-11-06T11:00:00Z", "06:00", "2027-11-07T06:00:00-06:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tt.now)
			require.NoError(t, err)

			got, err := NextNotify(now, tt.at, tt.zone)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Format(time.RFC3339))
		})
	}
}

func TestNextNotifyErrors(t *testing.T) {
	const (
		badTime = "notify_at must be a time such as 20:00"
		badZone = "timezone must be a name such as America/Chicago"
	)
	tests := []struct {
		name     string
		notifyAt string
		timezone string
		wantErr  string
	}{
		{"no time", "", "America/Chicago", badTime},
		{"not a time", "25:00", "America/Chicago", badTime},
		{"no time zone", "20:00", "", badZone},
		{"the server's time zone", "20:00", "Local", badZone},
		{"unknown time zone", "20:00", "America/Nowhere", badZone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NextNotify(time.Now(), tt.notifyAt, tt.timezone)
			assert.EqualError(t, err, tt.wantErr)
		})
	}
}
