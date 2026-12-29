package alerts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextNotify(t *testing.T) {
	tests := []struct {
		name         string
		zone         string
		now          string // in UTC
		hour, minute int
		want         string // in the person's time zone
	}{
		{"later today", "America/Chicago", "2026-12-29T21:00:00Z", 20, 0, "2026-12-29T20:00:00-06:00"},
		{"already passed", "America/Chicago", "2026-12-29T21:00:00Z", 6, 30, "2026-12-30T06:30:00-06:00"},
		{"right now", "America/Chicago", "2026-12-29T12:00:00Z", 6, 0, "2026-12-30T06:00:00-06:00"},
		{"sent 10 minutes late", "America/Chicago", "2026-12-29T12:10:00Z", 6, 0, "2026-12-30T06:00:00-06:00"},
		{"last day of the year", "America/Chicago", "2026-12-31T21:00:00Z", 6, 0, "2027-01-01T06:00:00-06:00"},
		{"already tomorrow there", "Asia/Tokyo", "2026-12-29T16:00:00Z", 6, 0, "2026-12-30T06:00:00+09:00"},
		{"clocks go forward", "America/Chicago", "2027-03-13T12:00:00Z", 6, 0, "2027-03-14T06:00:00-05:00"},
		{"clocks go back", "America/Chicago", "2027-11-06T11:00:00Z", 6, 0, "2027-11-07T06:00:00-06:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tt.zone)
			require.NoError(t, err)
			now, err := time.Parse(time.RFC3339, tt.now)
			require.NoError(t, err)

			got := nextNotify(now, tt.hour, tt.minute, loc)
			assert.Equal(t, tt.want, got.Format(time.RFC3339))
		})
	}
}
