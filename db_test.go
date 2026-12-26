package main

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	name := "test_" + strings.ToLower(rand.Text()) // crypto/rand

	cfg, err := pgxpool.ParseConfig(url)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+name+" CASCADE")
		assert.NoError(t, err)
		pool.Close()
	})

	_, err = pool.Exec(t.Context(), "CREATE SCHEMA "+name)
	require.NoError(t, err)
	require.NoError(t, createTables(t.Context(), pool))
	return pool
}

// func addFakeLocations()

func TestUpdateForecasts(t *testing.T) {
	db := testDB(t)

	// add fake locations
	_, err := db.Exec(t.Context(),
		`INSERT INTO cities (name, lat, lon, timezone) VALUES ($1, $2, $3, $4)`,
		"fake", 30, -30, "UTC")
	require.NoError(t, err)

	err = updateForecasts(t.Context(), db, fakeNWS(t))
	require.NoError(t, err)

	var count int
	err = db.QueryRow(t.Context(), `SELECT count(*) FROM hourly_forecasts`).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 3, count) // houston, austin and fake, one hour each
}
