// Package openmeteo gets forecasts from the Open-Meteo API, which covers the
// whole world. It's free without a key for non-commercial use, up to 10,000
// calls a day.
package openmeteo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// maxCallsPerDay leaves some room below the free 10,000, because a restart
// forgets the count.
const maxCallsPerDay = 8000

type Client struct {
	baseURL string
	http    *http.Client

	mu    sync.Mutex // protects day and calls, because requests run at the same time
	day   string     // the day that calls is for, in UTC
	calls int
}

func NewClient(baseURL string, httpClient *http.Client) *Client {
	return &Client{baseURL: baseURL, http: httpClient}
}

// countCall counts one call, or returns an error if there were too many today.
func (c *Client) countCall() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if today := time.Now().UTC().Format(time.DateOnly); c.day != today {
		c.day, c.calls = today, 0
	}
	if c.calls >= maxCallsPerDay {
		return fmt.Errorf("already made %d calls to Open-Meteo today", c.calls)
	}
	c.calls++
	return nil
}

// response has one list per value. The first items of all lists belong to the
// first hour, and so on.
type response struct {
	Hourly struct {
		Time      []int64    `json:"time"` // seconds since 1970, because of timeformat=unixtime
		TempF     []*float64 `json:"temperature_2m"`
		DewPointF []*float64 `json:"dew_point_2m"`
	} `json:"hourly"`
}

// GetForecast returns the hourly forecast for one location: this hour and the
// rest of the next 7 days. 2m is 2 meters above the ground, the usual height
// for weather reports.
func (c *Client) GetForecast(ctx context.Context, lat, lon float64) ([]pace.ForecastHour, error) {
	if err := c.countCall(); err != nil {
		return nil, err
	}
	url := fmt.Sprintf("%s/v1/forecast?latitude=%.4f&longitude=%.4f"+
		"&hourly=temperature_2m,dew_point_2m&temperature_unit=fahrenheit&timeformat=unixtime&forecast_hours=168",
		c.baseURL, lat, lon)
	var resp response
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, err
	}

	h := resp.Hourly
	if len(h.Time) == 0 || len(h.TempF) != len(h.Time) || len(h.DewPointF) != len(h.Time) {
		return nil, fmt.Errorf("get %s: got %d times, %d temperatures and %d dew points",
			url, len(h.Time), len(h.TempF), len(h.DewPointF))
	}
	var forecasts []pace.ForecastHour
	for i, start := range h.Time {
		if h.TempF[i] == nil || h.DewPointF[i] == nil {
			continue // null means there's no value, and without pointers it would be 0°F
		}
		forecasts = append(forecasts, pace.ForecastHour{
			Start:      time.Unix(start, 0),
			Conditions: pace.Conditions{TempF: *h.TempF[i], DewPointF: *h.DewPointF[i]},
		})
	}
	return forecasts, nil
}

func (c *Client) getJSON(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "weather-client")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("get request %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK { // such as 429 after too many calls
		return fmt.Errorf("get %s: status %s", url, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}
	return nil
}
