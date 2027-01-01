package store

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/testdb"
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

// testDB returns a temporary database with two cities: Houston has ID 1 and
// Austin has ID 2.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testdb.New(t)
	require.NoError(t, CreateTables(t.Context(), pool))
	_, err := pool.Exec(t.Context(), `
		INSERT INTO cities (name, state, lat, lon, timezone) VALUES
			('Houston', 'TX', 29.76, -95.37, 'America/Chicago'),
			('Austin', 'TX', 30.27, -97.74, 'America/Chicago')`)
	require.NoError(t, err)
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
		{
			"keeps hours not in the new forecast",
			testHours(75, 76),
			testHours(80),
			[]float64{80, 76},
		},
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
	require.NoError(
		t,
		saveForecasts(t.Context(), db, 1, testHours(75, 76, 77, 78)),
	) // houston, 5-8 AM
	require.NoError(
		t,
		saveForecasts(t.Context(), db, 2, testHours(90, 91, 92, 93)),
	) // austin, same hours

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
		{
			"row doesn't fit the struct",
			`ALTER TABLE hourly_forecasts ALTER COLUMN temp_f TYPE TEXT`,
			"read forecasts",
		},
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

func TestGetCity(t *testing.T) {
	db := testDB(t)

	got, err := GetCity(t.Context(), db, 2)
	require.NoError(t, err)
	want := City{
		ID:       2,
		Name:     "Austin",
		State:    "TX",
		Lat:      30.27,
		Lon:      -97.74,
		Timezone: "America/Chicago",
	}
	assert.Equal(t, want, got)

	_, err = GetCity(t.Context(), db, 999)
	assert.ErrorContains(t, err, "get city 999")
}

func TestFindCity(t *testing.T) {
	tests := []struct {
		text string
		want string // empty means unknown
	}{
		{"Austin, TX", "Austin, TX"},
		{"austin,tx", "Austin, TX"}, // as in a link
		{"Austin", ""},
		{"Austin, MN", ""},
		{"Aus, TX", ""},
		{"", ""},
	}
	db := testDB(t)
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			got, err := FindCity(t.Context(), db, tt.text)
			if tt.want == "" {
				assert.ErrorIs(t, err, ErrUnknownCity)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.String())
		})
	}

	_, err := db.Exec(t.Context(), `DROP TABLE cities CASCADE`)
	require.NoError(t, err)
	_, err = FindCity(t.Context(), db, "Austin, TX")
	assert.ErrorContains(t, err, "find city")
}

func TestAddCities(t *testing.T) {
	db := testDB(t) // already has Houston and Austin
	count := func() (n int) {
		require.NoError(t, db.QueryRow(t.Context(), `SELECT count(*) FROM cities`).Scan(&n))
		return n
	}

	require.NoError(t, AddCities(t.Context(), db))
	added := count()
	assert.Greater(t, added, 30000)

	// Every start runs it again, so it must not add anything twice.
	require.NoError(t, AddCities(t.Context(), db))
	assert.Equal(t, added, count())

	// Databases from before the population was added get it too.
	_, err := db.Exec(t.Context(), `UPDATE cities SET population = 0`)
	require.NoError(t, err)
	require.NoError(t, AddCities(t.Context(), db))
	var unknown int
	require.NoError(t, db.QueryRow(t.Context(),
		`SELECT count(*) FROM cities WHERE name = 'Bangkok' AND population = 0`).Scan(&unknown))
	assert.Zero(t, unknown)

	// Check one city, in case the columns are mixed up.
	var c City
	err = db.QueryRow(t.Context(), `
		SELECT name, state, lat, lon, timezone FROM cities WHERE name = 'Austin' AND state = 'MN'`).
		Scan(&c.Name, &c.State, &c.Lat, &c.Lon, &c.Timezone)
	require.NoError(t, err)
	assert.Equal(
		t,
		City{Name: "Austin", State: "MN", Lat: 43.6666, Lon: -92.9746, Timezone: "America/Chicago"},
		c,
	)

	// Go must know every time zone, or the page can't show the paces.
	rows, err := db.Query(t.Context(), `SELECT DISTINCT timezone FROM cities`)
	require.NoError(t, err)
	zones, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	for _, zone := range zones {
		_, err := time.LoadLocation(zone)
		assert.NoError(t, err)
	}
}

func TestSameCityNameInTwoStates(t *testing.T) {
	db := testDB(t) // already has Austin, TX
	insert := `INSERT INTO cities (name, state, lat, lon, timezone) VALUES ('Austin', $1, 43.67, -92.97, 'America/Chicago')`

	_, err := db.Exec(t.Context(), insert, "MN")
	assert.NoError(t, err)
	_, err = db.Exec(t.Context(), insert, "TX")
	assert.Error(t, err)
}

func TestSearchCities(t *testing.T) {
	db := testDB(t)
	require.NoError(t, AddCities(t.Context(), db))

	tests := []struct {
		text string
		want []string
	}{
		{"AUSTIN", []string{"Austin, TX", "Austintown, OH", "Austin, MN"}}, // the biggest first
		{"austin tx", []string{"Austin, TX"}},
		{"Austin, TX", []string{"Austin, TX"}},
		{
			"houston",
			[]string{"Houston, TX", "South Houston, TX"},
		}, // starts with it, then contains it
		{"st paul", []string{"Saint Paul, MN", "South Saint Paul, MN", "West Saint Paul, MN"}},
		{"saint louis, mo", []string{"St. Louis, MO"}},
		{"bangkok", []string{"Bangkok, Thailand", "Bangkok Noi, Thailand", "Bangkok Yai, Thailand"}},
		{"sao paulo, brazil", []string{"São Paulo, Brazil"}},
		{"Düsseldorf", []string{"Düsseldorf, Germany"}},
		{"giessen", []string{"Gießen, Germany"}},
		{"ma'anshan", []string{"Ma’anshan, China"}},
		{"Đà Nẵng", []string{"Da Nang, Vietnam"}},
		{"canon city", []string{"Cañon City, CO"}},
		{"%", []string{}}, // not a wildcard
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			cities, err := SearchCities(t.Context(), db, tt.text)
			require.NoError(t, err)
			got := []string{}
			for _, c := range cities {
				got = append(got, c.String())
			}
			assert.Equal(t, tt.want, got)
		})
	}

	many, err := SearchCities(t.Context(), db, "a")
	require.NoError(t, err)
	assert.Len(t, many, 10)
}
