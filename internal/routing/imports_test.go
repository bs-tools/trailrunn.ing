package routing_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/elevation"
	"github.com/bs-tools/trailrunn.ing/internal/errreport"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/routing"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/bs-tools/trailrunn.ing/internal/store/storetest"
	"github.com/jackc/pgx/v5/pgtype"
)

// createImport creates an import reading an extract that doesn't exist, so
// running it fails without a download.
func createImport(t *testing.T, db *store.DB) *routing.ImportRecord {
	t.Helper()
	return createRegionImport(t, db, "test")
}

func createRegionImport(t *testing.T, db *store.DB, region string) *routing.ImportRecord {
	t.Helper()
	extracts := []routing.Extract{{Name: "Testland", URL: filepath.Join(t.TempDir(), "missing.osm.pbf")}}
	bounds := geo.Bounds{MinLat: 46, MinLng: 7, MaxLat: 46.5, MaxLng: 7.5}
	r, err := routing.CreateImport(context.Background(), db, region, bounds, extracts, pgtype.UUID{})
	if err != nil {
		t.Fatalf("CreateImport: %v", err)
	}
	return r
}

func wantImport(t *testing.T, db *store.DB, id pgtype.UUID, state routing.ImportState, message string) {
	t.Helper()
	r, err := routing.GetImport(context.Background(), db, id)
	if err != nil {
		t.Fatalf("GetImport: %v", err)
	}
	if r.State != state || (message != "" && r.Message != message) {
		t.Errorf("got import %s %q, want %s %q", r.State, r.Message, state, message)
	}
}

func TestRunImport(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dem := elevation.NewDEM("http://localhost:0", t.TempDir(), &http.Client{})

	// A region is queued once.
	r := createImport(t, db)
	if _, err := routing.CreateImport(ctx, db, "test", r.Bounds, r.Extracts, pgtype.UUID{}); !errors.Is(err, routing.ErrRegionQueued) {
		t.Errorf("CreateImport: got %v, want ErrRegionQueued", err)
	}

	// A failed import records why, and isn't run again.
	if err := routing.RunImport(ctx, log, errreport.NewLocal(log), nil, db, dem, r.ID); err == nil {
		t.Fatal("RunImport: want an error for a missing extract")
	}
	failed, err := routing.GetImport(ctx, db, r.ID)
	if err != nil || failed.State != routing.ImportFailed || failed.Message == "" || !failed.FinishTime.Valid {
		t.Fatalf("GetImport: %+v %v", failed, err)
	}
	if err := routing.RunImport(ctx, log, errreport.NewLocal(log), nil, db, dem, r.ID); !errors.Is(err, routing.ErrNotQueued) {
		t.Errorf("RunImport: got %v, want ErrNotQueued", err)
	}
	wantImport(t, db, r.ID, routing.ImportFailed, failed.Message)

	// An import running elsewhere, such as one dispatched twice, isn't
	// marked as failed by running it again.
	r = createImport(t, db)
	if _, err := db.Exec(ctx, "update routing_imports set state = 'running', start_time = now() where id = $1", r.ID); err != nil {
		t.Fatal(err)
	}
	if err := routing.RunImport(ctx, log, errreport.NewLocal(log), nil, db, dem, r.ID); !errors.Is(err, routing.ErrNotQueued) {
		t.Errorf("RunImport: got %v, want ErrNotQueued", err)
	}
	wantImport(t, db, r.ID, routing.ImportRunning, "")

	// Another import waits while one runs.
	other := createRegionImport(t, db, "other")
	if err := routing.RunImport(ctx, log, errreport.NewLocal(log), nil, db, dem, other.ID); !errors.Is(err, routing.ErrImportRunning) {
		t.Errorf("RunImport: got %v, want ErrImportRunning", err)
	}
	wantImport(t, db, other.ID, routing.ImportQueued, "")
	for _, id := range []pgtype.UUID{r.ID, other.ID} {
		if _, err := db.Exec(ctx, "update routing_imports set state = 'done' where id = $1", id); err != nil {
			t.Fatal(err)
		}
	}

	// A finished import isn't marked as failed.
	r = createImport(t, db)
	if _, err := db.Exec(ctx, "update routing_imports set state = 'done' where id = $1", r.ID); err != nil {
		t.Fatal(err)
	}
	if err := routing.RunImport(ctx, log, errreport.NewLocal(log), nil, db, dem, r.ID); err == nil {
		t.Error("RunImport: want an error for an import that isn't queued")
	}
	if err := routing.FailImport(ctx, db, r.ID, "too late"); err != nil {
		t.Fatal(err)
	}
	wantImport(t, db, r.ID, routing.ImportDone, "")

	// An import still waiting to run when the server stops is marked as
	// failed.
	r = createImport(t, db)
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	runner := routing.NewLocalRunner(stopped, log, errreport.NewLocal(log), nil, db, dem)
	if err := runner.Run(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	runner.Wait()
	wantImport(t, db, r.ID, routing.ImportFailed, "")

	// The server's runner runs the queue through, one import after another,
	// even when they fail.
	first, second := createRegionImport(t, db, "first"), createRegionImport(t, db, "second")
	runner = routing.NewLocalRunner(ctx, log, errreport.NewLocal(log), nil, db, dem)
	if _, err := routing.StartNextImport(ctx, db, runner); err != nil {
		t.Fatal(err)
	}
	runner.Wait()
	for _, id := range []pgtype.UUID{first.ID, second.ID} {
		got, err := routing.GetImport(ctx, db, id)
		if err != nil || got.State != routing.ImportFailed || !strings.Contains(got.Message, "missing.osm.pbf") {
			t.Errorf("GetImport: got %+v %v, want it failed reading the extract", got, err)
		}
	}
}

// fakeRunner records the imports it's asked to run, failing if err is set.
type fakeRunner struct {
	ids []pgtype.UUID
	err error
}

func (f *fakeRunner) Run(_ context.Context, id pgtype.UUID) error {
	f.ids = append(f.ids, id)
	return f.err
}

func TestImportQueue(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := context.Background()

	// Imports queue up and are handed to the runner one at a time, in the
	// order they were queued.
	first := createRegionImport(t, db, "first")
	second := createRegionImport(t, db, "second")
	third := createRegionImport(t, db, "third")
	runner := &fakeRunner{}
	next, err := routing.StartNextImport(ctx, db, runner)
	if err != nil || next == nil || next.ID != first.ID || len(runner.ids) != 1 {
		t.Fatalf("StartNextImport: got %+v %v and runs %v, want the first import", next, err, runner.ids)
	}
	pending, err := routing.PendingRegions(ctx, db)
	if err != nil || len(pending) != 3 || !pending["second"] {
		t.Errorf("PendingRegions: got %v %v, want all three", pending, err)
	}

	// Nothing else starts while it's dispatched or running, even when asked
	// at once.
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if next, err := routing.DispatchNextImport(ctx, db); err != nil || next != nil {
				t.Errorf("DispatchNextImport: got %+v %v, want nothing", next, err)
			}
		})
	}
	wg.Wait()
	if _, err := db.Exec(ctx, "update routing_imports set state = 'running', start_time = now() where id = $1", first.ID); err != nil {
		t.Fatal(err)
	}
	if next, err := routing.StartNextImport(ctx, db, runner); err != nil || next != nil || len(runner.ids) != 1 {
		t.Errorf("StartNextImport while running: got %+v %v and runs %v, want nothing", next, err, runner.ids)
	}

	// Once it finishes, the next starts. An import that fails to start is
	// recorded as failed, and those after it wait for the next try.
	if _, err := db.Exec(ctx, "update routing_imports set state = 'done' where id = $1", first.ID); err != nil {
		t.Fatal(err)
	}
	runner.err = errors.New("the job is down")
	if next, err := routing.StartNextImport(ctx, db, runner); err == nil || next != nil {
		t.Errorf("StartNextImport: got %+v %v, want an error", next, err)
	}
	wantImport(t, db, second.ID, routing.ImportFailed, "failed to start the import")
	wantImport(t, db, third.ID, routing.ImportQueued, "")
	runner.err = nil
	if next, err := routing.StartNextImport(ctx, db, runner); err != nil || next == nil || next.ID != third.ID {
		t.Errorf("StartNextImport: got %+v %v, want the third import", next, err)
	}

	// A region can be queued again once its import has started.
	if _, err := db.Exec(ctx, "update routing_imports set state = 'running', start_time = now() where id = $1", third.ID); err != nil {
		t.Fatal(err)
	}
	createRegionImport(t, db, "third")
}

func TestStaleImports(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := context.Background()

	// An import waiting its turn in the queue doesn't go stale.
	queued := createImport(t, db)
	if _, err := db.Exec(ctx, "update routing_imports set create_time = create_time - interval '1 day' where id = $1", queued.ID); err != nil {
		t.Fatal(err)
	}
	if stale, err := routing.FailStaleImports(ctx, db); err != nil || len(stale) != 0 {
		t.Errorf("FailStaleImports: got %v %v, want none", stale, err)
	}

	// An import dispatched a few minutes ago never started.
	if _, err := db.Exec(ctx, "update routing_imports set dispatch_time = now() - interval '10 minutes' where id = $1", queued.ID); err != nil {
		t.Fatal(err)
	}
	stale, err := routing.FailStaleImports(ctx, db)
	if err != nil || len(stale) != 1 || stale[0].ID != queued.ID {
		t.Fatalf("FailStaleImports: got %v %v, want the queued import", stale, err)
	}
	if pending, err := routing.PendingRegions(ctx, db); err != nil || len(pending) != 0 {
		t.Errorf("PendingRegions: got %v %v, want none", pending, err)
	}
	wantImport(t, db, queued.ID, routing.ImportFailed, "the import didn't start")

	// An import running for an hour stopped without recording its result.
	running := createImport(t, db)
	if _, err := db.Exec(ctx, "update routing_imports set state = 'running', start_time = current_timestamp - interval '30 minutes' where id = $1", running.ID); err != nil {
		t.Fatal(err)
	}
	if stale, err := routing.FailStaleImports(ctx, db); err != nil || len(stale) != 0 {
		t.Errorf("FailStaleImports: got %v %v, want none", stale, err)
	}
	if pending, err := routing.PendingRegions(ctx, db); err != nil || !pending["test"] {
		t.Errorf("PendingRegions: got %v %v, want the running import's region", pending, err)
	}
	if _, err := db.Exec(ctx, "update routing_imports set start_time = current_timestamp - interval '2 hours' where id = $1", running.ID); err != nil {
		t.Fatal(err)
	}
	stale, err = routing.FailStaleImports(ctx, db)
	if err != nil || len(stale) != 1 || stale[0].ID != running.ID || stale[0].Message != "the import stopped without finishing" {
		t.Fatalf("FailStaleImports: got %v %v, want the running import", stale, err)
	}
	imports, err := routing.ListImports(ctx, db, 10)
	if err != nil || len(imports) != 2 {
		t.Fatalf("ListImports: %v %v", imports, err)
	}
	if imports[0].State != routing.ImportFailed || imports[0].Message != "the import stopped without finishing" || !imports[0].FinishTime.Valid {
		t.Errorf("got import %+v, want it failed", imports[0])
	}
}
