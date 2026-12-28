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

// hoursFromNow makes n forecast hours, starting with the current one.
func hoursFromNow(n int) []pace.ForecastHour {
	now := time.Now().Truncate(time.Hour)
	var hours []pace.ForecastHour
	for i := range n {
		cond := pace.Conditions{TempF: 60, DewPointF: 50}
		hours = append(
			hours,
			pace.ForecastHour{Start: now.Add(time.Duration(i) * time.Hour), Conditions: cond},
		)
	}
	return hours
}

func TestEnsureForecast(t *testing.T) {
	tests := []struct {
		name      string
		saved     []pace.ForecastHour // already there for Houston
		wantFetch bool
	}{
		{"no forecast", nil, true},
		{"only part of the next 24 hours", hoursFromNow(23), true},
		{"all of the next 24 hours", hoursFromNow(24), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			require.NoError(
				t,
				saveForecasts(t.Context(), db, 2, hoursFromNow(24)),
			) // Austin's doesn't count
			require.NoError(t, saveForecasts(t.Context(), db, 1, tt.saved))

			require.NoError(t, EnsureForecast(t.Context(), db, fakeForecaster{}, 1))

			// fakeForecaster's only hour is at fakeTime, so it's there if there was a fetch.
			fetched, err := LoadForecasts(t.Context(), db, 1, fakeTime, fakeTime.Add(time.Hour))
			require.NoError(t, err)
			assert.Equal(t, tt.wantFetch, len(fetched) == 1)
		})
	}
}

func TestEnsureForecastErrors(t *testing.T) {
	tests := []struct {
		name    string
		cityID  int
		breakDB string
		wantErr string
	}{
		{"forecast request fails", 1, ``, "get forecast for Houston, TX: status 500"},
		{"unknown city", 999, ``, "get city 999"},
		{"database error", 1, `DROP TABLE hourly_forecasts`, "check forecast for city 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			_, err := db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)

			err = EnsureForecast(
				t.Context(),
				db,
				fakeForecaster{houstonErr: errors.New("status 500")},
				tt.cityID,
			)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}
