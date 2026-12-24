package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

const nwsBaseURL = "https://api.weather.gov"

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := &nwsClient{nwsBaseURL, &http.Client{Timeout: 10 * time.Second}}
	data, err := os.ReadFile("locations.json")
	if err != nil {
		log.Fatal("Failed to read file: %w", err)
	}

	var locations Locations
	err = json.Unmarshal(data, &locations)
	if err != nil {
		log.Fatal("Unable to parse json: %w", err)
	}

	points := make([]pointsResponse, len(locations.Data))
	var forecasts []locationForecast

	for idx, location := range locations.Data {
		url := fmt.Sprintf("%s/points/%.4f,%.4f", client.baseURL, location.Lat, location.Lon)
		if err := client.getJSON(ctx, url, &points[idx]); err != nil {
			log.Fatalf("fetching weather data from %s (%.4f, %.4f): %v", location.Name, location.Lat, location.Lon, err)
			continue
		}
		hourly, err := client.getHourlyForecast(ctx, points[idx].Properties.HourlyUrl)
		if err != nil {
			log.Fatalf("fetching hourly data from %s: %v", points[idx].Properties.HourlyUrl, err)
			continue
		}
		forecasts = append(forecasts, locationForecast{Location: location, Hours: hourly})

	}

	// log.Println(forecasts)
	var dummyPaceRange = PaceRange{7 * time.Minute, 8 * time.Minute}
	for _, forecast := range forecasts {
		fmt.Println(forecast.Location.Name)
		blocks, err := groupByPace(dummyPaceRange, restOfDay(forecast.Hours))
		if err != nil {
			log.Fatalf("convert temperatures to F: %v", err)
		}

		for _, block := range blocks {
			when := block.Start.Format("3 PM")
			if !block.End.Equal(block.Start) {
				when += "-" + block.End.Format("3 PM")
			}
			pace := formatPace(block.pace.Fast) + "-" + formatPace(block.pace.Slow)
			if block.tooHot {
				pace = "too hot outside"
			}

			fmt.Printf("%-12s %s\n", when, pace)
		}

	}

}
