package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const nwsBaseURL = "https://api.weather.gov"
const ntfyBaseURL = "https://ntfy.sh"
const configFile = "config.json"

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cfg, err := readConfig(configFile)
	if err != nil {
		log.Fatal(err)
	}
	client := &nwsClient{nwsBaseURL, &http.Client{Timeout: 10 * time.Second}}

	var dummyPaceRange = PaceRange{7 * time.Minute, 8 * time.Minute}
	var messages []string
	for _, location := range cfg.Locations {
		hours, err := client.getForecast(ctx, location)
		if err != nil {
			log.Printf("get forecast for %s: %v", location.Name, err)
			continue
		}
		blocks, err := groupByPace(dummyPaceRange, restOfDay(hours))
		if err != nil {
			log.Printf("group paces for %s: %v", location.Name, err)
			continue
		}
		messages = append(messages, formatMessage(location.Name, blocks))
	}
	if len(messages) == 0 {
		log.Fatal("no forecasts to send")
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
