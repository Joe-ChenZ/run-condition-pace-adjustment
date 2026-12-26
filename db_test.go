package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
	require.NoError(t, createTables(t.Context(), pool))
	return pool
}

// func addFakeLocations()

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
		first  []hourlyForecast
		second []hourlyForecast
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
	badUnit := testHours(75, 76)
	badUnit[1].TempUnit = "C"

	tests := []struct {
		name    string
		cityID  int
		hours   []hourlyForecast
		wantErr string
	}{
		{"bad unit in the second hour", 1, badUnit, "conditions at"},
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

func TestUpdateForecasts(t *testing.T) {
	db := testDB(t)

	// add fake locations
	_, err := db.Exec(t.Context(),
		`INSERT INTO cities (name, lat, lon, timezone) VALUES ($1, $2, $3, $4)`,
		"fake", 30, -30, "UTC")
	require.NoError(t, err)

	err = updateForecasts(t.Context(), db, fakeNWS(t))
	require.NoError(t, err)

	var count int
	err = db.QueryRow(t.Context(), `SELECT count(*) FROM hourly_forecasts`).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 3, count) // houston, austin and fake, one hour each
}

// TestUpdateForecastsOneCityFails breaks Houston and checks that Austin is
// still saved. Houston is the one that fails because it comes first: if the
// loop stopped at the first error, Austin would be missing.
func TestUpdateForecastsOneCityFails(t *testing.T) {
	// %s is the temperature unit
	const hourly = `{"properties": {"periods": [{
		"startTime": "2026-07-01T06:00:00-05:00",
		"temperature": 78,
		"temperatureUnit": "%s",
		"dewpoint": {"unitCode": "wmoUnit:degC", "value": 20}
	}]}}`

	tests := []struct {
		name          string
		houstonStatus int
		houstonBody   string
		wantErr       string
	}{
		{"forecast request fails", 500, ``, "get forecast for houston"},
		{"forecast can't be saved", 200, fmt.Sprintf(hourly, "C"), "houston: conditions at"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			mux := http.NewServeMux()
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)

			// getForecast makes two requests: /points returns a URL, then getForecast
			// requests that URL. Giving Houston its own URL lets us break only Houston.
			mux.HandleFunc("GET /points/{coords}", func(w http.ResponseWriter, r *http.Request) {
				path := "/hourly"
				if r.PathValue("coords") == "29.7600,-95.3700" { // houston in schema.sql
					path = "/houston"
				}
				_, err := fmt.Fprintf(w, `{"properties": {"forecastHourly": "%s%s"}}`, srv.URL, path)
				assert.NoError(t, err)
			})
			// Every other city gets a good forecast.
			mux.HandleFunc("GET /hourly", func(w http.ResponseWriter, r *http.Request) {
				_, err := fmt.Fprintf(w, hourly, "F")
				assert.NoError(t, err)
			})
			// Houston gets whatever this test case says.
			mux.HandleFunc("GET /houston", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.houstonStatus)
				_, err := fmt.Fprint(w, tt.houstonBody)
				assert.NoError(t, err)
			})

			err := updateForecasts(t.Context(), db, &nwsClient{srv.URL, srv.Client()})
			require.ErrorContains(t, err, tt.wantErr)

			var saved []string
			err = db.QueryRow(t.Context(), `
				SELECT array_agg(c.name) FROM hourly_forecasts f
				JOIN cities c ON c.id = f.city_id`).Scan(&saved)
			require.NoError(t, err)
			assert.Equal(t, []string{"austin"}, saved)
		})
	}
}

func TestUpdateForecastsListCitiesFails(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE cities CASCADE`)
	require.NoError(t, err)

	err = updateForecasts(t.Context(), db, fakeNWS(t))
	assert.ErrorContains(t, err, "list cities")
}

func TestLoadForecasts(t *testing.T) {
	db := testDB(t)
	require.NoError(t, saveForecasts(t.Context(), db, 1, testHours(75, 76, 77, 78))) // houston, 5-8 AM
	require.NoError(t, saveForecasts(t.Context(), db, 2, testHours(90, 91, 92, 93))) // austin, same hours

	from := fakeTime.Add(time.Hour) // 6 AM
	to := from.Add(2 * time.Hour)   // 8 AM, not included
	hours, err := loadForecasts(t.Context(), db, 1, from, to)
	require.NoError(t, err)

	require.Len(t, hours, 2) // 6-7, 7-8, two forecasts
	assert.Equal(t, Conditions{TempF: 76, DewPointF: 68}, hours[0].Conditions)
	assert.Equal(t, Conditions{TempF: 77, DewPointF: 68}, hours[1].Conditions)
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

			_, err = loadForecasts(t.Context(), db, 1, fakeTime, fakeTime.Add(time.Hour))
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func addFakeProfile(t *testing.T, db *pgxpool.Pool, cityID int, notifyAt string, pacesSecs []int) (profile, error) {
	t.Helper()

	return createProfile(t.Context(), db, cityID, notifyAt, pacesSecs)

}

func TestCreateProfileErrors(t *testing.T) {
	tests := []struct {
		name     string
		cityID   int
		notifyAt string
		paces    []int
	}{
		{"unknown city", 999, "06:00", []int{500}},
		{"bad time", 1, "25:99", []int{500}},
		{"no paces", 1, "06:00", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := createProfile(t.Context(), testDB(t), tt.cityID, tt.notifyAt, tt.paces)
			assert.ErrorContains(t, err, "create profile")
		})
	}
}

func TestCreateGetProfile(t *testing.T) {
	tests := []struct {
		name     string
		cityID   int
		notifyAt string
		paces    []int
	}{
		{"houston 1 pace", 1, "06:00", []int{500}},
		{"houston 2 paces", 1, "06:00", []int{500, 600}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			p, err := addFakeProfile(t, db, tt.cityID, tt.notifyAt, tt.paces)
			require.NoError(t, err)
			gotP, err := getProfile(t.Context(), db, p.ID)
			require.NoError(t, err)
			assert.Equal(t, p, gotP)

		})
	}

}
func TestGetEmptyProfile(t *testing.T) {
	db := testDB(t)
	_, err := getProfile(t.Context(), db, "dadada")
	require.Error(t, err)
	assert.ErrorIs(t, err, errProfileNotFound)
}

func TestGetProfileError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), "DROP TABLE profiles")
	require.NoError(t, err)

	_, err2 := getProfile(t.Context(), db, "dadada")
	require.Error(t, err2)
	assert.NotErrorIs(t, err, errProfileNotFound)
}
