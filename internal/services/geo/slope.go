package geo

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/bs-tools/trailrunn.ing/internal/authn"
	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/slope"
)

// SlopeTilePath is where slope angle tiles are served, as
// /tiles/slope/{z}/{x}/{y}.png.
const SlopeTilePath = "/tiles/slope/"

const (
	// maxSlopeRenders is how many slope tiles render at once. A map asks
	// for a screen of tiles together, and each takes a few megabytes while
	// it renders, so the others wait rather than fill the memory.
	maxSlopeRenders = 4
	// slopeTileMaxAgeSeconds is how long browsers keep a tile: the
	// elevation model doesn't change, so a month.
	slopeTileMaxAgeSeconds = 30 * 24 * 60 * 60
)

// slopeRenders limits the slope tiles rendering at once.
var slopeRenders = make(chan struct{}, maxSlopeRenders)

// The paths of the other terrain tiles, rendered from the elevation model
// like slope angles:
//
//   - /tiles/aspect/{aspects}/{z}/{x}/{y}.png shades slopes by the direction
//     they face, only those of the aspects, like "N-NE-E", or "all".
//   - /tiles/below/{meters}/{z}/{x}/{y}.png shades terrain below an
//     elevation, like the snow line or the freezing level.
//   - /tiles/exposure/{z}/{x}/{y}.png shades terrain by its estimated
//     exposure to avalanches.
const (
	AspectTilePath   = "/tiles/aspect/"
	BelowTilePath    = "/tiles/below/"
	ExposureTilePath = "/tiles/exposure/"
)

// SlopeTileHandler serves slope angle tiles for signed in users, rendered
// from the elevation model. Tiles outside the zoom levels slope renders at
// aren't found, so maps show nothing there.
func (s *Service) SlopeTileHandler() http.Handler {
	return s.terrainTileHandler(SlopeTilePath, "/tiles/slope/{z}/{x}/{y}.png",
		func(string) (terrainRenderer, error) {
			return terrainRenderer{points: slope.GridPoints, render: slope.Render}, nil
		})
}

// AspectTileHandler serves aspect tiles for signed in users.
func (s *Service) AspectTileHandler() http.Handler {
	return s.terrainTileHandler(AspectTilePath, "/tiles/aspect/{aspects}/{z}/{x}/{y}.png, with aspects like N-NE-E or all",
		func(param string) (terrainRenderer, error) {
			set, err := slope.ParseAspects(param)
			if err != nil {
				return terrainRenderer{}, err
			}
			return terrainRenderer{points: slope.GridPoints, render: func(z, x, y int, e []float64) ([]byte, error) {
				return slope.RenderAspect(z, x, y, e, set)
			}}, nil
		})
}

// maxBelowMeters bounds the elevations terrain can be shaded below, above
// the highest mountains.
const maxBelowMeters = 9000

// BelowTileHandler serves tiles shading the terrain below an elevation, for
// signed in users.
func (s *Service) BelowTileHandler() http.Handler {
	return s.terrainTileHandler(BelowTilePath, "/tiles/below/{meters}/{z}/{x}/{y}.png",
		func(param string) (terrainRenderer, error) {
			meters, err := strconv.Atoi(param)
			if err != nil || meters < 0 || meters > maxBelowMeters {
				return terrainRenderer{}, fmt.Errorf("the elevation must be whole meters from 0 to %d, got %q", maxBelowMeters, param)
			}
			return terrainRenderer{points: slope.GridPoints, render: func(z, x, y int, e []float64) ([]byte, error) {
				return slope.RenderBelow(z, x, y, e, float64(meters))
			}}, nil
		})
}

// ExposureTileHandler serves tiles of the estimated exposure to avalanches,
// for signed in users.
func (s *Service) ExposureTileHandler() http.Handler {
	return s.terrainTileHandler(ExposureTilePath, "/tiles/exposure/{z}/{x}/{y}.png",
		func(string) (terrainRenderer, error) {
			return terrainRenderer{points: slope.ExposurePoints, render: slope.RenderExposure}, nil
		})
}

// terrainRenderer renders a kind of terrain tile: the points to look up the
// elevations of, and the rendering from them.
type terrainRenderer struct {
	points func(z, x, y int) []geo.Point
	render func(z, x, y int, elevations []float64) ([]byte, error)
}

// terrainTileHandler serves the terrain tiles under prefix, rendered from
// the elevation model. If usage names a parameter before {z}, the path's
// first part is passed to renderer, which reports an error for an invalid
// one. Tiles outside the zoom levels terrain renders at aren't found, so
// maps show nothing there.
func (s *Service) terrainTileHandler(prefix, usage string, renderer func(param string) (terrainRenderer, error)) http.Handler {
	hasParam := !strings.HasPrefix(strings.TrimPrefix(usage, prefix), "{z}")
	notFound := func(w http.ResponseWriter, detail string) {
		msg := fmt.Sprintf("tiles are %s at zooms %d to %d", usage, slope.MinZoom, slope.MaxZoom)
		if detail != "" {
			msg = detail + "; " + msg
		}
		http.Error(w, msg, http.StatusNotFound)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// Rendering costs the server's time, so it isn't offered to
		// anyone on the internet.
		if _, ok := authn.GetUserID(r.Context()); !ok {
			http.Error(w, "sign in to see terrain tiles", http.StatusUnauthorized)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, prefix)
		param := ""
		if hasParam {
			var ok bool
			param, path, ok = strings.Cut(path, "/")
			if !ok {
				notFound(w, "")
				return
			}
		}
		z, x, y, err := parseTile(path)
		if err != nil || !slope.ValidTile(z, x, y) {
			notFound(w, "")
			return
		}
		tr, err := renderer(param)
		if err != nil {
			notFound(w, err.Error())
			return
		}
		select {
		case slopeRenders <- struct{}{}:
			defer func() { <-slopeRenders }()
		case <-r.Context().Done():
			return
		}
		elevations, err := s.mapData.Elevations(r.Context(), tr.points(z, x, y))
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			s.report.Report(r.Context(), "Failed to look up the elevations of a terrain tile", err,
				slog.String("path", r.URL.Path))
			http.Error(w, "the elevation data is unavailable, try again later", http.StatusServiceUnavailable)
			return
		}
		data, err := tr.render(z, x, y, elevations)
		if err != nil {
			s.report.Report(r.Context(), "Failed to render a terrain tile", err, slog.String("path", r.URL.Path))
			http.Error(w, "failed to render the tile", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		// Private, as only signed in users may get tiles.
		w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", slopeTileMaxAgeSeconds))
		_, _ = w.Write(data)
	})
}

// parseTile parses a tile's path, "{z}/{x}/{y}.png".
func parseTile(path string) (z, x, y int, err error) {
	name, ok := strings.CutSuffix(path, ".png")
	if !ok {
		return 0, 0, 0, fmt.Errorf("not a PNG: %q", path)
	}
	parts := strings.Split(name, "/")
	if len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("not z/x/y: %q", path)
	}
	var values [3]int
	for i, part := range parts {
		values[i], err = strconv.Atoi(part)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("not z/x/y: %q", path)
		}
	}
	return values[0], values[1], values[2], nil
}
