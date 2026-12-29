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

func TestCreateProfileUnknownCity(t *testing.T) {
	_, err := CreateProfile(t.Context(), testDB(t), 999, "06:00", []int{500})
	assert.ErrorIs(t, err, ErrUnknownCity)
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
	_, err := db.Exec(t.Context(), "DROP TABLE profiles CASCADE")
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
	_, err := db.Exec(t.Context(), "DROP TABLE profiles CASCADE")
	require.NoError(t, err)

	err = DeleteProfile(t.Context(), db, "nope")
	assert.ErrorContains(t, err, "delete profile")
}

func TestUpdateProfile(t *testing.T) {
	tests := []struct {
		name   string
		cityID int
		paces  []int
	}{
		{"only the city", 2, []int{500}},
		{"only the paces", 1, []int{300, 400}},
		{"both", 2, []int{200, 300, 400}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			other, err := CreateProfile(t.Context(), db, 1, "07:00", []int{700}) // someone else's
			require.NoError(t, err)
			p, err := CreateProfile(t.Context(), db, 1, "06:00", []int{500})
			require.NoError(t, err)

			require.NoError(t, UpdateProfile(t.Context(), db, p.ID, tt.cityID, tt.paces))

			want := p // the ID, topic and notification time stay the same
			want.CityID = tt.cityID
			want.PacesSecs = tt.paces
			got, err := GetProfile(t.Context(), db, p.ID)
			require.NoError(t, err)
			assert.Equal(t, want, got)

			gotOther, err := GetProfile(t.Context(), db, other.ID)
			require.NoError(t, err)
			assert.Equal(t, other, gotOther) // not touched
		})
	}
}

func TestUpdateProfileErrors(t *testing.T) {
	db := testDB(t)
	p, err := CreateProfile(t.Context(), db, 1, "06:00", []int{500})
	require.NoError(t, err)

	err = UpdateProfile(t.Context(), db, "nope", 2, []int{500})
	assert.ErrorIs(t, err, ErrProfileNotFound)

	err = UpdateProfile(t.Context(), db, p.ID, 333, []int{200})
	assert.ErrorIs(t, err, ErrUnknownCity)

	got, err := GetProfile(t.Context(), db, p.ID)
	require.NoError(t, err)
	assert.Equal(t, p, got) // the failed update changed nothing
}

func TestUpdateProfileDatabaseError(t *testing.T) {
	db := testDB(t)
	_, err := db.Exec(t.Context(), "DROP TABLE profiles CASCADE")
	require.NoError(t, err)

	err = UpdateProfile(t.Context(), db, "nope", 1, []int{500})
	assert.ErrorContains(t, err, "update profile")
}

func TestUpdateNotificationTime(t *testing.T) {
	db := testDB(t)
	other, err := CreateProfile(t.Context(), db, 1, "07:00", []int{700}) // someone else's
	require.NoError(t, err)
	p, err := CreateProfile(t.Context(), db, 1, "06:00", []int{500})
	require.NoError(t, err)

	require.NoError(t, UpdateNotificationTime(t.Context(), db, p.ID, "20:30", "Asia/Tokyo"))

	want := p // the city and paces stay the same
	want.NotifyAt = "20:30"
	want.Timezone = "Asia/Tokyo"
	got, err := GetProfile(t.Context(), db, p.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	gotOther, err := GetProfile(t.Context(), db, other.ID)
	require.NoError(t, err)
	assert.Equal(t, other, gotOther) // not touched
}

func TestUpdateNotificationTimeErrors(t *testing.T) {
	db := testDB(t)
	err := UpdateNotificationTime(t.Context(), db, "nope", "20:30", "Asia/Tokyo")
	assert.ErrorIs(t, err, ErrProfileNotFound)

	_, err = db.Exec(t.Context(), "DROP TABLE profiles CASCADE")
	require.NoError(t, err)
	err = UpdateNotificationTime(t.Context(), db, "nope", "20:30", "Asia/Tokyo")
	assert.ErrorContains(t, err, "update notification time")
}
