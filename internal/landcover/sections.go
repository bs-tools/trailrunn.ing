package landcover

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

const (
	// SampleMeters is how far apart the points of a path are whose cover is
	// looked up, about the size of a pixel.
	SampleMeters = 10
	// minSectionMeters is the shortest section of cover kept: shorter ones
	// are merged into those around them, as where a path runs along the
	// edge of a forest, or crosses pixels at an angle, the cover would
	// otherwise flicker every few meters.
	minSectionMeters = 50
)

// Samples returns the points SampleMeters apart along a path whose cover
// stands for it: sample i stands for the SampleMeters from i*SampleMeters.
// A path shorter than that has one, at its middle.
func Samples(path []geo.Point) []geo.Point {
	var samples []geo.Point
	next := SampleMeters / 2.0
	along := 0.0
	for i := 1; i < len(path); i++ {
		d := geo.Distance(path[i-1], path[i])
		for d > 0 && next <= along+d {
			samples = append(samples, geo.Interpolate(path[i-1], path[i], (next-along)/d))
			next += SampleMeters
		}
		along += d
	}
	if len(samples) == 0 && along > 0 {
		samples = []geo.Point{geo.Interpolate(path[0], path[len(path)-1], 0.5)}
	}
	return samples
}

// Sections returns the sections of cover along a path, from the cover and
// cut year of its Samples. Sections shorter than minSectionMeters are
// merged into their neighbors, and the sections cover the whole path.
func Sections(path []geo.Point, covers []geo.Cover, years []int) []geo.CoverSection {
	length := 0.0
	for i := 1; i < len(path); i++ {
		length += geo.Distance(path[i-1], path[i])
	}
	if len(covers) == 0 || length == 0 {
		return nil
	}
	var sections []geo.CoverSection
	for i, c := range covers {
		start, end := float64(i)*SampleMeters, min(float64(i+1)*SampleMeters, length)
		if i == len(covers)-1 {
			end = length
		}
		if n := len(sections); n > 0 && sections[n-1].Cover == c && sections[n-1].CutYear == years[i] {
			sections[n-1].EndMeters = end
			continue
		}
		sections = append(sections, geo.CoverSection{StartMeters: start, EndMeters: end, Cover: c, CutYear: years[i]})
	}
	return smooth(sections)
}

// smooth merges sections shorter than minSectionMeters into their
// neighbors, shortest first, and neighbors of the same cover together.
func smooth(sections []geo.CoverSection) []geo.CoverSection {
	sections = mergeSame(sections)
	for len(sections) > 1 {
		shortest := -1
		for i, s := range sections {
			if s.EndMeters-s.StartMeters < minSectionMeters &&
				(shortest < 0 || s.EndMeters-s.StartMeters < sections[shortest].EndMeters-sections[shortest].StartMeters) {
				shortest = i
			}
		}
		if shortest < 0 {
			break
		}
		// Take the cover of the longer neighbor, or of both if they match.
		into := shortest - 1
		if into < 0 || shortest+1 < len(sections) && length(sections[shortest+1]) > length(sections[into]) {
			into = shortest + 1
		}
		s := sections[shortest]
		if into < shortest {
			sections[into].EndMeters = s.EndMeters
		} else {
			sections[into].StartMeters = s.StartMeters
		}
		sections = append(sections[:shortest], sections[shortest+1:]...)
		sections = mergeSame(sections)
	}
	return sections
}

func length(s geo.CoverSection) float64 { return s.EndMeters - s.StartMeters }

// mergeSame merges neighboring sections of the same cover, keeping the cut
// year of the longer.
func mergeSame(sections []geo.CoverSection) []geo.CoverSection {
	var merged []geo.CoverSection
	for _, s := range sections {
		if n := len(merged); n > 0 && merged[n-1].Cover == s.Cover {
			if length(s) > length(merged[n-1]) {
				merged[n-1].CutYear = s.CutYear
			}
			merged[n-1].EndMeters = s.EndMeters
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

// tilesMagic starts files of tiles.
const tilesMagic = "TTCOVER1"

// WriteTiles writes tiles to w, such as the demo region's to embed.
func WriteTiles(w io.Writer, tiles map[TileKey][]byte) error {
	bw := bufio.NewWriter(w)
	_, _ = bw.WriteString(tilesMagic)
	var buf [binary.MaxVarintLen64]byte
	varint := func(v int64) { _, _ = bw.Write(buf[:binary.PutVarint(buf[:], v)]) }
	varint(int64(len(tiles)))
	for k, data := range tiles {
		varint(int64(k.X))
		varint(int64(k.Y))
		varint(int64(len(data)))
		_, _ = bw.Write(data)
	}
	return bw.Flush()
}

// ReadTiles reads tiles written by WriteTiles.
func ReadTiles(r io.Reader) (map[TileKey][]byte, error) {
	br := bufio.NewReader(r)
	magic := make([]byte, len(tilesMagic))
	if _, err := io.ReadFull(br, magic); err != nil || string(magic) != tilesMagic {
		return nil, errors.New("not a land cover tiles file")
	}
	count, err := binary.ReadVarint(br)
	if err != nil || count < 0 || count > 1<<20 {
		return nil, errors.New("the land cover tiles file is corrupt")
	}
	tiles := make(map[TileKey][]byte, count)
	for range count {
		x, err1 := binary.ReadVarint(br)
		y, err2 := binary.ReadVarint(br)
		n, err3 := binary.ReadVarint(br)
		if err := errors.Join(err1, err2, err3); err != nil || n < 0 || n > maxBlockBytes {
			return nil, fmt.Errorf("the land cover tiles file is corrupt: %w", err)
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(br, data); err != nil {
			return nil, fmt.Errorf("the land cover tiles file is corrupt: %w", err)
		}
		tiles[TileKey{X: int(x), Y: int(y)}] = data
	}
	return tiles, nil
}
