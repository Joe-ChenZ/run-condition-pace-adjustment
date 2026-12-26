package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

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
