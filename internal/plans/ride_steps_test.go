package plans

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"
)

func TestDefaultRideBlocks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		durationSeconds int32
		wantSeconds     int32
		wantWarmUp      int32
	}{
		// Without a duration, it's an hour.
		{0, 3600, 600},
		{45 * 60, 45 * 60, 600},
		// A short ride warms up for less.
		{20 * 60, 20 * 60, 300},
	} {
		blocks := DefaultRideBlocks(tc.durationSeconds)
		if got := RideDurationSeconds(blocks); got != tc.wantSeconds {
			t.Errorf("%d s: got %d s, want %d", tc.durationSeconds, got, tc.wantSeconds)
		}
		steps := blocks[0].Steps
		if steps[0].DurationSeconds != tc.wantWarmUp || !steps[0].Ramp() {
			t.Errorf("%d s: got warm-up %+v, want a %d s ramp", tc.durationSeconds, steps[0], tc.wantWarmUp)
		}
		// The steady part is in zone 2.
		if p := steps[1].PowerPercentFTP; p < 56 || p > 75 || steps[1].Ramp() {
			t.Errorf("%d s: got steady %+v, want a steady zone 2 power", tc.durationSeconds, steps[1])
		}
	}
}

func TestWriteZWO(t *testing.T) {
	t.Parallel()
	blocks := []RideBlock{
		{Repeats: 1, Steps: []RideStep{{Kind: RideStepWarmUp, DurationSeconds: 600, PowerPercentFTP: 45, EndPowerPercentFTP: 70}}},
		{Repeats: 2, Steps: []RideStep{
			{Kind: RideStepRide, DurationSeconds: 480, PowerPercentFTP: 90, CadenceRPM: 90, Notes: "Steady & strong"},
			{Kind: RideStepRecovery, DurationSeconds: 240, PowerPercentFTP: 55},
		}},
		{Repeats: 1, Steps: []RideStep{{Kind: RideStepCoolDown, DurationSeconds: 300, PowerPercentFTP: 60, EndPowerPercentFTP: 40}}},
	}
	var buf bytes.Buffer
	if err := WriteZWO(&buf, "Sweet spot", "3 x 8", blocks); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		`<sportType>bike</sportType>`,
		`<Warmup Duration="600" PowerLow="0.45" PowerHigh="0.7"></Warmup>`,
		`<SteadyState Duration="480" Power="0.9" Cadence="90">`,
		`<textevent timeoffset="0" message="Steady &amp; strong"></textevent>`,
		`<SteadyState Duration="240" Power="0.55"></SteadyState>`,
		// Zwift ramps a cool-down from PowerLow down to PowerHigh.
		`<Cooldown Duration="300" PowerLow="0.6" PowerHigh="0.4"></Cooldown>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	// The repeated block is written out.
	if n := strings.Count(out, `Power="0.9"`); n != 2 {
		t.Errorf("got the interval %d times, want 2", n)
	}
	var parsed struct {
		Steps []struct {
			XMLName xml.Name
		} `xml:"workout>Warmup"`
	}
	if err := xml.Unmarshal(buf.Bytes(), &parsed); err != nil || len(parsed.Steps) != 1 {
		t.Errorf("got %d warm-ups, %v, want valid XML with one", len(parsed.Steps), err)
	}
}
