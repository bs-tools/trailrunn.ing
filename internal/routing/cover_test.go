package routing_test

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/routing"
	"github.com/bs-tools/trailrunn.ing/internal/store/storetest"
)

// TestCoverWithoutTiles checks that where a region has no land cover
// tiles, as when it was imported before land cover was, or where no raster
// covers it, the cover falls back on the forests on OpenStreetMap.
func TestCoverWithoutTiles(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := context.Background()
	// A trail north through a mapped forest at longitude 10, and one
	// through open ground at longitude 11.
	trail := func(source int64, lng float64) routing.Edge {
		return routing.Edge{
			WayID: source, Source: source, Target: source + 1, Highway: "path", Terrain: geo.TerrainTrail, Name: "Trail",
			Points: []geo.Point{{Lat: 10, Lng: lng}, {Lat: 10.01, Lng: lng}},
		}
	}
	forest := routing.Forest{ID: 1, Ring: []geo.Point{
		{Lat: 9.99, Lng: 9.99}, {Lat: 9.99, Lng: 10.01}, {Lat: 10.03, Lng: 10.01}, {Lat: 10.03, Lng: 9.99}, {Lat: 9.99, Lng: 9.99},
	}}
	bounds := geo.Bounds{MinLat: 9.9, MinLng: 9.9, MaxLat: 10.1, MaxLng: 11.1}
	if _, err := routing.SaveRegion(ctx, db, "forest", bounds, slices.Values([]routing.Edge{trail(1, 10), trail(3, 11)}), nil, []routing.Forest{forest}, nil); err != nil {
		t.Fatalf("SaveRegion: %v", err)
	}
	router := routing.NewRouter(db)
	inForest := []geo.Point{{Lat: 10, Lng: 10}, {Lat: 10.01, Lng: 10}}
	inOpen := []geo.Point{{Lat: 10, Lng: 11}, {Lat: 10.01, Lng: 11}}
	sections, err := router.CoverSections(ctx, [][]geo.Point{inForest, inOpen})
	if err != nil {
		t.Fatalf("CoverSections: %v", err)
	}
	length := geo.Distance(inForest[0], inForest[1])
	if m := geo.CoverMeters(sections[0]); math.Abs(m[geo.CoverForest]-length) > 0.01 {
		t.Errorf("the trail in the forest is %v, want %.0f m of forest", m, length)
	}
	// Without tiles, only forests are known: the rest is unknown, but the
	// sections still cover the whole path.
	if m := geo.CoverMeters(sections[1]); math.Abs(m[geo.CoverUnknown]-length) > 0.01 {
		t.Errorf("the trail in the open is %v, want %.0f m unknown", m, length)
	}

	// FindTrails takes the trails' cover from the forests too.
	trails, err := routing.NewFinder(db).FindTrails(ctx, geo.Point{Lat: 10.005, Lng: 10}, 200, 10)
	if err != nil {
		t.Fatalf("FindTrails: %v", err)
	}
	if len(trails) != 1 || trails[0].Cover != geo.CoverForest || trails[0].ForestFraction != 1 {
		t.Errorf("FindTrails: got %+v, want the trail in forest", trails)
	}

	// Preferring forest still routes where there is no land cover.
	if _, err := router.Route(ctx, routing.Request{From: inOpen[0], To: inOpen[1], Profile: routing.ProfileTrail, PreferForest: true}); err != nil {
		t.Errorf("Route preferring forest: %v", err)
	}
}
