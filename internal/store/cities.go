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

// citiesCSV has the US places with at least 15,000 people, from GeoNames
// (https://www.geonames.org, CC BY 4.0). Columns: name, state, lat, lon, timezone.
//
//go:embed cities.csv
var citiesCSV string

// AddCities adds the cities from cities.csv that aren't in the database yet.
func AddCities(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := csv.NewReader(strings.NewReader(citiesCSV)).ReadAll()
	if err != nil {
		return fmt.Errorf("read cities.csv: %w", err)
	}

	batch := &pgx.Batch{}
	for _, r := range rows[1:] { // the first row has the column names
		// The CSV has only text, so Postgres converts lat and lon to numbers.
		batch.Queue(`
			INSERT INTO cities (name, state, lat, lon, timezone)
			VALUES ($1, $2, $3::text::double precision, $4::text::double precision, $5)
			ON CONFLICT (name, state) DO NOTHING`, r[0], r[1], r[2], r[3], r[4])
	}
	if err := pool.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("add cities: %w", err)
	}
	return nil
}

// SearchCities returns up to 10 cities whose "name, state" contains the text,
// with the ones that start with it first. It ignores case, periods and commas,
// and treats Saint and St. as the same.
func SearchCities(ctx context.Context, pool *pgxpool.Pool, text string) ([]City, error) {
	rows, err := pool.Query(ctx, `
		WITH search AS (
			SELECT id, name, state, lat, lon, timezone, forecast_at, strpos(
				regexp_replace(translate(lower(name || ' ' || state), '.,', ''), '\msaint\M', 'st', 'g'),
				regexp_replace(translate(lower($1), '.,', ''), '\msaint\M', 'st', 'g')
			) AS position -- 1 is the start of the name, 0 is no match
			FROM cities
		)
		SELECT id, name, state, lat, lon, timezone, forecast_at FROM search
		WHERE position > 0
		ORDER BY position > 1, name, state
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
