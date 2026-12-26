package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

func openDB(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return pool, nil
}

// createTables creates any missing tables. It doesn't change existing ones.
func createTables(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, schema); err != nil {
		return fmt.Errorf("create tables: %w", err)
	}
	return nil
}

type city struct {
	ID       int
	Name     string
	Lat, Lon float64
	Timezone string
}

func listCities(ctx context.Context, pool *pgxpool.Pool) ([]city, error) {
	rows, err := pool.Query(ctx, `SELECT id, name, lat, lon, timezone FROM cities`)
	if err != nil {
		return nil, fmt.Errorf("query cities: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[city])
}

const upsertForecast = `
        INSERT INTO hourly_forecasts (city_id, start_time, temp_f, dew_point_f)
        VALUES ($1, $2, $3, $4)
        ON CONFLICT (city_id, start_time) DO UPDATE
        SET temp_f = excluded.temp_f, dew_point_f = excluded.dew_point_f`

func saveForecasts(ctx context.Context, pool *pgxpool.Pool, cityID int, hours []hourlyForecast) error {
	batch := &pgx.Batch{}
	for _, h := range hours {
		cond, err := h.conditions()
		if err != nil {
			return fmt.Errorf("conditions at %s: %w", h.StartTime, err)
		}
		batch.Queue(upsertForecast, cityID, h.StartTime, cond.TempF, cond.DewPointF)
	}
	if err := pool.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("save forecasts: %w", err)
	}
	return nil
}
func updateForecasts(ctx context.Context, pool *pgxpool.Pool, client *nwsClient) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cities, err := listCities(ctx, pool)
	if err != nil {
		return fmt.Errorf("list cities: %w", err)
	}

	var errs []error
	for _, c := range cities {
		hours, err := client.getForecast(ctx, Location{c.Name, c.Lat, c.Lon})
		if err != nil {
			errs = append(errs, fmt.Errorf("get forecast for %s: %w", c.Name, err))
			continue
		}
		if err := saveForecasts(ctx, pool, c.ID, hours); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Name, err))
		}

		slog.Info("forecast saved", "city", c.Name, "hours", len(hours))
	}
	return errors.Join(errs...)
}

type forecastHour struct {
	Start      time.Time
	Conditions // direct embeddings, f.Conditions and f.TempF both work
}

func loadForecasts(ctx context.Context, pool *pgxpool.Pool, cityID int, from time.Time, to time.Time) ([]forecastHour, error) {
	// load forecast hours for a city
	query := `
	SELECT start_time, temp_f, dew_point_f
	FROM hourly_forecasts
	WHERE city_id = $1 AND start_time >= $2 AND start_time < $3
	ORDER BY start_time`

	rows, err := pool.Query(ctx, query, cityID, from, to)

	if err != nil {
		return nil, fmt.Errorf("load forecast of city_id: %d from %s to %s: %w", cityID, from, to, err)
	}

	hours, err := pgx.CollectRows(rows, pgx.RowToStructByPos[forecastHour])
	if err != nil {
		return nil, fmt.Errorf("read forecasts for city %d: %w", cityID, err)
	}
	return hours, nil
}
