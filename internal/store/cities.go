package store

import (
	"context"
	_ "embed"
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// citiesCSV has the places with at least 15,000 people, from GeoNames
// (https://www.geonames.org, CC BY 4.0). Outside the US, state is the country.
// cmd/cities makes this file.
//
//go:embed cities.csv
var citiesCSV string

// AddCities adds the cities from cities.csv that aren't in the database yet,
// and updates the population of the others.
func AddCities(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := csv.NewReader(strings.NewReader(citiesCSV)).ReadAll()
	if err != nil {
		return fmt.Errorf("read cities.csv: %w", err)
	}

	batch := &pgx.Batch{}
	for _, r := range rows[1:] { // the first row has the column names
		// The CSV has only text, so Postgres converts the numbers.
		batch.Queue(`
			INSERT INTO cities (name, state, lat, lon, timezone, population)
			VALUES ($1, $2, $3::text::double precision, $4::text::double precision, $5, $6::text::integer)
			ON CONFLICT (name, state) DO UPDATE SET population = excluded.population
			WHERE cities.population <> excluded.population`, r[0], r[1], r[2], r[3], r[4], r[5])
	}
	if err := pool.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("add cities: %w", err)
	}
	return nil
}

// SearchCities returns up to 10 cities whose "name, state" contains the text:
// first the ones that start with it, and the biggest first. See search_text in
// schema.sql for the differences that it ignores, such as accents.
func SearchCities(ctx context.Context, pool *pgxpool.Pool, text string) ([]City, error) {
	rows, err := pool.Query(ctx, `
		WITH search AS (
			SELECT *, strpos(search_name, search_text($1)) AS position -- 1 is the start, 0 is no match
			FROM cities
		)
		SELECT id, name, state, lat, lon, timezone, forecast_at FROM search
		WHERE position > 0
		ORDER BY position > 1, population DESC, name, state
		LIMIT 10`, text)
	if err != nil {
		return nil, fmt.Errorf("search cities: %w", err)
	}
	cities, err := pgx.CollectRows(rows, pgx.RowToStructByPos[City])
	if err != nil {
		return nil, fmt.Errorf("search cities: %w", err)
	}
	return cities, nil
}
