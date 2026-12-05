package route

import (
	"fmt"

	routesv1 "github.com/bs-tools/trailrunn.ing/internal/gen/routes/v1"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/routes"
)

// offMapWarningMeters is how far from a mapped path a waypoint of a routed
// leg must be to warn about it: further than map errors and a click beside
// a trail put it, but close enough to catch spurs to a waypoint off it.
const offMapWarningMeters = 25

const (
	// detourRatio is how many times longer than the straight line between
	// its waypoints a routed leg must be to warn about it. Switchbacks and
	// going around a lake or a ridge make legs up to two or three times
	// longer; more usually means the waypoints are on paths that aren't
	// connected nearby, like a trail on the far side of a river or a fence.
	detourRatio = 4
	// minDetourMeters is how much longer than the straight line a leg must
	// also be, so short legs that wind a little aren't flagged.
	minDetourMeters = 1000
)

// routeWarnings returns what to check about a route: the sections that
// retrace ground it already covered, the waypoints of routed legs off any
// mapped path, the routed legs that take a long detour between waypoints
// close together, and the sections going the wrong way along one way
// trails. It needs the route's legs.
func routeWarnings(route *routes.Route) []*routesv1.RouteWarning {
	if len(route.Legs) == 0 {
		return nil
	}
	var warnings []*routesv1.RouteWarning
	// The distance along the route to the start of each leg, and of each
	// waypoint off the map, by its index.
	along := 0.0
	offMap := map[int]float64{}
	waypointAlong := map[int]float64{}
	// The legs that take a long detour, with their length.
	var detours []int
	// The sections going the wrong way along one way trails, along the
	// route.
	var wrongWays []routes.OneWaySection
	lengths := make([]float64, len(route.Legs))
	for i, leg := range route.Legs {
		waypointAlong[i] = along
		if leg.FromOffMapMeters > offMapWarningMeters {
			offMap[i] = max(offMap[i], leg.FromOffMapMeters)
		}
		for _, s := range leg.OneWays {
			if !s.WrongWay {
				continue
			}
			s.StartMeters, s.EndMeters = along+s.StartMeters, along+s.EndMeters
			// A trail continuing past a waypoint is one section.
			if n := len(wrongWays); n > 0 && wrongWays[n-1].Name == s.Name && s.StartMeters-wrongWays[n-1].EndMeters < 1 {
				wrongWays[n-1].EndMeters = s.EndMeters
				continue
			}
			wrongWays = append(wrongWays, s)
		}
		points := leg.GeoPoints()
		if len(points) > 0 {
			lengths[i] = geo.CumulativeDistances(points)[len(points)-1]
			along += lengths[i]
		}
		if routed(leg.Profile) && isDetour(lengths[i], legSpan(leg)) {
			detours = append(detours, i)
		}
		waypointAlong[i+1] = along
		if leg.ToOffMapMeters > offMapWarningMeters {
			offMap[i+1] = max(offMap[i+1], leg.ToOffMapMeters)
		}
	}
	for i := range len(route.Legs) + 1 {
		meters, ok := offMap[i]
		if !ok {
			continue
		}
		at := waypointAlong[i]
		warnings = append(warnings, routesv1.RouteWarning_builder{
			Kind: routesv1.RouteWarningKind_ROUTE_WARNING_KIND_OFF_MAP_WAYPOINT,
			Message: fmt.Sprintf("Waypoint %d, at km %.1f, is %.0f m from the nearest mapped path, so the route goes straight to it off the trail.",
				i+1, at/1000, meters),
			StartDistanceMeters: at,
			EndDistanceMeters:   at,
			WaypointIndex:       new(int32(i)),
		}.Build())
	}
	for _, i := range detours {
		leg := route.Legs[i]
		start, end := waypointAlong[i], waypointAlong[i+1]
		warnings = append(warnings, routesv1.RouteWarning_builder{
			Kind: routesv1.RouteWarningKind_ROUTE_WARNING_KIND_LONG_DETOUR,
			Message: fmt.Sprintf("The leg from waypoint %d to %d, km %.1f-%.1f, is %s long, though the waypoints are only %s apart: there's no mapped path between them nearby. "+
				"Move a waypoint onto a path that connects, or draw the leg as a straight line if there's a way through: the Manual mode in the route editor, the STRAIGHT profile in the API.",
				i+1, i+2, start/1000, end/1000, formatDistance(lengths[i]), formatDistance(legSpan(leg))),
			StartDistanceMeters: start,
			EndDistanceMeters:   end,
			WaypointIndex:       new(int32(i)),
		}.Build())
	}
	for _, s := range wrongWays {
		trail := "a one way trail"
		if s.Name != "" {
			trail = s.Name + ", a one way trail,"
		}
		warnings = append(warnings, routesv1.RouteWarning_builder{
			Kind: routesv1.RouteWarningKind_ROUTE_WARNING_KIND_WRONG_WAY,
			Message: fmt.Sprintf("Km %.1f-%.1f goes along %s the wrong way. One way trails are mostly downhill mountain bike trails: "+
				"watch for riders coming down, or run the loop the other way.", s.StartMeters/1000, s.EndMeters/1000, trail),
			StartDistanceMeters: s.StartMeters,
			EndDistanceMeters:   s.EndMeters,
		}.Build())
	}
	path, _ := route.Path()
	for _, s := range geo.RepeatedSections(path) {
		message := fmt.Sprintf("Km %.1f-%.1f repeats km %.1f-%.1f.", s.StartMeters/1000, s.EndMeters/1000, s.EarlierStartMeters/1000, s.EarlierEndMeters/1000)
		if s.EarlierEndMeters < s.EarlierStartMeters {
			message = fmt.Sprintf("Km %.1f-%.1f goes back over km %.1f-%.1f.", s.StartMeters/1000, s.EndMeters/1000, s.EarlierEndMeters/1000, s.EarlierStartMeters/1000)
		}
		warnings = append(warnings, routesv1.RouteWarning_builder{
			Kind:                       routesv1.RouteWarningKind_ROUTE_WARNING_KIND_REPEATED_SECTION,
			Message:                    message,
			StartDistanceMeters:        s.StartMeters,
			EndDistanceMeters:          s.EndMeters,
			EarlierStartDistanceMeters: new(s.EarlierStartMeters),
			EarlierEndDistanceMeters:   new(s.EarlierEndMeters),
		}.Build())
	}
	return warnings
}

// routed reports whether a leg was routed on the map, rather than drawn
// straight or imported from a track.
func routed(profile routes.Profile) bool {
	return profile != "" && profile != routes.ProfileStraight
}

// legSpan returns the straight-line distance between a leg's waypoints in
// meters.
func legSpan(leg routes.Leg) float64 {
	return geo.Distance(geo.Point{Lat: leg.From.Lat, Lng: leg.From.Lng}, geo.Point{Lat: leg.To.Lat, Lng: leg.To.Lng})
}

// isDetour reports whether a leg of a length in meters is a long detour
// between waypoints span meters apart.
func isDetour(length, span float64) bool {
	return length >= detourRatio*span && length-span >= minDetourMeters
}

// formatDistance formats a distance for a warning: "245 m" or "2.3 km".
func formatDistance(meters float64) string {
	if meters < 1000 {
		return fmt.Sprintf("%.0f m", meters)
	}
	return fmt.Sprintf("%.1f km", meters/1000)
}
