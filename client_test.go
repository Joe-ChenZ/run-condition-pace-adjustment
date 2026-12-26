package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testHours makes one forecast per temperature, starting at 5 AM, all with a
// dew point of 20°C (68°F).
var fakeTime = time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC)

func testHours(temps ...float64) []hourlyForecast {
	var hours []hourlyForecast
	for i, temp := range temps {
		h := hourlyForecast{StartTime: fakeTime.Add(time.Duration(i) * time.Hour), Temp: temp, TempUnit: "F"}
		h.Dewpoint.Value = 20
		h.Dewpoint.Unit = "wmoUnit:degC"
		hours = append(hours, h)
	}
	return hours
}

// fakeNWS starts a fake NWS server that returns one good hour for any
// location, and returns a client that talks to it.
func fakeNWS(t *testing.T) *nwsClient {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	mux.HandleFunc("GET /points/{coords}", func(w http.ResponseWriter, r *http.Request) {
		_, err := fmt.Fprintf(w, `{"properties": {"forecastHourly": "%s/hourly"}}`, srv.URL)
		assert.NoError(t, err)
	})
	mux.HandleFunc("GET /hourly", func(w http.ResponseWriter, r *http.Request) {
		_, err := fmt.Fprint(w, `{"properties": {"periods": [{
			"startTime": "2026-07-01T00:00:00-05:00",
			"temperature": 78,
			"temperatureUnit": "F",
			"dewpoint": {"unitCode": "wmoUnit:degC", "value": 20}
		}]}}`)
		assert.NoError(t, err)
	})
	return &nwsClient{srv.URL, srv.Client()}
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
			require.NoError(t, err)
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
	_, err := groupByPace(PaceRange{}, hours)
	assert.ErrorIs(t, err, errBadTempUnit)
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
			require.Len(t, got, tt.want)
			for i := range got {
				assert.Equal(t, tt.hours[i].StartTime, got[i].StartTime)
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

func TestGetForecast(t *testing.T) {
	fakeLocation := Location{"fake", 30, -30}

	c := fakeNWS(t)

	hourly, err := c.getForecast(context.Background(), fakeLocation)
	require.NoError(t, err)
	require.Len(t, hourly, 1)

	// A wrong JSON tag gives no error, only a zero time. WithinDuration compares
	// the moment and ignores the time zone, which assert.Equal would not.
	assert.WithinDuration(t, fakeTime, hourly[0].StartTime, 0)
	assert.Equal(t, 78.0, hourly[0].Temp)
	assert.Equal(t, "F", hourly[0].TempUnit)
	assert.Equal(t, "wmoUnit:degC", hourly[0].Dewpoint.Unit)
	assert.Equal(t, 20.0, hourly[0].Dewpoint.Value)
}

func TestGetForecastErrors(t *testing.T) {
	const goodPoints = `{"properties": {"forecastHourly": "SERVER/hourly"}}`

	tests := []struct {
		name         string
		pointsStatus int
		pointsBody   string
		hourlyStatus int
		hourlyBody   string
		wantErr      string
	}{
		{"points not found", 404, ``, 200, ``, "status 404"},
		{"points broken json", 200, `{`, 200, ``, "decode"},
		{"points without url", 200, `{}`, 200, ``, "no hourly forecast URL"},
		{"hourly server error", 200, goodPoints, 500, ``, "/hourly: status 500"},
		{"hourly broken json", 200, goodPoints, 200, `{`, "/hourly: unexpected EOF"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)

			mux.HandleFunc("GET /points/29.7600,-95.3700", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.pointsStatus)
				_, err := fmt.Fprint(w, strings.ReplaceAll(tt.pointsBody, "SERVER", srv.URL))
				assert.NoError(t, err)
			})
			mux.HandleFunc("GET /hourly", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.hourlyStatus)
				_, err := fmt.Fprint(w, tt.hourlyBody)
				assert.NoError(t, err)
			})

			client := &nwsClient{srv.URL, srv.Client()}
			_, err := client.getForecast(t.Context(), Location{Lat: 29.76, Lon: -95.37})
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestGetForecastCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // canceled before the request starts

	client := &nwsClient{"http://localhost", http.DefaultClient}
	_, err := client.getForecast(ctx, Location{})
	assert.ErrorIs(t, err, context.Canceled)
}

func TestGetForecastBadURL(t *testing.T) {
	client := &nwsClient{"://bad", http.DefaultClient}
	_, err := client.getForecast(t.Context(), Location{})
	assert.ErrorContains(t, err, "build request")
}
