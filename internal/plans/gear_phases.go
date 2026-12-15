package plans

import (
	"fmt"
	"math"
	"slices"
)

// GearPhase is what to have on in a phase of a ski tour.
type GearPhase struct {
	// Name is the phase, like "Ascent".
	Name string
	// Conditions are what it's dressed for, like "Feels like −6 °C at
	// 1600 m, warm from the climb".
	Conditions string
	// Layers are the gear to have on, from the skin out.
	Layers []GearItem
}

// PhaseWeather is the weather of a part of a ski tour: at its start, or up
// high, where it spends the day skiing.
type PhaseWeather struct {
	// The lowest apparent (feels like) temperature in degrees Celsius.
	MinApparentCelsius float64
	// The strongest gusts in kilometers per hour.
	MaxGustsKMH float64
	// Whether snow or rain is likely.
	Precipitation bool
	// The elevation in meters, 0 if unknown.
	ElevationMeters float64
}

const (
	// climbWarmthCelsius is how much warmer skinning uphill feels than
	// standing still: a steady climb makes as much heat as a run, which
	// runners dress about 10 °C warmer for.
	climbWarmthCelsius = 10
	// descentChillCelsius is how much colder skiing down feels than
	// standing still, from the wind of skiing at 30 to 40 km/h.
	descentChillCelsius = 5
)

// SkiTourPhases splits a ski tour's advice into what to have on in each of
// its phases: the ascent, warm from the climb; the transitions on top,
// standing still where it's coldest and windiest; and the descents and
// laps, cold from the speed. The gear is the advice's own, so the phases
// only say when to put on and take off what's worn and carried. start is
// the weather at the start, and top up high, the same as start for a tour
// that doesn't climb.
func SkiTourPhases(advice GearAdvice, profile *GearProfile, start, top PhaseWeather) []GearPhase {
	have := func(choices ...Gear) (GearItem, bool) {
		for _, g := range choices {
			for _, list := range [][]GearItem{advice.Wear, advice.Carry} {
				if i := slices.IndexFunc(list, func(item GearItem) bool { return item.Gear == g }); i >= 0 {
					return list[i], true
				}
			}
		}
		return GearItem{}, false
	}
	comfort := func(area GearArea) float64 {
		c, _ := profile.comfort(area, start.Precipitation || top.Precipitation)
		return c.OffsetCelsius
	}
	body := -comfort(GearAreaBody)
	hands := -comfort(GearAreaHands)
	head := -comfort(GearAreaHead)
	windy := max(start.MaxGustsKMH, top.MaxGustsKMH) >= windyGustsKMH
	precipitation := start.Precipitation || top.Precipitation
	coldest := math.Min(start.MinApparentCelsius, top.MinApparentCelsius)
	where := ""
	if top.ElevationMeters > 0 {
		where = fmt.Sprintf(" at %.0f m", top.ElevationMeters)
	}

	type layer struct {
		reason  string
		choices []Gear
	}
	build := func(layers []layer) []GearItem {
		var items []GearItem
		for _, l := range layers {
			item, ok := have(l.choices...)
			if !ok || slices.ContainsFunc(items, func(i GearItem) bool { return i.Gear == item.Gear }) {
				continue
			}
			item.Reason = l.reason
			items = append(items, item)
		}
		return items
	}

	// The ascent, warm from the climb, from the start to the top.
	climb := coldest + climbWarmthCelsius
	ascent := []layer{{"Next to the skin, wicks sweat", []Gear{GearBaseLayer, GearLongSleeve, GearThermalLongSleeve}}}
	if climb+body < 0 {
		ascent = append(ascent, layer{"Cold even while climbing", []Gear{GearFleece}})
	}
	switch {
	case precipitation:
		ascent = append(ascent, layer{"Snow or rain: the shell keeps you dry, open its vents", []Gear{GearShellJacket, GearRainJacket}})
	case top.MaxGustsKMH >= windyGustsKMH:
		ascent = append(ascent, layer{"For the wind near the top", []Gear{GearShellJacket, GearRainJacket}})
	}
	if climb < -10 {
		ascent = append(ascent, layer{"Under the pants in the cold", []Gear{GearThermalTights, GearTights}})
	}
	ascent = append(ascent, layer{"Breathable on the climb", []Gear{GearSoftshellPants, GearShellPants}})
	if climb+hands < -5 {
		ascent = append(ascent, layer{"Too cold for liners", []Gear{GearSkiGloves, GearThickGloves}})
	} else {
		ascent = append(ascent, layer{"Light gloves, warm enough while climbing", []Gear{GearLinerGloves, GearGloves}})
	}
	if climb+head < 0 {
		ascent = append(ascent, layer{"Cold on the head even climbing", []Gear{GearToque}})
	}
	ascent = append(ascent,
		layer{"Sun and wind on the face", []Gear{GearBuff}},
		layer{"Glare off the snow", []Gear{GearSunglasses}},
		layer{"On and sending from the car", []Gear{GearAvalancheTransceiver}},
	)
	if !precipitation {
		ascent = append(ascent, layer{"For hard or icy snow", []Gear{GearSkiCrampons}})
	}

	// The transitions and stops on top: standing still, skins off, in the
	// wind.
	stop := top.MinApparentCelsius
	transitions := []layer{{"Stays on", []Gear{GearBaseLayer, GearLongSleeve, GearThermalLongSleeve}}}
	switch {
	case climb+body < 0:
		transitions = append(transitions, layer{"Stays on", []Gear{GearFleece}})
	case stop+body < -5:
		transitions = append(transitions, layer{"Under the shell in the cold", []Gear{GearFleece}})
	}
	transitions = append(transitions, []layer{
		{"Over the base layers as soon as you stop", []Gear{GearShellJacket, GearRainJacket}},
		{"Over everything while you stop, before you cool", []Gear{GearInsulatedJacket}},
		{"Warm gloves while you rip skins", []Gear{GearSkiGloves, GearThickGloves}},
		{"Before your head cools", []Gear{GearToque}},
	}...)

	// The descents and laps, cold from the speed. On the laps' climbs, the
	// ascent's layers again.
	ride := top.MinApparentCelsius - descentChillCelsius
	descent := []layer{
		{"Stays on", []Gear{GearBaseLayer, GearLongSleeve, GearThermalLongSleeve}},
	}
	if ride+body < -5 {
		descent = append(descent, layer{"An extra layer in the cold", []Gear{GearFleece}})
	}
	descent = append(descent, layer{"Wind and snow on the way down", []Gear{GearShellJacket, GearRainJacket}})
	if ride+body < -15 {
		descent = append(descent, layer{"Cold enough to ski in it", []Gear{GearInsulatedJacket}})
	}
	descent = append(descent,
		layer{"Wind and snow", []Gear{GearShellPants, GearSoftshellPants}},
		layer{"Warm, and to grip the poles", []Gear{GearSkiGloves, GearThickGloves}},
		layer{"Protects the head in a fall", []Gear{GearHelmet}},
	)
	if !slices.ContainsFunc(build(descent), func(i GearItem) bool { return i.Gear == GearHelmet }) {
		descent = append(descent, layer{"Warmth on the way down", []Gear{GearToque}})
	}
	if windy || precipitation || ride+head < -10 {
		descent = append(descent, layer{"Wind, snow or cold in the face", []Gear{GearGoggles, GearSunglasses}})
	} else {
		descent = append(descent, layer{"Glare and flat light", []Gear{GearSunglasses, GearGoggles}})
	}

	return []GearPhase{
		{
			Name:       "Ascent",
			Conditions: fmt.Sprintf("Feels like %s on the way up, warm from the climb", formatCelsius(climb)),
			Layers:     build(ascent),
		},
		{
			Name:       "Transitions",
			Conditions: fmt.Sprintf("Feels like %s%s standing still", formatCelsius(stop), where),
			Layers:     build(transitions),
		},
		{
			Name:       "Descents and laps",
			Conditions: fmt.Sprintf("Feels like %s skiing down; on the laps' climbs, back to the ascent's layers", formatCelsius(ride)),
			Layers:     build(descent),
		},
	}
}

// formatCelsius formats a temperature, e.g. "−6 °C", with a minus sign.
func formatCelsius(v float64) string {
	r := math.Round(v)
	if r < 0 {
		return fmt.Sprintf("−%.0f °C", -r)
	}
	return fmt.Sprintf("%.0f °C", r)
}
