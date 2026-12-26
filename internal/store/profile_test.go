package store

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func addFakeProfile(t *testing.T, db *pgxpool.Pool, cityID int, notifyAt string, pacesSecs []int) (Profile, error) {
	t.Helper()

	return CreateProfile(t.Context(), db, cityID, notifyAt, pacesSecs)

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
			_, err := CreateProfile(t.Context(), testDB(t), tt.cityID, tt.notifyAt, tt.paces)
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
			_, err2 := CreateProfile(t.Context(), db, 2, "18:30", []int{700}) // someone else's
			require.NoError(t, err)
			require.NoError(t, err2)
			gotP, err := GetProfile(t.Context(), db, p.ID)
			require.NoError(t, err)
			assert.Equal(t, p, gotP)

		})
	}

}
func TestGetEmptyProfile(t *testing.T) {
	db := testDB(t)
	_, err := GetProfile(t.Context(), db, "dadada")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrProfileNotFound)
}

func TestGetProfileError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), "DROP TABLE profiles")
	require.NoError(t, err)

	_, err2 := GetProfile(t.Context(), db, "dadada")
	require.Error(t, err2)
	assert.NotErrorIs(t, err2, ErrProfileNotFound)
}
