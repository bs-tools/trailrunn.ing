package services_test

import (
	"context"
	"strings"
	"testing"

	routesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/routes/v1"
)

func TestRouteMajorRoadCrossings(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	detours := func(route *routesv1.Route) []*routesv1.RouteWarning {
		var found []*routesv1.RouteWarning
		for _, w := range route.GetWarnings() {
			if w.GetKind() == routesv1.RouteWarningKind_ROUTE_WARNING_KIND_LONG_DETOUR {
				found = append(found, w)
			}
		}
		return found
	}
	eastmost := func(route *routesv1.Route) float64 {
		east := -180.0
		for _, p := range route.GetPoints() {
			east = max(east, p.GetLng())
		}
		return east
	}
	preview := func(avoid bool, profile routesv1.RoutingProfile) *routesv1.Route {
		t.Helper()
		resp, err := e.routes.PreviewRoute(ctx, routesv1.PreviewRouteRequest_builder{
			Waypoints:               latLngs(1, 1, 1.002, 1),
			Profile:                 profile,
			IncludePoints:           true,
			AvoidMajorRoadCrossings: avoid,
		}.Build())
		if err != nil {
			t.Fatalf("PreviewRoute: %v", err)
		}
		return resp.GetRoute()
	}

	// Waypoints about 220 m apart are routed straight between, without
	// warnings.
	direct := preview(false, routesv1.RoutingProfile_ROUTING_PROFILE_TRAIL)
	if direct.GetAvoidMajorRoadCrossings() || eastmost(direct) > 1.0001 || len(direct.GetWarnings()) != 0 {
		t.Errorf("got route avoiding crossings %v to longitude %v with warnings %v, want a direct route without",
			direct.GetAvoidMajorRoadCrossings(), eastmost(direct), direct.GetWarnings())
	}

	// Avoiding crossings, the same leg is routed again rather than reused,
	// around the road, a detour the route warns about.
	calls := e.router.routeCallCount()
	around := preview(true, routesv1.RoutingProfile_ROUTING_PROFILE_TRAIL)
	if n := e.router.routeCallCount() - calls; n != 1 {
		t.Errorf("routed %d legs, want the leg routed again avoiding crossings", n)
	}
	if !around.GetAvoidMajorRoadCrossings() || eastmost(around) < 1.009 {
		t.Errorf("got route avoiding crossings %v to longitude %v, want it around the road", around.GetAvoidMajorRoadCrossings(), eastmost(around))
	}
	if d := detours(around); len(d) != 1 || d[0].GetWaypointIndex() != 0 || d[0].GetStartDistanceMeters() != 0 ||
		!strings.Contains(d[0].GetMessage(), "The leg from waypoint 1 to 2, km 0.0-2.2, is 2.2 km long, though the waypoints are only 222 m apart") {
		t.Errorf("got detour warnings %v, want one for the leg", d)
	}
	// Straight legs don't follow the map, so avoiding crossings doesn't
	// change them.
	if straight := preview(true, routesv1.RoutingProfile_ROUTING_PROFILE_STRAIGHT); eastmost(straight) > 1.0001 || len(detours(straight)) != 0 {
		t.Errorf("got a straight leg to longitude %v with warnings %v, want it straight without", eastmost(straight), straight.GetWarnings())
	}

	// A saved route keeps the setting, and an update of its waypoints
	// without it routes the leg directly again.
	created, err := e.routes.CreateRoute(ctx, routesv1.CreateRouteRequest_builder{
		Name: "Around the highway",
		Waypoints: routesv1.Waypoints_builder{
			Waypoints:               latLngs(1, 1, 1.002, 1),
			AvoidMajorRoadCrossings: true,
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}
	got, err := e.routes.GetRoute(ctx, routesv1.GetRouteRequest_builder{Id: created.GetRoute().GetId(), IncludePoints: true}.Build())
	if err != nil {
		t.Fatalf("GetRoute: %v", err)
	}
	if r := got.GetRoute(); !r.GetAvoidMajorRoadCrossings() || eastmost(r) < 1.009 || len(detours(r)) != 1 {
		t.Errorf("got saved route avoiding crossings %v to longitude %v, want it around the road", r.GetAvoidMajorRoadCrossings(), eastmost(r))
	}
	updated, err := e.routes.UpdateRoute(ctx, routesv1.UpdateRouteRequest_builder{
		Id:            created.GetRoute().GetId(),
		Waypoints:     routesv1.Waypoints_builder{Waypoints: latLngs(1, 1, 1.002, 1)}.Build(),
		IncludePoints: true,
	}.Build())
	if err != nil {
		t.Fatalf("UpdateRoute: %v", err)
	}
	if r := updated.GetRoute(); r.GetAvoidMajorRoadCrossings() || eastmost(r) > 1.0001 || len(detours(r)) != 0 {
		t.Errorf("got updated route avoiding crossings %v to longitude %v, want a direct route", r.GetAvoidMajorRoadCrossings(), eastmost(r))
	}
}
