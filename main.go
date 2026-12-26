package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/nws"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/store"
)

const nwsBaseURL = "https://api.weather.gov"

func runForecastJob(ctx context.Context, pool *pgxpool.Pool, client *nws.Client) {

	// open the database, create tables, build the NWS client

	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		start := time.Now()
		if err := store.UpdateForecasts(ctx, pool, client); err != nil {
			slog.Error("update forecasts", "error", err)
		}
		slog.Info("update finished", "took", time.Since(start), "next", start.Add(time.Hour).Format("3:04 PM"))

		select {
		case <-ticker.C: // an hour passed, go around again
		case <-ctx.Done(): // asked to stop
			log.Print("shutting down")
			return
		}
	}
}

// type app struct {
// 	pool *pgxpool.Pool
// }

// func (a *app) getPaces(w http.ResponseWriter, r *http.Request) {
// 	id := r.PathValue("id")
// 	// use a.pool and r.Context() to load the profile and its forecast
// }

func main() {
	app_ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// open and connect to DB
	pool, err := store.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := store.CreateTables(ctx, pool); err != nil {
		log.Fatal(err)
	}

	// topic := os.Getenv("NTFY_TOPIC")
	// if topic == "" {
	// 	log.Fatal("NTFY_TOPIC is not set")
	// }

	httpClient := &http.Client{Timeout: 10 * time.Second}
	client := nws.NewClient(nwsBaseURL, httpClient)
	go runForecastJob(app_ctx, pool, client)

	mux := http.NewServeMux()
	// mux.HandleFunc("POST /profiles", app.createProfile)
	// mux.HandleFunc("GET /profiles/{id}/paces", app.getPaces)

	srv := &http.Server{Addr: ":8080", Handler: mux}
	// ListenAndServe blocks, so it runs in its own goroutine while main waits below.
	go func() {
		slog.Info("server starting", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err) // such as the port already being in use
		}
	}()

	<-app_ctx.Done() // wait here until Ctrl+C or docker stop
	slog.Info("server shutting down")

	// app_ctx is already canceled, so the time limit needs a fresh context.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil { // lets requests in progress finish
		slog.Error("server shutdown", "error", err)
	}
}

// locationAlert returns the message for one location, or "" if it isn't hot
// enough right now to be worth one.
// func locationAlert(ctx context.Context, client *nwsClient, loc Location) (string, error) {
// 	hours, err := client.getForecast(ctx, loc)
// 	if err != nil {
// 		return "", fmt.Errorf("get forecast: %w", err)
// 	}
// 	if len(hours) == 0 {
// 		return "", errors.New("forecast has no hours")
// 	}

// 	now, err := hours[0].conditions()
// 	if err != nil {
// 		return "", fmt.Errorf("read conditions: %w", err)
// 	}
// 	if !needsAlert(now) {
// 		log.Printf("%s: temp + dew point is %.0f, no alert", loc.Name, now.heatSum())
// 		return "", nil
// 	}

// 	blocks, err := groupByPace(basePace, restOfDay(hours))
// 	if err != nil {
// 		return "", fmt.Errorf("group paces: %w", err)
// 	}
// 	return formatMessage(loc.Name, blocks), nil
// }
