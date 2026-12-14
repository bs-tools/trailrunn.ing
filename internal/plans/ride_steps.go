package plans

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
)

// RideStepKind is what a step of a structured indoor ride is.
type RideStepKind string

// Ride step kinds.
const (
	RideStepWarmUp   RideStepKind = "warm_up"
	RideStepRide     RideStepKind = "ride"
	RideStepRecovery RideStepKind = "recovery"
	RideStepCoolDown RideStepKind = "cool_down"
)

// RideBlock is a block of a structured indoor ride: its steps, done Repeats
// times. It's stored as JSON with the workout, so its field names mustn't
// change.
type RideBlock struct {
	Repeats int        `json:"repeats"`
	Steps   []RideStep `json:"steps"`
}

// RideStep is a step of a structured indoor ride, at a power relative to
// the rider's functional threshold power (FTP), as Zwift and other trainer
// apps ride them: they set the trainer's resistance from their own FTP for
// the rider. Steps have durations, as trainer apps need them.
type RideStep struct {
	Kind            RideStepKind `json:"kind"`
	DurationSeconds int32        `json:"duration_seconds"`
	// The power in percent of FTP, at the start of a ramp.
	PowerPercentFTP float64 `json:"power_percent_ftp"`
	// The power at the end of a ramp, 0 for a steady step.
	EndPowerPercentFTP float64 `json:"end_power_percent_ftp,omitempty"`
	// The cadence to hold, in revolutions per minute, 0 for any.
	CadenceRPM int32  `json:"cadence_rpm,omitempty"`
	Notes      string `json:"notes,omitempty"`
}

// Ramp reports whether the step's power changes over it.
func (s RideStep) Ramp() bool {
	return s.EndPowerPercentFTP > 0 && s.EndPowerPercentFTP != s.PowerPercentFTP
}

// The default indoor ride: an easy ride in zone 2, for aerobic fitness, as
// a percentage of FTP. Zone 2 of Coggan's power zones is 56 to 75% of FTP;
// the steady part is in its lower half, where it stays easy on a rider's
// estimated FTP, as Zwift sets it from their rides without a test.
const (
	defaultRideMinutes          = 60
	defaultRideWarmUpStartPct   = 45
	defaultRideSteadyPct        = 65
	defaultRideCoolDownEndPct   = 45
	defaultRideWarmUpMinutes    = 10
	defaultRideCoolDownMinutes  = 5
	shortRideMinutes            = 30
	shortRideWarmUpMinutes      = 5
	shortRideCoolDownMinutes    = 3
	defaultRideSteadyCadenceRPM = 85
	defaultRideSteadyNotes      = "Zone 2: easy enough to talk in full sentences. Ease off if your breathing gets heavy."
)

// DefaultRideBlocks returns the structure of an indoor ride planned without
// one: a warm-up ramping up to an easy zone 2 effort, held for the rest of
// the ride but a short cool-down. durationSeconds is the planned duration,
// 0 for an hour.
func DefaultRideBlocks(durationSeconds int32) []RideBlock {
	minutes := int32(defaultRideMinutes)
	if durationSeconds > 0 {
		minutes = max(durationSeconds/60, 10)
	}
	warmUp, coolDown := int32(defaultRideWarmUpMinutes), int32(defaultRideCoolDownMinutes)
	if minutes < shortRideMinutes {
		warmUp, coolDown = shortRideWarmUpMinutes, shortRideCoolDownMinutes
	}
	return []RideBlock{{Repeats: 1, Steps: []RideStep{
		{
			Kind:               RideStepWarmUp,
			DurationSeconds:    warmUp * 60,
			PowerPercentFTP:    defaultRideWarmUpStartPct,
			EndPowerPercentFTP: defaultRideSteadyPct,
			Notes:              "Warm up gradually.",
		},
		{
			Kind:            RideStepRide,
			DurationSeconds: (minutes - warmUp - coolDown) * 60,
			PowerPercentFTP: defaultRideSteadyPct,
			CadenceRPM:      defaultRideSteadyCadenceRPM,
			Notes:           defaultRideSteadyNotes,
		},
		{
			Kind:               RideStepCoolDown,
			DurationSeconds:    coolDown * 60,
			PowerPercentFTP:    defaultRideSteadyPct - 5,
			EndPowerPercentFTP: defaultRideCoolDownEndPct,
			Notes:              "Spin easy to cool down.",
		},
	}}}
}

// RideBlocks returns the structure of an indoor ride: its own blocks, or
// else the default easy ride for its duration.
func (w *Workout) RideBlocks() []RideBlock {
	if len(w.RideSteps) > 0 {
		return w.RideSteps
	}
	return DefaultRideBlocks(w.TargetDurationSeconds)
}

// IsIndoorRide reports whether the workout is an indoor ride, which trainer
// apps like Zwift can guide.
func (w *Workout) IsIndoorRide() bool {
	return w.Type == WorkoutTypeCrossTraining && w.CrossTrainingSport == CrossTrainingSportIndoorCycling
}

// RideDurationSeconds returns how long a ride's blocks take.
func RideDurationSeconds(blocks []RideBlock) int32 {
	var total int32
	for _, b := range blocks {
		var block int32
		for _, s := range b.Steps {
			block += s.DurationSeconds
		}
		total += block * int32(max(b.Repeats, 1))
	}
	return total
}

// rideBlocksToDB returns a ride's blocks as stored, empty for none.
func rideBlocksToDB(blocks []RideBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	data, err := json.Marshal(blocks)
	if err != nil {
		// The blocks are plain values, which always marshal.
		panic(fmt.Sprintf("marshaling ride blocks: %v", err))
	}
	return string(data)
}

// rideBlocksFromDB returns a ride's blocks from the database.
func rideBlocksFromDB(data []byte) []RideBlock {
	if len(data) == 0 {
		return nil
	}
	var blocks []RideBlock
	if err := json.Unmarshal(data, &blocks); err != nil {
		return nil
	}
	return blocks
}

// zwoWorkout is a Zwift workout file, of the elements this app writes.
// Zwift reads powers as fractions of the rider's FTP.
type zwoWorkout struct {
	XMLName     xml.Name     `xml:"workout_file"`
	Author      string       `xml:"author"`
	Name        string       `xml:"name"`
	Description string       `xml:"description"`
	SportType   string       `xml:"sportType"`
	Steps       []zwoElement `xml:"workout>step"`
}

// zwoElement is a step of a Zwift workout: its element name is its kind.
type zwoElement struct {
	XMLName    xml.Name
	Duration   int32          `xml:"Duration,attr"`
	Power      string         `xml:"Power,attr,omitempty"`
	PowerLow   string         `xml:"PowerLow,attr,omitempty"`
	PowerHigh  string         `xml:"PowerHigh,attr,omitempty"`
	Cadence    int32          `xml:"Cadence,attr,omitempty"`
	TextEvents []zwoTextEvent `xml:"textevent"`
}

type zwoTextEvent struct {
	TimeOffset int    `xml:"timeoffset,attr"`
	Message    string `xml:"message,attr"`
}

// zwoPower formats a percentage of FTP as Zwift's fraction of it.
func zwoPower(percent float64) string {
	return strconv.FormatFloat(percent/100, 'f', -1, 64)
}

// WriteZWO writes an indoor ride as a Zwift workout file, which Zwift and
// other trainer apps import, and intervals.icu sends on to Zwift. Repeated
// blocks are written out step by step, as Zwift's own repeats only take
// two steps.
func WriteZWO(w io.Writer, name, description string, blocks []RideBlock) error {
	f := zwoWorkout{Author: "trailrunn.ing", Name: name, Description: description, SportType: "bike"}
	for _, b := range blocks {
		for range max(b.Repeats, 1) {
			for _, s := range b.Steps {
				f.Steps = append(f.Steps, zwoStep(s))
			}
		}
	}
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(f); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

func zwoStep(s RideStep) zwoElement {
	e := zwoElement{Duration: s.DurationSeconds, Cadence: s.CadenceRPM}
	if s.Notes != "" {
		e.TextEvents = []zwoTextEvent{{Message: s.Notes}}
	}
	if !s.Ramp() {
		e.XMLName.Local = "SteadyState"
		e.Power = zwoPower(s.PowerPercentFTP)
		return e
	}
	// Zwift ramps from PowerLow at the start to PowerHigh at the end, down
	// as well as up, and shows warm-ups and cool-downs as such.
	switch s.Kind {
	case RideStepWarmUp:
		e.XMLName.Local = "Warmup"
	case RideStepCoolDown:
		e.XMLName.Local = "Cooldown"
	default:
		e.XMLName.Local = "Ramp"
	}
	e.PowerLow, e.PowerHigh = zwoPower(s.PowerPercentFTP), zwoPower(s.EndPowerPercentFTP)
	return e
}
