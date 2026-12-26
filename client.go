package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

type nwsClient struct {
	baseURL string
	http    *http.Client
}

type pointsResponse struct {
	Properties struct {
		HourlyUrl string `json:"forecastHourly"`
	} `json:"properties"`
}

type hourlyForecast struct {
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

func (h hourlyForecast) conditions() (Conditions, error) {
	if h.TempUnit != "F" {
		return Conditions{}, errBadTempUnit
	}
	if h.Dewpoint.Unit != "wmoUnit:degC" {
		return Conditions{}, errBadDewPointUnit
	}
	return Conditions{h.Temp, cToF(h.Dewpoint.Value)}, nil
}

type hourlyResponse struct {
	Properties struct {
		Periods []hourlyForecast `json:"periods"`
	} `json:"properties"`
}

type Location struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// getForecast returns the hourly forecast for one location. NWS needs two
// requests: /points gives the forecast URL for the coordinates, and that URL
// gives the hours.
func (c *nwsClient) getForecast(ctx context.Context, loc Location) ([]hourlyForecast, error) {
	var points pointsResponse
	url := fmt.Sprintf("%s/points/%.4f,%.4f", c.baseURL, loc.Lat, loc.Lon)
	if err := c.getJSON(ctx, url, &points); err != nil {
		return nil, err
	}
	if points.Properties.HourlyUrl == "" {
		return nil, fmt.Errorf("get %s: no hourly forecast URL in response", url)
	}
	return c.getHourlyForecast(ctx, points.Properties.HourlyUrl)
}

func (c *nwsClient) getJSON(ctx context.Context, url string, dst any) error {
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

func (c *nwsClient) getHourlyForecast(ctx context.Context, url string) ([]hourlyForecast, error) {
	var resp hourlyResponse
	err := c.getJSON(ctx, url, &resp)
	if err != nil {
		return nil, err
	}
	return resp.Properties.Periods, err
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func restOfDay(hours []hourlyForecast) []hourlyForecast {
	// drop forecasts that are not in the same day
	var out []hourlyForecast
	for _, hour := range hours {
		if !sameDate(hours[0].StartTime, hour.StartTime) {
			return out
		}
		out = append(out, hour)
	}
	return out
}

type paceBlock struct {
	Start, End time.Time
	pace       PaceRange
	tooHot     bool
}

// merges consecutive hours with the same pace
func groupByPace(base PaceRange, hours []hourlyForecast) ([]paceBlock, error) {
	var blocks []paceBlock
	for _, h := range hours {
		cond, err := h.conditions()
		if err != nil {
			return nil, fmt.Errorf("conditions at %s: %w", h.StartTime, err)
		}

		pace, err := adjustPace(base, cond)
		tooHot := errors.Is(err, errTooHot)
		if err != nil && !tooHot {
			return nil, fmt.Errorf("adjust pace at %s: %w", h.StartTime, err)
		}

		// Same pace as the previous hour: extend that block.
		if n := len(blocks); n > 0 && blocks[n-1].pace == pace && blocks[n-1].tooHot == tooHot {
			blocks[n-1].End = h.StartTime
			continue
		}
		blocks = append(blocks, paceBlock{Start: h.StartTime, End: h.StartTime, pace: pace, tooHot: tooHot})
	}
	return blocks, nil
}
