package store

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// fakeForecaster returns one good hour for every city, except that Houston
// gets houstonErr if it's set.
type fakeForecaster struct {
	houstonErr error
}

func (f fakeForecaster) GetForecast(_ context.Context, lat, _ float64) ([]pace.ForecastHour, error) {
	if lat == 29.76 && f.houstonErr != nil { // Houston in testDB
		return nil, f.houstonErr
	}
	return testHours(78), nil
}

func TestUpdateForecasts(t *testing.T) {
	db := testDB(t)

	// add fake locations
	_, err := db.Exec(t.Context(),
		`INSERT INTO cities (name, state, lat, lon, timezone) VALUES ($1, $2, $3, $4, $5)`,
		"fake", "XX", 30, -30, "UTC")
	require.NoError(t, err)

	err = UpdateForecasts(t.Context(), db, fakeForecaster{})
	require.NoError(t, err)
	assert.Equal(t, []float64{78, 78, 78}, savedTemps(t, db)) // Houston, Austin and fake
}

// TestUpdateForecastsOneCityFails breaks Houston and checks that Austin is
// still saved. Houston is the one that fails because it comes first: if the
// loop stopped at the first error, Austin would be missing.
func TestUpdateForecastsOneCityFails(t *testing.T) {
	tests := []struct {
		name       string
		houstonErr error
		breakDB    string
		wantErr    string
	}{
		{"forecast request fails", errors.New("status 500"), ``, "get forecast for Houston, TX: status 500"},
		{"forecast can't be saved", nil, `ALTER TABLE hourly_forecasts ADD CHECK (city_id <> 1)`, "Houston, TX: save forecasts"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			_, err := db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)

			err = UpdateForecasts(t.Context(), db, fakeForecaster{houstonErr: tt.houstonErr})
			require.ErrorContains(t, err, tt.wantErr)

			var saved []string
			err = db.QueryRow(t.Context(), `
				SELECT array_agg(c.name) FROM hourly_forecasts f
				JOIN cities c ON c.id = f.city_id`).Scan(&saved)
			require.NoError(t, err)
			assert.Equal(t, []string{"Austin"}, saved)
		})
	}
}

func TestUpdateForecastsListCitiesFails(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE cities CASCADE`)
	require.NoError(t, err)

	err = UpdateForecasts(t.Context(), db, fakeForecaster{})
	assert.ErrorContains(t, err, "list cities")
}
