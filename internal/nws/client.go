// Package nws gets forecasts from the National Weather Service API.
package nws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string, httpClient *http.Client) *Client {
	return &Client{baseURL: baseURL, http: httpClient}
}

type pointsResponse struct {
	Properties struct {
		HourlyUrl string `json:"forecastHourly"`
	} `json:"properties"`
}

// period is one hour as NWS sends it. The rest of the program uses
// pace.ForecastHour.
type period struct {
	StartTime time.Time `json:"startTime"`
	Temp      float64   `json:"temperature"`
	TempUnit  string    `json:"temperatureUnit"`
	Dewpoint  struct {
		Value float64 `json:"value"`
		Unit  string  `json:"unitCode"`
	} `json:"dewpoint"`
}

var errBadTempUnit = errors.New("invalid temperature unit")
var errBadDewPointUnit = errors.New("invalid dew point unit")

func cToF(c float64) float64 {
	return c*9/5 + 32
}

func (p period) conditions() (pace.Conditions, error) {
	if p.TempUnit != "F" {
		return pace.Conditions{}, errBadTempUnit
	}
	if p.Dewpoint.Unit != "wmoUnit:degC" {
		return pace.Conditions{}, errBadDewPointUnit
	}
	return pace.Conditions{TempF: p.Temp, DewPointF: cToF(p.Dewpoint.Value)}, nil
}

type hourlyResponse struct {
	Properties struct {
		Periods []period `json:"periods"`
	} `json:"properties"`
}

// GetForecast returns the hourly forecast for one location. NWS needs two
// requests: /points gives the forecast URL for the coordinates, and that URL
// gives the hours.
func (c *Client) GetForecast(ctx context.Context, lat, lon float64) ([]pace.ForecastHour, error) {
	var points pointsResponse
	url := fmt.Sprintf("%s/points/%.4f,%.4f", c.baseURL, lat, lon)
	if err := c.getJSON(ctx, url, &points); err != nil {
		return nil, err
	}
	if points.Properties.HourlyUrl == "" {
		return nil, fmt.Errorf("get %s: no hourly forecast URL in response", url)
	}
	return c.getHourlyForecast(ctx, points.Properties.HourlyUrl)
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

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("get %s: status %s", url, resp.Status)
	}

	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}

	return nil
}

func (c *Client) getHourlyForecast(ctx context.Context, url string) ([]pace.ForecastHour, error) {
	var resp hourlyResponse
	err := c.getJSON(ctx, url, &resp)
	if err != nil {
		return nil, err
	}
	var forecasts []pace.ForecastHour
	for _, p := range resp.Properties.Periods {
		cond, err := p.conditions()
		if err != nil {
			return nil, fmt.Errorf("conditions at %s: %w", p.StartTime, err)
		}
		forecasts = append(forecasts, pace.ForecastHour{Start: p.StartTime, Conditions: cond})
	}
	return forecasts, nil
}
