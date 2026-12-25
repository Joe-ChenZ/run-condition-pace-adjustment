package main

import (
	"encoding/json"
	"log"
	"os"
)

func readConfig() config {
	data, err := os.ReadFile("config.json")
	if err != nil {
		log.Fatalf("Failed to read file: %w", err)
	}

	var cfg config
	err = json.Unmarshal(data, &cfg)
	if err != nil {
		log.Fatalf("Unable to parse json: %w", err)
	}

	return cfg
}
