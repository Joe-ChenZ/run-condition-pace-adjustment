package main

import (
	"context"
	"encoding/json"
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
