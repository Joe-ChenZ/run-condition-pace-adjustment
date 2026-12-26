package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
			_, err := CreateProfile(t.Context(), db, 2, "18:30", []int{700}) // someone else's
			require.NoError(t, err)
			p, err := CreateProfile(t.Context(), db, tt.cityID, tt.notifyAt, tt.paces)
			require.NoError(t, err)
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

func TestDeleteProfile(t *testing.T) {
	db := testDB(t)
	other, err := CreateProfile(t.Context(), db, 2, "18:30", []int{700}) // someone else's
	require.NoError(t, err)
	p, err := CreateProfile(t.Context(), db, 1, "06:00", []int{500})
	require.NoError(t, err)

	require.NoError(t, DeleteProfile(t.Context(), db, p.ID))

	_, err = GetProfile(t.Context(), db, p.ID)
	assert.ErrorIs(t, err, ErrProfileNotFound)
	_, err = GetProfile(t.Context(), db, other.ID)
	assert.NoError(t, err) // still there
}

func TestDeleteProfileNotFound(t *testing.T) {
	err := DeleteProfile(t.Context(), testDB(t), "nope")
	assert.ErrorIs(t, err, ErrProfileNotFound)
}

func TestDeleteProfileError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), "DROP TABLE profiles")
	require.NoError(t, err)

	err = DeleteProfile(t.Context(), db, "nope")
	assert.ErrorContains(t, err, "delete profile")
}

func TestUpdateProfile(t *testing.T) {
	db := testDB(t)
	p, err := CreateProfile(t.Context(), db, 1, "06:00", []int{500})
	require.NoError(t, err)

	// update just the cityID
	err = UpdateProfile(t.Context(), db, p.ID, 2, []int{500})
	require.NoError(t, err)

	// update just the paces
	err = UpdateProfile(t.Context(), db, p.ID, 2, []int{300})
	require.NoError(t, err)

	// update to no paces
	err = UpdateProfile(t.Context(), db, p.ID, 2, []int{})
	require.NoError(t, err)

	// update both cityID and paces
	err = UpdateProfile(t.Context(), db, p.ID, 1, []int{200, 300, 400})
	require.NoError(t, err)

	// update a bad id
	err = UpdateProfile(t.Context(), db, "what the man", 2, []int{500})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrProfileNotFound)

	// bad input to trigger other errors
	err = UpdateProfile(t.Context(), db, p.ID, 333, []int{200})
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrProfileNotFound)
}
