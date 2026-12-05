package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"syscall"

	"github.com/bs-tools/trailrunn.ing/internal/routes"
	"github.com/bs-tools/trailrunn.ing/internal/routing"
	"github.com/bs-tools/trailrunn.ing/internal/services/route"
	"github.com/bs-tools/trailrunn.ing/internal/store"
)

// backfillCover runs the backfill-cover command, which computes the land
// cover along every saved route again, and returns the exit code. Run it
// once the regions have been imported with land cover, e.g. with "Import
// all again" on the map data page: routes saved before then have none, or
// only the forests mapped on OpenStreetMap.
func backfillCover(args []string) int {
	fs := flag.NewFlagSet("backfill-cover", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s backfill-cover [flags]\n\n", os.Args[0])
		fmt.Fprintln(fs.Output(), "Computes the land cover along every saved route again, from the imported regions.")
		fmt.Fprintln(fs.Output())
		fs.PrintDefaults()
	}
	databaseURL := fs.String("database-url", "", "The URL of the postgres database")
	logLevel := fs.String("log-level", "info", "The log level to use")
	logFormat := fs.String("log-format", "text", "The log format: \"text\" for terminals, or \"json\" for Cloud Logging")
	_ = fs.Parse(args)
	if err := setFlagsFromEnv(fs); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to set flags from the environment: %v\n", err)
		return 1
	}
	log, err := newLogger(*logLevel, *logFormat)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to set up logging: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runBackfillCover(ctx, log, *databaseURL); err != nil {
		log.ErrorContext(ctx, "Failed to backfill the land cover of routes", slog.String("error", err.Error()))
		return 1
	}
	return 0
}

func runBackfillCover(ctx context.Context, log *slog.Logger, databaseURL string) error {
	if databaseURL == "" {
		return errors.New("database-url is required")
	}
	dbURL, err := url.Parse(databaseURL)
	if err != nil {
		return fmt.Errorf("failed to parse database-url: %w", err)
	}
	db, err := store.New(ctx, slog.New(slog.DiscardHandler), dbURL)
	if err != nil {
		return fmt.Errorf("failed to create store: %w", err)
	}
	defer db.Close()
	repo, err := routes.NewRepository(log, db)
	if err != nil {
		return err
	}
	_, err = route.BackfillCover(ctx, log, repo, routing.NewRouter(db))
	return err
}
