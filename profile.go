package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type profile struct {
	ID        string
	CityID    int
	Topic     string
	NotifyAt  string // "06:00", in the city's time zone
	PacesSecs []int  // target paces, seconds per mile
}

var errProfileNotFound = errors.New("profile not found")

func createProfile(ctx context.Context, pool *pgxpool.Pool, cityID int, notifyAt string, pacesSecs []int) (profile, error) {
	p := profile{
		ID:        rand.Text(), // crypto/rand, not math/rand
		CityID:    cityID,
		Topic:     "runs-" + rand.Text(),
		NotifyAt:  notifyAt,
		PacesSecs: pacesSecs,
	}
	_, err := pool.Exec(ctx, `
                INSERT INTO profiles (id, city_id, topic, notify_at, paces_secs)
                VALUES ($1, $2, $3, $4, $5)`,
		p.ID, p.CityID, p.Topic, p.NotifyAt, p.PacesSecs)
	if err != nil {
		return profile{}, fmt.Errorf("create profile: %w", err)
	}
	return p, nil
}

func getProfile(ctx context.Context, pool *pgxpool.Pool, profileID string) (profile, error) {
	query := `
		SELECT id, city_id, topic, to_char(notify_at, 'HH24:MI'), paces_secs
		FROM profiles
		WHERE id = $1`

	var p profile
	err := pool.QueryRow(ctx, query, profileID).Scan(&p.ID, &p.CityID, &p.Topic, &p.NotifyAt, &p.PacesSecs)
	if errors.Is(err, pgx.ErrNoRows) {
		return profile{}, errProfileNotFound
	}
	if err != nil {
		return profile{}, fmt.Errorf("get profile: %w", err)
	}
	return p, nil
}
