package demo_test

import (
	"context"
	"io"
	"log/slog"
	"math"
	"net/http"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/demo"
	"github.com/bs-tools/trailrunn.ing/internal/elevation"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/routing"
	"github.com/bs-tools/trailrunn.ing/internal/store/storetest"
)

// Points on the trails of Diamond Head, north of Squamish, which cross a
// cut block logged in 2007: Seppuku runs down through it, and Hornets Nest
// beside it in the trees, but for a short connector at its bottom.
var (
	seppukuTop     = geo.Point{Lat: 49.73076, Lng: -123.08172}
	seppukuBottom  = geo.Point{Lat: 49.72773, Lng: -123.07566}
	seppukuMiddle  = geo.Point{Lat: 49.7292, Lng: -123.0785}
	hornetsTop     = geo.Point{Lat: 49.72883, Lng: -123.08009}
	hornetsBottom  = geo.Point{Lat: 49.72764, Lng: -123.0788}
	connectorStart = geo.Point{Lat: 49.72772, Lng: -123.07695}
	mojoBottom     = geo.Point{Lat: 49.73061, Lng: -123.08353}
	powerHoodsTop  = geo.Point{Lat: 49.7274, Lng: -123.07512}
)

// TestCover checks the land cover of the demo region against what's on the
// ground at Diamond Head.
func TestCover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := storetest.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dem := elevation.NewDEM("http://invalid.test", t.TempDir(), &http.Client{})
	if err := demo.Load(ctx, log, db, dem); err != nil {
		t.Fatalf("Load: %v", err)
	}
	router := routing.NewRouter(db)
	route := func(from, to geo.Point, preferForest bool) []geo.Point {
		t.Helper()
		path, err := router.Route(ctx, routing.Request{From: from, To: to, Profile: routing.ProfileTrail, PreferForest: preferForest})
		if err != nil {
			t.Fatalf("Route: %v", err)
		}
		return path.Points
	}
	cover := func(path []geo.Point) map[geo.Cover]float64 {
		t.Helper()
		sections, err := router.CoverSections(ctx, [][]geo.Point{path})
		if err != nil {
			t.Fatalf("CoverSections: %v", err)
		}
		// The sections cover the whole path, without gaps or overlaps.
		end := 0.0
		for _, s := range sections[0] {
			if s.StartMeters != end || s.EndMeters <= s.StartMeters {
				t.Errorf("got sections %+v, want them end to end", sections[0])
			}
			end = s.EndMeters
		}
		dists := geo.CumulativeDistances(path)
		if total := dists[len(dists)-1]; math.Abs(end-total) > 0.01 {
			t.Errorf("the sections end at %.1f m, want at the path's end at %.1f m", end, total)
		}
		return geo.CoverMeters(sections[0])
	}
	passes := func(path []geo.Point, p geo.Point) bool {
		for _, q := range path {
			if geo.Distance(p, q) < 30 {
				return true
			}
		}
		return false
	}

	seppuku := route(seppukuTop, seppukuBottom, false)
	if m := cover(seppuku); m[geo.CoverClearcut] < 250 {
		t.Errorf("Seppuku has %.0f m of clear cut, want the cut block's 300 m or so (%v)", m[geo.CoverClearcut], m)
	}
	if m := cover(route(hornetsTop, hornetsBottom, false)); m[geo.CoverForest] < 0.9*(m[geo.CoverForest]+m[geo.CoverClearcut]+m[geo.CoverOpen]) {
		t.Errorf("the top of Hornets Nest is %v, want forest", m)
	}
	if m := cover(route(connectorStart, seppukuBottom, false)); m[geo.CoverClearcut] < 50 {
		t.Errorf("the connector at the bottom of Hornets Nest is %v, want its short clear cut", m)
	}

	// Preferring forest takes Hornets Nest rather than Seppuku down to
	// Power-Hoods.
	direct := route(mojoBottom, powerHoodsTop, false)
	forest := route(mojoBottom, powerHoodsTop, true)
	if !passes(direct, seppukuMiddle) {
		t.Error("the route from Mojo to Power-Hoods doesn't take Seppuku, want the shortest way")
	}
	if !passes(forest, hornetsTop) || passes(forest, seppukuMiddle) {
		t.Error("the route preferring forest doesn't take Hornets Nest instead of Seppuku")
	}
	if d, f := cover(direct), cover(forest); f[geo.CoverClearcut] >= d[geo.CoverClearcut] {
		t.Errorf("preferring forest has %.0f m of clear cut, want less than the %.0f m without", f[geo.CoverClearcut], d[geo.CoverClearcut])
	}

	// FindTrails reports the cover of the trails.
	trails, err := routing.NewFinder(db).FindTrails(ctx, hornetsTop, 100, 20)
	if err != nil {
		t.Fatalf("FindTrails: %v", err)
	}
	found := false
	for _, trail := range trails {
		if trail.Name == "Hornets Nest" {
			found = true
			if trail.Cover != geo.CoverForest || trail.ForestFraction < 0.7 {
				t.Errorf("Hornets Nest is %q, %.0f%% forest, want forest", trail.Cover, trail.ForestFraction*100)
			}
		}
	}
	if !found {
		t.Error("FindTrails doesn't find Hornets Nest")
	}
}
