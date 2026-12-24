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
		ForecastHourly string `json:"forecastHourly"`
	} `json:"properties"`
}

type period struct {
	StartTime time.Time `json:"startTime"`
	Temp      float64   `json:"temperature"`
	Dewpoint  struct {
		Value float64 `json:"value"`
	} `json:"dewpoint"`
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
