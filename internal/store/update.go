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

// forecaster is what UpdateForecasts needs from a weather client. nws.Client
// has this method, so this package doesn't have to import nws.
type forecaster interface {
	GetForecast(ctx context.Context, lat, lon float64) ([]pace.ForecastHour, error)
}

// UpdateForecasts fetches and saves the forecast for every city. If one city
// fails, the others are still updated.
func UpdateForecasts(ctx context.Context, pool *pgxpool.Pool, client forecaster) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cities, err := listCities(ctx, pool)
	if err != nil {
		return fmt.Errorf("list cities: %w", err)
	}

	var errs []error
	for _, c := range cities {
		hours, err := client.GetForecast(ctx, c.Lat, c.Lon)
		if err != nil {
			errs = append(errs, fmt.Errorf("get forecast for %s: %w", c.Name, err))
			continue
		}
		if err := saveForecasts(ctx, pool, c.ID, hours); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Name, err))
			continue
		}

		slog.Info("forecast saved", "city", c.Name, "hours", len(hours))
	}
	return errors.Join(errs...)
}
