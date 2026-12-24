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

var errBadTempUnit = errors.New("Invalid Temperature Unit")
var errBadDewPointUnit = errors.New("Invalid Dew Point Unit")

func cToF(c float64) float64 {
    return c * 9 / 5 + 32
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

type locationForecast struct {
	Location Location
	Hours    []hourlyForecast
}

type hourlyResponse struct {
	Properties struct {
		Peroids []hourlyForecast `json:"periods"`
	} `json:"properties"`
}

func (c *nwsClient) getJSON(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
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
	return resp.Properties.Peroids, err
}
