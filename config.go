package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func readConfig(path string) (config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config{}, fmt.Errorf("read file: %w", err)
	}

	var cfg config
	err = json.Unmarshal(data, &cfg)
	if err != nil {
		return config{}, fmt.Errorf("parse json: %w", err)
	}

	return cfg, nil
}
