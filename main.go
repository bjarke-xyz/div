package main

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// tzdata is embedded so Europe/Copenhagen resolves in a distroless image.
	// TV2 and DMI report local wall-clock time, so without it every forecast
	// timestamp would be wrong.
	_ "time/tzdata"

	"github.com/bjarke-xyz/div/internal/cache"
	"github.com/bjarke-xyz/div/internal/clock"
	"github.com/bjarke-xyz/div/internal/fooddays"
	"github.com/bjarke-xyz/div/internal/fuelprices"
	"github.com/bjarke-xyz/div/internal/fuelprices/fuel"
	"github.com/bjarke-xyz/div/internal/httpx"
	"github.com/bjarke-xyz/div/internal/jobmetrics"
	"github.com/bjarke-xyz/div/internal/logging"
	"github.com/bjarke-xyz/div/internal/server"
	"github.com/bjarke-xyz/div/internal/stonks"
	"github.com/bjarke-xyz/div/internal/va"
	_ "modernc.org/sqlite"
)

// dist is the built frontend. It is not in git, so `go build` needs
// `npm run build` to have run first; the Makefile's build target does both.
//
//go:embed all:dist
var distFS embed.FS

//go:embed schema.sql
var schema string

func main() {
	logging.Setup()
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		dbPath           = env("DB_PATH", "./div.db")
		port             = env("PORT", "3000")
		owmAPIKey        = os.Getenv("OWM_API_KEY")
		jobKey           = os.Getenv("JOB_KEY")
		stonksJobKey     = os.Getenv("STONKS_JOB_KEY")
		fuelpricesJobKey = os.Getenv("FUELPRICES_JOB_KEY")
	)
	if owmAPIKey == "" {
		slog.Warn("OWM_API_KEY is not set; the owm source and /api/va/sun will be empty")
	}
	// Each site keeps its own key, so the cron-job.org jobs did not have to
	// change when the sites moved in here.
	for name, key := range map[string]string{"JOB_KEY": jobKey, "STONKS_JOB_KEY": stonksJobKey, "FUELPRICES_JOB_KEY": fuelpricesJobKey} {
		if key == "" {
			slog.Warn(name + " is not set; its job endpoint will reject every request")
		}
	}

	// WAL so a slow scrape being written does not block readers, and
	// busy_timeout to absorb the contention that remains. _time_format=sqlite
	// because stonks binds time.Time: without it the driver writes
	// time.Time.String(), which parses back nowhere.
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_time_format=sqlite")
	if err != nil {
		return err
	}
	defer db.Close()

	// The schema is idempotent, so it is replayed on every boot instead of
	// being migrated.
	if _, err := db.Exec(schema); err != nil {
		return err
	}

	dist, err := fs.Sub(distFS, "dist")
	if err != nil {
		return err
	}

	c := cache.New(db)
	if err := c.DeleteExpired(context.Background()); err != nil {
		slog.Error("cache sweep failed", "error", err)
	}

	// One binary, four sites, told apart by host. Caddy sends all four
	// domains here; anything unrecognised is div.
	store := fuel.NewStore(db)
	handler := http.NewServeMux()
	handler.Handle("/", httpx.ByHost(map[string]http.Handler{
		"stonks":     stonks.New(db, c, stonksJobKey).Handler(),
		"fuelprices": fuelprices.New(store, fuel.NewFetcher(store), fuelpricesJobKey).Handler(),
		"time":       clock.Handler(),
	}, server.New(va.NewService(c, owmAPIKey), fooddays.NewService(c), jobKey, dist).Handler()))
	// For the uptime monitor, on every host. Deliberately touches nothing: it
	// answers whether the process serves requests, not whether upstreams work.
	handler.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           httpx.Log(handler),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go serveMetrics()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	slog.Info("listening", "addr", srv.Addr, "db", dbPath)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// serveMetrics serves the job metrics on :9091, where Caddy proxies Alloy's scrape.
func serveMetrics() {
	if err := http.ListenAndServe(":9091", jobmetrics.Handler()); err != nil {
		slog.Error("metrics server stopped", "error", err)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
