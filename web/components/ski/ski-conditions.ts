import { timestampDate } from "@bufbuild/protobuf/wkt";
import type { HourWeather, WorkoutWeather } from "gen/plans/v1/plans_pb";

/**
 * ASPECTS are the compass directions slopes face, clockwise from north, as
 * the server's aspect tiles and avalanche forecasts name them.
 */
export const ASPECTS = ["N", "NE", "E", "SE", "S", "SW", "W", "NW"] as const;

/**
 * ASPECT_COLORS are the colors of the aspects, as the server renders them
 * in internal/slope: cold blues for the shaded north, warm reds and yellows
 * for the sunny south.
 */
export const ASPECT_COLORS = [
  "#1d4ed8",
  "#06b6d4",
  "#16a34a",
  "#a3e635",
  "#facc15",
  "#f97316",
  "#dc2626",
  "#9333ea",
];

/**
 * ACCESS_MS is how long the way in and the way out take at each end of a
 * tour, at the trailhead's weather: on the coast, the first and last hour
 * or so is on a forest road or trail below the snow.
 */
const ACCESS_MS = 60 * 60 * 1000;

const HOUR_MS = 60 * 60 * 1000;

export interface TourHours {
  /**
   * The trailhead's hours of the way in and out, empty without a start
   * time.
   */
  in: HourWeather[];
  out: HourWeather[];
  // The hours skiing, at the high point if the forecast has it.
  skiing: HourWeather[];
  // When skiing starts and ends, undefined without a start time.
  skiingStart: Date | undefined;
  skiingEnd: Date | undefined;
}

// StartOf returns the start of an hour in milliseconds.
const startOf = (hour: HourWeather): number =>
  hour.time === undefined ? 0 : timestampDate(hour.time).getTime();

// Overlaps reports whether an hour overlaps the time from from to to.
const overlaps = (hour: HourWeather, from: number, to: number): boolean => {
  const hourStart = startOf(hour);
  return hourStart + HOUR_MS > from && hourStart < to;
};

/**
 * SKI_DAY_START and SKI_DAY_END are the hours of a tour without a start
 * time that are taken as skiing: a usual day out in winter's short days.
 */
const SKI_DAY_START = 9;
const SKI_DAY_END = 15;

/**
 * TourHours splits a ski tour's forecast into the way in and out, at the
 * trailhead, and the skiing between them, at the high point if the forecast
 * has it: the way in and out is set, and the skiing is what's planned.
 */
export const tourHours = (weather: WorkoutWeather): TourHours => {
  const up = weather.highPoint?.hours ?? [];
  const skiingSource = up.length > 0 ? up : weather.hours;
  const { workoutStartTime, workoutEndTime } = weather;
  if (workoutStartTime === undefined || workoutEndTime === undefined) {
    return {
      in: [],
      out: [],
      skiing: skiingSource.filter((hour) => {
        if (hour.time === undefined) {
          return false;
        }
        const local = timestampDate(hour.time).getHours();
        return local >= SKI_DAY_START && local < SKI_DAY_END;
      }),
      skiingEnd: undefined,
      skiingStart: undefined,
    };
  }
  const start = timestampDate(workoutStartTime).getTime();
  const end = timestampDate(workoutEndTime).getTime();
  // Short tours have no access of their own: it's skiing from the car.
  const access = end - start >= 4 * ACCESS_MS ? ACCESS_MS : 0;
  const skiingStart = start + access;
  const skiingEnd = end - access;
  return {
    in:
      access === 0
        ? []
        : weather.hours.filter((hour) => overlaps(hour, start, skiingStart)),
    out:
      access === 0
        ? []
        : weather.hours.filter((hour) => overlaps(hour, skiingEnd, end)),
    skiing: skiingSource.filter((hour) =>
      overlaps(hour, skiingStart, skiingEnd)
    ),
    skiingEnd: new Date(skiingEnd),
    skiingStart: new Date(skiingStart),
  };
};

/**
 * TRANSPORT_KMH is the wind speed from which wind moves snow and loads the
 * slopes downwind: from about 15 to 20 km/h, more as it strengthens.
 */
export const TRANSPORT_KMH = 15;

export interface WindLoading {
  // Where the wind comes from, in degrees clockwise from north.
  fromDegrees: number;
  // The average speed, in kilometers per hour.
  speedKmh: number;
  // The strongest gusts, in kilometers per hour.
  gustsKmh: number;
  // The aspects it loads: those facing away from it, downwind.
  aspects: string[];
}

/**
 * WindLoading averages the wind of some hours, weighting each direction by
 * its speed, and returns the aspects it loads, the lee slopes facing away
 * from it, if it's strong enough to move snow.
 */
export const windLoading = (hours: HourWeather[]): WindLoading | undefined => {
  if (hours.length === 0) {
    return undefined;
  }
  let east = 0;
  let north = 0;
  let speed = 0;
  let gusts = 0;
  for (const hour of hours) {
    const radians = (hour.windDirectionDegrees * Math.PI) / 180;
    east += Math.sin(radians) * hour.windSpeedKmh;
    north += Math.cos(radians) * hour.windSpeedKmh;
    speed += hour.windSpeedKmh;
    gusts = Math.max(gusts, hour.windGustsKmh);
  }
  speed /= hours.length;
  const fromDegrees = ((Math.atan2(east, north) * 180) / Math.PI + 360) % 360;
  let aspects: string[] = [];
  if (speed >= TRANSPORT_KMH) {
    /**
     * The lee slopes face the way the wind blows, and the aspects either
     * side of it, where it eddies over ridges.
     */
    const lee = Math.round(((fromDegrees + 180) % 360) / 45) % 8;
    aspects = [lee + 7, lee, lee + 1].map((index) => ASPECTS[index % 8] ?? "N");
  }
  return { aspects, fromDegrees, gustsKmh: gusts, speedKmh: speed };
};

/**
 * MaxFreezingLevel returns the highest freezing level of some hours in
 * meters, 0 if none is known.
 */
export const maxFreezingLevel = (hours: HourWeather[]): number =>
  Math.max(0, ...hours.map((hour) => hour.freezingLevelMeters));

/**
 * MinFreezingLevel returns the lowest known freezing level of some hours
 * in meters, 0 if none is known.
 */
export const minFreezingLevel = (hours: HourWeather[]): number => {
  const known = hours
    .map((hour) => hour.freezingLevelMeters)
    .filter((level) => level > 0);
  return known.length === 0 ? 0 : Math.min(...known);
};

/**
 * FormatAge formats how long ago a time was, e.g. "25 min ago" or "3 days
 * ago".
 */
export const formatAge = (time: Date, now: Date): string => {
  const minutes = Math.max(0, (now.getTime() - time.getTime()) / 60_000);
  if (minutes < 60) {
    return `${Math.round(minutes)} min ago`;
  }
  const hours = minutes / 60;
  if (hours < 36) {
    return `${Math.round(hours)} h ago`;
  }
  const days = Math.round(hours / 24);
  return `${days} days ago`;
};

// FormatKm formats a distance in meters in kilometers, e.g. "12 km".
export const formatDistance = (meters: number): string =>
  meters < 10_000
    ? `${(meters / 1000).toFixed(1)} km`
    : `${Math.round(meters / 1000)} km`;
