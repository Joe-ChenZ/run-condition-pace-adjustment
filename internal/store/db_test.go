package store

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// fakeTime is the first hour that testHours returns.
var fakeTime = time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC)

// testHours makes one forecast per temperature, starting at fakeTime (5 AM),
// all with a dew point of 68°F.
func testHours(temps ...float64) []pace.ForecastHour {
	var hours []pace.ForecastHour
	for i, temp := range temps {
		cond := pace.Conditions{TempF: temp, DewPointF: 68}
		h := pace.ForecastHour{Start: fakeTime.Add(time.Duration(i) * time.Hour), Conditions: cond}
		hours = append(hours, h)
	}
	return hours
}

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	name := "test_" + strings.ToLower(rand.Text()) // crypto/rand

	cfg, err := pgxpool.ParseConfig(url)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+name+" CASCADE")
		assert.NoError(t, err)
		pool.Close()
	})

	_, err = pool.Exec(t.Context(), "CREATE SCHEMA "+name)
	require.NoError(t, err)
	require.NoError(t, CreateTables(t.Context(), pool))
	return pool
}

// savedTemps returns every saved temperature, in time order.
func savedTemps(t *testing.T, db *pgxpool.Pool) []float64 {
	t.Helper()
	rows, err := db.Query(t.Context(), `SELECT temp_f FROM hourly_forecasts ORDER BY start_time`)
	require.NoError(t, err)
	temps, err := pgx.CollectRows(rows, pgx.RowTo[float64])
	require.NoError(t, err)
	return temps
}

func TestSaveForecasts(t *testing.T) {
	tests := []struct {
		name   string
		first  []pace.ForecastHour
		second []pace.ForecastHour
		want   []float64
	}{
		{"overwrites the same hour", testHours(75), testHours(80), []float64{80}},
		{"adds a new hour", testHours(75), testHours(75, 76), []float64{75, 76}},
		// 80 overwrites 75, nothing overwrites 76, keep 76 -> (80, 76)
		{"keeps hours not in the new forecast", testHours(75, 76), testHours(80), []float64{80, 76}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			require.NoError(t, saveForecasts(t.Context(), db, 1, tt.first)) // 1 is houston
			require.NoError(t, saveForecasts(t.Context(), db, 1, tt.second))
			assert.Equal(t, tt.want, savedTemps(t, db))
		})
	}
}

func TestSaveForecastsErrors(t *testing.T) {
	tests := []struct {
		name    string
		cityID  int
		hours   []pace.ForecastHour
		wantErr string
	}{
		{"city doesn't exist", 999, testHours(75), "save forecasts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			err := saveForecasts(t.Context(), db, tt.cityID, tt.hours)
			require.ErrorContains(t, err, tt.wantErr)
			assert.Empty(t, savedTemps(t, db))
		})
	}
}

func TestLoadForecasts(t *testing.T) {
	db := testDB(t)
	require.NoError(t, saveForecasts(t.Context(), db, 1, testHours(75, 76, 77, 78))) // houston, 5-8 AM
	require.NoError(t, saveForecasts(t.Context(), db, 2, testHours(90, 91, 92, 93))) // austin, same hours

	from := fakeTime.Add(time.Hour) // 6 AM
	to := from.Add(2 * time.Hour)   // 8 AM, not included
	hours, err := LoadForecasts(t.Context(), db, 1, from, to)
	require.NoError(t, err)

	require.Len(t, hours, 2) // 6-7, 7-8, two forecasts
	assert.Equal(t, pace.Conditions{TempF: 76, DewPointF: 68}, hours[0].Conditions)
	assert.Equal(t, pace.Conditions{TempF: 77, DewPointF: 68}, hours[1].Conditions)
	assert.WithinDuration(t, from, hours[0].Start, 0)
}

func TestLoadForecastsErrors(t *testing.T) {
	tests := []struct {
		name    string
		breakDB string
		wantErr string
	}{
		{"query fails", `DROP TABLE hourly_forecasts`, "load forecast"},
		{"row doesn't fit the struct", `ALTER TABLE hourly_forecasts ALTER COLUMN temp_f TYPE TEXT`, "read forecasts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			require.NoError(t, saveForecasts(t.Context(), db, 1, testHours(75)))
			_, err := db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)

			_, err = LoadForecasts(t.Context(), db, 1, fakeTime, fakeTime.Add(time.Hour))
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}
