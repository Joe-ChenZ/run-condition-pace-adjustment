package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func readConfig() (config, error) {
	data, err := os.ReadFile("config.json")
	if err != nil {
		return config{}, fmt.Errorf("Failed to read file: %w", err)
	}

	var cfg config
	err = json.Unmarshal(data, &cfg)
	if err != nil {
		return config{}, fmt.Errorf("Unable to parse json: %w", err)
	}

	return cfg, nil
}
