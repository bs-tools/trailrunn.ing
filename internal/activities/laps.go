package activities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/bs-tools/trailrunn.ing/internal/blob"
	"github.com/bs-tools/trailrunn.ing/internal/fit"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

// LapIntensity is what part of a workout a lap was, as the watch recorded
// it.
type LapIntensity string

// Lap intensities. Strava doesn't say, so its laps' is unknown.
const (
	LapIntensityUnknown  LapIntensity = ""
	LapIntensityActive   LapIntensity = "active"
	LapIntensityRest     LapIntensity = "rest"
	LapIntensityWarmUp   LapIntensity = "warm_up"
	LapIntensityCoolDown LapIntensity = "cool_down"
	LapIntensityRecovery LapIntensity = "recovery"
	LapIntensityInterval LapIntensity = "interval"
)

var fitIntensities = map[fit.Intensity]LapIntensity{
	fit.IntensityActive:   LapIntensityActive,
	fit.IntensityRest:     LapIntensityRest,
	fit.IntensityWarmUp:   LapIntensityWarmUp,
	fit.IntensityCoolDown: LapIntensityCoolDown,
	fit.IntensityRecovery: LapIntensityRecovery,
	fit.IntensityInterval: LapIntensityInterval,
}

// Lap is a lap of an activity, as the watch split it: by the lap button,
// automatically every kilometer, or at each step of a workout. Values that
// weren't recorded are zero.
type Lap struct {
	// The time from the activity's start to the lap's, the same as the
	// streams' times.
	StartOffset time.Duration
	// The time from the lap's start to its end, and the time moving in it.
	ElapsedTime, MovingTime time.Duration
	DistanceMeters          float64
	AverageSpeedMPS         float64
	MaxSpeedMPS             float64
	AverageHeartRateBPM     float64
	MaxHeartRateBPM         float64
	ElevationGainMeters     float64
	ElevationLossMeters     float64
	Intensity               LapIntensity
}

// GetActivityLaps gets the laps of one of the user's activities, from the
// watch's file for activities whose data came from Garmin, and from Strava's
// detailed activity for Strava's. It returns no laps for activities without
// either, like those imported from a Strava archive.
func (r *Repository) GetActivityLaps(ctx context.Context, userID pgtype.UUID, a *Activity) ([]Lap, error) {
	switch {
	case a.DataSource == DataSourceGarmin && a.GarminActivityID != 0:
		file, err := r.GetGarminActivityFile(ctx, userID, a.GarminActivityID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		decoded, err := fit.DecodeActivity(file)
		if err != nil {
			return nil, fmt.Errorf("failed to decode the Garmin file: %w", err)
		}
		return LapsFromFIT(decoded), nil
	case a.StravaID != 0:
		gz, err := r.blobs.Get(ctx, responseKey(userID, a.StravaID, detailResponse))
		if errors.Is(err, blob.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("failed to get Strava's activity: %w", err)
		}
		detail, err := gunzipped(gz)
		if err != nil {
			return nil, err
		}
		return LapsFromStrava(detail, a.StartTime)
	}
	return nil, nil
}

// LapsFromFIT returns the laps of a FIT activity. Their offsets are from the
// first record, as the streams' times are, see StreamsFromFIT.
func LapsFromFIT(a *fit.Activity) []Lap {
	start := a.StartTime
	if len(a.Records) > 0 {
		start = a.Records[0].Time
	}
	laps := make([]Lap, 0, len(a.Laps))
	for _, l := range a.Laps {
		lap := Lap{
			StartOffset:         max(l.StartTime.Sub(start), 0),
			ElapsedTime:         l.ElapsedTime,
			MovingTime:          l.TimerTime,
			DistanceMeters:      l.DistanceMeters,
			AverageSpeedMPS:     l.AverageSpeedMPS,
			MaxSpeedMPS:         l.MaxSpeedMPS,
			AverageHeartRateBPM: l.AverageHeartRateBPM,
			MaxHeartRateBPM:     l.MaxHeartRateBPM,
			ElevationGainMeters: l.AscentMeters,
			ElevationLossMeters: l.DescentMeters,
		}
		if l.HasIntensity {
			lap.Intensity = fitIntensities[l.Intensity]
		}
		laps = append(laps, lap)
	}
	return laps
}

// stravaLap is a lap of Strava's detailed activity.
type stravaLap struct {
	StartDate          time.Time `json:"start_date"`
	ElapsedTime        int32     `json:"elapsed_time"`
	MovingTime         int32     `json:"moving_time"`
	Distance           float64   `json:"distance"`
	AverageSpeed       float64   `json:"average_speed"`
	MaxSpeed           float64   `json:"max_speed"`
	AverageHeartrate   float64   `json:"average_heartrate"`
	MaxHeartrate       float64   `json:"max_heartrate"`
	TotalElevationGain float64   `json:"total_elevation_gain"`
}

// LapsFromStrava returns the laps of Strava's detailed activity, which
// started at start. Its offsets are from the start, as Strava's time
// stream's are.
func LapsFromStrava(detail []byte, start time.Time) ([]Lap, error) {
	var activity struct {
		Laps []stravaLap `json:"laps"`
	}
	if err := json.Unmarshal(detail, &activity); err != nil {
		return nil, fmt.Errorf("failed to decode Strava's activity: %w", err)
	}
	laps := make([]Lap, 0, len(activity.Laps))
	for _, l := range activity.Laps {
		laps = append(laps, Lap{
			StartOffset:         max(l.StartDate.Sub(start), 0),
			ElapsedTime:         time.Duration(l.ElapsedTime) * time.Second,
			MovingTime:          time.Duration(l.MovingTime) * time.Second,
			DistanceMeters:      l.Distance,
			AverageSpeedMPS:     l.AverageSpeed,
			MaxSpeedMPS:         l.MaxSpeed,
			AverageHeartRateBPM: l.AverageHeartrate,
			MaxHeartRateBPM:     l.MaxHeartrate,
			ElevationGainMeters: l.TotalElevationGain,
		})
	}
	return laps, nil
}
