package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// fakeForecaster returns one good hour for every city, except that Houston
// gets houstonErr if it's set.
type fakeForecaster struct {
	houstonErr error
}

func (f fakeForecaster) GetForecast(
	_ context.Context,
	lat, _ float64,
) ([]pace.ForecastHour, error) {
	if lat == 29.76 && f.houstonErr != nil { // Houston in testDB
		return nil, f.houstonErr
	}
	return testHours(78), nil
}

// updatedCities returns the names of the cities with a saved forecast.
func updatedCities(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	rows, err := db.Query(t.Context(), `
		SELECT c.name FROM hourly_forecasts f JOIN cities c ON c.id = f.city_id ORDER BY c.id`)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

func TestEnsureForecast(t *testing.T) {
	ago := func(d time.Duration) *time.Time {
		at := time.Now().Add(-d)
		return &at
	}
	tests := []struct {
		name       string
		forecastAt *time.Time
		wantFetch  bool
	}{
		{"never fetched", nil, true},
		{"old", ago(2 * time.Hour), true},
		{"new enough", ago(50 * time.Minute), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			houston, err := GetCity(t.Context(), db, 1)
			require.NoError(t, err)
			houston.ForecastAt = tt.forecastAt

			require.NoError(t, EnsureForecast(t.Context(), db, fakeForecaster{}, houston))
			assert.Equal(t, tt.wantFetch, len(updatedCities(t, db)) == 1)

			if tt.wantFetch { // and then it's new
				houston, err = GetCity(t.Context(), db, 1)
				require.NoError(t, err)
				require.NotNil(t, houston.ForecastAt)
				assert.WithinDuration(t, time.Now(), *houston.ForecastAt, time.Minute)
			}
		})
	}
}

func TestEnsureForecastError(t *testing.T) {
	tests := []struct {
		name       string
		houstonErr error
		breakDB    string
		wantErr    string
	}{
		{"request fails", errors.New("status 500"), ``, "get forecast for Houston, TX: status 500"},
		{"can't be saved", nil, `DROP TABLE hourly_forecasts`, "Houston, TX: save forecasts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			houston, err := GetCity(t.Context(), db, 1)
			require.NoError(t, err)
			_, err = db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)

			err = EnsureForecast(t.Context(), db, fakeForecaster{houstonErr: tt.houstonErr}, houston)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}
