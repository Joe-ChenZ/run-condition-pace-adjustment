package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const nwsBaseURL = "https://api.weather.gov"
const ntfyBaseURL = "https://ntfy.sh"
const configFile = "config.json"

// basePace is a placeholder until the message shows a chart of common paces.
var basePace = PaceRange{Fast: 7 * time.Minute, Slow: 8 * time.Minute}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cfg, err := readConfig(configFile)
	if err != nil {
		log.Fatal(err)
	}

	pool, err := openDB(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := createTables(ctx, pool); err != nil {
		log.Fatal(err)
	}

	topic := os.Getenv("NTFY_TOPIC")
	if topic == "" {
		log.Fatal("NTFY_TOPIC is not set")
	}

	httpClient := &http.Client{Timeout: 10 * time.Second}
	client := &nwsClient{nwsBaseURL, httpClient}
	ntfy := &ntfyClient{ntfyBaseURL, topic, httpClient}

	var messages []string
	failed := 0
	for _, location := range cfg.Locations {
		msg, err := locationAlert(ctx, client, location)
		if err != nil {
			log.Printf("%s: %v", location.Name, err)
			failed++
			continue
		}
		if msg != "" {
			messages = append(messages, msg)
		}
	}
	if failed == len(cfg.Locations) {
		log.Fatal("could not get any forecast")
	}
	if len(messages) == 0 {
		log.Print("nothing to send")
		return
	}

	if err := ntfy.Notify(ctx, cfg.Title, strings.Join(messages, "\n")); err != nil {
		log.Fatalf("send notification: %v", err)
	}
	log.Print("notification sent")
}

// locationAlert returns the message for one location, or "" if it isn't hot
// enough right now to be worth one.
func locationAlert(ctx context.Context, client *nwsClient, loc Location) (string, error) {
	hours, err := client.getForecast(ctx, loc)
	if err != nil {
		return "", fmt.Errorf("get forecast: %w", err)
	}
	if len(hours) == 0 {
		return "", errors.New("forecast has no hours")
	}

	now, err := hours[0].conditions()
	if err != nil {
		return "", fmt.Errorf("read conditions: %w", err)
	}
	if !needsAlert(now) {
		log.Printf("%s: temp + dew point is %.0f, no alert", loc.Name, now.heatSum())
		return "", nil
	}

	blocks, err := groupByPace(basePace, restOfDay(hours))
	if err != nil {
		return "", fmt.Errorf("group paces: %w", err)
	}
	return formatMessage(loc.Name, blocks), nil
}
