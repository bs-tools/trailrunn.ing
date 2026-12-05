// Package landcover classifies what covers the ground, forest, a recent
// clear cut or open ground, from ESA WorldCover, Hansen et al.'s Global
// Forest Change and, in British Columbia, the province's cut blocks.
//
// The sources are combined into tiles of one cover class per pixel, on
// WorldCover's grid of 1/12000 degree, about 9 m by 6 m at 49 degrees. Tiles
// are built for each imported region of the map data and stored with it,
// so routes are classified without reading the sources, which are hundreds
// of MB per file.
package landcover

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sync"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

const (
	// pixelsPerDegree is the resolution of the tiles, WorldCover's.
	pixelsPerDegree = 12000
	// forestChangePixelsPerDegree is the resolution of Global Forest Change,
	// a third of WorldCover's, on the same grid.
	forestChangePixelsPerDegree = 4000
	// TileSize is the width and height of a tile in pixels, 1/12 degree,
	// about 9 km by 6 km at 49 degrees, so that a route's tiles take a
	// moment to load and decode.
	TileSize = 1000
	// tilesPerDegree is the number of tiles across a degree.
	tilesPerDegree = pixelsPerDegree / TileSize
	// DefaultRecentCutYears is how many years a clear cut counts as one.
	// Clear cuts regrow into young forest that WorldCover takes for trees
	// or shrubs after about 10 to 15 years, though it's still exposed.
	DefaultRecentCutYears = 20
)

// The cover classes of pixels. A clear cut's code holds the year it was
// cut, from cutYearBase on.
const (
	codeUnknown  = 0
	codeForest   = 1
	codeClearcut = 2
	codeOpen     = 3
	codeBuiltUp  = 4
	codeSnowIce  = 5
	codeWater    = 6
	// codeCutYearBase is the code of a clear cut in cutYearOrigin: the
	// codes after it are the years after.
	codeCutYearBase = 32
	cutYearOrigin   = 1990
)

// TileKey identifies a tile: X counts tiles east from 180 degrees west, and
// Y south from 90 degrees north.
type TileKey struct{ X, Y int }

// TileAt returns the key of the tile containing lat, lng.
func TileAt(lat, lng float64) TileKey {
	return TileKey{X: int(math.Floor((lng + 180) * tilesPerDegree)), Y: int(math.Floor((90 - lat) * tilesPerDegree))}
}

// TilesIn returns the keys of the tiles covering bounds.
func TilesIn(bounds geo.Bounds) []TileKey {
	nw, se := TileAt(bounds.MaxLat, bounds.MinLng), TileAt(bounds.MinLat, bounds.MaxLng)
	var keys []TileKey
	for y := nw.Y; y <= se.Y; y++ {
		for x := nw.X; x <= se.X; x++ {
			keys = append(keys, TileKey{X: x, Y: y})
		}
	}
	return keys
}

// Config configures where the sources are read from.
type Config struct {
	Client          *http.Client
	WorldCoverURL   string
	ForestChangeURL string
	// The web feature service with BC's cut blocks. Empty leaves them out.
	CutBlocksURL string
	// The current year, which clear cuts are counted back from.
	Year int
	// How many years a clear cut counts as one.
	RecentCutYears int
}

// DefaultConfig returns the configuration reading the published sources
// with client, in year.
func DefaultConfig(client *http.Client, year int) Config {
	return Config{
		Client:          client,
		WorldCoverURL:   DefaultWorldCoverURL,
		ForestChangeURL: DefaultForestChangeURL,
		CutBlocksURL:    DefaultCutBlocksURL,
		Year:            year,
		RecentCutYears:  DefaultRecentCutYears,
	}
}

// Builder builds the tiles of an area from the sources.
type Builder struct {
	cfg          Config
	worldCover   rasters
	forestChange rasters
}

// NewBuilder creates a Builder.
func NewBuilder(cfg Config) *Builder {
	return &Builder{
		cfg:          cfg,
		worldCover:   rasters{client: cfg.Client, baseURL: cfg.WorldCoverURL},
		forestChange: rasters{client: cfg.Client, baseURL: cfg.ForestChangeURL},
	}
}

// Build builds the tiles covering bounds, compressed, leaving out tiles
// with no data, like those of the open ocean.
func (b *Builder) Build(ctx context.Context, bounds geo.Bounds) (map[TileKey][]byte, error) {
	keys := TilesIn(bounds)
	if len(keys) == 0 {
		return nil, nil
	}
	first, last := keys[0], keys[len(keys)-1]
	extent := geo.Bounds{
		MinLat: 90 - float64(last.Y+1)/tilesPerDegree, MaxLat: 90 - float64(first.Y)/tilesPerDegree,
		MinLng: float64(first.X)/tilesPerDegree - 180, MaxLng: float64(last.X+1)/tilesPerDegree - 180,
	}
	since := b.cfg.Year - b.cfg.RecentCutYears
	var blocks []CutBlock
	if b.cfg.CutBlocksURL != "" {
		var err error
		if blocks, err = CutBlocks(ctx, b.cfg.Client, b.cfg.CutBlocksURL, extent, since); err != nil {
			return nil, err
		}
	}
	tiles := map[TileKey][]byte{}
	for y := first.Y; y <= last.Y; y++ {
		if err := b.buildRow(ctx, y, first.X, last.X, blocks, since, tiles); err != nil {
			return nil, err
		}
	}
	return tiles, nil
}

// buildRow builds the tiles of row y from x0 to x1.
func (b *Builder) buildRow(ctx context.Context, y, x0, x1 int, blocks []CutBlock, since int, tiles map[TileKey][]byte) error {
	gx0, gy0 := x0*TileSize, y*TileSize
	width := (x1 - x0 + 1) * TileSize
	worldCover := make([]byte, width*TileSize)
	if err := readGrid(ctx, &b.worldCover, pixelsPerDegree, 3, worldCoverTileName, gx0, gy0, width, TileSize, worldCover); err != nil {
		return err
	}
	// The forest change pixels covering the row's, three to one.
	fx0, fy0 := gx0/3, gy0/3
	fWidth, fHeight := (gx0+width+2)/3-fx0, (gy0+TileSize+2)/3-fy0
	lossYears := make([]byte, fWidth*fHeight)
	if err := readGrid(ctx, &b.forestChange, forestChangePixelsPerDegree, 10, forestChangeTileName, fx0, fy0, fWidth, fHeight, lossYears); err != nil {
		return err
	}
	cutYears := rasterizeCutBlocks(blocks, gx0, gy0, width, TileSize)
	codes := make([]byte, width*TileSize)
	for row := range TileSize {
		for col := range width {
			i := row*width + col
			lossYear := 0
			if l := lossYears[((gy0+row)/3-fy0)*fWidth+(gx0+col)/3-fx0]; l > 0 {
				lossYear = 2000 + int(l)
			}
			cutYear := 0
			if c := cutYears[i]; c > 0 {
				cutYear = 1900 + int(c)
			}
			codes[i] = classify(worldCover[i], lossYear, cutYear, since)
		}
	}
	for x := x0; x <= x1; x++ {
		tile := make([]byte, TileSize*TileSize)
		known := false
		for row := range TileSize {
			src := codes[row*width+(x-x0)*TileSize : row*width+(x-x0+1)*TileSize]
			copy(tile[row*TileSize:], src)
			known = known || slices.ContainsFunc(src, func(c byte) bool { return c != codeUnknown })
		}
		if !known {
			continue
		}
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		if _, err := w.Write(tile); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		tiles[TileKey{X: x, Y: y}] = buf.Bytes()
	}
	return nil
}

func worldCoverTileName(lat, lng int) string {
	// WorldCover names its files by their south west corner.
	return worldCoverTile(lat-3, lng)
}

func forestChangeTileName(lat, lng int) string {
	// Global Forest Change names its files by their north west corner.
	return forestChangeTile(lat, lng)
}

// readGrid reads the window of a source's grid of ppd pixels per degree
// from column gx0 east of 180 degrees west and row gy0 south of 90 degrees
// north, width by height pixels, into out, from its files of fileDegrees
// by fileDegrees named by name(north, west).
func readGrid(ctx context.Context, r *rasters, ppd, fileDegrees int, name func(north, west int) string, gx0, gy0, width, height int, out []byte) error {
	filePixels := ppd * fileDegrees
	for fy := floorDiv(gy0, filePixels); fy <= floorDiv(gy0+height-1, filePixels); fy++ {
		for fx := floorDiv(gx0, filePixels); fx <= floorDiv(gx0+width-1, filePixels); fx++ {
			north, west := 90-fy*fileDegrees, fx*fileDegrees-180
			t, err := r.get(ctx, name(north, west))
			if err != nil {
				return err
			}
			if t == nil {
				continue
			}
			if t.width != filePixels || t.height != filePixels ||
				math.Abs(t.west-float64(west)) > 1e-6 || math.Abs(t.north-float64(north)) > 1e-6 {
				return fmt.Errorf("the land cover file %s isn't on the expected grid", name(north, west))
			}
			// The part of the window in this file, in the file's pixels.
			fileX, fileY := fx*filePixels, fy*filePixels
			x0, x1 := max(gx0, fileX), min(gx0+width, fileX+filePixels)
			y0, y1 := max(gy0, fileY), min(gy0+height, fileY+filePixels)
			pixels, err := t.window(ctx, x0-fileX, y0-fileY, x1-x0, y1-y0)
			if err != nil {
				return fmt.Errorf("failed to read %s: %w", name(north, west), err)
			}
			for y := y0; y < y1; y++ {
				copy(out[(y-gy0)*width+(x0-gx0):], pixels[(y-y0)*(x1-x0):(y-y0+1)*(x1-x0)])
			}
		}
	}
	return nil
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// classify returns the code of a pixel from its WorldCover class, the year
// forest was lost there, if any, and the year its cut block was logged, if
// any, counting cuts from since on as clear cuts:
//
//  1. A recent cut block is a clear cut.
//  2. Recent forest loss is a clear cut, unless WorldCover saw trees after
//     it, as the forest regrew or the loss was a few trees.
//  3. Otherwise, WorldCover's class.
func classify(worldCover byte, lossYear, cutYear, since int) byte {
	switch {
	case cutYear >= since:
		return cutCode(cutYear)
	case lossYear >= since && (lossYear > worldCoverYear || worldCover != worldCoverTrees):
		return cutCode(lossYear)
	}
	switch worldCover {
	case worldCoverTrees, worldCoverMangroves:
		return codeForest
	case worldCoverShrubs, worldCoverGrass, worldCoverCropland, worldCoverBare, worldCoverWetland, worldCoverMoss:
		return codeOpen
	case worldCoverBuiltUp:
		return codeBuiltUp
	case worldCoverSnowIce:
		return codeSnowIce
	case worldCoverWater:
		return codeWater
	}
	return codeUnknown
}

func cutCode(year int) byte {
	if year < cutYearOrigin || year-cutYearOrigin > 255-codeCutYearBase {
		return codeClearcut
	}
	return byte(codeCutYearBase + year - cutYearOrigin)
}

// decodeCover returns the cover and cut year of a code.
func decodeCover(code byte) (geo.Cover, int) {
	switch {
	case code >= codeCutYearBase:
		return geo.CoverClearcut, cutYearOrigin + int(code) - codeCutYearBase
	case code == codeForest:
		return geo.CoverForest, 0
	case code == codeClearcut:
		return geo.CoverClearcut, 0
	case code == codeOpen:
		return geo.CoverOpen, 0
	case code == codeBuiltUp:
		return geo.CoverBuiltUp, 0
	case code == codeSnowIce:
		return geo.CoverSnowIce, 0
	case code == codeWater:
		return geo.CoverWater, 0
	}
	return geo.CoverUnknown, 0
}

// rasterizeCutBlocks returns the year each pixel of the window was logged,
// counted from 1900, 0 if it wasn't, from the cut blocks. Pixels are in a
// cut block if their center is, by the even-odd rule, so the holes of
// multipolygons are left out.
func rasterizeCutBlocks(blocks []CutBlock, gx0, gy0, width, height int) []uint8 {
	years := make([]uint8, width*height)
	north := 90 - float64(gy0)/pixelsPerDegree
	south := 90 - float64(gy0+height)/pixelsPerDegree
	west := float64(gx0)/pixelsPerDegree - 180
	east := float64(gx0+width)/pixelsPerDegree - 180
	var crossings []float64
	for _, block := range blocks {
		year := uint8(min(max(block.Year-1900, 1), 255))
		for _, polygon := range block.Polygons {
			minLat, maxLat, minLng, maxLng := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
			for _, ring := range polygon {
				for _, p := range ring {
					minLng, maxLng = math.Min(minLng, p[0]), math.Max(maxLng, p[0])
					minLat, maxLat = math.Min(minLat, p[1]), math.Max(maxLat, p[1])
				}
			}
			if maxLat < south || minLat > north || maxLng < west || minLng > east {
				continue
			}
			row0 := max(0, int((90-maxLat)*pixelsPerDegree)-gy0)
			row1 := min(height-1, int((90-minLat)*pixelsPerDegree)-gy0)
			for row := row0; row <= row1; row++ {
				lat := 90 - (float64(gy0+row)+0.5)/pixelsPerDegree
				crossings = crossings[:0]
				for _, ring := range polygon {
					for i := range ring {
						a, b := ring[i], ring[(i+1)%len(ring)]
						if (a[1] > lat) != (b[1] > lat) {
							crossings = append(crossings, a[0]+(lat-a[1])/(b[1]-a[1])*(b[0]-a[0]))
						}
					}
				}
				sortFloats(crossings)
				for i := 0; i+1 < len(crossings); i += 2 {
					// The pixels whose centers are between the crossings.
					c0 := int(math.Ceil((crossings[i]+180)*pixelsPerDegree-0.5)) - gx0
					c1 := int(math.Floor((crossings[i+1]+180)*pixelsPerDegree-0.5)) - gx0
					for col := max(c0, 0); col <= min(c1, width-1); col++ {
						years[row*width+col] = max(years[row*width+col], year)
					}
				}
			}
		}
	}
	return years
}

func sortFloats(s []float64) {
	// Insertion sort: a row crosses a polygon's rings a few times.
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ErrBadTile is returned for a tile that doesn't decode.
var ErrBadTile = errors.New("the land cover tile is corrupt")

// Tiles looks up the cover of points from compressed tiles, decoding them
// as they're needed. It's safe for concurrent use.
type Tiles struct {
	mu      sync.Mutex
	data    map[TileKey][]byte
	decoded map[TileKey][]byte
	// The order tiles were decoded in, to drop the oldest.
	order []TileKey
}

// maxDecodedTiles bounds the memory of decoded tiles, 1 MB each: a long
// route crosses a few dozen.
const maxDecodedTiles = 64

// NewTiles creates Tiles from compressed tiles.
func NewTiles(data map[TileKey][]byte) *Tiles {
	return &Tiles{data: data, decoded: map[TileKey][]byte{}}
}

// Empty reports whether there are no tiles.
func (t *Tiles) Empty() bool {
	return t == nil || len(t.data) == 0
}

// At returns the cover at lat, lng, and for a clear cut the year it was
// cut, if known. The cover is unknown outside the tiles.
func (t *Tiles) At(lat, lng float64) (geo.Cover, int) {
	if t.Empty() {
		return geo.CoverUnknown, 0
	}
	gx, gy := int(math.Floor((lng+180)*pixelsPerDegree)), int(math.Floor((90-lat)*pixelsPerDegree))
	key := TileKey{X: floorDiv(gx, TileSize), Y: floorDiv(gy, TileSize)}
	tile := t.tile(key)
	if tile == nil {
		return geo.CoverUnknown, 0
	}
	return decodeCover(tile[(gy-key.Y*TileSize)*TileSize+gx-key.X*TileSize])
}

func (t *Tiles) tile(key TileKey) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if tile, ok := t.decoded[key]; ok {
		return tile
	}
	data, ok := t.data[key]
	if !ok {
		return nil
	}
	tile, err := decodeTile(data)
	if err != nil {
		// A corrupt tile is taken as missing: the cover is unknown there.
		tile = nil
	}
	if len(t.order) >= maxDecodedTiles {
		delete(t.decoded, t.order[0])
		t.order = t.order[1:]
	}
	t.decoded[key] = tile
	t.order = append(t.order, key)
	return tile
}

func decodeTile(data []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBadTile
	}
	defer r.Close()
	tile := make([]byte, TileSize*TileSize)
	if _, err := io.ReadFull(r, tile); err != nil {
		return nil, ErrBadTile
	}
	return tile, nil
}
