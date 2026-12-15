package store_test

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/blob"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/bs-tools/trailrunn.ing/internal/store/storetest"
)

// TestSchemaMarker checks that starting with a marker of the last migration
// doesn't connect to the database, so a start doesn't wake it, and that
// migrating writes the marker.
func TestSchemaMarker(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	marker, err := blob.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Nothing listens on port 1, so connecting fails at once.
	unreachable, err := url.Parse("postgres://postgres:password@127.0.0.1:1/postgres?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}

	// Without a marker, or with one of an older migration, starting
	// migrates, which needs the database.
	if db, err := store.New(ctx, logger, unreachable, store.WithSchemaMarker(marker)); err == nil {
		db.Close()
		t.Fatal("New without a marker started without migrating")
	}
	if err := marker.Put(ctx, store.SchemaMarkerKey, []byte("1"), "text/plain"); err != nil {
		t.Fatal(err)
	}
	if db, err := store.New(ctx, logger, unreachable, store.WithSchemaMarker(marker)); err == nil {
		db.Close()
		t.Fatal("New with an old marker started without migrating")
	}

	// Migrating writes the marker.
	migrated := storetest.New(t)
	u, err := url.Parse(migrated.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.New(ctx, logger, u, store.WithSchemaMarker(marker))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	db.Close()
	data, err := marker.Get(ctx, store.SchemaMarkerKey)
	if err != nil {
		t.Fatalf("getting the marker: %v", err)
	}
	last, err := strconv.Atoi(string(data))
	if err != nil || last < 89 {
		t.Fatalf("got marker %q, want the last migration's version", data)
	}

	// With it, starting doesn't connect.
	db, err = store.New(ctx, logger, unreachable, store.WithSchemaMarker(marker))
	if err != nil {
		t.Fatalf("New with the marker: %v", err)
	}
	db.Close()
}
