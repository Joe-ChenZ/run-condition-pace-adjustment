package store

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Profile struct {
	ID        string
	CityID    int
	Topic     string
	NotifyAt  string // "06:00", in the city's time zone
	PacesSecs []int  // target paces, seconds per mile
	Timezone  string // such as America/Chicago, empty if not set yet
}

var ErrProfileNotFound = errors.New("profile not found")
var ErrUnknownCity = errors.New("unknown city")

// isForeignKeyViolation reports whether Postgres rejected an ID that isn't in
// the table it points to, such as a city_id that isn't in cities.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func CreateProfile(
	ctx context.Context,
	pool *pgxpool.Pool,
	cityID int,
	notifyAt string,
	pacesSecs []int,
) (Profile, error) {
	p := Profile{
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
	if isForeignKeyViolation(err) {
		return Profile{}, ErrUnknownCity
	}
	if err != nil {
		return Profile{}, fmt.Errorf("create profile: %w", err)
	}
	return p, nil
}

func GetProfile(ctx context.Context, pool *pgxpool.Pool, profileID string) (Profile, error) {
	query := `
		SELECT id, city_id, topic, to_char(notify_at, 'HH24:MI'),  coalesce(timezone, ''), paces_secs
		FROM profiles
		WHERE id = $1`

	var p Profile
	err := pool.QueryRow(ctx, query, profileID).
		Scan(&p.ID, &p.CityID, &p.Topic, &p.NotifyAt, &p.Timezone, &p.PacesSecs)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrProfileNotFound
	}
	if err != nil {
		return Profile{}, fmt.Errorf("get profile: %w", err)
	}
	return p, nil
}

func DeleteProfile(ctx context.Context, pool *pgxpool.Pool, profileID string) error {
	result, err := pool.Exec(ctx, `DELETE FROM profiles WHERE id = $1`, profileID)
	if err != nil {
		return fmt.Errorf("delete profile: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrProfileNotFound
	}
	return nil
}

func UpdateProfile(
	ctx context.Context,
	pool *pgxpool.Pool,
	profileID string,
	cityID int,
	paces []int,
) error {

	query := `UPDATE profiles SET city_id = $1, paces_secs = $2 WHERE id = $3`
	result, err := pool.Exec(ctx, query, cityID, paces, profileID)
	if isForeignKeyViolation(err) {
		return ErrUnknownCity
	}
	if err != nil {
		return fmt.Errorf("update profile: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrProfileNotFound
	}
	return nil
}

func UpdateNotificationTime(
	ctx context.Context,
	pool *pgxpool.Pool,
	profileID string,
	notificationTime string,
	timezone string,
) error {

	query := `UPDATE profiles SET notify_at = $1, timezone = $2 WHERE id = $3`
	result, err := pool.Exec(ctx, query, notificationTime, timezone, profileID)
	if err != nil {
		return fmt.Errorf("update notification time/timezone: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrProfileNotFound
	}
	return nil
}

func SetNextNotify(ctx context.Context, pool *pgxpool.Pool, profileID string, nextNotifyAt time.Time) error {
	query := `UPDATE profiles SET next_notify_at = $1 WHERE id = $2`
	_, err := pool.Exec(ctx, query, nextNotifyAt, profileID)
	if err != nil {
		return fmt.Errorf("update next_notify_at: %w", err)
	}

	return nil
}
