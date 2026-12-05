package routing

import (
	"context"
	"fmt"
	"iter"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/landcover"
	"github.com/jackc/pgx/v5"
)

// coverSampleMeters is how far apart the points of an edge are whose cover
// is looked up, about the size of a pixel of the land cover tiles.
const coverSampleMeters = 10

// EdgeCover is the land cover along an edge.
type EdgeCover struct {
	// The most common cover along the edge, unknown if none is known.
	Cover geo.Cover
	// The fractions of the edge's length in forest, in recent clear cuts
	// and on open ground.
	ForestFraction, ClearcutFraction, OpenFraction float64
}

// edgeCover returns the cover along the points of an edge, from tiles.
func edgeCover(points []geo.Point, tiles *landcover.Tiles) EdgeCover {
	samples := samplePath(points, coverSampleMeters)
	if len(samples) == 0 && len(points) > 0 {
		// An edge shorter than the spacing is classified at its middle.
		samples = []geo.Point{geo.Interpolate(points[0], points[len(points)-1], 0.5)}
	}
	counts := map[geo.Cover]int{}
	for _, p := range samples {
		c, _ := tiles.At(p.Lat, p.Lng)
		counts[c]++
	}
	var ec EdgeCover
	most := 0
	for c, n := range counts {
		if c != geo.CoverUnknown && (n > most || n == most && c < ec.Cover) {
			ec.Cover, most = c, n
		}
	}
	if n := float64(len(samples)); n > 0 {
		ec.ForestFraction = float64(counts[geo.CoverForest]) / n
		ec.ClearcutFraction = float64(counts[geo.CoverClearcut]) / n
		ec.OpenFraction = float64(counts[geo.CoverOpen]) / n
	}
	return ec
}

// withCover sets the cover of the edges from tiles, if there are any.
func withCover(edges iter.Seq[Edge], tiles *landcover.Tiles) iter.Seq[Edge] {
	if tiles.Empty() {
		return edges
	}
	return func(yield func(Edge) bool) {
		for e := range edges {
			e.EdgeCover = edgeCover(e.Points, tiles)
			if !yield(e) {
				return
			}
		}
	}
}

// saveCoverTiles replaces the land cover tiles of a region.
func saveCoverTiles(ctx context.Context, tx pgx.Tx, regionID int16, tiles map[landcover.TileKey][]byte) error {
	if _, err := tx.Exec(ctx, `delete from land_cover_tiles where region_id = $1`, regionID); err != nil {
		return fmt.Errorf("failed to delete the region's land cover: %w", err)
	}
	rows := make([][]any, 0, len(tiles))
	for k, data := range tiles {
		rows = append(rows, []any{regionID, int32(k.X), int32(k.Y), data})
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"land_cover_tiles"}, []string{"region_id", "x", "y", "data"}, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("failed to save the region's land cover: %w", err)
	}
	return nil
}

// maxCoverTiles bounds the tiles loaded for one path, 1 MB each once
// decoded: a path across a whole 3 by 3 degree region needs a few hundred,
// and is classified from the edges' cover instead.
const maxCoverTiles = 64

// CoverSections returns the land cover along each path, in sections of a
// single cover. Where there are no land cover tiles, like in regions
// imported before cover was, points take the forest of the nearest edge
// from OpenStreetMap, or are unknown. A path whose tiles aren't loaded, as
// it spans too many, is classified the same way.
func (r *Router) CoverSections(ctx context.Context, paths [][]geo.Point) ([][]geo.CoverSection, error) {
	var keys []landcover.TileKey
	seen := map[landcover.TileKey]bool{}
	for _, path := range paths {
		for _, p := range samplePath(path, coverSampleMeters*50) {
			if k := landcover.TileAt(p.Lat, p.Lng); !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
		for _, p := range path {
			if k := landcover.TileAt(p.Lat, p.Lng); !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	tiles, err := r.coverTiles(ctx, keys)
	if err != nil {
		return nil, err
	}
	result := make([][]geo.CoverSection, len(paths))
	for i, path := range paths {
		samples := landcover.Samples(path)
		covers := make([]geo.Cover, len(samples))
		years := make([]int, len(samples))
		var unknown []int
		for j, s := range samples {
			covers[j], years[j] = tiles.At(s.Lat, s.Lng)
			if covers[j] == geo.CoverUnknown {
				unknown = append(unknown, j)
			}
		}
		if len(unknown) > 0 {
			points := make([]geo.Point, len(unknown))
			for j, k := range unknown {
				points[j] = samples[k]
			}
			forest, err := r.nearestForest(ctx, points)
			if err != nil {
				return nil, err
			}
			for j, k := range unknown {
				if forest[j] {
					covers[k] = geo.CoverForest
				}
			}
		}
		result[i] = landcover.Sections(path, covers, years)
	}
	return result, nil
}

// coverTiles loads the land cover tiles with the keys, from whichever
// region has them: regions overlap only where they were imported from the
// same sources.
func (r *Router) coverTiles(ctx context.Context, keys []landcover.TileKey) (*landcover.Tiles, error) {
	if len(keys) == 0 || len(keys) > maxCoverTiles {
		return landcover.NewTiles(nil), nil
	}
	xs, ys := make([]int32, len(keys)), make([]int32, len(keys))
	for i, k := range keys {
		xs[i], ys[i] = int32(k.X), int32(k.Y)
	}
	rows, err := r.db.Query(ctx, `select distinct on (t.x, t.y) t.x, t.y, t.data
	from unnest($1::int[], $2::int[]) as k (x, y)
	join land_cover_tiles t on t.x = k.x and t.y = k.y
	order by t.x, t.y, t.region_id desc`, xs, ys)
	if err != nil {
		return nil, fmt.Errorf("failed to load the land cover: %w", err)
	}
	defer rows.Close()
	data := map[landcover.TileKey][]byte{}
	for rows.Next() {
		var x, y int32
		var tile []byte
		if err := rows.Scan(&x, &y, &tile); err != nil {
			return nil, fmt.Errorf("failed to load the land cover: %w", err)
		}
		data[landcover.TileKey{X: int(x), Y: int(y)}] = tile
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to load the land cover: %w", err)
	}
	return landcover.NewTiles(data), nil
}

// nearestForest returns whether the nearest edge within forestSnapMeters
// of each point is in a forest mapped on OpenStreetMap.
func (r *Router) nearestForest(ctx context.Context, points []geo.Point) ([]bool, error) {
	forest := make([]bool, len(points))
	lats, lngs := make([]float64, len(points)), make([]float64, len(points))
	for i, p := range points {
		lats[i], lngs[i] = p.Lat, p.Lng
	}
	dy := forestSnapMeters / metersPerDegreeLat
	rows, err := r.db.Query(ctx, `select s.i - 1
	from unnest($1::float8[], $2::float8[]) with ordinality as s (lat, lng, i),
		ST_SetSRID(ST_MakePoint(s.lng, s.lat), 4326) as point (geom)
	where (select e.forest from routing_edges e
		where e.geom && ST_Expand(point.geom, $3 / greatest(0.01, cos(radians(s.lat))), $3)
		order by e.geom <-> point.geom limit 1)`, lats, lngs, dy)
	if err != nil {
		return nil, fmt.Errorf("failed to look up forests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var i int64
		if err := rows.Scan(&i); err != nil {
			return nil, fmt.Errorf("failed to look up forests: %w", err)
		}
		forest[i] = true
	}
	return forest, rows.Err()
}

// coverCostFactor returns the SQL factor scaling the cost of edges by their
// cover when preferring forest: forest costs less, and clear cuts and open
// ground more, so routes stay in the trees where they reasonably can,
// taking a detour of up to about a third, but not much longer.
func coverCostFactor() string {
	return fmt.Sprintf("(1 + %g * forest_fraction + %g * clearcut_fraction + %g * open_fraction)",
		forestCostChange, clearcutCostChange, openCostChange)
}

const (
	// forestCostChange, clearcutCostChange and openCostChange change the
	// cost of an edge in forest, in a clear cut or on open ground when
	// preferring forest: running in the woods costs 20% less, and in a
	// clear cut 50% more, as runners mind clear cuts most: hot, exposed and
	// often rerouted or slashed. Open ground, like alpine meadows and
	// ridges, is often the point of a run, so it only costs 20% more.
	forestCostChange   = -0.2
	clearcutCostChange = 0.5
	openCostChange     = 0.2
)
