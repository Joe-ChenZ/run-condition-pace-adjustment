package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/testdb"
)

// testDB returns a temporary database with the tables from schema.sql.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testdb.New(t)
	require.NoError(t, store.CreateTables(t.Context(), pool))
	return pool
}

// send makes a request to the routes and returns the response.
func send(t *testing.T, db *pgxpool.Pool, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	Handler(db).ServeHTTP(rec, req)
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
		{"input validation error", `{"city_id": 1, "paces_secs": [100, 540]}`, http.StatusBadRequest},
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
	_, err := db.Exec(t.Context(), `DROP TABLE profiles`)
	require.NoError(t, err)

	rec := send(t, db, "POST", "/profiles", `{"city_id": 1, "paces_secs": [480]}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "profiles") // no database details for the user
}

func TestGetProfile(t *testing.T) {
	db := testDB(t)
	p, err := store.CreateProfile(t.Context(), db, 1, "06:00", []int{300, 400})
	require.NoError(t, err)

	rec := send(t, db, "GET", "/profiles/"+p.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)

	var resp profileResponse
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, profileResponse{ID: p.ID, CityID: 1, PacesSecs: []int{300, 400}}, resp)
}

func TestGetProfileNotFound(t *testing.T) {
	rec := send(t, testDB(t), "GET", "/profiles/nope", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestGetProfileDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), `DROP TABLE profiles`)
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
	_, err := db.Exec(t.Context(), `DROP TABLE profiles`)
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
	_, err := db.Exec(t.Context(), `DROP TABLE profiles`)
	require.NoError(t, err)

	rec := send(t, db, "PUT", "/profiles/nope", `{"city_id": 1, "paces_secs": [480]}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "profiles") // no database details for the user
}
