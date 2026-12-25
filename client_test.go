package main

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
			assert.Equal(t, tt.want, got)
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

func TestRestOfDay(t *testing.T) {
	// testHours starts at 5 AM, so 19 hours reach 11 PM and the 20th is the next day.
	tests := []struct {
		name  string
		hours []hourlyForecast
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
			if len(got) != tt.want {
				t.Fatalf("got %d hours, want %d", len(got), tt.want)
			}
			for i := range got {
				if !got[i].StartTime.Equal(tt.hours[i].StartTime) {
					t.Errorf("hour %d = %s, want %s", i, got[i].StartTime, tt.hours[i].StartTime)
				}
			}
		})
	}
}

func TestConditionConversion(t *testing.T) {

	tests := []struct {
		name     string
		tempUnit string
		dewUnit  string
		want     Conditions
		wantErr  error
	}{
		{"converts dew point", "F", "wmoUnit:degC", Conditions{TempF: 44, DewPointF: 23}, nil},
		{"bad temp unit", "C", "wmoUnit:degC", Conditions{}, errBadTempUnit},
		{"bad dew point unit", "F", "wmoUnit:degF", Conditions{}, errBadDewPointUnit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := hourlyForecast{Temp: 44, TempUnit: tt.tempUnit}
			h.Dewpoint.Value = -5
			h.Dewpoint.Unit = tt.dewUnit

			out, err := h.conditions()
			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.want, out)
		})
	}
}
