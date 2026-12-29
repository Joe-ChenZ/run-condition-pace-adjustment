package pace

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdjustPace(t *testing.T) {
	base := Range{Fast: 9 * time.Minute, Slow: 10 * time.Minute}

	tests := []struct {
		name     string
		temp     float64
		dewPoint float64
		wantFast string
		wantSlow string
		wantErr  error
	}{
		{"top of no-adjustment band", 60, 40, "9:00", "10:00", nil},
		{"fraction above 100", 60.4, 40, "9:00", "10:03", nil},
		{"top of 101-110 band", 65, 45, "9:00", "10:03", nil},
		{"middle of 141-150 band", 78, 67, "9:16", "10:27", nil},
		{"top of last band", 100, 80, "9:43", "11:00", nil},
		{"above last band", 100.1, 80, "", "", errTooHot},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := adjustPace(base, Conditions{TempF: tt.temp, DewPointF: tt.dewPoint})
			require.ErrorIs(t, err, tt.wantErr)
			if tt.wantErr != nil {
				return
			}
			assert.Equal(t, tt.wantFast, formatPace(got.Fast))
			assert.Equal(t, tt.wantSlow, formatPace(got.Slow))
		})
	}
}

func TestFormatPace(t *testing.T) {
	tests := []struct {
		in   time.Duration
		want string
	}{
		{9*time.Minute + 5*time.Second, "9:05"},
		{10*time.Minute + 3*time.Second - 1, "10:03"},
		{9*time.Minute + 59*time.Second + 600*time.Millisecond, "10:00"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, formatPace(tt.in), "formatPace(%v)", tt.in)
	}
}

func TestNeedsAlert(t *testing.T) {
	tests := []struct {
		name string
		c    Conditions
		want bool
	}{
		{"cold", Conditions{TempF: 44, DewPointF: 23}, false},
		{"exactly at the limit", Conditions{TempF: 65, DewPointF: 55}, false},
		{"just above the limit", Conditions{TempF: 65.5, DewPointF: 55}, true},
		{"warm December morning", Conditions{TempF: 71, DewPointF: 71}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, needsAlert(tt.c))
		})
	}
}

func TestAnyWarm(t *testing.T) {
	cool := ForecastHour{Conditions: Conditions{TempF: 60, DewPointF: 60}} // exactly at the limit
	warm := ForecastHour{Conditions: Conditions{TempF: 61, DewPointF: 60}}
	assert.False(t, AnyWarm(nil))
	assert.False(t, AnyWarm([]ForecastHour{cool, cool}))
	assert.True(t, AnyWarm([]ForecastHour{cool, warm, cool}))
}
