package landcover

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"math"
	"testing"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

func TestClassify(t *testing.T) {
	const since = 2006
	tests := []struct {
		name              string
		worldCover        byte
		lossYear, cutYear int
		wantCover         geo.Cover
		wantYear          int
	}{
		{"trees", worldCoverTrees, 0, 0, geo.CoverForest, 0},
		{"grass", worldCoverGrass, 0, 0, geo.CoverOpen, 0},
		{"snow", worldCoverSnowIce, 0, 0, geo.CoverSnowIce, 0},
		{"no data", worldCoverNoData, 0, 0, geo.CoverUnknown, 0},
		// A BC cut block counts even where the forest regrew.
		{"recent cut block", worldCoverTrees, 0, 2007, geo.CoverClearcut, 2007},
		{"old cut block", worldCoverTrees, 0, 1995, geo.CoverForest, 0},
		// Loss before WorldCover's year that it saw trees on regrew.
		{"loss regrown", worldCoverTrees, 2010, 0, geo.CoverForest, 0},
		{"loss still open", worldCoverShrubs, 2010, 0, geo.CoverClearcut, 2010},
		// Loss after WorldCover's year is a clear cut whatever it saw.
		{"loss after WorldCover", worldCoverTrees, 2023, 0, geo.CoverClearcut, 2023},
		{"old loss", worldCoverShrubs, 2002, 0, geo.CoverOpen, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cover, year := decodeCover(classify(tt.worldCover, tt.lossYear, tt.cutYear, since))
			if cover != tt.wantCover || year != tt.wantYear {
				t.Errorf("got %q in %d, want %q in %d", cover, year, tt.wantCover, tt.wantYear)
			}
		})
	}
}

// line returns a path due north from a point, length meters long.
func line(length float64) []geo.Point {
	start := geo.Point{Lat: 49.7, Lng: -123.08}
	return []geo.Point{start, {Lat: start.Lat + length/111_195, Lng: start.Lng}}
}

func TestSections(t *testing.T) {
	path := line(200)
	total := 0.0
	for i := 1; i < len(path); i++ {
		total += geo.Distance(path[i-1], path[i])
	}
	samples := Samples(path)
	if len(samples) != 20 {
		t.Fatalf("got %d samples, want 20", len(samples))
	}
	covers := make([]geo.Cover, 20)
	years := make([]int, 20)
	for i := range covers {
		switch {
		case i < 10:
			covers[i] = geo.CoverForest
		case i < 18:
			covers[i], years[i] = geo.CoverClearcut, 2007
		default:
			// 20 m of open ground is too short to keep.
			covers[i] = geo.CoverOpen
		}
	}
	// A single sample of open ground in the forest is too.
	covers[3] = geo.CoverOpen
	sections := Sections(path, covers, years)
	want := []geo.CoverSection{
		{StartMeters: 0, EndMeters: 100, Cover: geo.CoverForest},
		{StartMeters: 100, EndMeters: total, Cover: geo.CoverClearcut, CutYear: 2007},
	}
	if len(sections) != len(want) {
		t.Fatalf("got sections %+v, want %+v", sections, want)
	}
	for i := range want {
		if math.Abs(sections[i].StartMeters-want[i].StartMeters) > 0.01 || math.Abs(sections[i].EndMeters-want[i].EndMeters) > 0.01 ||
			sections[i].Cover != want[i].Cover || sections[i].CutYear != want[i].CutYear {
			t.Errorf("got section %d %+v, want %+v", i, sections[i], want[i])
		}
	}
	// The sections add up to the path.
	sum := 0.0
	for _, m := range geo.CoverMeters(sections) {
		sum += m
	}
	if math.Abs(sum-total) > 0.01 {
		t.Errorf("the sections add up to %.2f m, want %.2f m", sum, total)
	}
}

func TestSectionsShortPath(t *testing.T) {
	path := line(4)
	samples := Samples(path)
	if len(samples) != 1 {
		t.Fatalf("got %d samples, want 1 at the middle", len(samples))
	}
	sections := Sections(path, []geo.Cover{geo.CoverForest}, []int{0})
	if len(sections) != 1 || sections[0].Cover != geo.CoverForest || math.Abs(sections[0].EndMeters-4) > 0.01 {
		t.Errorf("got %+v, want 4 m of forest", sections)
	}
}

// tileWith returns a compressed tile whose pixels are all code but one,
// other, at col, row.
func tileWith(t *testing.T, code, other byte, col, row int) []byte {
	t.Helper()
	pixels := bytes.Repeat([]byte{code}, TileSize*TileSize)
	pixels[row*TileSize+col] = other
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	if _, err := w.Write(pixels); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTiles(t *testing.T) {
	p := geo.Point{Lat: 49.7279, Lng: -123.0790}
	key := TileAt(p.Lat, p.Lng)
	gx, gy := int(math.Floor((p.Lng+180)*pixelsPerDegree)), int(math.Floor((90-p.Lat)*pixelsPerDegree))
	data := map[TileKey][]byte{key: tileWith(t, codeForest, cutCode(2007), gx-key.X*TileSize, gy-key.Y*TileSize)}

	// The tiles survive being written and read, as the demo's are.
	var buf bytes.Buffer
	if err := WriteTiles(&buf, data); err != nil {
		t.Fatalf("WriteTiles: %v", err)
	}
	read, err := ReadTiles(&buf)
	if err != nil {
		t.Fatalf("ReadTiles: %v", err)
	}
	tiles := NewTiles(read)
	if cover, year := tiles.At(p.Lat, p.Lng); cover != geo.CoverClearcut || year != 2007 {
		t.Errorf("got %q in %d at the pixel, want a clear cut in 2007", cover, year)
	}
	if cover, _ := tiles.At(p.Lat+0.001, p.Lng); cover != geo.CoverForest {
		t.Errorf("got %q next to the pixel, want forest", cover)
	}
	// Outside the tiles, and with a corrupt tile, the cover is unknown.
	if cover, _ := tiles.At(p.Lat+1, p.Lng); cover != geo.CoverUnknown {
		t.Errorf("got %q outside the tiles, want unknown", cover)
	}
	bad := NewTiles(map[TileKey][]byte{key: []byte("not zlib")})
	if cover, _ := bad.At(p.Lat, p.Lng); cover != geo.CoverUnknown {
		t.Errorf("got %q from a corrupt tile, want unknown", cover)
	}
}

func TestRasterizeCutBlocks(t *testing.T) {
	// A square cut block of 10 by 10 pixels, with a hole of 2 by 2 pixels,
	// in a window of 20 by 20 pixels whose north west corner is at 49.75,
	// -123.1.
	gx0, gy0 := int((-123.1+180)*pixelsPerDegree), int((90-49.75)*pixelsPerDegree)
	at := func(col, row int) [2]float64 {
		return [2]float64{float64(gx0+col)/pixelsPerDegree - 180, 90 - float64(gy0+row)/pixelsPerDegree}
	}
	ring := func(c0, r0, c1, r1 int) [][2]float64 {
		return [][2]float64{at(c0, r0), at(c1, r0), at(c1, r1), at(c0, r1), at(c0, r0)}
	}
	blocks := []CutBlock{{Polygons: [][][][2]float64{{ring(5, 5, 15, 15), ring(9, 9, 11, 11)}}, Year: 2007}}
	years := rasterizeCutBlocks(blocks, gx0, gy0, 20, 20)
	count := 0
	for _, y := range years {
		if y != 0 {
			if y != 107 {
				t.Fatalf("got year %d, want 107 (2007)", y)
			}
			count++
		}
	}
	if count != 96 {
		t.Errorf("got %d pixels in the cut block, want 96", count)
	}
	if years[10*20+10] != 0 {
		t.Error("the hole is in the cut block")
	}
}

// memRange reads ranges of a file in memory.
type memRange []byte

func (m memRange) ReadRange(_ context.Context, offset, length int64) ([]byte, error) {
	end := min(offset+length, int64(len(m)))
	return m[min(offset, end):end], nil
}

// tiledGeoTIFF returns a little endian GeoTIFF of width by height pixels
// whose value is their column plus 10 times their row, in Deflate
// compressed tiles of 16 by 16, with its north west corner at north, west.
func tiledGeoTIFF(t *testing.T, width, height int, north, west, pixelDegrees float64) []byte {
	t.Helper()
	const block = 16
	across, down := (width+block-1)/block, (height+block-1)/block
	var blocks [][]byte
	for by := range down {
		for bx := range across {
			pixels := make([]byte, block*block)
			for y := range block {
				for x := range block {
					pixels[y*block+x] = byte(bx*block + x + 10*(by*block+y))
				}
			}
			var buf bytes.Buffer
			w := zlib.NewWriter(&buf)
			_, _ = w.Write(pixels)
			_ = w.Close()
			blocks = append(blocks, buf.Bytes())
		}
	}
	le := binary.LittleEndian
	var out []byte
	out = append(out, 'I', 'I', 42, 0, 8, 0, 0, 0)
	type entry struct {
		tag, typ uint16
		count    uint32
		value    []byte
	}
	u16 := func(v int) []byte { return le.AppendUint16(nil, uint16(v)) }
	u32s := func(vs []uint32) []byte {
		var b []byte
		for _, v := range vs {
			b = le.AppendUint32(b, v)
		}
		return b
	}
	f64s := func(vs ...float64) []byte {
		var b []byte
		for _, v := range vs {
			b = le.AppendUint64(b, math.Float64bits(v))
		}
		return b
	}
	n := len(blocks)
	offsets, counts := make([]uint32, n), make([]uint32, n)
	entries := []entry{
		{tagImageWidth, 3, 1, u16(width)},
		{tagImageLength, 3, 1, u16(height)},
		{tagBitsPerSample, 3, 1, u16(8)},
		{tagCompression, 3, 1, u16(compressionDeflate)},
		{tagSamplesPerPixel, 3, 1, u16(1)},
		{tagTileWidth, 3, 1, u16(block)},
		{tagTileLength, 3, 1, u16(block)},
		{tagTileOffsets, 4, uint32(n), nil},
		{tagTileByteCounts, 4, uint32(n), nil},
		{tagModelPixelScale, 12, 3, f64s(pixelDegrees, pixelDegrees, 0)},
		{tagModelTiepoint, 12, 6, f64s(0, 0, 0, west, north, 0)},
	}
	// The directory, then the values that don't fit in it, then the tiles.
	ifdSize := 2 + len(entries)*12 + 4
	extra := 8 + ifdSize
	dataStart := extra
	for _, e := range entries {
		size := len(e.value)
		if e.value == nil {
			size = int(e.count) * 4
		}
		if size > 4 {
			dataStart += size
		}
	}
	off := dataStart
	for i, b := range blocks {
		offsets[i], counts[i] = uint32(off), uint32(len(b))
		off += len(b)
	}
	entries[7].value, entries[8].value = u32s(offsets), u32s(counts)
	out = le.AppendUint16(out, uint16(len(entries)))
	var values []byte
	for _, e := range entries {
		out = le.AppendUint16(out, e.tag)
		out = le.AppendUint16(out, e.typ)
		out = le.AppendUint32(out, e.count)
		if len(e.value) <= 4 {
			out = append(out, append(e.value, make([]byte, 4-len(e.value))...)...)
		} else {
			out = le.AppendUint32(out, uint32(extra+len(values)))
			values = append(values, e.value...)
		}
	}
	out = le.AppendUint32(out, 0)
	out = append(out, values...)
	for _, b := range blocks {
		out = append(out, b...)
	}
	return out
}

func TestGeoTIFFWindow(t *testing.T) {
	ctx := context.Background()
	file := tiledGeoTIFF(t, 40, 24, 50, -124, 1.0/12000)
	tiff, err := openGeoTIFF(ctx, memRange(file))
	if err != nil {
		t.Fatalf("openGeoTIFF: %v", err)
	}
	if tiff.width != 40 || tiff.height != 24 || tiff.west != -124 || tiff.north != 50 {
		t.Errorf("got %dx%d at %v, %v, want 40x24 at 50, -124", tiff.width, tiff.height, tiff.north, tiff.west)
	}
	// A window across four tiles and past the image's east edge.
	pixels, err := tiff.window(ctx, 12, 10, 32, 8)
	if err != nil {
		t.Fatalf("window: %v", err)
	}
	for row := range 8 {
		for col := range 32 {
			x, y := 12+col, 10+row
			want := byte(x + 10*y)
			if x >= 40 {
				want = 0
			}
			if got := pixels[row*32+col]; got != want {
				t.Fatalf("got %d at %d, %d, want %d", got, x, y, want)
			}
		}
	}
}
