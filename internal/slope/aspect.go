package slope

import (
	"fmt"
	"image/color"
	"math"
	"strings"
)

// Aspects are the eight compass directions slopes face, as avalanche
// forecasts name them, clockwise from north.
var Aspects = []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}

// AspectColors are the colors of the aspects, in the order of Aspects: cold
// blues for the shaded north, warm reds and yellows for the sunny south.
var AspectColors = []color.NRGBA{
	{R: 0x1d, G: 0x4e, B: 0xd8, A: 0xb0},
	{R: 0x06, G: 0xb6, B: 0xd4, A: 0xb0},
	{R: 0x16, G: 0xa3, B: 0x4a, A: 0xb0},
	{R: 0xa3, G: 0xe6, B: 0x35, A: 0xb0},
	{R: 0xfa, G: 0xcc, B: 0x15, A: 0xb0},
	{R: 0xf9, G: 0x73, B: 0x16, A: 0xb0},
	{R: 0xdc, G: 0x26, B: 0x26, A: 0xb0},
	{R: 0x93, G: 0x33, B: 0xea, A: 0xb0},
}

// MinAspectDegrees is the slope angle from which aspects are shaded. On
// gentler slopes the aspect hardly changes how the sun and wind treat the
// snow, and shading them would cover the map.
const MinAspectDegrees = 20

// ParseAspects parses a set of aspects, like "N-NE-E", or "all" for every
// aspect, into which of Aspects it includes.
func ParseAspects(s string) ([8]bool, error) {
	var set [8]bool
	if s == "all" {
		for i := range set {
			set[i] = true
		}
		return set, nil
	}
	for name := range strings.SplitSeq(s, "-") {
		i := aspectIndex(name)
		if i < 0 {
			return set, fmt.Errorf("unknown aspect %q, want one of %s", name, strings.Join(Aspects, ", "))
		}
		set[i] = true
	}
	return set, nil
}

func aspectIndex(name string) int {
	for i, a := range Aspects {
		if a == name {
			return i
		}
	}
	return -1
}

// AspectOf returns the index in Aspects of the direction a slope faces, from
// its aspect in degrees clockwise from north.
func AspectOf(degrees float64) int {
	return int(math.Mod(degrees+22.5, 360)/45) % 8
}

// RenderAspect renders the tile z/x/y as a PNG from the elevations of its
// GridPoints, shading the slopes of MinAspectDegrees and steeper that face
// one of the aspects in the set by the direction they face.
func RenderAspect(z, x, y int, elevations []float64, set [8]bool) ([]byte, error) {
	palette := color.Palette{color.NRGBA{}}
	for _, c := range AspectColors {
		palette = append(palette, c)
	}
	return renderPixels(z, x, y, elevations, palette, func(p pixel) uint8 {
		// NaN, from missing elevations, isn't steep.
		if !(p.degrees >= MinAspectDegrees) {
			return 0
		}
		i := AspectOf(p.aspectDegrees)
		if !set[i] {
			return 0
		}
		return uint8(i + 1)
	})
}

// BelowColor shades the terrain below an elevation.
var BelowColor = color.NRGBA{R: 0x78, G: 0x50, B: 0x28, A: 0x70}

// RenderBelow renders the tile z/x/y as a PNG from the elevations of its
// GridPoints, shading the terrain below an elevation in meters: below the
// snow line, where there's too little snow to ski, or below the freezing
// level, where it rains on the snow.
func RenderBelow(z, x, y int, elevations []float64, meters float64) ([]byte, error) {
	palette := color.Palette{color.NRGBA{}, BelowColor}
	return renderPixels(z, x, y, elevations, palette, func(p pixel) uint8 {
		if p.elevationMeters < meters {
			return 1
		}
		return 0
	})
}
