package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/testdb"
)

// testDB returns a temporary database with two cities: Houston has ID 1 and
// Austin has ID 2.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testdb.New(t)
	require.NoError(t, store.CreateTables(t.Context(), pool))
	_, err := pool.Exec(t.Context(), `
		INSERT INTO cities (name, state, lat, lon, timezone) VALUES
			('Houston', 'TX', 29.76, -95.37, 'America/Chicago'),
			('Austin', 'TX', 30.27, -97.74, 'America/Chicago')`)
	require.NoError(t, err)
	return pool
}

// send makes a request to the routes and returns the response. The weather
// client has no hours; use sendWith to choose one.
func send(t *testing.T, db *pgxpool.Pool, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return sendWith(t, db, fakeForecast{}, method, path, body)
}

func sendWith(
	t *testing.T, db *pgxpool.Pool, client store.Forecaster, method, path, body string,
) *httptest.ResponseRecorder {
	t.Helper()
	return serve(t, Handler(db, client, nil), method, path, body)
}

func serve(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestProfileRequestValidate(t *testing.T) {
	const (
		badCity  = "city_id is missing"
		badCount = "paces_secs needs 1 to 5 paces"
		badPace  = "each pace must be between 3:00 and 30:00 per mile"
	)

	tests := []struct {
		name    string
		cityID  int
		paces   []int
		wantErr string // empty means no error
	}{
		{"one pace", 1, []int{480}, ""},
		{"five paces", 1, []int{480, 490, 500, 510, 520}, ""},
		{"fastest and slowest allowed", 1, []int{180, 1800}, ""},

		{"no city", 0, []int{480}, badCity},
		{"negative city", -1, []int{480}, badCity},

		{"paces missing", 1, nil, badCount},
		{"empty paces", 1, []int{}, badCount},
		{"six paces", 1, []int{480, 490, 500, 510, 520, 530}, badCount},

		{"too fast", 1, []int{179}, badPace},
		{"too slow", 1, []int{1801}, badPace},
		{"negative pace", 1, []int{-480}, badPace},
		{"bad pace after a good one", 1, []int{480, 5}, badPace},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := profileRequest{CityID: tt.cityID, PacesSecs: tt.paces}.validate()
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestParsePaces(t *testing.T) {
	const (
		badCount  = "use 1 to 5 paces, such as 8:00,10:00"
		badFormat = "write each pace as minutes and seconds, such as 8:30"
		badPace   = "each pace must be between 3:00 and 30:00 per mile"
	)
	tests := []struct {
		name    string
		text    string
		want    []int
		wantErr string // empty means no error
	}{
		{"one pace", "8:00", []int{480}, ""},
		{"five paces", "8:00,8:10,8:20,8:30,8:40", []int{480, 490, 500, 510, 520}, ""},
		{"fastest and slowest allowed", "3:00,30:00", []int{180, 1800}, ""},
		{"spaces", "8:00, 10:05", []int{480, 605}, ""},

		{"empty", "", nil, badCount},
		{"six paces", "8:00,8:00,8:00,8:00,8:00,8:00", nil, badCount},

		{"only minutes", "8", nil, badFormat},
		{"one digit for the seconds", "8:5", nil, badFormat},
		{"too many seconds", "8:60", nil, badFormat},
		{"negative", "-8:00", nil, badFormat},
		{"comma at the end", "8:00,", nil, badFormat},

		{"too fast", "2:59", nil, badPace},
		{"too slow", "30:01", nil, badPace},
		{"bad pace after a good one", "8:00,0:05", nil, badPace},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parsePaces(tt.text)
			assert.Equal(t, tt.want, got)
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestPage(t *testing.T) {
	t.Setenv("WEB_DIR", "") // use the built-in files, whatever .env says
	tests := []struct {
		path        string
		wantStatus  int
		wantContent string
	}{
		{"/", http.StatusOK, "text/html"},
		{"/app.js", http.StatusOK, "text/javascript"},
		{"/style.css", http.StatusOK, "text/css"},
		{"/sw.js", http.StatusOK, "text/javascript"},
		{"/manifest.json", http.StatusOK, "application/json"},
		{"/icon-192.png", http.StatusOK, "image/png"},
		{"/nope", http.StatusNotFound, "text/plain"},
	}
	db := testDB(t)
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := send(t, db, "GET", tt.path, "")
			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Contains(t, rec.Header().Get("Content-Type"), tt.wantContent)
		})
	}
}

func TestSearchCities(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"match", "/cities?q=aus", http.StatusOK, `[{"name":"Austin","state":"TX"}]`},
		{
			"with the state",
			"/cities?q=Austin,%20TX",
			http.StatusOK,
			`[{"name":"Austin","state":"TX"}]`,
		},
		{"no match", "/cities?q=zzz", http.StatusOK, `[]`},
		{"missing", "/cities", http.StatusBadRequest, "q is missing"},
		{"only spaces", "/cities?q=%20", http.StatusBadRequest, "q is missing"},
	}
	db := testDB(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(t, db, "GET", tt.path, "")
			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, strings.TrimSpace(rec.Body.String()))
		})
	}
}

func TestSearchCitiesDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE cities CASCADE`)
	require.NoError(t, err)

	rec := send(t, db, "GET", "/cities?q=aus", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "cities") // no database details for the user
}

func TestCreateProfile(t *testing.T) {
	db := testDB(t)
	rec := send(t, db, "POST", "/profiles", `{"city_id": 1, "paces_secs": [480, 540]}`)
	require.Equal(t, http.StatusCreated, rec.Code)

	var resp struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))

	p, err := store.GetProfile(t.Context(), db, resp.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, p.CityID)
	assert.Equal(t, []int{480, 540}, p.PacesSecs)
}

func TestCreateProfileErrors(t *testing.T) {
	tests := []struct {
		name         string
		payload      string
		httpExpected int
	}{
		{"bad json", `{"city_id": 1, "paces_secs": [480, 540}`, http.StatusBadRequest},
		{
			"input validation error",
			`{"city_id": 1, "paces_secs": [100, 540]}`,
			http.StatusBadRequest,
		},
		{"unknown city", `{"city_id": 1333, "paces_secs": [480, 540]}`, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(t, testDB(t), "POST", "/profiles", tt.payload)
			assert.Equal(t, tt.httpExpected, rec.Code)
		})
	}
}

func TestCreateProfileDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE profiles CASCADE`)
	require.NoError(t, err)

	rec := send(t, db, "POST", "/profiles", `{"city_id": 1, "paces_secs": [480]}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "profiles") // no database details for the user
}

// fakeForecast returns the same hours for every city.
type fakeForecast []pace.ForecastHour

func (f fakeForecast) GetForecast(context.Context, float64, float64) ([]pace.ForecastHour, error) {
	return f, nil
}

// failingForecast is a weather client that is down.
type failingForecast struct{}

func (failingForecast) GetForecast(context.Context, float64, float64) ([]pace.ForecastHour, error) {
	return nil, errors.New("status 500")
}

// TestPickCity checks that paces are ready right after a profile picks a city,
// and that the profile is saved even if the weather client is down.
func TestPickCity(t *testing.T) {
	now := time.Now().Truncate(time.Hour)
	working := fakeForecast{{Start: now, Conditions: pace.Conditions{TempF: 78, DewPointF: 67}}}

	tests := []struct {
		name       string
		client     store.Forecaster
		wantBlocks int
	}{
		{"client works", working, 1},
		{"client is down", failingForecast{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			var got profileResponse
			get := func(id string) {
				rec := send(t, db, "GET", "/profiles/"+id, "")
				require.Equal(t, http.StatusOK, rec.Code)
				got = profileResponse{}
				require.NoError(t, json.NewDecoder(rec.Body).Decode(&got))
				require.Len(t, got.Adjustments, 1)
			}

			rec := sendWith(
				t,
				db,
				tt.client,
				"POST",
				"/profiles",
				`{"city_id": 1, "paces_secs": [480]}`,
			)
			require.Equal(t, http.StatusCreated, rec.Code)
			var created struct {
				ID string `json:"id"`
			}
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&created))
			get(created.ID)
			assert.Equal(t, "Houston, TX", got.City)
			assert.Len(t, got.Adjustments[0].Blocks, tt.wantBlocks)

			rec = sendWith(
				t,
				db,
				tt.client,
				"PUT",
				"/profiles/"+created.ID,
				`{"city_id": 2, "paces_secs": [480]}`,
			)
			require.Equal(t, http.StatusOK, rec.Code)
			get(created.ID)
			assert.Equal(t, "Austin, TX", got.City)
			assert.Len(t, got.Adjustments[0].Blocks, tt.wantBlocks)
		})
	}
}

func TestGetProfile(t *testing.T) {
	db := testDB(t)
	p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{480, 600})
	require.NoError(t, err)

	now := time.Now().Truncate(time.Hour)
	houston, err := store.GetCity(t.Context(), db, 1)
	require.NoError(t, err)
	require.NoError(t, store.EnsureForecast(t.Context(), db, fakeForecast{
		{
			Start:      now.Add(-time.Hour),
			Conditions: pace.Conditions{TempF: 50, DewPointF: 40},
		}, // over, left out
		{Start: now, Conditions: pace.Conditions{TempF: 78, DewPointF: 67}},
		{Start: now.Add(time.Hour), Conditions: pace.Conditions{TempF: 78, DewPointF: 67}},
		{Start: now.Add(2 * time.Hour), Conditions: pace.Conditions{TempF: 105, DewPointF: 80}},
		{
			Start:      now.Add(24 * time.Hour),
			Conditions: pace.Conditions{TempF: 50, DewPointF: 40},
		}, // too far ahead
	}, houston))

	rec := send(t, db, "GET", "/profiles/"+p.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)

	var resp profileResponse
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, p.ID, resp.ID)
	assert.Equal(t, "Houston, TX", resp.City)
	require.NotNil(t, resp.ForecastAt)
	assert.Equal(t, []int{480, 600}, resp.PacesSecs)

	require.Len(t, resp.Adjustments, 2)
	assert.Equal(t, 480, resp.Adjustments[0].TargetSecs)
	assert.Equal(t, 600, resp.Adjustments[1].TargetSecs)
	blocks := resp.Adjustments[0].Blocks
	require.Len(t, blocks, 2)
	assert.WithinDuration(t, now, blocks[0].Start, 0)
	chicago, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	assert.Equal(
		t,
		now.In(chicago).Format(time.RFC3339),
		blocks[0].Start.Format(time.RFC3339),
	) // in Houston's time
	assert.WithinDuration(t, now.Add(time.Hour), blocks[0].End, 0)
	assert.Equal(t, 494, blocks[0].FastSecs) // 3% slower
	assert.Equal(t, 502, blocks[0].SlowSecs) // 4.5% slower
	assert.True(t, blocks[0].Warm)
	assert.True(t, blocks[1].TooHot)
}

func TestGetProfileNoForecast(t *testing.T) {
	db := testDB(t)
	p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{480})
	require.NoError(t, err)

	rec := send(t, db, "GET", "/profiles/"+p.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"blocks":[]`)
	assert.Contains(t, rec.Body.String(), `"forecast_at":null`)
}

func TestGetProfileForecastError(t *testing.T) {
	db := testDB(t)
	p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{480})
	require.NoError(t, err)
	_, err = db.Exec(t.Context(), `DROP TABLE hourly_forecasts`)
	require.NoError(t, err)

	rec := send(t, db, "GET", "/profiles/"+p.ID, "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "forecast") // no database details for the user
}

func TestGetProfileNotFound(t *testing.T) {
	rec := send(t, testDB(t), "GET", "/profiles/nope", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestGetProfileDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE profiles CASCADE`)
	require.NoError(t, err)

	rec := send(t, db, "GET", "/profiles/nope", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "profiles") // no database details for the user
}

func TestDeleteProfile(t *testing.T) {
	db := testDB(t)
	p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{300, 400})
	require.NoError(t, err)

	rec := send(t, db, "DELETE", "/profiles/"+p.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)

	p, err2 := store.GetProfile(t.Context(), db, p.ID)
	require.ErrorIs(t, err2, store.ErrProfileNotFound)
}

func TestDeleteProfileNotFound(t *testing.T) {
	rec := send(t, testDB(t), "DELETE", "/profiles/nope", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestDeleteProfileDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE profiles CASCADE`)
	require.NoError(t, err)

	rec := send(t, db, "DELETE", "/profiles/nope", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "profiles") // no database details for the user
}

func TestUpdateProfile(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantCity  int
		wantPaces []int
	}{
		{"only the city", `{"city_id": 2, "paces_secs": [300, 400]}`, 2, []int{300, 400}},
		{"only the paces", `{"city_id": 1, "paces_secs": [500]}`, 1, []int{500}},
		{"both", `{"city_id": 2, "paces_secs": [500]}`, 2, []int{500}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{300, 400})
			require.NoError(t, err)

			rec := send(t, db, "PUT", "/profiles/"+p.ID, tt.body)
			require.Equal(t, http.StatusOK, rec.Code)

			got, err := store.GetProfile(t.Context(), db, p.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantCity, got.CityID)
			assert.Equal(t, tt.wantPaces, got.PacesSecs)
		})
	}
}

func TestUpdateProfileErrors(t *testing.T) {
	db := testDB(t)
	p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{300, 400})
	require.NoError(t, err)

	tests := []struct {
		name       string
		id         string
		body       string
		wantStatus int
	}{
		{"bad json", p.ID, `{`, http.StatusBadRequest},
		{"city missing", p.ID, `{"paces_secs": [500]}`, http.StatusBadRequest},
		{"paces missing", p.ID, `{"city_id": 2}`, http.StatusBadRequest},
		{"unknown city", p.ID, `{"city_id": 1333, "paces_secs": [500]}`, http.StatusBadRequest},
		{"unknown profile", "nope", `{"city_id": 2, "paces_secs": [500]}`, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(t, db, "PUT", "/profiles/"+tt.id, tt.body)
			assert.Equal(t, tt.wantStatus, rec.Code)

			got, err := store.GetProfile(t.Context(), db, p.ID)
			require.NoError(t, err)
			assert.Equal(t, p, got) // nothing changed
		})
	}
}

func TestUpdateProfileDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE profiles CASCADE`)
	require.NoError(t, err)

	rec := send(t, db, "PUT", "/profiles/nope", `{"city_id": 1, "paces_secs": [480]}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "profiles") // no database details for the user
}

func TestUpdateNotificationTime(t *testing.T) {
	good := `{"notify_at": "20:30", "timezone": "Asia/Tokyo"}`
	tests := []struct {
		name       string
		id         string // empty means the profile in the database
		body       string
		wantStatus int
	}{
		{"works", "", good, http.StatusOK},
		{"bad json", "", `{`, http.StatusBadRequest},
		{"bad time", "", `{"notify_at": "8 PM", "timezone": "Asia/Tokyo"}`, http.StatusBadRequest},
		{"unknown timezone", "", `{"notify_at": "20:30", "timezone": "Mars/Base"}`, http.StatusBadRequest},
		{"timezone missing", "", `{"notify_at": "20:30"}`, http.StatusBadRequest},
		{"server's timezone", "", `{"notify_at": "20:30", "timezone": "Local"}`, http.StatusBadRequest},
		{"unknown profile", "nope", good, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{480})
			require.NoError(t, err)

			rec := send(t, db, "PUT", "/profiles/"+cmp.Or(tt.id, p.ID)+"/notify", tt.body)
			require.Equal(t, tt.wantStatus, rec.Code)

			want := p // the city and paces stay the same
			if tt.wantStatus == http.StatusOK {
				want.NotifyAt = "20:30"
				want.Timezone = "Asia/Tokyo"
			}
			got, err := store.GetProfile(t.Context(), db, p.ID)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUpdateNotificationTimeDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE profiles CASCADE`)
	require.NoError(t, err)

	rec := send(t, db, "PUT", "/profiles/nope/notify", `{"notify_at": "20:30", "timezone": "Asia/Tokyo"}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

// getPaces asks for paces that should work.
func getPaces(t *testing.T, db *pgxpool.Pool, client store.Forecaster, path string) pacesResponse {
	t.Helper()
	rec := sendWith(t, db, client, "GET", path, "")
	require.Equal(t, http.StatusOK, rec.Code)
	var resp pacesResponse
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	return resp
}

func TestGetPaces(t *testing.T) {
	now := time.Now().Truncate(time.Hour)
	hour := func(fromNow int, temp, dewPoint float64) pace.ForecastHour {
		start := now.Add(time.Duration(fromNow) * time.Hour)
		return pace.ForecastHour{Start: start, Conditions: pace.Conditions{TempF: temp, DewPointF: dewPoint}}
	}
	client := fakeForecast{
		hour(-1, 50, 40), // over, left out
		hour(0, 78, 67),
		hour(1, 78, 67),
		hour(2, 105, 80),
		hour(24, 50, 40), // too far ahead
	}

	resp := getPaces(t, testDB(t), client, "/paces?city=houston,tx&paces=8:00,10:00")
	assert.Equal(t, "Houston, TX", resp.City) // as it's written in the list
	require.NotNil(t, resp.ForecastAt)

	require.Len(t, resp.Adjustments, 2)
	assert.Equal(t, 480, resp.Adjustments[0].TargetSecs)
	assert.Equal(t, 600, resp.Adjustments[1].TargetSecs)
	blocks := resp.Adjustments[0].Blocks
	require.Len(t, blocks, 2)
	houston, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	// In Houston's time.
	assert.Equal(t, now.In(houston).Format(time.RFC3339), blocks[0].Start.Format(time.RFC3339))
	assert.WithinDuration(t, now.Add(time.Hour), blocks[0].End, 0)
	assert.Equal(t, 494, blocks[0].FastSecs) // 3% slower
	assert.Equal(t, 502, blocks[0].SlowSecs) // 4.5% slower
	assert.True(t, blocks[0].Warm)
	assert.True(t, blocks[1].TooHot)
}

// TestGetPacesWeatherDown checks that an old forecast is still shown if there's
// no way to get a new one.
func TestGetPacesWeatherDown(t *testing.T) {
	const path = "/paces?city=Houston,TX&paces=8:00"
	db := testDB(t)

	resp := getPaces(t, db, failingForecast{}, path)
	assert.Nil(t, resp.ForecastAt)
	assert.Equal(t, []paceBlock{}, resp.Adjustments[0].Blocks) // [] and not null

	now := time.Now().Truncate(time.Hour)
	getPaces(t, db, fakeForecast{{Start: now, Conditions: pace.Conditions{TempF: 78, DewPointF: 67}}}, path)
	_, err := db.Exec(t.Context(), `UPDATE cities SET forecast_at = now() - interval '3 hours'`)
	require.NoError(t, err)

	resp = getPaces(t, db, failingForecast{}, path)
	assert.Len(t, resp.Adjustments[0].Blocks, 1)
	require.NotNil(t, resp.ForecastAt)
	assert.WithinDuration(t, time.Now().Add(-3*time.Hour), *resp.ForecastAt, time.Minute)
}

func TestGetPacesErrors(t *testing.T) {
	const good = "/paces?city=Houston,TX&paces=8:00"
	tests := []struct {
		name       string
		path       string
		breakDB    string
		wantStatus int
		wantBody   string
	}{
		{
			"bad pace", "/paces?city=Houston,TX&paces=8", ``,
			http.StatusBadRequest, "write each pace as minutes and seconds, such as 8:30",
		},
		{"no city", "/paces?paces=8:00", ``, http.StatusBadRequest, "unknown city"},
		{"unknown city", "/paces?city=Nowhere,TX&paces=8:00", ``, http.StatusBadRequest, "unknown city"},
		{
			"can't read cities",
			good,
			`DROP TABLE cities CASCADE`,
			http.StatusInternalServerError,
			"something went wrong",
		},
		{
			"can't read forecasts",
			good,
			`DROP TABLE hourly_forecasts`,
			http.StatusInternalServerError,
			"something went wrong",
		},
		{
			"bad time zone", good, `UPDATE cities SET timezone = 'Mars'`,
			http.StatusInternalServerError, "something went wrong",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			_, err := db.Exec(t.Context(), tt.breakDB)
			require.NoError(t, err)

			rec := send(t, db, "GET", tt.path, "")
			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, strings.TrimSpace(rec.Body.String()))
		})
	}
}
