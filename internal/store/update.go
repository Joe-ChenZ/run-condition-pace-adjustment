package store

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// Forecaster is what this package needs from a weather client.
// openmeteo.Client has this method, so this package doesn't have to import it.
type Forecaster interface {
	GetForecast(ctx context.Context, lat, lon float64) ([]pace.ForecastHour, error)
}

// maxForecastAge is how old a saved forecast can be before it's fetched again.
const maxForecastAge = time.Hour

// EnsureForecast fetches a city's forecast, unless the saved one is new enough.
// It's for right before someone needs it: when they open the page, or when their
// alert is due.
func EnsureForecast(ctx context.Context, pool *pgxpool.Pool, client Forecaster, c City) error {
	if c.ForecastAt != nil && time.Since(*c.ForecastAt) < maxForecastAge {
		return nil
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
