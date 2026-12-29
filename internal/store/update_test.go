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

// addProfiles adds one profile in each city, because only cities with a
// profile get a forecast.
func addProfiles(t *testing.T, db *pgxpool.Pool, cityIDs ...int) {
	t.Helper()
	for _, id := range cityIDs {
		_, err := CreateProfile(t.Context(), db, id, "06:00", []int{480})
		require.NoError(t, err)
	}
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

func TestUpdateForecasts(t *testing.T) {
	tests := []struct {
		name     string
		profiles []int // the city of each profile
		want     []string
	}{
		{"no profiles", nil, []string{}},
		{"skips a city without a profile", []int{2}, []string{"Austin"}},
		{"two profiles in one city", []int{1, 1}, []string{"Houston"}},
		{"every city has a profile", []int{1, 2}, []string{"Houston", "Austin"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			addProfiles(t, db, tt.profiles...)
			require.NoError(t, UpdateForecasts(t.Context(), db, fakeForecaster{}))
			assert.Equal(t, tt.want, updatedCities(t, db))
		})
	}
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
		{
			"forecast request fails",
			errors.New("status 500"),
			``,
			"get forecast for Houston, TX: status 500",
		},
		{
			"forecast can't be saved",
			nil,
			`ALTER TABLE hourly_forecasts ADD CHECK (city_id <> 1)`,
			"Houston, TX: save forecasts",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			addProfiles(t, db, 1, 2)
			_, err := db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)

			err = UpdateForecasts(t.Context(), db, fakeForecaster{houstonErr: tt.houstonErr})
			require.ErrorContains(t, err, tt.wantErr)

			assert.Equal(t, []string{"Austin"}, updatedCities(t, db))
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
		{"new enough", ago(time.Hour), false},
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
	db := testDB(t)
	houston, err := GetCity(t.Context(), db, 1)
	require.NoError(t, err)
	err = EnsureForecast(t.Context(), db, fakeForecaster{houstonErr: errors.New("status 500")}, houston)
	assert.ErrorContains(t, err, "get forecast for Houston, TX: status 500")
}
