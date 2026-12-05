package routing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5"
)

// ErrNoMapData is returned when finding trails or points of interest in an
// area outside every imported region.
var ErrNoMapData = errors.New("no map data has been imported for the area")

// TrailHighways are the highway types of the ways FindTrails finds.
var TrailHighways = []string{"path", "footway", "track", "bridleway", "steps", "cycleway"}

// trailHighwaysSQL is the SQL list of TrailHighways. It matches the
// predicate of the routing_edges_trail_way index, so it must stay a literal.
var trailHighwaysSQL = "('" + strings.Join(TrailHighways, "', '") + "')"

// Trail is a section of an OpenStreetMap way that can be run on.
type Trail struct {
	// The OpenStreetMap way ID.
	WayID                            int64
	Name, Highway, Surface, SacScale string
	Terrain                          geo.Terrain
	// The points of the trail, without elevations. A one way trail's are
	// in the direction it may be run in, once oriented.
	Points []geo.Point
	TrailTags
	// The trail's most common land cover, unknown if no cover is known,
	// and the fraction of its length in forest. Set by FindTrails only.
	Cover          geo.Cover
	ForestFraction float64
	// The length in meters of each cover, while reading the trail's edges.
	coverMeters map[geo.Cover]float64
	length      float64
}

// addEdgeCover adds the cover of an edge to the trail's. Edges of regions
// imported before land cover was take the forests mapped on OpenStreetMap.
func (t *Trail) addEdgeCover(length float64, ec EdgeCover, osmForest bool) {
	if t.coverMeters == nil {
		t.coverMeters = map[geo.Cover]float64{}
	}
	t.length += length
	if ec.Cover == geo.CoverUnknown {
		if osmForest {
			t.coverMeters[geo.CoverForest] += length
		}
		return
	}
	t.coverMeters[geo.CoverForest] += length * ec.ForestFraction
	t.coverMeters[geo.CoverClearcut] += length * ec.ClearcutFraction
	t.coverMeters[geo.CoverOpen] += length * ec.OpenFraction
	switch ec.Cover {
	case geo.CoverForest, geo.CoverClearcut, geo.CoverOpen:
	default:
		// The rest of the edge, mostly its main cover.
		t.coverMeters[ec.Cover] += length * max(0, 1-ec.ForestFraction-ec.ClearcutFraction-ec.OpenFraction)
	}
}

// finishCover sets the trail's cover from its edges'.
func (t *Trail) finishCover() {
	if t.length > 0 {
		t.ForestFraction = min(1, t.coverMeters[geo.CoverForest]/t.length)
	}
	most := 0.0
	for c, m := range t.coverMeters {
		if m > most || m == most && m > 0 && c < t.Cover {
			t.Cover, most = c, m
		}
	}
	t.coverMeters = nil
}

// trailTagColumns are the columns of the trail tags of routing_edges, in
// the order trailTagDest scans them.
const trailTagColumns = `oneway, foot, bicycle, mtb_scale, trail_visibility, informal`

// trailTagDest returns the destinations to scan trailTagColumns into.
func trailTagDest(t *TrailTags) []any {
	return []any{&t.Oneway, &t.Foot, &t.Bicycle, &t.MTBScale, &t.TrailVisibility, &t.Informal}
}

// orient puts the points of a one way trail in the direction it may be run
// in, from its first point to its last, so the direction is always
// OnewayForward or OnewayNone.
func (t *Trail) orient() {
	if t.Oneway == OnewayBackward {
		slices.Reverse(t.Points)
		t.Oneway = OnewayForward
	}
}

// Finder finds trails and points of interest in the imported regions.
type Finder struct {
	db *store.DB
}

// NewFinder creates a Finder.
func NewFinder(db *store.DB) *Finder {
	return &Finder{db: db}
}

// searchArea returns the SQL arguments for a search within radius meters of
// center: its longitude and latitude, the radius, and the half width and
// height of a bounding box around it in degrees, to use the spatial
// indexes.
func searchArea(center geo.Point, radius float64) []any {
	dy := radius / metersPerDegreeLat
	dx := dy / math.Max(0.01, math.Cos(center.Lat*math.Pi/180))
	return []any{center.Lng, center.Lat, radius, dx, dy}
}

// nearSQL is true for a geometry within the search area of searchArea's
// arguments.
func nearSQL(column string) string {
	return column + ` && ST_Expand(ST_SetSRID(ST_MakePoint($1, $2), 4326), $4, $5)
	and ST_DWithin(` + column + `::geography, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography, $3)`
}

// FindTrails returns the up to limit trails nearest center with a section
// within radius meters of it, whole, nearest first. A way that's only partly
// imported is returned as one trail for each part. It returns ErrNoMapData if
// the area is outside every imported region.
func (f *Finder) FindTrails(ctx context.Context, center geo.Point, radius float64, limit int) ([]Trail, error) {
	// Ways are found by their edges near the center, and returned with all
	// their edges, in order. Overlapping regions can both have a way, so
	// it's taken from one of them. The edges are read as encoded polylines,
	// which are accurate to about a meter and much cheaper to decode than
	// GeoJSON.
	rows, err := f.db.Query(ctx, `with near as (
		select way_id, min(region_id) as region_id,
			min(ST_Distance(geom::geography, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography, false)) as distance
		from routing_edges
		where way_id is not null and highway in `+trailHighwaysSQL+` and `+nearSQL("geom")+`
		group by way_id
		order by distance, way_id
		limit $6
	)
	select e.way_id, e.source, e.target, ST_AsEncodedPolyline(e.geom), e.name, e.highway, e.surface, e.sac_scale, e.terrain,
		`+trailTagColumns+`, e.length_meters, e.cover, e.forest_fraction, e.clearcut_fraction, e.open_fraction, e.forest
	from routing_edges e join near n on e.way_id = n.way_id and e.region_id = n.region_id
	where e.highway in `+trailHighwaysSQL+`
	order by n.distance, e.way_id, e.id`, append(searchArea(center, radius), limit)...)
	if err != nil {
		return nil, fmt.Errorf("failed to find trails: %w", err)
	}
	var trails []Trail
	// The target of the last edge of the last trail.
	var lastTarget int64
	for rows.Next() {
		var t Trail
		var source, target int64
		var polyline, terrain string
		var length, forestFraction, clearcutFraction, openFraction float32
		var cover string
		var osmForest bool
		dest := append([]any{&t.WayID, &source, &target, &polyline, &t.Name, &t.Highway, &t.Surface, &t.SacScale, &terrain}, trailTagDest(&t.TrailTags)...)
		dest = append(dest, &length, &cover, &forestFraction, &clearcutFraction, &openFraction, &osmForest)
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("failed to find trails: %w", err)
		}
		points, err := geo.DecodePolyline(polyline)
		if err != nil {
			return nil, fmt.Errorf("failed to decode a section of way %d: %w", t.WayID, err)
		}
		// The edges of a way were imported in order, each starting where the
		// one before ends.
		if n := len(trails); n > 0 && trails[n-1].WayID == t.WayID && lastTarget == source {
			trails[n-1].Points = append(trails[n-1].Points, points[1:]...)
		} else {
			t.Terrain = geo.Terrain(terrain)
			t.Points = points
			trails = append(trails, t)
		}
		trails[len(trails)-1].addEdgeCover(float64(length), EdgeCover{
			Cover: geo.Cover(cover), ForestFraction: float64(forestFraction),
			ClearcutFraction: float64(clearcutFraction), OpenFraction: float64(openFraction),
		}, osmForest)
		lastTarget = target
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to find trails: %w", err)
	}
	if len(trails) == 0 {
		return nil, f.checkImported(ctx, center, radius)
	}
	for i := range trails {
		trails[i].orient()
		trails[i].finishCover()
	}
	return trails, nil
}

// FindFeatures returns the points of interest of the given kinds within
// radius meters of center. It returns ErrNoMapData if the area is outside
// every imported region.
func (f *Finder) FindFeatures(ctx context.Context, center geo.Point, radius float64, kinds []geo.FeatureKind) ([]Feature, error) {
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k)
	}
	rows, err := f.db.Query(ctx, `select distinct on (osm_id, is_way)
		osm_id, is_way, kind, name, ST_Y(location), ST_X(location), coalesce(elevation_meters, 'NaN')
	from points_of_interest
	where kind = any($6) and `+nearSQL("location"), append(searchArea(center, radius), names)...)
	if err != nil {
		return nil, fmt.Errorf("failed to find points of interest: %w", err)
	}
	features, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Feature, error) {
		var f Feature
		var kind string
		err := row.Scan(&f.ID, &f.Way, &kind, &f.Name, &f.Point.Lat, &f.Point.Lng, &f.Point.Ele)
		f.Kind = geo.FeatureKind(kind)
		return f, err
	})
	if err != nil {
		return nil, fmt.Errorf("failed to find points of interest: %w", err)
	}
	if len(features) == 0 {
		return nil, f.checkImported(ctx, center, radius)
	}
	return features, nil
}

// checkImported returns ErrNoMapData if no imported region is within radius
// meters of center.
func (f *Finder) checkImported(ctx context.Context, center geo.Point, radius float64) error {
	var imported bool
	if err := f.db.QueryRow(ctx, `select exists (select 1 from routing_regions
		where ST_DWithin(bounds::geography, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography, $3))`,
		center.Lng, center.Lat, radius).Scan(&imported); err != nil {
		return fmt.Errorf("failed to check the imported regions: %w", err)
	}
	if !imported {
		return ErrNoMapData
	}
	return nil
}
