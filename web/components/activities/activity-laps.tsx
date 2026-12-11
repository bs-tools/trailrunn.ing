import {
  KIND_DOTS,
  KIND_LABELS,
  formatTarget,
} from "@components/plans/run-steps";
import Card from "@components/ui/card";
import { Badge } from "@components/ui/misc";
import { tableClass } from "@components/ui/styles";
import type {
  ActivityLap,
  ActivitySplit,
} from "gen/activities/v1/activities_pb";
import { LapIntensity } from "gen/activities/v1/activities_pb";
import type { TargetResult } from "helpers/activity-laps";
import { lapTargetResult } from "helpers/activity-laps";
import {
  formatDurationLong,
  formatKm,
  formatSpeedAsPace,
} from "helpers/format";
import React from "react";

// StretchKind is which table is shown: the watch's laps, or kilometers.
export type StretchKind = "laps" | "splits";

const INTENSITY_LABELS: Record<LapIntensity, string> = {
  [LapIntensity.UNSPECIFIED]: "",
  [LapIntensity.ACTIVE]: "",
  [LapIntensity.REST]: "Rest",
  [LapIntensity.WARM_UP]: "Warm-up",
  [LapIntensity.COOL_DOWN]: "Cool-down",
  [LapIntensity.RECOVERY]: "Recovery",
  [LapIntensity.INTERVAL]: "Interval",
};

// ResultBadge says how a lap went against its target.
const ResultBadge: React.FC<{ lap: ActivityLap; result: TargetResult }> = ({
  lap,
  result,
}) => {
  if (result === "on") {
    return (
      <Badge className="bg-green-50 text-green-700 ring-green-600/20">
        On target
      </Badge>
    );
  }
  const isPace = lap.plannedStep?.target.case === "pace";
  let label = result === "over" ? "Too high" : "Too low";
  if (isPace) {
    label = result === "over" ? "Too fast" : "Too slow";
  }
  return (
    <Badge className="bg-amber-50 text-amber-800 ring-amber-600/20">
      {label}
    </Badge>
  );
};

// Pace formats a speed as a pace without the unit, which the header has.
const pace = (metersPerSecond: number): string =>
  formatSpeedAsPace(metersPerSecond).replace(" /km", "");

const heartRate = (bpm: number): string =>
  bpm > 0 ? `${Math.round(bpm)}` : "–";

// Signed formats meters with a sign, leaving none on zero.
const signed = (meters: number, sign: string): string => {
  const rounded = Math.round(meters);
  return rounded === 0 ? "0" : `${sign}${rounded.toLocaleString()}`;
};

/**
 * Cell classes, with less padding than the app's tables, so that the splits
 * fit a phone's width without scrolling.
 */
const headClass =
  "px-1.5 py-2 text-xs font-semibold tracking-wide text-gray-500 uppercase whitespace-nowrap sm:px-2";
const cellClass = "px-1.5 py-2 align-top text-gray-800 sm:px-2";
const numberClass = `${cellClass} text-right whitespace-nowrap tabular-nums`;

interface ActivityLapsProps {
  laps: ActivityLap[];
  splits: ActivitySplit[];
  kind: StretchKind;
  onKindChange: (kind: StretchKind) => void;
  // Called with the index of the hovered row, or null, to show it on the chart.
  onHover: (index: number | null) => void;
  activeIndex: number | null;
}

/**
 * ActivityLaps shows the laps of an activity, as recorded on the watch with
 * the planned steps they were run for, or its kilometer splits.
 */
const ActivityLaps: React.FC<ActivityLapsProps> = ({
  laps,
  splits,
  kind,
  onKindChange,
  onHover,
  activeIndex,
}) => {
  const hasLaps = laps.length > 1;
  const shown = hasLaps ? kind : "splits";
  const rows: (ActivityLap | ActivitySplit)[] =
    shown === "laps" ? laps : splits;
  if (rows.length === 0) {
    return null;
  }
  const hasHeartRate = rows.some((row) => row.averageHeartrateBpm > 0);
  const hasGradeAdjusted = rows.some((row) => row.gradeAdjustedSpeedMps > 0);
  const hasPlan =
    shown === "laps" && laps.some((lap) => lap.plannedStep !== undefined);
  const hasIntensity =
    shown === "laps" &&
    !hasPlan &&
    laps.some((lap) => INTENSITY_LABELS[lap.intensity] !== "");
  const isLaps = shown === "laps";
  /**
   * On phones, splits leave out the time, which is the pace for a whole
   * kilometer, and laps leave out the climb, and the GAP too beside a plan,
   * which needs the room; wider screens show everything.
   */
  const phoneHidden = "hidden sm:table-cell";
  const splitsWide = isLaps ? "" : phoneHidden;
  const lapsWide = isLaps ? phoneHidden : "";
  const planWide = hasPlan ? phoneHidden : "";
  const rightHead = `${headClass} text-right`;

  return (
    <Card
      title={shown === "laps" ? "Laps" : "Splits"}
      actions={
        hasLaps && (
          <div
            className="inline-flex overflow-hidden rounded-md ring-1 ring-gray-300"
            role="radiogroup"
            aria-label="Laps or splits"
          >
            {(["laps", "splits"] as const).map((option) => (
              <button
                key={option}
                type="button"
                role="radio"
                aria-checked={shown === option}
                className={`px-2 py-1 text-xs font-medium ${shown === option ? "bg-ink text-white" : "bg-white text-gray-700 hover:bg-gray-50"}`}
                onClick={() => {
                  onKindChange(option);
                }}
              >
                {option === "laps" ? "Laps" : "Kilometers"}
              </button>
            ))}
          </div>
        )
      }
    >
      <div className="-mx-4 overflow-x-auto px-4">
        <table
          className={tableClass}
          onPointerLeave={() => {
            onHover(null);
          }}
        >
          <thead>
            <tr>
              <th className={`${headClass} text-left`}>
                {isLaps ? "Lap" : "Km"}
              </th>
              {hasPlan && <th className={`${headClass} text-left`}>Planned</th>}
              {hasIntensity && (
                <th className={`${headClass} text-left`}>Type</th>
              )}
              {isLaps && <th className={rightHead}>Distance</th>}
              <th className={`${rightHead} ${splitsWide}`}>Time</th>
              <th className={rightHead}>Pace</th>
              {hasGradeAdjusted && (
                <th
                  className={`${rightHead} ${planWide}`}
                  title="Grade-adjusted pace"
                >
                  GAP
                </th>
              )}
              {hasHeartRate && <th className={rightHead}>Bpm</th>}
              <th className={`${rightHead} ${lapsWide}`}>Climb m</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-gray-100">
            {rows.map((row, index) => {
              const lap = shown === "laps" ? laps[index] : undefined;
              const step = lap?.plannedStep;
              const result =
                lap === undefined ? undefined : lapTargetResult(lap);
              return (
                <tr
                  // Rows are positional, and never reordered.
                  // oxlint-disable-next-line react/no-array-index-key
                  key={index}
                  className={index === activeIndex ? "bg-brand-50" : ""}
                  onPointerEnter={() => {
                    onHover(index);
                  }}
                >
                  <td className={`${cellClass} whitespace-nowrap tabular-nums`}>
                    {index + 1}
                    {/* A short last kilometer says how short it is. */}
                    {!isLaps && row.distanceMeters < 950 && (
                      <span className="block text-xs text-gray-500">
                        {formatKm(row.distanceMeters)}
                      </span>
                    )}
                  </td>
                  {hasPlan && (
                    <td className={cellClass}>
                      {step !== undefined && (
                        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                          <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
                            <span
                              className={`size-2 rounded-full ${KIND_DOTS[step.kind]}`}
                            />
                            {KIND_LABELS[step.kind]}
                          </span>
                          {step.target.case !== undefined && (
                            <span className="whitespace-nowrap text-gray-500">
                              {formatTarget(step)}
                            </span>
                          )}
                          {lap !== undefined && result !== undefined && (
                            <ResultBadge lap={lap} result={result} />
                          )}
                        </div>
                      )}
                    </td>
                  )}
                  {hasIntensity && (
                    <td className={cellClass}>
                      {lap === undefined ? "" : INTENSITY_LABELS[lap.intensity]}
                    </td>
                  )}
                  {isLaps && (
                    <td className={numberClass}>
                      {formatKm(row.distanceMeters)}
                    </td>
                  )}
                  <td className={`${numberClass} ${splitsWide}`}>
                    {formatDurationLong(row.movingTimeSeconds).replace(
                      /^0:0?/u,
                      ""
                    )}
                  </td>
                  <td className={numberClass}>{pace(row.averageSpeedMps)}</td>
                  {hasGradeAdjusted && (
                    <td className={`${numberClass} ${planWide}`}>
                      {pace(row.gradeAdjustedSpeedMps)}
                    </td>
                  )}
                  {hasHeartRate && (
                    <td className={numberClass}>
                      {heartRate(row.averageHeartrateBpm)}
                    </td>
                  )}
                  <td className={`${numberClass} ${lapsWide}`}>
                    {signed(row.elevationGainMeters, "+")}{" "}
                    <span className="text-gray-500">
                      {signed(row.elevationLossMeters, "−")}
                    </span>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </Card>
  );
};

export default ActivityLaps;
