package nws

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

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// fakeTime is the first hour that fakeNWS returns.
var fakeTime = time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC)

// fakeNWS starts a fake NWS server that returns one good hour for any
// location, and returns a client that talks to it.
func fakeNWS(t *testing.T) *Client {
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
	return NewClient(srv.URL, srv.Client())
}

func TestConditionConversion(t *testing.T) {

	tests := []struct {
		name     string
		tempUnit string
		dewUnit  string
		want     pace.Conditions
		wantErr  error
	}{
		{"converts dew point", "F", "wmoUnit:degC", pace.Conditions{TempF: 44, DewPointF: 23}, nil},
		{"bad temp unit", "C", "wmoUnit:degC", pace.Conditions{}, errBadTempUnit},
		{"bad dew point unit", "F", "wmoUnit:degF", pace.Conditions{}, errBadDewPointUnit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := period{Temp: 44, TempUnit: tt.tempUnit}
			h.Dewpoint.Value = -5
			h.Dewpoint.Unit = tt.dewUnit

			out, err := h.conditions()
			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.want, out)
		})
	}
}

func TestGetForecast(t *testing.T) {
	c := fakeNWS(t)

	hourly, err := c.GetForecast(context.Background(), 30, -30)
	require.NoError(t, err)
	require.Len(t, hourly, 1)

	// A wrong JSON tag gives no error, only a zero time. WithinDuration compares
	// the moment and ignores the time zone, which assert.Equal would not.
	assert.WithinDuration(t, fakeTime, hourly[0].Start, 0)
	assert.Equal(t, pace.Conditions{TempF: 78, DewPointF: 68}, hourly[0].Conditions) // 20°C is 68°F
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
		{
			"hourly bad unit",
			200,
			goodPoints,
			200,
			`{"properties": {"periods": [{"temperatureUnit": "C"}]}}`,
			"invalid temperature unit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)

			mux.HandleFunc(
				"GET /points/29.7600,-95.3700",
				func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tt.pointsStatus)
					_, err := fmt.Fprint(w, strings.ReplaceAll(tt.pointsBody, "SERVER", srv.URL))
					assert.NoError(t, err)
				},
			)
			mux.HandleFunc("GET /hourly", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.hourlyStatus)
				_, err := fmt.Fprint(w, tt.hourlyBody)
				assert.NoError(t, err)
			})

			client := NewClient(srv.URL, srv.Client())
			_, err := client.GetForecast(t.Context(), 29.76, -95.37)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestGetForecastCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // canceled before the request starts

	client := NewClient("http://localhost", http.DefaultClient)
	_, err := client.GetForecast(ctx, 0, 0)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestGetForecastBadURL(t *testing.T) {
	client := NewClient("://bad", http.DefaultClient)
	_, err := client.GetForecast(t.Context(), 0, 0)
	assert.ErrorContains(t, err, "build request")
}
