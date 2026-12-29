// Package store saves and loads data in Postgres.
package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

//go:embed schema.sql
var schema string

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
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

// CreateTables creates any missing tables. It doesn't change existing ones.
func CreateTables(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, schema); err != nil {
		return fmt.Errorf("create tables: %w", err)
	}
	return nil
}

type City struct {
	ID         int
	Name       string
	State      string // such as TX
	Lat, Lon   float64
	Timezone   string
	ForecastAt *time.Time // nullable
}

// String returns the name with the state, such as "Austin, TX", because
// several states have an Austin.
func (c City) String() string {
	return c.Name + ", " + c.State
}

// citiesInUse returns the cities that at least one profile uses.
func citiesInUse(ctx context.Context, pool *pgxpool.Pool) ([]City, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, name, state, lat, lon, timezone, forecast_at FROM cities
		WHERE id IN (SELECT city_id FROM profiles)
		ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query cities: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[City])
}

// GetCity returns one city.
func GetCity(ctx context.Context, pool *pgxpool.Pool, id int) (City, error) {
	var c City
	err := pool.QueryRow(ctx, `SELECT id, name, state, lat, lon, timezone, forecast_at FROM cities WHERE id = $1`, id).
		Scan(&c.ID, &c.Name, &c.State, &c.Lat, &c.Lon, &c.Timezone, &c.ForecastAt)
	if err != nil {
		return City{}, fmt.Errorf("get city %d: %w", id, err)
	}
	return c, nil
}

// ErrUnknownCity means that a city isn't in the list.
var ErrUnknownCity = errors.New("unknown city")

// FindCity returns the city with a name such as "Austin, TX", ignoring case.
func FindCity(ctx context.Context, pool *pgxpool.Pool, text string) (City, error) {
	name, state, _ := strings.Cut(text, ",")
	rows, err := pool.Query(ctx, `
		SELECT id, name, state, lat, lon, timezone, forecast_at FROM cities
		WHERE lower(name) = lower($1) AND lower(state) = lower($2)`,
		strings.TrimSpace(name), strings.TrimSpace(state))
	if err != nil {
		return City{}, fmt.Errorf("find city: %w", err)
	}
	c, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[City])
	if errors.Is(err, pgx.ErrNoRows) {
		return City{}, ErrUnknownCity
	}
	if err != nil {
		return City{}, fmt.Errorf("find city: %w", err)
	}
	return c, nil
}

const upsertForecast = `
        INSERT INTO hourly_forecasts (city_id, start_time, temp_f, dew_point_f)
        VALUES ($1, $2, $3, $4)
        ON CONFLICT (city_id, start_time) DO UPDATE
        SET temp_f = excluded.temp_f, dew_point_f = excluded.dew_point_f`

func saveForecasts(
	ctx context.Context,
	pool *pgxpool.Pool,
	cityID int,
	hours []pace.ForecastHour,
) error {
	batch := &pgx.Batch{}
	for _, h := range hours {
		batch.Queue(upsertForecast, cityID, h.Start, h.TempF, h.DewPointF)
	}
	// update the last updated time for a city
	batch.Queue(`UPDATE cities SET forecast_at = now() WHERE id = $1`, cityID)
	if err := pool.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("save forecasts: %w", err)
	}
	return nil
}

// LoadForecasts returns a city's hours in order, starting at from and stopping before to.
func LoadForecasts(
	ctx context.Context,
	pool *pgxpool.Pool,
	cityID int,
	from time.Time,
	to time.Time,
) ([]pace.ForecastHour, error) {
	query := `
	SELECT start_time, temp_f, dew_point_f
	FROM hourly_forecasts
	WHERE city_id = $1 AND start_time >= $2 AND start_time < $3
	ORDER BY start_time`

	rows, err := pool.Query(ctx, query, cityID, from, to)

	if err != nil {
		return nil, fmt.Errorf(
			"load forecast of city_id: %d from %s to %s: %w",
			cityID,
			from,
			to,
			err,
		)
	}

	hours, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pace.ForecastHour])
	if err != nil {
		return nil, fmt.Errorf("read forecasts for city %d: %w", cityID, err)
	}
	return hours, nil
}

// DueProfile is someone whose alert should go out now.
type DueProfile struct {
	ProfileID string
	CityID    int
	NotifyAt  string // these two are for planning the next alert
	Timezone  string
}

func ClaimDue(ctx context.Context, pool *pgxpool.Pool) ([]DueProfile, error) {
	query := `
	UPDATE profiles SET next_notify_at = now() + interval '5 minutes'
	WHERE id IN (
        SELECT id FROM profiles WHERE next_notify_at <= now()
        ORDER BY next_notify_at LIMIT 100
        FOR UPDATE SKIP LOCKED
	)
	RETURNING id, city_id, to_char(notify_at, 'HH24:MI'), coalesce(timezone, '')`

	rows, err := pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("claim due profiles: %w", err)
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[DueProfile])
	if err != nil {
		return nil, fmt.Errorf("claim due profiles: %w", err)
	}

	return due, nil
}
