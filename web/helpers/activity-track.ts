import type { ProfilePoint } from "@components/charts/elevation-profile";
import type {
  Activity,
  ActivityStreams,
} from "gen/activities/v1/activities_pb";
import { decodePolyline } from "helpers/polyline";
import type { LatLngTuple } from "leaflet";

// Track is an activity's streams, ready for the map and the profile chart.
export interface Track {
  positions: LatLngTuple[];
  // Profile points, with the index of the matching position.
  profile: ProfilePoint[];
  // Heart rate in beats per minute per profile point, 0 where unknown.
  heartRate: number[];
  /**
   * Pace in seconds per kilometer per profile point, smoothed, and NaN where
   * the runner stopped or the pace is unknown. Empty when the activity has
   * neither a speed stream nor distance and time streams.
   */
  pace: number[];
  // The pace clamped to PACE_PLOT_RANGE, to plot without flattening the chart.
  plottedPace: number[];
}

/**
 * STOPPED_METERS_PER_SECOND is the speed below which the runner is taken to
 * be stopped, e.g. at the start line or between reps. It's about 33 min/km,
 * far slower than even steep power-hiking, so a stop's pace is left out
 * rather than drawn as a spike.
 */
export const STOPPED_METERS_PER_SECOND = 0.5;

/**
 * PACE_SMOOTHING_SECONDS is the width of the rolling mean that smooths the
 * speed. Strava's speed is already smoothed, but the speed in Garmin's FIT
 * records is the watch's raw GPS speed, which is noisy on a track or under
 * trees.
 */
export const PACE_SMOOTHING_SECONDS = 30;

/**
 * PACE_PLOT_RANGE is the range of plotted pace in seconds per kilometer,
 * 2:30–15:00 /km. Steep power-hiking is slower than that, and would flatten
 * the rest of the chart; the hover readout still shows the real pace.
 */
export const PACE_PLOT_RANGE = { fastest: 150, slowest: 900 };

/**
 * DeriveSpeeds returns the speed at each point in meters per second from the
 * distance and time streams, over the neighboring points. Points without
 * elapsed time between their neighbors get 0, like a stop.
 */
const deriveSpeeds = (distances: number[], times: number[]): number[] =>
  distances.map((_distance, index) => {
    const before = Math.max(index - 1, 0);
    const after = Math.min(index + 1, distances.length - 1);
    const seconds = (times[after] ?? 0) - (times[before] ?? 0);
    if (seconds <= 0) {
      return 0;
    }
    return ((distances[after] ?? 0) - (distances[before] ?? 0)) / seconds;
  });

// Moving reports whether a speed is known and fast enough to not be a stop.
const moving = (speed: number): boolean =>
  Number.isFinite(speed) && speed >= STOPPED_METERS_PER_SECOND;

/**
 * SmoothSpeeds replaces each moving point's speed with the mean speed of the
 * moving points within PACE_SMOOTHING_SECONDS around it. Stopped points are
 * NaN, and don't slow down their neighbors. Without times, the speeds are
 * left as they are, as there's no way to know the window.
 */
const smoothSpeeds = (speeds: number[], times: number[]): number[] => {
  if (times.length !== speeds.length) {
    return speeds.map((speed) => (moving(speed) ? speed : NaN));
  }
  const half = PACE_SMOOTHING_SECONDS / 2;
  const result: number[] = [];
  // The window holds the points from low up to, but not including, high.
  let low = 0;
  let high = 0;
  let sum = 0;
  let count = 0;
  for (const [index, speed] of speeds.entries()) {
    const time = times[index] ?? 0;
    while (high < speeds.length && (times[high] ?? 0) <= time + half) {
      const added = speeds[high] ?? 0;
      if (moving(added)) {
        sum += added;
        count++;
      }
      high++;
    }
    while (low < high && (times[low] ?? 0) < time - half) {
      const removed = speeds[low] ?? 0;
      if (moving(removed)) {
        sum -= removed;
        count--;
      }
      low++;
    }
    result.push(moving(speed) && count > 0 ? sum / count : NaN);
  }
  return result;
};

/**
 * BuildPace returns the smoothed pace in seconds per kilometer at each of
 * the count points, from the speed stream, or else from the distance and
 * time streams. It's empty when neither matches the points.
 */
export const buildPace = (
  streams: ActivityStreams,
  count: number
): number[] => {
  const times = streams.timeSeconds.length === count ? streams.timeSeconds : [];
  let speeds: number[] = [];
  if (streams.velocityMps.length === count) {
    speeds = streams.velocityMps;
  } else if (streams.distanceMeters.length === count && times.length > 0) {
    speeds = deriveSpeeds(streams.distanceMeters, times);
  }
  if (count === 0 || speeds.length === 0) {
    return [];
  }
  return smoothSpeeds(speeds, times).map((speed) =>
    Number.isNaN(speed) ? NaN : 1000 / speed
  );
};

// ClampPace limits a pace to PACE_PLOT_RANGE, keeping NaN gaps.
export const clampPace = (secondsPerKm: number): number =>
  Number.isNaN(secondsPerKm)
    ? NaN
    : Math.min(
        Math.max(secondsPerKm, PACE_PLOT_RANGE.fastest),
        PACE_PLOT_RANGE.slowest
      );

/**
 * BuildTrack turns the activity streams into map positions and profile
 * points, falling back to the summary polyline without streams.
 */
export const buildTrack = (
  activity: Activity,
  streams: ActivityStreams | undefined
): Track => {
  if (streams === undefined || streams.lat.length === 0) {
    return {
      heartRate: [],
      pace: [],
      plottedPace: [],
      positions: decodePolyline(activity.summaryPolyline),
      profile: [],
    };
  }
  const positions: LatLngTuple[] = [];
  const profile: ProfilePoint[] = [];
  const heartRate: number[] = [];
  const count = streams.lat.length;
  const hasAltitude = streams.altitudeMeters.length === count;
  const hasDistance = streams.distanceMeters.length === count;
  const hasHeartRate = streams.heartrateBpm.length === count;
  for (const [index, lat] of streams.lat.entries()) {
    positions.push([lat, streams.lng[index] ?? 0]);
    if (hasAltitude && hasDistance) {
      profile.push({
        distanceMeters: streams.distanceMeters[index] ?? 0,
        elevationMeters: streams.altitudeMeters[index] ?? 0,
      });
      heartRate.push(hasHeartRate ? (streams.heartrateBpm[index] ?? 0) : 0);
    }
  }
  // The profile, and so the pace plotted along it, needs both streams.
  const pace = profile.length > 0 ? buildPace(streams, count) : [];
  return {
    heartRate,
    pace,
    plottedPace: pace.map(clampPace),
    positions,
    profile,
  };
};
