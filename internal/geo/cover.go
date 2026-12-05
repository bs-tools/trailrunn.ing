package geo

// Cover is what covers the ground: forest, a recent clear cut or open
// ground. Runners often prefer to run in the woods, which also shade them
// and shelter them from wind and rain.
type Cover string

// Cover classes. The zero value means unknown.
const (
	CoverUnknown Cover = ""
	// Tree cover: forest or woods.
	CoverForest Cover = "forest"
	// Recently logged: a cut block or forest loss within the last years.
	CoverClearcut Cover = "clearcut"
	// Open ground: grassland, shrubland, bare rock, alpine or wetland.
	CoverOpen Cover = "open"
	// Towns, roads and buildings.
	CoverBuiltUp Cover = "built_up"
	CoverSnowIce Cover = "snow_ice"
	CoverWater   Cover = "water"
)

// CoverSection is a stretch of a path with one cover.
type CoverSection struct {
	// Where the section starts and ends, in meters along the path.
	StartMeters float64 `json:"start"`
	EndMeters   float64 `json:"end"`
	Cover       Cover   `json:"cover,omitempty"`
	// For a clear cut, the year it was harvested or the forest was lost, 0
	// if unknown.
	CutYear int `json:"cut_year,omitempty"`
}

// CoverMeters returns the distance in meters of each cover in sections.
func CoverMeters(sections []CoverSection) map[Cover]float64 {
	meters := map[Cover]float64{}
	for _, s := range sections {
		meters[s.Cover] += s.EndMeters - s.StartMeters
	}
	return meters
}
