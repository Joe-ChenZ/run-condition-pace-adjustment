package pace

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeTime is the first hour that testHours returns.
var fakeTime = time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC)

// testHours makes one forecast per temperature, starting at fakeTime (5 AM),
// all with a dew point of 68°F.
func testHours(temps ...float64) []ForecastHour {
	var hours []ForecastHour
	for i, temp := range temps {
		cond := Conditions{TempF: temp, DewPointF: 68}
		h := ForecastHour{fakeTime.Add(time.Duration(i) * time.Hour), cond}
		hours = append(hours, h)
	}
	return hours
}

func TestGroup(t *testing.T) {
	base := Range{Fast: 9 * time.Minute, Slow: 10 * time.Minute}

	tests := []struct {
		name  string
		hours []ForecastHour
		want  []string
	}{
		{"no hours", nil, nil},
		{"all the same", testHours(75, 76, 77), []string{"5-7 9:16-10:27"}},
		{
			"changes and comes back",
			testHours(75, 85, 75),
			[]string{"5-5 9:16-10:27", "6-6 9:24-10:36", "7-7 9:16-10:27"},
		},
		{
			"too hot in the middle",
			testHours(75, 113, 114, 75),
			[]string{"5-5 9:16-10:27", "6-7 too hot", "8-8 9:16-10:27"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks, err := Group(base, tt.hours)
			require.NoError(t, err)
			var got []string
			for _, b := range blocks {
				pace := formatPace(b.Pace.Fast) + "-" + formatPace(b.Pace.Slow)
				if b.TooHot {
					pace = "too hot"
				}
				got = append(got, fmt.Sprintf("%d-%d %s", b.Start.Hour(), b.End.Hour(), pace))
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGroupWarm(t *testing.T) {
	// With a dew point of 68, 52°F is a sum of 120 and 53°F is 121.
	blocks, err := Group(
		Range{Fast: 8 * time.Minute, Slow: 8 * time.Minute},
		testHours(52, 53, 113, 52),
	)
	require.NoError(t, err)
	var got []bool
	for _, b := range blocks {
		got = append(got, b.Warm)
	}
	assert.Equal(t, []bool{false, true, true, false}, got) // 113°F is too hot, so also warm
}

func TestRestOfDay(t *testing.T) {
	// testHours starts at 5 AM, so 19 hours reach 11 PM and the 20th is the next day.
	tests := []struct {
		name  string
		hours []ForecastHour
		want  int
	}{
		{"no hours", nil, 0},
		{"one hour", testHours(make([]float64, 1)...), 1},
		{"all on the same day", testHours(make([]float64, 4)...), 4},
		{"stops at midnight", testHours(make([]float64, 20)...), 19},
		{"same hours a day later are left out", testHours(make([]float64, 48)...), 19},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := restOfDay(tt.hours)
			require.Len(t, got, tt.want)
			for i := range got {
				assert.Equal(t, tt.hours[i].Start, got[i].Start)
			}
		})
	}
}

func TestGroupWeather(t *testing.T) {
	// All three have the same pace, so they become one block.
	hours := []ForecastHour{
		{fakeTime, Conditions{TempF: 79, DewPointF: 73}},
		{fakeTime.Add(time.Hour), Conditions{TempF: 78, DewPointF: 74}},
		{fakeTime.Add(2 * time.Hour), Conditions{TempF: 80, DewPointF: 72}},
	}
	blocks, err := Group(Range{Fast: 8 * time.Minute, Slow: 8 * time.Minute}, hours)
	require.NoError(t, err)
	require.Len(t, blocks, 1)
	assert.Equal(t, Conditions{TempF: 78, DewPointF: 72}, blocks[0].Low)
	assert.Equal(t, Conditions{TempF: 80, DewPointF: 74}, blocks[0].High)
}
