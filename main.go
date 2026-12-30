package main

import (
	"cmp"
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the time zone list, because small server images don't have it

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/alerts"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/api"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/nws"
	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/push"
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
		slog.Info(
			"update finished",
			"took",
			time.Since(start),
			"next",
			start.Add(time.Hour).Format("3:04 PM"),
		)

		select {
		case <-ticker.C: // an hour passed, go around again
		case <-ctx.Done(): // asked to stop
			log.Print("shutting down")
			return
		}
	}
}

// newNotifier returns nil if there are no keys: the server then runs without alerts.
func newNotifier(httpClient *http.Client) api.Notifier {
	public, private := os.Getenv("VAPID_PUBLIC_KEY"), os.Getenv("VAPID_PRIVATE_KEY")
	if public == "" || private == "" {
		slog.Warn("alerts are off: VAPID_PUBLIC_KEY or VAPID_PRIVATE_KEY is not set")
		return nil
	}
	subject := os.Getenv("VAPID_SUBJECT")
	if subject == "" {
		subject = "https://example.com" // good enough for development
	}
	return push.NewClient(public, private, subject, httpClient)
}

// setUpLogs adds the file and line to each log line, such as
// source=internal/api/api.go:176.
func setUpLogs() {
	_, thisFile, _, _ := runtime.Caller(0) // the full path of main.go
	root := filepath.Dir(thisFile) + "/"

	shorten := func(_ []string, a slog.Attr) slog.Attr {
		if src, ok := a.Value.Any().(*slog.Source); ok {
			src.File = strings.TrimPrefix(src.File, root)
		}
		return a
	}
	options := &slog.HandlerOptions{AddSource: true, ReplaceAttr: shorten}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, options)))
}

func main() {
	setUpLogs()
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
	if err := store.AddCities(ctx, pool); err != nil {
		log.Fatal(err)
	}

	httpClient := &http.Client{Timeout: 10 * time.Second}
	client := nws.NewClient(nwsBaseURL, httpClient)
	go runForecastJob(app_ctx, pool, client)

	notifier := newNotifier(httpClient)
	if notifier != nil {
		go alerts.Run(app_ctx, pool, notifier)
	}

	port := cmp.Or(os.Getenv("PORT"), "8080") // hosts choose the port
	srv := &http.Server{Addr: ":" + port, Handler: api.Handler(pool, client, notifier)}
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
