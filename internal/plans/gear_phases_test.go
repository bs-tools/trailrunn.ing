package plans

import (
	"slices"
	"testing"
)

func TestSkiTourPhases(t *testing.T) {
	t.Parallel()
	profile := &GearProfile{Gear: []Gear{
		GearBaseLayer, GearFleece, GearSoftshellPants, GearShellPants, GearShellJacket, GearInsulatedJacket,
		GearLinerGloves, GearSkiGloves, GearToque, GearBuff, GearSunglasses, GearGoggles, GearHelmet,
		GearAvalancheTransceiver, GearShovel, GearProbe, GearSkiCrampons, GearHeadlamp,
	}}
	for name, tc := range map[string]struct {
		start, top PhaseWeather
		// The gear of the ascent, transitions and descent.
		ascent, transitions, descent []string
	}{
		"mild and calm": {
			start:       PhaseWeather{MinApparentCelsius: 2},
			top:         PhaseWeather{MinApparentCelsius: -2, ElevationMeters: 1600},
			ascent:      []string{"base_layer", "softshell_pants", "liner_gloves", "buff", "sunglasses", "avalanche_transceiver", "ski_crampons"},
			transitions: []string{"base_layer", "shell_jacket", "insulated_jacket", "ski_gloves", "toque"},
			// The pants worn on the climb, and a fleece at −7 °C skiing.
			descent: []string{"base_layer", "fleece", "shell_jacket", "softshell_pants", "ski_gloves", "helmet", "sunglasses"},
		},
		"cold, windy and snowing up high": {
			start: PhaseWeather{MinApparentCelsius: -8},
			top:   PhaseWeather{MinApparentCelsius: -18, MaxGustsKMH: 60, Precipitation: true, ElevationMeters: 2200},
			ascent: []string{
				"base_layer", "fleece", "shell_jacket", "shell_pants", "ski_gloves", "toque", "buff", "sunglasses",
				"avalanche_transceiver",
			},
			transitions: []string{"base_layer", "fleece", "shell_jacket", "insulated_jacket", "ski_gloves", "toque"},
			descent:     []string{"base_layer", "fleece", "shell_jacket", "insulated_jacket", "shell_pants", "ski_gloves", "helmet", "goggles"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := GearConditions{
				TimeKnown: true, SkiTour: true, SnowOnGround: true,
				MinApparentCelsius: tc.top.MinApparentCelsius, MaxApparentCelsius: tc.start.MinApparentCelsius,
				MaxGustsKMH: tc.top.MaxGustsKMH,
			}
			if tc.top.Precipitation {
				c.SnowfallCM = 5
			}
			advice := AdviseGear(c, profile)
			phases := SkiTourPhases(advice, profile, tc.start, tc.top)
			if len(phases) != 3 || phases[0].Name != "Ascent" || phases[1].Name != "Transitions" || phases[2].Name != "Descents and laps" {
				t.Fatalf("got phases %+v", phases)
			}
			for i, want := range [][]string{tc.ascent, tc.transitions, tc.descent} {
				if got := gearOf(phases[i].Layers); !slices.Equal(got, want) {
					t.Errorf("%s: got %v, want %v", phases[i].Name, got, want)
				}
			}
			// Every layer is gear the advice wears or carries.
			for _, phase := range phases {
				for _, item := range phase.Layers {
					if !slices.ContainsFunc(append(slices.Clone(advice.Wear), advice.Carry...), func(i GearItem) bool { return i.Gear == item.Gear }) {
						t.Errorf("%s has %s, which the advice doesn't", phase.Name, item.Gear)
					}
				}
			}
		})
	}
}
