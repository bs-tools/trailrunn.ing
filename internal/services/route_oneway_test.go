package services_test

import (
	"context"
	"testing"

	routesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/routes/v1"
)

func TestRouteWrongWayWarnings(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	wrongWays := func(waypoints ...float64) []*routesv1.RouteWarning {
		t.Helper()
		resp, err := e.routes.PreviewRoute(ctx, routesv1.PreviewRouteRequest_builder{
			Waypoints: latLngs(waypoints...),
			Profile:   routesv1.RoutingProfile_ROUTING_PROFILE_TRAIL,
		}.Build())
		if err != nil {
			t.Fatalf("PreviewRoute: %v", err)
		}
		var found []*routesv1.RouteWarning
		for _, w := range resp.GetRoute().GetWarnings() {
			if w.GetKind() == routesv1.RouteWarningKind_ROUTE_WARNING_KIND_WRONG_WAY {
				found = append(found, w)
			}
		}
		return found
	}

	// Up the trail, northward, is its direction.
	if w := wrongWays(1, oneWayLng, 1.002, oneWayLng); len(w) != 0 {
		t.Errorf("got warnings %v going the trail's way, want none", w)
	}
	// Down it is the wrong way, which is routed and warned about.
	w := wrongWays(1.002, oneWayLng, 1, oneWayLng)
	const want = "Km 0.0-0.2 goes along Pseudo-Tsuga, a one way trail, the wrong way. " +
		"One way trails are mostly downhill mountain bike trails: watch for riders coming down, or run the loop the other way."
	if len(w) != 1 || w[0].GetMessage() != want || w[0].GetStartDistanceMeters() != 0 || w[0].GetEndDistanceMeters() < 220 {
		t.Errorf("got warnings %v going against the trail, want one for the leg", w)
	}
	// Up and back down, the leg back is the one up reversed, which goes the
	// wrong way along the trail.
	w = wrongWays(1, oneWayLng, 1.002, oneWayLng, 1, oneWayLng)
	if len(w) != 1 || w[0].GetStartDistanceMeters() < 220 || w[0].GetEndDistanceMeters() < 440 {
		t.Errorf("got warnings %v up and back, want one for the way back", w)
	}
}
