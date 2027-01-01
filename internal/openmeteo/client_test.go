package openmeteo

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// fakeAPI starts a fake Open-Meteo that always gives this answer. It returns a
// client that talks to it, and the parameters of the last request.
func fakeAPI(t *testing.T, status int, body string) (*Client, *url.Values) {
	t.Helper()
	var query url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/forecast", func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.WriteHeader(status)
		_, err := fmt.Fprint(w, body)
		assert.NoError(t, err)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, srv.Client()), &query
}

func TestGetForecast(t *testing.T) {
	client, query := fakeAPI(t, http.StatusOK, `{"hourly": {
		"time": [1782882000, 1782885600, 1782889200],
		"temperature_2m": [78.5, null, 80],
		"dew_point_2m": [68.2, 69, 70]
	}}`)

	hours, err := client.GetForecast(t.Context(), 1.28967, 103.85007)
	require.NoError(t, err)

	require.Len(t, hours, 2) // the hour without a temperature is left out
	start := time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC)
	assert.WithinDuration(t, start, hours[0].Start, 0)
	assert.Equal(t, pace.Conditions{TempF: 78.5, DewPointF: 68.2}, hours[0].Conditions)
	assert.WithinDuration(t, start.Add(2*time.Hour), hours[1].Start, 0)
	assert.Equal(t, pace.Conditions{TempF: 80, DewPointF: 70}, hours[1].Conditions)

	assert.Equal(t, "1.2897", query.Get("latitude"))
	assert.Equal(t, "103.8501", query.Get("longitude"))
	assert.Equal(t, "fahrenheit", query.Get("temperature_unit")) // the default is °C
}

func TestGetForecastErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"too many calls", http.StatusTooManyRequests, `{"error": true}`, "status 429"},
		{"not JSON", http.StatusOK, `<html>`, "decode"},
		{"no hours", http.StatusOK, `{}`, "got 0 times"},
		{
			"a value is missing",
			http.StatusOK,
			`{"hourly": {"time": [1, 2], "temperature_2m": [78, 79], "dew_point_2m": [68]}}`,
			"got 2 times, 2 temperatures and 1 dew points",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := fakeAPI(t, tt.status, tt.body)
			_, err := client.GetForecast(t.Context(), 1.29, 103.85)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestGetForecastServerDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	_, err := NewClient(srv.URL, srv.Client()).GetForecast(t.Context(), 1.29, 103.85)
	assert.ErrorContains(t, err, "get request")
}

func TestCallsPerDay(t *testing.T) {
	// Inside synctest.Test, the clock is fake, so Sleep doesn't really wait.
	synctest.Test(t, func(t *testing.T) {
		client := NewClient("http://not-used.example", http.DefaultClient)
		for range maxCallsPerDay {
			require.NoError(t, client.countCall())
		}
		_, err := client.GetForecast(t.Context(), 1.29, 103.85)
		require.ErrorContains(t, err, "already made 8000 calls")

		time.Sleep(24 * time.Hour)
		assert.NoError(t, client.countCall()) // a new day
	})
}
