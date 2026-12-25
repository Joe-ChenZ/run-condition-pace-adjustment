package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const nwsBaseURL = "https://api.weather.gov"
const ntfyBaseURL = "https://ntfy.sh"

func formatMessage(name string, blocks []paceBlock) string {
	var sb strings.Builder
	fmt.Fprintln(&sb, name)
	for _, block := range blocks {
		when := block.Start.Format("3 PM")
		if !block.End.Equal(block.Start) {
			when += "-" + block.End.Format("3 PM")
		}
		pace := formatPace(block.pace.Fast) + "-" + formatPace(block.pace.Slow)
		if block.tooHot {
			pace = "too hot outside"
		}

		fmt.Fprintf(&sb, "suggested pace: %s %s\n", when, pace)
	}
	return sb.String()
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := &nwsClient{nwsBaseURL, &http.Client{Timeout: 10 * time.Second}}
	data, err := os.ReadFile("config.json")
	if err != nil {
		log.Fatal("Failed to read file: %w", err)
	}

	var cfg config
	err = json.Unmarshal(data, &cfg)
	if err != nil {
		log.Fatal("Unable to parse json: %w", err)
	}

	points := make([]pointsResponse, len(cfg.Locations))
	var forecasts []locationForecast

	for idx, location := range cfg.Locations {
		url := fmt.Sprintf("%s/points/%.4f,%.4f", client.baseURL, location.Lat, location.Lon)
		if err := client.getJSON(ctx, url, &points[idx]); err != nil {
			log.Printf("fetching weather data from %s (%.4f, %.4f): %v", location.Name, location.Lat, location.Lon, err)
			continue
		}
		hourly, err := client.getHourlyForecast(ctx, points[idx].Properties.HourlyUrl)
		if err != nil {
			log.Printf("fetching hourly data from %s: %v", points[idx].Properties.HourlyUrl, err)
			continue
		}
		forecasts = append(forecasts, locationForecast{Location: location, Hours: hourly})

	}

	// log.Println(forecasts)
	var dummyPaceRange = PaceRange{7 * time.Minute, 8 * time.Minute}
	var messages []string
	for _, forecast := range forecasts {
		fmt.Println(forecast.Location.Name)
		blocks, err := groupByPace(dummyPaceRange, restOfDay(forecast.Hours))
		if err != nil {
			log.Printf("convert temperatures to F: %v", err)
		}

		msg := formatMessage(forecast.Location.Name, blocks)
		messages = append(messages, msg)

	}

	topic := os.Getenv("NTFY_TOPIC")
	if topic == "" {
		log.Fatal("NTFY_TOPIC is not set")
	}

	dummyTopic := "runs-2e04cd16f826ae0ed716f507"
	dummyTitle := "Run Pace Adjustment"

	ntfy := ntfyClient{ntfyBaseURL, dummyTopic, &http.Client{Timeout: 10 * time.Second}}

	err = ntfy.Notify(ctx, dummyTitle, strings.Join(messages, "\n"))

	if err != nil {
		log.Fatalf("Sent NTFY Topic: %v", err)
	}

}
