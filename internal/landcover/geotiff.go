package landcover

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"

	"golang.org/x/image/tiff/lzw"
)

// TIFF tags read from GeoTIFFs.
const (
	tagImageWidth       = 256
	tagImageLength      = 257
	tagBitsPerSample    = 258
	tagCompression      = 259
	tagStripOffsets     = 273
	tagSamplesPerPixel  = 277
	tagRowsPerStrip     = 278
	tagStripByteCounts  = 279
	tagPredictor        = 317
	tagTileWidth        = 322
	tagTileLength       = 323
	tagTileOffsets      = 324
	tagTileByteCounts   = 325
	tagModelPixelScale  = 33550
	tagModelTiepoint    = 33922
	compressionNone     = 1
	compressionLZW      = 5
	compressionDeflate  = 8
	compressionDeflate2 = 32946
)

const (
	// headerBytes is how much of a GeoTIFF is read first, which holds the
	// image's directory in the files read here. Arrays beyond it, like a
	// large file's block offsets, are read separately.
	headerBytes = 64 << 10
	// maxRangeGap is the largest gap between blocks read in one request:
	// downloading a little extra costs less than another round trip.
	maxRangeGap = 256 << 10
	// maxBlockBytes bounds a block's size, compressed or not, so a corrupt
	// file can't exhaust memory.
	maxBlockBytes = 16 << 20
)

// rangeReader reads byte ranges of a file, such as a GeoTIFF on a web
// server, without downloading all of it.
type rangeReader interface {
	ReadRange(ctx context.Context, offset, length int64) ([]byte, error)
}

// httpRange reads ranges of a file over HTTP.
type httpRange struct {
	client *http.Client
	url    string
}

// errNotFound is returned when a file doesn't exist, like a WorldCover tile
// of the open ocean, which has no land to cover.
var errNotFound = errors.New("the file doesn't exist")

func (h httpRange) ReadRange(ctx context.Context, offset, length int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-"+strconv.FormatInt(offset+length-1, 10))
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", h.url, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusNotFound, http.StatusForbidden:
		// S3 answers 403 for missing objects of public buckets.
		return nil, errNotFound
	default:
		return nil, fmt.Errorf("failed to read %s: status %d", h.url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, length+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", h.url, err)
	}
	if int64(len(data)) != length {
		return nil, fmt.Errorf("failed to read %s: got %d bytes of a range of %d", h.url, len(data), length)
	}
	return data, nil
}

// geoTIFF is a single band, 8 bit GeoTIFF in geographic coordinates, read
// in windows: only the blocks, tiles or strips, covering a window are
// downloaded. WorldCover and Hansen's Global Forest Change files are
// several hundred MB each, of which an imported region needs a few.
type geoTIFF struct {
	src         rangeReader
	order       binary.ByteOrder
	width       int
	height      int
	blockWidth  int
	blockHeight int
	offsets     []uint64
	counts      []uint64
	compression int
	// The longitude and latitude of the north west corner of the image,
	// and the size of a pixel in degrees.
	west, north, pixelDegrees float64
}

// openGeoTIFF reads the directory of a GeoTIFF.
func openGeoTIFF(ctx context.Context, src rangeReader) (*geoTIFF, error) {
	head, err := src.ReadRange(ctx, 0, headerBytes)
	if err != nil {
		return nil, err
	}
	var order binary.ByteOrder
	switch string(head[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return nil, errors.New("not a TIFF file")
	}
	if order.Uint16(head[2:]) != 42 {
		return nil, errors.New("not a classic TIFF file")
	}
	ifd := int64(order.Uint32(head[4:]))
	if ifd+2 > int64(len(head)) {
		return nil, errors.New("the TIFF's directory is past its header")
	}
	entries := int64(order.Uint16(head[ifd:]))
	if ifd+2+entries*12 > int64(len(head)) {
		return nil, errors.New("the TIFF's directory is past its header")
	}
	t := &geoTIFF{src: src, order: order, compression: compressionNone}
	values := map[int][]float64{}
	var stripOffsets, stripCounts, tileOffsets, tileCounts []uint64
	bits, samples, predictor, rowsPerStrip := 8, 1, 1, 0
	for i := range entries {
		e := head[ifd+2+i*12 : ifd+14+i*12]
		tag, typ, count := int(order.Uint16(e)), order.Uint16(e[2:]), int64(order.Uint32(e[4:]))
		size := typeSize(typ)
		if size == 0 {
			continue
		}
		raw := e[8:12]
		if n := size * count; n > 4 {
			offset := int64(order.Uint32(e[8:]))
			if n > maxBlockBytes {
				return nil, fmt.Errorf("the TIFF's tag %d is too large", tag)
			}
			if offset+n <= int64(len(head)) {
				raw = head[offset : offset+n]
			} else if raw, err = src.ReadRange(ctx, offset, n); err != nil {
				return nil, err
			}
		}
		ints := make([]uint64, count)
		floats := make([]float64, count)
		for j := range count {
			b := raw[j*size:]
			switch typ {
			case 3:
				ints[j] = uint64(order.Uint16(b))
			case 4:
				ints[j] = uint64(order.Uint32(b))
			case 16:
				ints[j] = order.Uint64(b)
			case 12:
				floats[j] = math.Float64frombits(order.Uint64(b))
			}
			if typ != 12 {
				floats[j] = float64(ints[j])
			}
		}
		switch tag {
		case tagImageWidth:
			t.width = int(ints[0])
		case tagImageLength:
			t.height = int(ints[0])
		case tagBitsPerSample:
			bits = int(ints[0])
		case tagSamplesPerPixel:
			samples = int(ints[0])
		case tagCompression:
			t.compression = int(ints[0])
		case tagPredictor:
			predictor = int(ints[0])
		case tagRowsPerStrip:
			rowsPerStrip = int(ints[0])
		case tagTileWidth:
			t.blockWidth = int(ints[0])
		case tagTileLength:
			t.blockHeight = int(ints[0])
		case tagStripOffsets:
			stripOffsets = ints
		case tagStripByteCounts:
			stripCounts = ints
		case tagTileOffsets:
			tileOffsets = ints
		case tagTileByteCounts:
			tileCounts = ints
		case tagModelPixelScale, tagModelTiepoint:
			values[tag] = floats
		}
	}
	switch {
	case bits != 8 || samples != 1:
		return nil, fmt.Errorf("the TIFF has %d samples of %d bits, want one of 8", samples, bits)
	case predictor != 1:
		return nil, fmt.Errorf("the TIFF uses predictor %d, which isn't supported", predictor)
	case t.compression != compressionNone && t.compression != compressionLZW &&
		t.compression != compressionDeflate && t.compression != compressionDeflate2:
		return nil, fmt.Errorf("the TIFF uses compression %d, which isn't supported", t.compression)
	case t.width <= 0 || t.height <= 0:
		return nil, errors.New("the TIFF has no size")
	}
	if tileOffsets != nil {
		t.offsets, t.counts = tileOffsets, tileCounts
	} else {
		if rowsPerStrip <= 0 || rowsPerStrip > t.height {
			rowsPerStrip = t.height
		}
		t.offsets, t.counts = stripOffsets, stripCounts
		t.blockWidth, t.blockHeight = t.width, rowsPerStrip
	}
	if t.blockWidth <= 0 || t.blockHeight <= 0 || t.blockWidth*t.blockHeight > maxBlockBytes {
		return nil, errors.New("the TIFF's blocks have no size or are too large")
	}
	blocks := t.blocksAcross() * ((t.height + t.blockHeight - 1) / t.blockHeight)
	if len(t.offsets) != blocks || len(t.counts) != blocks {
		return nil, fmt.Errorf("the TIFF has %d block offsets and %d sizes, want %d", len(t.offsets), len(t.counts), blocks)
	}
	scale, tie := values[tagModelPixelScale], values[tagModelTiepoint]
	if len(scale) < 2 || len(tie) < 6 || scale[0] <= 0 || scale[0] != scale[1] {
		return nil, errors.New("the TIFF isn't a GeoTIFF with square pixels")
	}
	// The tie point maps pixel (i, j) to the point (x, y).
	t.pixelDegrees = scale[0]
	t.west = tie[3] - tie[0]*scale[0]
	t.north = tie[4] + tie[1]*scale[1]
	return t, nil
}

func typeSize(typ uint16) int64 {
	switch typ {
	case 1, 2, 6, 7:
		return 1
	case 3, 8:
		return 2
	case 4, 9, 11:
		return 4
	case 5, 10, 12, 16:
		return 8
	}
	return 0
}

func (t *geoTIFF) blocksAcross() int {
	return (t.width + t.blockWidth - 1) / t.blockWidth
}

// window reads the pixels of the rows row0 to row0+rows and the columns
// col0 to col0+cols, row by row. Pixels outside the image are 0.
func (t *geoTIFF) window(ctx context.Context, col0, row0, cols, rows int) ([]byte, error) {
	out := make([]byte, cols*rows)
	bx0, bx1 := max(col0, 0)/t.blockWidth, min(col0+cols, t.width)-1
	by0, by1 := max(row0, 0)/t.blockHeight, min(row0+rows, t.height)-1
	if bx1 < 0 || by1 < 0 || bx0*t.blockWidth >= t.width || by0*t.blockHeight >= t.height {
		return out, nil
	}
	bx1 /= t.blockWidth
	by1 /= t.blockHeight
	var blocks []int
	for by := by0; by <= by1; by++ {
		for bx := bx0; bx <= bx1; bx++ {
			if i := by*t.blocksAcross() + bx; t.counts[i] > 0 {
				blocks = append(blocks, i)
			}
		}
	}
	// Read blocks stored close together in one request each.
	slices.SortFunc(blocks, func(a, b int) int { return int(int64(t.offsets[a]) - int64(t.offsets[b])) })
	for start := 0; start < len(blocks); {
		end := start + 1
		for end < len(blocks) {
			prev, next := blocks[end-1], blocks[end]
			if t.offsets[next] < t.offsets[prev]+t.counts[prev] || t.offsets[next]-(t.offsets[prev]+t.counts[prev]) > maxRangeGap {
				break
			}
			end++
		}
		first, last := blocks[start], blocks[end-1]
		offset := int64(t.offsets[first])
		data, err := t.src.ReadRange(ctx, offset, int64(t.offsets[last]+t.counts[last])-offset)
		if err != nil {
			return nil, err
		}
		for _, i := range blocks[start:end] {
			if t.counts[i] > maxBlockBytes {
				return nil, errors.New("a block of the TIFF is too large")
			}
			from := int64(t.offsets[i]) - offset
			pixels, err := t.decode(data[from : from+int64(t.counts[i])])
			if err != nil {
				return nil, err
			}
			t.copyBlock(out, pixels, i, col0, row0, cols, rows)
		}
		start = end
	}
	return out, nil
}

// decode decompresses a block.
func (t *geoTIFF) decode(data []byte) ([]byte, error) {
	size := t.blockWidth * t.blockHeight
	var r io.Reader
	switch t.compression {
	case compressionNone:
		r = bytes.NewReader(data)
	case compressionLZW:
		lr := lzw.NewReader(bytes.NewReader(data), lzw.MSB, 8)
		defer lr.Close()
		r = lr
	default:
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("failed to decompress a block of the TIFF: %w", err)
		}
		defer zr.Close()
		r = zr
	}
	pixels := make([]byte, size)
	// The last strip of an image may be shorter than the others.
	if _, err := io.ReadFull(r, pixels); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("failed to decompress a block of the TIFF: %w", err)
	}
	return pixels, nil
}

// copyBlock copies the pixels of block i that are within the window into
// out.
func (t *geoTIFF) copyBlock(out, pixels []byte, i, col0, row0, cols, rows int) {
	bx, by := i%t.blocksAcross()*t.blockWidth, i/t.blocksAcross()*t.blockHeight
	x0, x1 := max(bx, col0), min(bx+t.blockWidth, col0+cols, t.width)
	y0, y1 := max(by, row0), min(by+t.blockHeight, row0+rows, t.height)
	for y := y0; y < y1; y++ {
		src := pixels[(y-by)*t.blockWidth+(x0-bx) : (y-by)*t.blockWidth+(x1-bx)]
		copy(out[(y-row0)*cols+(x0-col0):], src)
	}
}
