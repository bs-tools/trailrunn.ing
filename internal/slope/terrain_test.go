package slope_test

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
	"github.com/bs-tools/trailrunn.ing/internal/slope"
)

// decoder returns a function decoding a rendered tile, failing the test
// on errors. It takes a renderer's results as they are.
func decoder(t *testing.T) func(data []byte, err error) *image.Paletted {
	return func(data []byte, err error) *image.Paletted {
		t.Helper()
		return decode(t, data, err)
	}
}

func decode(t *testing.T, data []byte, err error) *image.Paletted {
	t.Helper()
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	paletted, ok := img.(*image.Paletted)
	if !ok {
		t.Fatalf("got a %T, want a paletted image", img)
	}
	return paletted
}

// tilted returns the elevations of points on a plane rising degrees toward
// the bearing upDegrees, clockwise from north.
func tilted(points []geo.Point, degrees, upDegrees float64) []float64 {
	origin := points[0]
	rise := math.Tan(degrees * math.Pi / 180)
	up := upDegrees * math.Pi / 180
	elevations := make([]float64, len(points))
	for i, p := range points {
		north := (p.Lat - origin.Lat) * 111320
		east := (p.Lng - origin.Lng) * 111320 * math.Cos(origin.Lat*math.Pi/180)
		elevations[i] = 2000 + (north*math.Cos(up)+east*math.Sin(up))*rise
	}
	return elevations
}

func TestRenderAspect(t *testing.T) {
	t.Parallel()
	z, x, y := 14, 2593, 5578
	points := slope.GridPoints(z, x, y)
	all, err := slope.ParseAspects("all")
	if err != nil {
		t.Fatalf("ParseAspects: %v", err)
	}
	// A slope rising to the north faces south, and one rising to the east
	// faces west.
	for _, tc := range []struct {
		upDegrees float64
		want      string
	}{{0, "S"}, {90, "W"}, {180, "N"}, {225, "NE"}} {
		img := decoder(t)(slope.RenderAspect(z, x, y, tilted(points, 30, tc.upDegrees), all))
		if got := slope.Aspects[img.ColorIndexAt(128, 128)-1]; got != tc.want {
			t.Errorf("rising toward %v°: aspect %s, want %s", tc.upDegrees, got, tc.want)
		}
	}
	// Only the aspects asked for, and only steep enough slopes.
	north, err := slope.ParseAspects("N-NE")
	if err != nil {
		t.Fatalf("ParseAspects: %v", err)
	}
	if got := decoder(t)(slope.RenderAspect(z, x, y, tilted(points, 30, 0), north)).ColorIndexAt(128, 128); got != 0 {
		t.Errorf("a south face shaded %d for N-NE, want clear", got)
	}
	if got := decoder(t)(slope.RenderAspect(z, x, y, tilted(points, 10, 180), all)).ColorIndexAt(128, 128); got != 0 {
		t.Errorf("a 10° slope shaded %d, want clear", got)
	}
	if _, err := slope.ParseAspects("N-UP"); err == nil {
		t.Error("ParseAspects of an unknown aspect succeeded")
	}
}

func TestRenderBelow(t *testing.T) {
	t.Parallel()
	z, x, y := 14, 2593, 5578
	points := slope.GridPoints(z, x, y)
	// Rising to the north: the south of the tile is lower.
	elevations := tilted(points, 5, 0)
	middle := elevations[129*258+129]
	img := decoder(t)(slope.RenderBelow(z, x, y, elevations, middle))
	if img.ColorIndexAt(128, 250) != 1 || img.ColorIndexAt(128, 5) != 0 {
		t.Errorf("got %d in the south and %d in the north, want the south below shaded",
			img.ColorIndexAt(128, 250), img.ColorIndexAt(128, 5))
	}
}

func TestRenderExposure(t *testing.T) {
	t.Parallel()
	z, x, y := 14, 2593, 5578
	points := slope.ExposurePoints(z, x, y)
	// A valley floor in the south of the tile, under a 40° face rising to
	// the north from the middle of the tile.
	middleLat := (points[0].Lat + points[len(points)-1].Lat) / 2
	elevations := make([]float64, len(points))
	for i, p := range points {
		north := (p.Lat - middleLat) * 111320
		if north > 0 {
			elevations[i] = north * math.Tan(40*math.Pi/180)
		}
	}
	img := decoder(t)(slope.RenderExposure(z, x, y, elevations))
	if got := img.ColorIndexAt(128, 40); got != uint8(slope.ExposureComplex) {
		t.Errorf("the face is %d, want complex", got)
	}
	// Right below the face, avalanches from it reach.
	if got := img.ColorIndexAt(128, 140); got == uint8(slope.ExposureSimple) {
		t.Errorf("the foot of the face is simple, want exposed")
	}
	// Far out on the flat, beyond the runout, it's simple. A tile at zoom
	// 14 is about 1.6 km high, so its south edge is 800 m from the face.
	if got := img.ColorIndexAt(128, 255); got != uint8(slope.ExposureSimple) {
		t.Errorf("the flat far from the face is %d, want simple", got)
	}
}
