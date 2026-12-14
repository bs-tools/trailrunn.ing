import { create } from "@bufbuild/protobuf";
import Card from "@components/ui/card";
import { linkClass } from "@components/ui/styles";
import type { RideBlock, RideStep, Workout } from "gen/plans/v1/plans_pb";
import {
  RideBlockSchema,
  RideStepKind,
  RideStepSchema,
} from "gen/plans/v1/plans_pb";
import React from "react";
import { Link } from "react-router";

const KIND_LABELS: Record<RideStepKind, string> = {
  [RideStepKind.UNSPECIFIED]: "Step",
  [RideStepKind.WARM_UP]: "Warm-up",
  [RideStepKind.RIDE]: "Ride",
  [RideStepKind.RECOVERY]: "Recovery",
  [RideStepKind.COOL_DOWN]: "Cool-down",
};

const KIND_DOTS: Record<RideStepKind, string> = {
  [RideStepKind.UNSPECIFIED]: "bg-gray-400",
  [RideStepKind.WARM_UP]: "bg-amber-400",
  [RideStepKind.RIDE]: "bg-lime-600",
  [RideStepKind.RECOVERY]: "bg-sky-500",
  [RideStepKind.COOL_DOWN]: "bg-emerald-500",
};

/**
 * DefaultRideBlocks returns the easy zone 2 ride of a ride without
 * structure, as the server writes it for Zwift: see
 * plans.DefaultRideBlocks, which this mirrors.
 */
export const defaultRideBlocks = (durationSeconds: number): RideBlock[] => {
  const minutes =
    durationSeconds > 0 ? Math.max(Math.floor(durationSeconds / 60), 10) : 60;
  const short = minutes < 30;
  const warmUp = short ? 5 : 10;
  const coolDown = short ? 3 : 5;
  return [
    create(RideBlockSchema, {
      repeats: 1,
      steps: [
        create(RideStepSchema, {
          durationSeconds: warmUp * 60,
          endPowerPercentFtp: 65,
          kind: RideStepKind.WARM_UP,
          notes: "Warm up gradually.",
          powerPercentFtp: 45,
        }),
        create(RideStepSchema, {
          cadenceRpm: 85,
          durationSeconds: (minutes - warmUp - coolDown) * 60,
          kind: RideStepKind.RIDE,
          notes:
            "Zone 2: easy enough to talk in full sentences. Ease off if your breathing gets heavy.",
          powerPercentFtp: 65,
        }),
        create(RideStepSchema, {
          durationSeconds: coolDown * 60,
          endPowerPercentFtp: 45,
          kind: RideStepKind.COOL_DOWN,
          notes: "Spin easy to cool down.",
          powerPercentFtp: 60,
        }),
      ],
    }),
  ];
};

// FormatMinutes formats a step's duration, e.g. "8 min" or "1:30 min".
const formatMinutes = (seconds: number): string => {
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  if (rest === 0) {
    return `${minutes} min`;
  }
  return minutes === 0
    ? `${rest} s`
    : `${minutes}:${String(rest).padStart(2, "0")} min`;
};

// FormatPower formats a step's power, e.g. "65% FTP" or "45→65% FTP".
const formatPower = (step: RideStep): string =>
  step.endPowerPercentFtp > 0 &&
  step.endPowerPercentFtp !== step.powerPercentFtp
    ? `${step.powerPercentFtp}→${step.endPowerPercentFtp}% FTP`
    : `${step.powerPercentFtp}% FTP`;

const Step: React.FC<{ step: RideStep }> = ({ step }) => (
  <li className="flex items-start gap-2 py-1.5 text-sm">
    <span
      className={`mt-1.5 inline-block size-2 shrink-0 rounded-full ${KIND_DOTS[step.kind]}`}
    />
    <div className="min-w-0 grow">
      <p className="text-gray-900">
        <span className="font-medium">{KIND_LABELS[step.kind]}</span>{" "}
        <span className="text-gray-700 tabular-nums">
          {formatMinutes(step.durationSeconds)}
        </span>
        <span className="text-gray-600 tabular-nums">
          {" "}
          · {formatPower(step)}
          {step.cadenceRpm > 0 && ` · ${step.cadenceRpm} rpm`}
        </span>
      </p>
      {step.notes !== "" && (
        <p className="text-xs text-gray-600">{step.notes}</p>
      )}
    </div>
  </li>
);

const steps = (block: RideBlock, blockIndex: number) =>
  block.steps.map((step, stepIndex) => (
    // eslint-disable-next-line react/no-array-index-key
    <Step key={`${blockIndex}-${stepIndex}`} step={step} />
  ));

interface Props {
  workout: Workout;
  blocks: RideBlock[];
  durationSeconds: number;
}

/**
 * RideSteps shows an indoor ride's steps, or the default easy ride's, with
 * a download of the ride for Zwift.
 */
const RideSteps: React.FC<Props> = ({ workout, blocks, durationSeconds }) => {
  const shown = blocks.length > 0 ? blocks : defaultRideBlocks(durationSeconds);
  return (
    <Card title={blocks.length > 0 ? "Structure" : "Easy zone 2 ride"}>
      <ol className="flex flex-col gap-1">
        {shown.map((block, index) =>
          block.repeats > 1 ? (
            // eslint-disable-next-line react/no-array-index-key
            <li key={index} className="rounded-md bg-gray-50 px-2 py-1">
              <p className="text-xs font-semibold text-gray-700">
                {block.repeats} ×
              </p>
              <ul className="divide-y divide-gray-100">
                {steps(block, index)}
              </ul>
            </li>
          ) : (
            // eslint-disable-next-line react/no-array-index-key
            <li key={index}>
              <ul className="divide-y divide-gray-100">
                {steps(block, index)}
              </ul>
            </li>
          )
        )}
      </ol>
      <p className="mt-2 text-sm text-gray-600">
        Powers are a percentage of your FTP, which Zwift estimates from your
        rides. To get your rides on Zwift on any device, including iPad and
        Apple TV, connect intervals.icu in{" "}
        <Link to="/settings" className={linkClass}>
          Settings
        </Link>
        . Or{" "}
        <a
          href={`/workouts/${workout.id}.zwo`}
          download
          className={linkClass}
          title="A Zwift workout file"
        >
          download it for Zwift
        </a>
        : on a Mac or PC, put it in Documents/Zwift/Workouts/ in the folder
        named with your Zwift ID, and it's under Custom Workouts.
      </p>
    </Card>
  );
};

export default RideSteps;
