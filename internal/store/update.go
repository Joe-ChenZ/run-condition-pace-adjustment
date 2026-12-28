package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// Forecaster is what this package needs from a weather client. nws.Client has
// this method, so this package doesn't have to import nws.
type Forecaster interface {
	GetForecast(ctx context.Context, lat, lon float64) ([]pace.ForecastHour, error)
}

// UpdateForecasts fetches and saves the forecast for every city that has a
// profile. If one city fails, the others are still updated.
func UpdateForecasts(ctx context.Context, pool *pgxpool.Pool, client Forecaster) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cities, err := citiesInUse(ctx, pool)
	if err != nil {
		return fmt.Errorf("list cities: %w", err)
	}

	var errs []error
	for _, c := range cities {
		if err := updateCity(ctx, pool, client, c); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// EnsureForecast fetches a city's forecast, unless the next 24 hours are
// already saved. It's for a city that was just picked, so its paces don't have
// to wait for the next UpdateForecasts.
func EnsureForecast(ctx context.Context, pool *pgxpool.Pool, client Forecaster, cityID int) error {
	// Hours are saved in order without gaps, so having the last one is enough.
	lastHour := time.Now().Truncate(time.Hour).Add(23 * time.Hour)
	var saved bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM hourly_forecasts WHERE city_id = $1 AND start_time = $2)`,
		cityID, lastHour).Scan(&saved)
	if err != nil {
		return fmt.Errorf("check forecast for city %d: %w", cityID, err)
	}
	if saved {
		return nil
	}

	c, err := GetCity(ctx, pool, cityID)
	if err != nil {
		return err
	}
	return updateCity(ctx, pool, client, c)
}

// updateCity fetches and saves the forecast for one city.
func updateCity(ctx context.Context, pool *pgxpool.Pool, client Forecaster, c City) error {
	hours, err := client.GetForecast(ctx, c.Lat, c.Lon)
	if err != nil {
		return fmt.Errorf("get forecast for %s: %w", c, err)
	}
	if err := saveForecasts(ctx, pool, c.ID, hours); err != nil {
		return fmt.Errorf("%s: %w", c, err)
	}
	slog.Info("forecast saved", "city", c.String(), "hours", len(hours))
	return nil
}
