import { linkClass } from "@components/ui/styles";
import React from "react";
import { Link } from "react-router";

/*
 * ZONE1_FRACTION and ZONE2_FRACTION are the fractions of the aerobic
 * threshold's heart rate zones 1 and 2 start at, as on the server.
 */
const ZONE1_FRACTION = 0.8;
const ZONE2_FRACTION = 0.9;

// ZONE_COLORS mark the zones, from easy to hard.
const ZONE_COLORS = [
  "bg-sky-500",
  "bg-emerald-500",
  "bg-amber-500",
  "bg-orange-600",
  "bg-red-700",
];

// FiveZone is a zone of Garmin's five, with the heart rates it's between.
export interface FiveZone {
  zone: number;
  lowBpm: number;
  // 0 for an open top, when the maximum heart rate isn't known.
  highBpm: number;
  description: string;
}

/**
 * FiveZones returns Uphill Athlete's zones, from the aerobic threshold
 * (zone 1 from 80% to 90% of its heart rate, zone 2 up to it), the
 * anaerobic threshold (zone 3 up to it) and the maximum heart rate, with
 * the zone above the anaerobic threshold split in half into Garmin's zones
 * 4 and 5, as Garmin's watches take five. The zones end at the anaerobic
 * threshold without one or the maximum, and there are none without an
 * aerobic threshold.
 */
export const fiveZones = (
  aerobicBpm: number,
  anaerobicBpm: number,
  maxBpm: number
): FiveZone[] => {
  if (aerobicBpm <= 0) {
    return [];
  }
  const zone1 = Math.round(aerobicBpm * ZONE1_FRACTION);
  const zone2 = Math.round(aerobicBpm * ZONE2_FRACTION);
  const zones: FiveZone[] = [
    {
      description: "Recovery and easy aerobic base",
      highBpm: zone2,
      lowBpm: zone1,
      zone: 1,
    },
    {
      description: "Aerobic base: most of the volume",
      highBpm: aerobicBpm,
      lowBpm: zone2,
      zone: 2,
    },
  ];
  // An anaerobic threshold at or below the aerobic one is a mistaken test.
  if (anaerobicBpm <= aerobicBpm) {
    zones.push({
      description: "Above the aerobic threshold",
      highBpm: 0,
      lowBpm: aerobicBpm,
      zone: 3,
    });
    return zones;
  }
  zones.push({
    description: "Tempo, between the thresholds",
    highBpm: anaerobicBpm,
    lowBpm: aerobicBpm,
    zone: 3,
  });
  if (maxBpm <= anaerobicBpm) {
    zones.push({
      description: "Threshold and above",
      highBpm: 0,
      lowBpm: anaerobicBpm,
      zone: 4,
    });
    return zones;
  }
  const middle = Math.round((anaerobicBpm + maxBpm) / 2);
  zones.push(
    {
      description: "Threshold intervals",
      highBpm: middle,
      lowBpm: anaerobicBpm,
      zone: 4,
    },
    {
      description: "Hard intervals, up to the maximum",
      highBpm: maxBpm,
      lowBpm: middle,
      zone: 5,
    }
  );
  return zones;
};

interface GarminZonesProps {
  aerobicBpm: number;
  anaerobicBpm: number;
  // The maximum heart rate, set or estimated, 0 if unknown.
  maxBpm: number;
  // Whether maxBpm is estimated from activities rather than set.
  maxEstimated: boolean;
}

/**
 * GarminZones shows a test's heart rate zones as Garmin's five, to enter on
 * the watch: Uphill Athlete's four, with the top one split in half.
 */
const GarminZones: React.FC<GarminZonesProps> = ({
  aerobicBpm,
  anaerobicBpm,
  maxBpm,
  maxEstimated,
}) => {
  const zones = fiveZones(aerobicBpm, anaerobicBpm, maxBpm);
  if (zones.length === 0) {
    return (
      <p className="text-sm text-gray-600">
        The zones need the test&apos;s aerobic threshold.
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-3">
      <table className="w-full text-sm">
        <thead>
          <tr className="text-left text-xs font-medium text-gray-500">
            <th className="py-1 pr-3 font-medium">Zone</th>
            <th className="py-1 pr-3 font-medium">Heart rate</th>
            <th className="py-1 font-medium">For</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-gray-100">
          {zones.map((zone) => (
            <tr key={zone.zone}>
              <td className="py-1.5 pr-3 font-medium whitespace-nowrap text-gray-900">
                <span
                  className={`mr-2 inline-block size-2.5 rounded-full ${ZONE_COLORS[zone.zone - 1] ?? "bg-gray-400"}`}
                />
                Zone {zone.zone}
              </td>
              <td className="py-1.5 pr-3 whitespace-nowrap text-gray-900 tabular-nums">
                {zone.highBpm > 0
                  ? `${zone.lowBpm}–${zone.highBpm}`
                  : `${zone.lowBpm}+`}{" "}
                bpm
              </td>
              <td className="py-1.5 text-xs text-gray-600">
                {zone.description}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="text-xs text-gray-500">
        Uphill Athlete&apos;s zones from this test&apos;s thresholds, with the
        zone above the anaerobic threshold split in half, as Garmin&apos;s
        watches have five. On Garmin Connect, set heart rate zones based on BPM,
        with each zone&apos;s lowest heart rate as above
        {maxBpm > 0 &&
          ` and a max heart rate of ${maxBpm} bpm${maxEstimated ? ", the highest of your activities in the past year" : ""}`}
        .
        {anaerobicBpm <= aerobicBpm &&
          " The test didn't reach 4 mmol/L, so it has no anaerobic threshold to split zones 3 to 5 by."}
        {anaerobicBpm > aerobicBpm && maxBpm <= anaerobicBpm && (
          <>
            {" "}
            Set your max heart rate in{" "}
            <Link to="/settings" className={linkClass}>
              Settings
            </Link>{" "}
            for zones 4 and 5.
          </>
        )}
      </p>
    </div>
  );
};

export default GarminZones;
