package slope

import (
	"image"
	"image/color"
	"math"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

// Exposure estimates how exposed terrain is to avalanches, in the spirit
// of the Avalanche Terrain Exposure Scale (ATES), from the elevation model
// alone: whether a place is steep enough for avalanches to start, and
// whether one starting above it could reach it. Real ATES ratings also
// weigh forest, terrain traps and the size of the paths, which the model
// doesn't have, so this is a guide to where to look closer, not a rating.
type Exposure uint8

const (
	// ExposureSimple is gentle terrain with no avalanche start zones above
	// it, or only small ones far away.
	ExposureSimple Exposure = iota
	// ExposureChallenging is slopes of 30 to 35 degrees, and the
	// runouts of avalanche start zones.
	ExposureChallenging
	// ExposureComplex is slopes of 35 degrees and steeper, and the
	// tracks below large start zones.
	ExposureComplex
)

// ExposureColors are the colors of challenging and complex terrain, as on
// ATES maps: blue and black. Simple terrain is left clear.
var ExposureColors = []color.NRGBA{
	{R: 0x25, G: 0x63, B: 0xeb, A: 0x80},
	{R: 0x11, G: 0x18, B: 0x27, A: 0xa0},
}

const (
	// exposureCellMeters is the size of the cells exposure is estimated
	// on: the elevation model's 30 m samples, at every zoom, so the
	// estimate doesn't change with the zoom.
	exposureCellMeters = 30.0
	// exposureReachMeters is how far from its start zone an avalanche is
	// looked for: the runouts of most paths in ski touring terrain end
	// within it.
	exposureReachMeters = 600.0
	// alphaDegrees is the angle from the top of a start zone, above the
	// horizontal, within which avalanches are taken to reach. Runouts
	// commonly end where it's 22 to 28 degrees; the low end is the cautious
	// one.
	alphaDegrees = 22.0
	// trackDegrees is the angle from a start zone within which a place is
	// in its track, close below it, rather than in its runout, where only
	// the larger avalanches reach.
	trackDegrees = 30.0
	// The slope angles avalanches start on: steeper slopes shed their snow
	// in small sluffs.
	releaseMinDegrees = 30.0
	releaseMaxDegrees = 50.0
	// complexDegrees is the slope angle from which a start zone is complex
	// terrain itself.
	complexDegrees = 35.0
	// The number of start zone cells above a place, 900 m² each, from
	// which it's challenging, in their runout, and complex, in their
	// track: a few cells is a small slope that can still bury someone, a
	// hectare or more a large path.
	challengingReleaseCells = 3
	complexReleaseCells     = 15
	// runoutAspectDegrees is how far from straight down a start zone's
	// slope a place below it can be and still be reached.
	runoutAspectDegrees = 45.0
)

// exposureGrid is a grid of cells exposureCellMeters wide, in equal steps of
// latitude and longitude, covering a tile and exposureReachMeters around it.
type exposureGrid struct {
	// The north west cell's center, and the steps between cells in
	// degrees.
	north, west      float64
	latStep, lngStep float64
	rows, cols       int
}

func newExposureGrid(z, x, y int) exposureGrid {
	nw := pixelPoint(z, x, y, -0.5, -0.5)
	se := pixelPoint(z, x, y, TileSize-0.5, TileSize-0.5)
	latStep := exposureCellMeters / 111320
	lngStep := exposureCellMeters / (111320 * math.Cos(nw.Lat*math.Pi/180))
	marginLat := exposureReachMeters / 111320
	marginLng := marginLat * lngStep / latStep
	g := exposureGrid{
		north:   nw.Lat + marginLat,
		west:    nw.Lng - marginLng,
		latStep: latStep,
		lngStep: lngStep,
	}
	g.rows = int(math.Ceil((g.north-(se.Lat-marginLat))/latStep)) + 1
	g.cols = int(math.Ceil((se.Lng+marginLng-g.west)/lngStep)) + 1
	return g
}

func (g exposureGrid) point(row, col int) geo.Point {
	return geo.Point{Lat: g.north - float64(row)*g.latStep, Lng: g.west + float64(col)*g.lngStep}
}

// ExposurePoints returns the points to look up the elevations of to render
// a tile's exposure, by row from the north west. They're a grid of 30 m
// cells around the tile, whatever its zoom, and so a few thousand at the
// highest zoom and some tens of thousands at the lowest.
func ExposurePoints(z, x, y int) []geo.Point {
	g := newExposureGrid(z, x, y)
	points := make([]geo.Point, 0, g.rows*g.cols)
	for row := range g.rows {
		for col := range g.cols {
			points = append(points, g.point(row, col))
		}
	}
	return points
}

// exposures estimates the exposure of each cell of the grid from its
// elevations.
func (g exposureGrid) exposures(elevations []float64) []Exposure {
	n := g.rows * g.cols
	degrees := make([]float64, n)
	aspects := make([]float64, n)
	at := func(row, col int) float64 {
		row = min(max(row, 0), g.rows-1)
		col = min(max(col, 0), g.cols-1)
		return elevations[row*g.cols+col]
	}
	for row := range g.rows {
		for col := range g.cols {
			degrees[row*g.cols+col], aspects[row*g.cols+col] = horn([3][3]float64{
				{at(row-1, col-1), at(row-1, col), at(row-1, col+1)},
				{at(row, col-1), at(row, col), at(row, col+1)},
				{at(row+1, col-1), at(row+1, col), at(row+1, col+1)},
			}, exposureCellMeters)
		}
	}

	// Each start zone cell marks the cells below it that an avalanche
	// starting there could reach: down its slope, within the alpha angle.
	reach := int(exposureReachMeters / exposureCellMeters)
	tanAlpha := math.Tan(alphaDegrees * math.Pi / 180)
	tanTrack := math.Tan(trackDegrees * math.Pi / 180)
	cosAspect := math.Cos(runoutAspectDegrees * math.Pi / 180)
	runout := make([]int32, n)
	track := make([]int32, n)
	for row := range g.rows {
		for col := range g.cols {
			i := row*g.cols + col
			if d := degrees[i]; !(d >= releaseMinDegrees && d <= releaseMaxDegrees) {
				continue
			}
			top := elevations[i]
			// The downhill direction, east and south, as rows run south.
			rad := aspects[i] * math.Pi / 180
			downEast, downSouth := math.Sin(rad), -math.Cos(rad)
			for dr := -reach; dr <= reach; dr++ {
				r := row + dr
				if r < 0 || r >= g.rows {
					continue
				}
				for dc := -reach; dc <= reach; dc++ {
					c := col + dc
					if c < 0 || c >= g.cols || (dr == 0 && dc == 0) {
						continue
					}
					dist := math.Hypot(float64(dr), float64(dc)) * exposureCellMeters
					if dist > exposureReachMeters {
						continue
					}
					// Below the start zone, in the direction it slides.
					if (float64(dc)*downEast+float64(dr)*downSouth)*exposureCellMeters < dist*cosAspect {
						continue
					}
					drop := top - elevations[r*g.cols+c]
					if drop < dist*tanAlpha {
						continue
					}
					runout[r*g.cols+c]++
					if drop >= dist*tanTrack {
						track[r*g.cols+c]++
					}
				}
			}
		}
	}

	result := make([]Exposure, n)
	for i := range result {
		d := degrees[i]
		switch {
		case d >= complexDegrees, track[i] >= complexReleaseCells:
			result[i] = ExposureComplex
		case d >= releaseMinDegrees, runout[i] >= challengingReleaseCells:
			result[i] = ExposureChallenging
		}
	}
	return result
}

// RenderExposure renders the tile z/x/y as a PNG from the elevations of its
// ExposurePoints, shading challenging and complex terrain.
func RenderExposure(z, x, y int, elevations []float64) ([]byte, error) {
	g := newExposureGrid(z, x, y)
	if len(elevations) != g.rows*g.cols {
		return nil, errElevations(len(elevations), g.rows*g.cols)
	}
	exposures := g.exposures(elevations)
	palette := color.Palette{color.NRGBA{}}
	for _, c := range ExposureColors {
		palette = append(palette, c)
	}
	img := image.NewPaletted(image.Rect(0, 0, TileSize, TileSize), palette)
	for py := range TileSize {
		for px := range TileSize {
			p := pixelPoint(z, x, y, float64(px), float64(py))
			row := int(math.Round((g.north - p.Lat) / g.latStep))
			col := int(math.Round((p.Lng - g.west) / g.lngStep))
			if row < 0 || row >= g.rows || col < 0 || col >= g.cols {
				continue
			}
			img.SetColorIndex(px, py, uint8(exposures[row*g.cols+col]))
		}
	}
	return encode(img)
}
