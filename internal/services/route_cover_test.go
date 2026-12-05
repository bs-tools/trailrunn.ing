package services_test

import (
	"context"
	"io"
	"log/slog"
	"math"
	"testing"

	geov1 "github.com/bs-tools/trailrunn.ing/internal/gen/geo/v1"
	routesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/routes/v1"
	"github.com/bs-tools/trailrunn.ing/internal/routes"
	"github.com/bs-tools/trailrunn.ing/internal/services/route"
)

func TestRouteCover(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	// checkCover checks that a route's cover, all forest from the fake
	// router, adds up to its distance.
	checkCover := func(r *routesv1.Route) {
		t.Helper()
		distance := r.GetStats().GetDistanceMeters()
		cover := r.GetStats().GetCover()
		if len(cover) != 1 || cover[0].GetCover() != geov1.Cover_COVER_FOREST || cover[0].GetFraction() != 1 ||
			math.Abs(cover[0].GetDistanceMeters()-distance) > 0.1 {
			t.Errorf("got cover %v, want %.0f m of forest", cover, distance)
		}
		sections := r.GetCoverSections()
		if len(sections) != 1 || sections[0].GetStartDistanceMeters() != 0 ||
			math.Abs(sections[0].GetEndDistanceMeters()-distance) > 0.1 {
			t.Errorf("got cover sections %v, want one of forest along the %.0f m", sections, distance)
		}
	}

	preview, err := e.routes.PreviewRoute(ctx, routesv1.PreviewRouteRequest_builder{
		Waypoints:    latLngs(1, 1, 1.002, 1),
		PreferForest: true,
	}.Build())
	if err != nil {
		t.Fatalf("PreviewRoute: %v", err)
	}
	if !preview.GetRoute().GetPreferForest() || !e.router.lastPreferForest() {
		t.Error("the preview didn't prefer forest")
	}
	checkCover(preview.GetRoute())

	created, err := e.routes.CreateRoute(ctx, routesv1.CreateRouteRequest_builder{
		Name: "In the woods",
		Waypoints: routesv1.Waypoints_builder{
			Waypoints:    latLngs(3, 1, 3.002, 1),
			PreferForest: true,
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}
	id := created.GetRoute().GetId()
	// The sections are sent without the points.
	got, err := e.routes.GetRoute(ctx, routesv1.GetRouteRequest_builder{Id: id}.Build())
	if err != nil {
		t.Fatalf("GetRoute: %v", err)
	}
	if !got.GetRoute().GetPreferForest() {
		t.Error("the saved route doesn't prefer forest")
	}
	checkCover(got.GetRoute())
	// Listed routes have the cover in their stats, but not the sections.
	list, err := e.routes.ListRoutes(ctx, routesv1.ListRoutesRequest_builder{}.Build())
	if err != nil {
		t.Fatalf("ListRoutes: %v", err)
	}
	for _, r := range list.GetRoutes() {
		if len(r.GetStats().GetCover()) == 0 || len(r.GetCoverSections()) != 0 {
			t.Errorf("got listed cover %v and sections %v, want the cover only", r.GetStats().GetCover(), r.GetCoverSections())
		}
	}

	// Updating the waypoints without the setting routes legs without it.
	if _, err := e.routes.UpdateRoute(ctx, routesv1.UpdateRouteRequest_builder{
		Id:        id,
		Waypoints: routesv1.Waypoints_builder{Waypoints: latLngs(3, 1, 3.003, 1)}.Build(),
	}.Build()); err != nil {
		t.Fatalf("UpdateRoute: %v", err)
	}
	if e.router.lastPreferForest() {
		t.Error("the updated route still prefers forest")
	}

	// Routes saved before land cover get it from the backfill.
	if _, err := e.db.Exec(ctx, `update routes set stats = stats - 'CoverSections'`); err != nil {
		t.Fatal(err)
	}
	repo, err := routes.NewRepository(slog.New(slog.NewTextHandler(io.Discard, nil)), e.db)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := route.BackfillCover(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), repo, e.router); err != nil || n != 1 {
		t.Fatalf("BackfillCover: got %d, %v, want 1 route", n, err)
	}
	got, err = e.routes.GetRoute(ctx, routesv1.GetRouteRequest_builder{Id: id}.Build())
	if err != nil {
		t.Fatalf("GetRoute: %v", err)
	}
	checkCover(got.GetRoute())
}
