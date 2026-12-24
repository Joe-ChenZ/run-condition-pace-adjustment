package main

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// testHours makes one forecast per temperature, starting at 5 AM, all with a
// dew point of 20°C (68°F).
func testHours(temps ...float64) []hourlyForecast {
	start := time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC)
	var hours []hourlyForecast
	for i, temp := range temps {
		h := hourlyForecast{StartTime: start.Add(time.Duration(i) * time.Hour), Temp: temp, TempUnit: "F"}
		h.Dewpoint.Value = 20
		h.Dewpoint.Unit = "wmoUnit:degC"
		hours = append(hours, h)
	}
	return hours
}

func TestGroupByPace(t *testing.T) {
	base := PaceRange{Fast: 9 * time.Minute, Slow: 10 * time.Minute}

	tests := []struct {
		name  string
		hours []hourlyForecast
		want  []string
	}{
		{"no hours", nil, nil},
		{"all the same", testHours(75, 76, 77), []string{"5-7 9:16-10:27"}},
		{"changes and comes back", testHours(75, 85, 75), []string{"5-5 9:16-10:27", "6-6 9:24-10:36", "7-7 9:16-10:27"}},
		{"too hot in the middle", testHours(75, 113, 114, 75), []string{"5-5 9:16-10:27", "6-7 too hot", "8-8 9:16-10:27"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks, err := groupByPace(base, tt.hours)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, b := range blocks {
				pace := formatPace(b.pace.Fast) + "-" + formatPace(b.pace.Slow)
				if b.tooHot {
					pace = "too hot"
				}
				got = append(got, fmt.Sprintf("%d-%d %s", b.Start.Hour(), b.End.Hour(), pace))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGroupByPaceBadUnit(t *testing.T) {
	hours := testHours(75)
	hours[0].TempUnit = "C"
	if _, err := groupByPace(PaceRange{}, hours); !errors.Is(err, errBadTempUnit) {
		t.Errorf("error = %v, want %v", err, errBadTempUnit)
	}
}
