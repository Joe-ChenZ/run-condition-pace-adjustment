package main

import (
	"encoding/json"
	"errors"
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

	if err := cfg.validate(); err != nil {
		return config{}, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func (c config) validate() error {
	switch {
	case c.Title == "":
		return errors.New("title is missing")
	case len(c.Locations) == 0:
		return errors.New("locations is empty")
	}
	return nil
}
