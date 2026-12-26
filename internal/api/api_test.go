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
	body := `{"city_id": 1, "paces_secs": [480, 540]}`
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/profiles", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux := Handler(db)
	mux.ServeHTTP(rec, req)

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
