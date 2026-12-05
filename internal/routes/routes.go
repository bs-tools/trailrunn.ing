// Package routes stores running routes.
package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/routes/internal/gen"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Profile controls how legs between waypoints are computed.
type Profile string

// Routing profiles.
const (
	ProfileTrail    Profile = "trail"
	ProfileShortest Profile = "shortest"
	ProfileStraight Profile = "straight"
	// ProfileHeatmap prefers paths in the user's personal heatmap.
	ProfileHeatmap Profile = "heatmap"
)

// Source describes how a route was created.
type Source string

// Route sources.
const (
	SourceWaypoints Source = "waypoints"
	SourceGPX       Source = "gpx"
	SourceActivity  Source = "activity"
)

// LatLng is a coordinate.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Leg is the path between two consecutive waypoints.
type Leg struct {
	From LatLng `json:"from"`
	To   LatLng `json:"to"`
	// The profile the leg was routed with. Empty for imported legs.
	Profile Profile `json:"profile,omitempty"`
	// The path as [lat, lng, elevation] triples.
	Points [][3]float64 `json:"points"`
	// The terrain of each segment of the path, if known. Terrains[i] is the
	// terrain between Points[i] and Points[i+1].
	Terrains []geo.Terrain `json:"terrains,omitempty"`
	// How far the waypoints are from where routing joined the map, in
	// meters: the leg goes straight between them, off any mapped path.
	// Zero for legs that weren't routed, and those routed before it was
	// recorded.
	FromOffMapMeters float64 `json:"from_off_map_meters,omitempty"`
	ToOffMapMeters   float64 `json:"to_off_map_meters,omitempty"`
	// Whether the leg was routed avoiding crossing major roads at grade.
	AvoidCrossings bool `json:"avoid_crossings,omitempty"`
	// Whether the leg was routed preferring forest.
	PreferForest bool `json:"prefer_forest,omitempty"`
	// The sections along one way trails, in order. Nil for legs routed
	// before they were recorded.
	OneWays []OneWaySection `json:"one_ways,omitempty"`
}

// OneWaySection is a section of a leg along a one way trail, like a
// downhill-only mountain bike trail.
type OneWaySection struct {
	// Where the section starts and ends, in meters along the leg.
	StartMeters float64 `json:"start_meters"`
	EndMeters   float64 `json:"end_meters"`
	// The name of the trail, empty if it has none.
	Name string `json:"name,omitempty"`
	// Whether the section goes against the trail's direction.
	WrongWay bool `json:"wrong_way,omitempty"`
}

// GeoPoints returns the leg's path as geo points.
func (l *Leg) GeoPoints() []geo.Point {
	points := make([]geo.Point, len(l.Points))
	for i, p := range l.Points {
		points[i] = geo.Point{Lat: p[0], Lng: p[1], Ele: p[2]}
	}
	return points
}

// Reversed returns the leg in the opposite direction.
func (l Leg) Reversed() Leg {
	n := len(l.Points)
	reversed := Leg{
		From: l.To, To: l.From, Profile: l.Profile, Points: make([][3]float64, n),
		AvoidCrossings:   l.AvoidCrossings,
		PreferForest:     l.PreferForest,
		FromOffMapMeters: l.ToOffMapMeters, ToOffMapMeters: l.FromOffMapMeters,
	}
	for i, p := range l.Points {
		reversed.Points[n-1-i] = p
	}
	if len(l.OneWays) > 0 {
		// The other way along the leg, each section is at the other end, and
		// goes the other way along its trail.
		length := geo.CumulativeDistances(l.GeoPoints())[n-1]
		reversed.OneWays = make([]OneWaySection, len(l.OneWays))
		for i, s := range l.OneWays {
			reversed.OneWays[len(l.OneWays)-1-i] = OneWaySection{
				StartMeters: length - s.EndMeters, EndMeters: length - s.StartMeters, Name: s.Name, WrongWay: !s.WrongWay,
			}
		}
	}
	if l.Terrains != nil {
		// Terrains[i] is the terrain after Points[i], and the last entry is
		// unused.
		reversed.Terrains = make([]geo.Terrain, len(l.Terrains))
		for i := 0; i+1 < len(l.Terrains); i++ {
			reversed.Terrains[len(l.Terrains)-2-i] = l.Terrains[i]
		}
		reversed.Terrains[len(l.Terrains)-1] = geo.TerrainUnknown
	}
	return reversed
}

// NewLeg creates a leg from a path. Unknown elevations are stored as 0.
func NewLeg(from, to LatLng, profile Profile, points []geo.Point, terrains []geo.Terrain) Leg {
	leg := Leg{From: from, To: to, Profile: profile, Points: make([][3]float64, len(points))}
	for i, p := range points {
		ele := p.Ele
		if math.IsNaN(ele) {
			ele = 0
		}
		leg.Points[i] = [3]float64{p.Lat, p.Lng, ele}
	}
	for _, t := range terrains {
		if t != geo.TerrainUnknown {
			leg.Terrains = terrains
			break
		}
	}
	return leg
}

// Route is a running route.
type Route struct {
	ID          pgtype.UUID
	UserID      pgtype.UUID
	Name        string
	Description string
	// The default profile. Each leg stores the profile it was routed with.
	Profile Profile
	// Whether routed legs avoid crossing major roads at grade. Each leg
	// stores whether it was routed avoiding them.
	AvoidMajorRoadCrossings bool
	// Whether routed legs prefer forest. Each leg stores whether it was
	// routed so.
	PreferForest bool
	Source       Source
	Waypoints    []LatLng
	// The legs between waypoints. Not set when listing routes.
	Legs       []Leg
	Stats      geo.TrackStats
	CreateTime time.Time
	UpdateTime time.Time
}

// Path returns the full path of the route and the terrain of each segment.
func (r *Route) Path() ([]geo.Point, []geo.Terrain) {
	var points []geo.Point
	var terrains []geo.Terrain
	for _, leg := range r.Legs {
		legPoints := leg.GeoPoints()
		legTerrains := leg.Terrains
		if legTerrains == nil {
			legTerrains = make([]geo.Terrain, len(legPoints))
		}
		if len(points) > 0 && len(legPoints) > 0 {
			// Consecutive legs share their joining point. The segment after
			// the joining point is the first segment of this leg.
			terrains[len(terrains)-1] = legTerrains[0]
			legPoints = legPoints[1:]
			legTerrains = legTerrains[1:]
		}
		points = append(points, legPoints...)
		terrains = append(terrains, legTerrains...)
	}
	return points, terrains
}

// Repository stores routes.
type Repository struct {
	log *slog.Logger
	q   *gen.Queries
}

// NewRepository creates a new Repository from the provided logger and database.
func NewRepository(log *slog.Logger, db *store.DB) (*Repository, error) {
	return &Repository{
		log: log,
		q:   gen.New(db),
	}, nil
}

// CreateRoute stores a new route.
func (r *Repository) CreateRoute(ctx context.Context, route *Route) (*Route, error) {
	waypoints, legs, stats, err := marshalRoute(route)
	if err != nil {
		return nil, err
	}
	dbRoute, err := r.q.CreateRoute(ctx, &gen.CreateRouteParams{
		UserID:                  route.UserID,
		Name:                    route.Name,
		Description:             route.Description,
		Profile:                 gen.RoutingProfile(route.Profile),
		AvoidMajorRoadCrossings: route.AvoidMajorRoadCrossings,
		PreferForest:            route.PreferForest,
		Source:                  gen.RouteSource(route.Source),
		Waypoints:               waypoints,
		Legs:                    legs,
		Stats:                   stats,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create route: %w", err)
	}
	return routeFromDB(dbRoute.ID, dbRoute.UserID, dbRoute.Name, dbRoute.Description, dbRoute.Profile, dbRoute.AvoidMajorRoadCrossings, dbRoute.PreferForest,
		dbRoute.Source, dbRoute.Waypoints, dbRoute.Legs, dbRoute.Stats, dbRoute.CreateTime, dbRoute.UpdateTime)
}

// GetRoute gets one of the user's routes, including its legs.
func (r *Repository) GetRoute(ctx context.Context, userID, routeID pgtype.UUID) (*Route, error) {
	dbRoute, err := r.q.GetRoute(ctx, &gen.GetRouteParams{ID: routeID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, store.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get route: %w", err)
	}
	return routeFromDB(dbRoute.ID, dbRoute.UserID, dbRoute.Name, dbRoute.Description, dbRoute.Profile, dbRoute.AvoidMajorRoadCrossings, dbRoute.PreferForest,
		dbRoute.Source, dbRoute.Waypoints, dbRoute.Legs, dbRoute.Stats, dbRoute.CreateTime, dbRoute.UpdateTime)
}

// ListRoutes lists the user's routes without their legs, most recently
// updated first.
func (r *Repository) ListRoutes(ctx context.Context, userID pgtype.UUID) ([]*Route, error) {
	rows, err := r.q.ListRoutes(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list routes: %w", err)
	}
	routes := make([]*Route, 0, len(rows))
	for _, row := range rows {
		route, err := routeFromDB(row.ID, row.UserID, row.Name, row.Description, row.Profile, row.AvoidMajorRoadCrossings, row.PreferForest,
			row.Source, row.Waypoints, nil, row.Stats, row.CreateTime, row.UpdateTime)
		if err != nil {
			return nil, err
		}
		routes = append(routes, route)
	}
	return routes, nil
}

// UpdateRoute replaces a route's details and geometry.
func (r *Repository) UpdateRoute(ctx context.Context, route *Route) (*Route, error) {
	waypoints, legs, stats, err := marshalRoute(route)
	if err != nil {
		return nil, err
	}
	dbRoute, err := r.q.UpdateRoute(ctx, &gen.UpdateRouteParams{
		ID:                      route.ID,
		UserID:                  route.UserID,
		Name:                    route.Name,
		Description:             route.Description,
		Profile:                 gen.RoutingProfile(route.Profile),
		AvoidMajorRoadCrossings: route.AvoidMajorRoadCrossings,
		PreferForest:            route.PreferForest,
		Waypoints:               waypoints,
		Legs:                    legs,
		Stats:                   stats,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, store.ErrNotFound
		}
		return nil, fmt.Errorf("failed to update route: %w", err)
	}
	return routeFromDB(dbRoute.ID, dbRoute.UserID, dbRoute.Name, dbRoute.Description, dbRoute.Profile, dbRoute.AvoidMajorRoadCrossings, dbRoute.PreferForest,
		dbRoute.Source, dbRoute.Waypoints, dbRoute.Legs, dbRoute.Stats, dbRoute.CreateTime, dbRoute.UpdateTime)
}

// ListRoutesAfter lists up to limit routes of every user, including their
// legs, with IDs after the given one, in the order of their IDs, for jobs
// that go through all routes a page at a time. A zero ID starts from the
// first.
func (r *Repository) ListRoutesAfter(ctx context.Context, after pgtype.UUID, limit int) ([]*Route, error) {
	if !after.Valid {
		after = pgtype.UUID{Valid: true}
	}
	rows, err := r.q.ListRoutesAfter(ctx, &gen.ListRoutesAfterParams{ID: after, Limit: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("failed to list routes: %w", err)
	}
	routes := make([]*Route, 0, len(rows))
	for _, row := range rows {
		route, err := routeFromDB(row.ID, row.UserID, row.Name, row.Description, row.Profile, row.AvoidMajorRoadCrossings, row.PreferForest,
			row.Source, row.Waypoints, row.Legs, row.Stats, row.CreateTime, row.UpdateTime)
		if err != nil {
			return nil, err
		}
		routes = append(routes, route)
	}
	return routes, nil
}

// UpdateStats replaces a route's statistics, leaving its update time, as
// the route itself is unchanged.
func (r *Repository) UpdateStats(ctx context.Context, route *Route) error {
	stats, err := json.Marshal(route.Stats)
	if err != nil {
		return fmt.Errorf("failed to marshal stats: %w", err)
	}
	n, err := r.q.UpdateRouteStats(ctx, &gen.UpdateRouteStatsParams{ID: route.ID, Stats: stats})
	if err != nil {
		return fmt.Errorf("failed to update the route's stats: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// DeleteRoute deletes one of the user's routes.
func (r *Repository) DeleteRoute(ctx context.Context, userID, routeID pgtype.UUID) error {
	n, err := r.q.DeleteRoute(ctx, &gen.DeleteRouteParams{ID: routeID, UserID: userID})
	if err != nil {
		return fmt.Errorf("failed to delete route: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

func marshalRoute(route *Route) (waypoints, legs, stats []byte, err error) {
	waypoints, err = json.Marshal(route.Waypoints)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to marshal waypoints: %w", err)
	}
	legs, err = json.Marshal(route.Legs)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to marshal legs: %w", err)
	}
	stats, err = json.Marshal(route.Stats)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to marshal stats: %w", err)
	}
	return waypoints, legs, stats, nil
}

func routeFromDB(
	id, userID pgtype.UUID,
	name, description string,
	profile gen.RoutingProfile,
	avoidCrossings, preferForest bool,
	source gen.RouteSource,
	waypoints, legs, stats []byte,
	createTime, updateTime pgtype.Timestamptz,
) (*Route, error) {
	route := &Route{
		ID:                      id,
		UserID:                  userID,
		Name:                    name,
		Description:             description,
		Profile:                 Profile(profile),
		AvoidMajorRoadCrossings: avoidCrossings,
		PreferForest:            preferForest,
		Source:                  Source(source),
		CreateTime:              createTime.Time,
		UpdateTime:              updateTime.Time,
	}
	if err := json.Unmarshal(waypoints, &route.Waypoints); err != nil {
		return nil, fmt.Errorf("failed to unmarshal waypoints: %w", err)
	}
	if legs != nil {
		if err := json.Unmarshal(legs, &route.Legs); err != nil {
			return nil, fmt.Errorf("failed to unmarshal legs: %w", err)
		}
	}
	if err := json.Unmarshal(stats, &route.Stats); err != nil {
		return nil, fmt.Errorf("failed to unmarshal stats: %w", err)
	}
	if route.Stats.RepeatedMeters == nil && legs != nil {
		// Stored before the repeated distance was computed.
		points, _ := route.Path()
		repeated := geo.RepeatedDistance(points)
		route.Stats.RepeatedMeters = &repeated
	}
	return route, nil
}
