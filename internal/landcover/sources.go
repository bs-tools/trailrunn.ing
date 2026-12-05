package landcover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/bs-tools/trailrunn.ing/internal/geo"
)

const (
	// DefaultWorldCoverURL is where ESA WorldCover 2021 (v200), the latest
	// version, is published: 10 m land cover, in GeoTIFFs of 3 by 3
	// degrees. CC BY 4.0.
	DefaultWorldCoverURL = "https://esa-worldcover.s3.eu-central-1.amazonaws.com/v200/2021/map"
	// worldCoverYear is the year WorldCover maps. Forest lost after it is
	// a clear cut whatever WorldCover says.
	worldCoverYear = 2021
	// DefaultForestChangeURL is where Hansen et al.'s Global Forest Change
	// 2000-2025 (v1.13), the latest version, is published: the year of
	// forest loss at 30 m, in GeoTIFFs of 10 by 10 degrees. CC BY 4.0.
	DefaultForestChangeURL = "https://storage.googleapis.com/earthenginepartners-hansen/GFC-2025-v1.13"
	forestChangeVersion    = "GFC-2025-v1.13"
	// DefaultCutBlocksURL is DataBC's web feature service, which serves the
	// Harvested Areas of BC (Consolidated Cutblocks): the cut blocks
	// logged in British Columbia, with their harvest years. Open
	// Government Licence - British Columbia.
	DefaultCutBlocksURL = "https://openmaps.gov.bc.ca/geo/pub/wfs"
	cutBlocksLayer      = "pub:WHSE_FOREST_VEGETATION.VEG_CONSOLIDATED_CUT_BLOCKS_SP"
	// maxCutBlocks bounds the cut blocks read for an area, so an import of
	// a heavily logged area can't exhaust memory. A 3 by 3 degree area of
	// the Coast Mountains has a few thousand logged in 15 years.
	maxCutBlocks = 50000
	// maxCutBlocksBytes bounds the response with the cut blocks.
	maxCutBlocksBytes = 512 << 20
)

// Attribution credits the land cover data, as its licences require, where
// the map's attribution is shown.
const Attribution = "Land cover: ESA WorldCover 2021, Hansen/UMD/Google/USGS/NASA Global Forest Change, " +
	"Harvested Areas of BC from DataBC (Open Government Licence - BC)"

// WorldCover classes, the values of its GeoTIFFs.
const (
	worldCoverNoData    = 0
	worldCoverTrees     = 10
	worldCoverShrubs    = 20
	worldCoverGrass     = 30
	worldCoverCropland  = 40
	worldCoverBuiltUp   = 50
	worldCoverBare      = 60
	worldCoverSnowIce   = 70
	worldCoverWater     = 80
	worldCoverWetland   = 90
	worldCoverMangroves = 95
	worldCoverMoss      = 100
)

// worldCoverTile is the name of the WorldCover GeoTIFF covering the 3 by 3
// degrees whose south west corner is at lat, lng.
func worldCoverTile(lat, lng int) string {
	ns, ew := 'N', 'E'
	if lat < 0 {
		ns = 'S'
	}
	if lng < 0 {
		ew = 'W'
	}
	return fmt.Sprintf("ESA_WorldCover_10m_2021_v200_%c%02d%c%03d_Map.tif", ns, abs(lat), ew, abs(lng))
}

// forestChangeTile is the name of the Global Forest Change GeoTIFF of
// forest loss covering the 10 by 10 degrees whose north west corner is at
// lat, lng.
func forestChangeTile(lat, lng int) string {
	ns, ew := 'N', 'E'
	if lat < 0 {
		ns = 'S'
	}
	if lng < 0 {
		ew = 'W'
	}
	return fmt.Sprintf("Hansen_%s_lossyear_%02d%c_%03d%c.tif", forestChangeVersion, abs(lat), ns, abs(lng), ew)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// rasters opens the GeoTIFFs of a source as they're needed, keeping them
// open, as each open reads the file's directory.
type rasters struct {
	client  *http.Client
	baseURL string
	mu      sync.Mutex
	open    map[string]*geoTIFF
}

// get returns the GeoTIFF named name, or nil if it doesn't exist.
func (r *rasters) get(ctx context.Context, name string) (*geoTIFF, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.open[name]; ok {
		return t, nil
	}
	t, err := openGeoTIFF(ctx, httpRange{client: r.client, url: r.baseURL + "/" + name})
	if errors.Is(err, errNotFound) {
		t, err = nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", name, err)
	}
	if r.open == nil {
		r.open = map[string]*geoTIFF{}
	}
	r.open[name] = t
	return t, nil
}

// CutBlock is the outline of a logged area, with the year it was logged.
type CutBlock struct {
	// The polygons' rings, outer rings first, as [lng, lat] pairs.
	Polygons [][][][2]float64
	Year     int
}

// britishColumbia is about the extent of British Columbia, outside which
// there are no cut blocks to look up.
var britishColumbia = geo.Bounds{MinLat: 48.2, MinLng: -139.1, MaxLat: 60, MaxLng: -114}

// CutBlocks reads the cut blocks in British Columbia within bounds logged
// in or after since, from DataBC's web feature service at baseURL.
func CutBlocks(ctx context.Context, client *http.Client, baseURL string, bounds geo.Bounds, since int) ([]CutBlock, error) {
	if !intersects(bounds, britishColumbia) {
		return nil, nil
	}
	q := url.Values{
		"service":      {"WFS"},
		"version":      {"2.0.0"},
		"request":      {"GetFeature"},
		"typeName":     {cutBlocksLayer},
		"outputFormat": {"application/json"},
		"srsName":      {"EPSG:4326"},
		"propertyName": {"SHAPE,HARVEST_START_YEAR_CALENDAR,HARVEST_END_DATE"},
		"count":        {strconv.Itoa(maxCutBlocks)},
		"CQL_FILTER": {fmt.Sprintf("HARVEST_START_YEAR_CALENDAR >= %d AND BBOX(SHAPE,%f,%f,%f,%f,'EPSG:4326')",
			// Cut blocks harvested over several years start before they end.
			since-3, bounds.MinLng, bounds.MinLat, bounds.MaxLng, bounds.MaxLat)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to read BC cut blocks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("failed to read BC cut blocks: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var collection struct {
		Features []struct {
			Geometry struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
			Properties struct {
				StartYear int    `json:"HARVEST_START_YEAR_CALENDAR"`
				EndDate   string `json:"HARVEST_END_DATE"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxCutBlocksBytes)).Decode(&collection); err != nil {
		return nil, fmt.Errorf("failed to read BC cut blocks: %w", err)
	}
	var blocks []CutBlock
	for _, f := range collection.Features {
		// The year logging finished, when the ground was last cleared.
		year := f.Properties.StartYear
		if len(f.Properties.EndDate) >= 4 {
			if end, err := strconv.Atoi(f.Properties.EndDate[:4]); err == nil && end > year {
				year = end
			}
		}
		if year < since {
			continue
		}
		var polygons [][][][2]float64
		switch f.Geometry.Type {
		case "Polygon":
			var p [][][2]float64
			if err := json.Unmarshal(f.Geometry.Coordinates, &p); err != nil {
				return nil, fmt.Errorf("failed to read a BC cut block: %w", err)
			}
			polygons = [][][][2]float64{p}
		case "MultiPolygon":
			if err := json.Unmarshal(f.Geometry.Coordinates, &polygons); err != nil {
				return nil, fmt.Errorf("failed to read a BC cut block: %w", err)
			}
		default:
			continue
		}
		blocks = append(blocks, CutBlock{Polygons: polygons, Year: year})
	}
	if len(collection.Features) >= maxCutBlocks {
		return blocks, fmt.Errorf("the area has more than %d BC cut blocks; import a smaller area", maxCutBlocks)
	}
	return blocks, nil
}

func intersects(a, b geo.Bounds) bool {
	return a.MinLat < b.MaxLat && b.MinLat < a.MaxLat && a.MinLng < b.MaxLng && b.MinLng < a.MaxLng
}
