import Loading from "@components/loading";
import AnimationPlayer from "@components/strength/animation-player";
import BodyMap, { MuscleChips } from "@components/strength/body-map";
import Card from "@components/ui/card";
import { Badge } from "@components/ui/misc";
import QueryError, { ErrorText } from "@components/ui/query-error";
import { inputClass, labelClass } from "@components/ui/styles";
import type { ConnectError } from "@connectrpc/connect";
import { Code } from "@connectrpc/connect";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import {
  CheckIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { useQueryClient } from "@tanstack/react-query";
import { Equipment, WeightUnit } from "gen/plans/v1/equipment_pb";
import {
  getHomeEquipment,
  listExercises,
} from "gen/plans/v1/exercises-ExerciseService_connectquery";
import type { Exercise } from "gen/plans/v1/exercises_pb";
import {
  getWorkout,
  setStrengthLog,
} from "gen/plans/v1/plans-TrainingPlanService_connectquery";
import type {
  ExerciseGroup,
  PlannedExercise,
  StrengthWorkout,
} from "gen/plans/v1/plans_pb";
import {
  ExerciseEffort,
  ExerciseGroupKind,
  ExerciseVolume,
  SessionEffort,
  Stiffness,
  TrainingPlanService,
} from "gen/plans/v1/plans_pb";
import type { OwnedBand } from "helpers/bands";
import { findBand, formatResistance, ownedBands } from "helpers/bands";
import { useWakeLock } from "helpers/hooks";
import { invalidateServices } from "helpers/query";
import { readStorage, writeStorage } from "helpers/storage";
import {
  EXERCISE_EFFORTS,
  EXERCISE_VOLUMES,
  SESSION_EFFORTS,
  feedbackStyles,
  setFeedbackStyles,
  equipmentLabel,
  exerciseEquipment,
  EQUIPMENT_LABELS,
  formatTotal,
  formatWeight,
  isBanded,
  plannedLoads,
  weightName,
  weightEquipment,
  weightNote,
  formatReps,
  isEasyGroup,
  isOpen,
  roundGroup,
  STIFFNESSES,
  withRoundSets,
  formatDose,
  formatSeconds,
  workoutMuscles,
} from "helpers/strength";
import type {
  Draft,
  DraftExercise,
  DraftSet,
  DraftWeight,
} from "helpers/strength-draft";
import {
  initialDraft,
  loggedSetOf,
  mergeDraft,
  started,
} from "helpers/strength-draft";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";

// IsNetworkError reports whether a request failed for want of a connection.
const isNetworkError = (error: ConnectError): boolean =>
  error.code === Code.Unavailable ||
  error.code === Code.Unknown ||
  !navigator.onLine;

// EFFORT_SCALE is the levels of effort, from very easy to maximal.
const EFFORT_SCALE = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10];

const draftKey = (workoutId: string): string =>
  `trail-tools.strength-draft.${workoutId}`;

// PlanKeyOf returns the values of a planned exercise that make its sets.
const planKeyOf = (item: PlannedExercise): string =>
  [
    item.exerciseId,
    item.sets,
    item.reps,
    item.holdSeconds,
    item.leftReps,
    item.leftHoldSeconds,
    item.weight?.value ?? 0,
    item.weight?.unit ?? 0,
    item.band,
    item.weightEquipment,
    item.weightCount,
    ...item.addedWeights.flatMap((added) => [
      added.equipment,
      added.weight?.value ?? 0,
      added.weight?.unit ?? 0,
      added.count,
    ]),
  ].join(",");

/**
 * DescribeChanges describes the planned exercises a merge changed, e.g.
 * "Side plank is now 3 × 30 s each side · 1 lb".
 */
const describeChanges = (
  changed: number[],
  planned: PlannedExercise[],
  library: Map<string, Exercise>
): string[] =>
  changed.flatMap((index) => {
    const item = planned[index];
    if (item === undefined) {
      return [];
    }
    // The rest isn't part of a set, so it's left out.
    return [
      `${item.exerciseName} is now ${formatDose({ ...item, restSeconds: 0, tempo: "" }, library.get(item.exerciseId))}`,
    ];
  });

// Finished reports whether all the sets of an exercise are done.
const finished = (exercise: DraftExercise): boolean =>
  exercise.sets.length > 0 && exercise.sets.every((set) => set.done);

/**
 * StrengthSessionPage is a strength workout to follow on the phone, one
 * exercise at a time: what to do, how it should feel and how to do it. The
 * user ticks off each set, rates each exercise, and finishes with a
 * debrief, which saves the log and completes the workout.
 */
const StrengthSessionPage: React.FC = () => {
  const { id = "" } = useParams();
  const workoutQuery = useQuery(getWorkout, { id });
  const exercisesQuery = useQuery(listExercises, {});
  /*
   * Only for the strengths of bands and to pick another, so the workout
   * doesn't wait for it, nor fail with it.
   */
  const homeQuery = useQuery(getHomeEquipment, {});

  if (workoutQuery.isPending || exercisesQuery.isPending) {
    return <Loading />;
  }
  const queryError = workoutQuery.error ?? exercisesQuery.error;
  if (queryError !== null) {
    return (
      <div className="p-4">
        <QueryError
          error={queryError}
          onRetry={() => {
            void workoutQuery.refetch();
            void exercisesQuery.refetch();
          }}
        />
      </div>
    );
  }
  const workout = workoutQuery.data?.workout;
  if (workout?.details.case !== "strength") {
    return (
      <div className="p-4 text-center text-gray-700">
        <p>Only strength workouts can be followed here.</p>
        <Link to={`/workouts/${id}`} className="text-brand-600 hover:underline">
          Back to the workout
        </Link>
      </div>
    );
  }
  const library = new Map(
    (exercisesQuery.data?.exercises ?? []).map((ex) => [ex.id, ex])
  );
  return (
    <Session
      key={workout.id}
      workoutId={workout.id}
      title={workout.title === "" ? "Strength" : workout.title}
      strength={withRoundSets(workout.details.value)}
      library={library}
      bands={ownedBands(homeQuery.data?.equipment ?? [])}
    />
  );
};

interface SessionProps {
  workoutId: string;
  title: string;
  strength: StrengthWorkout;
  library: Map<string, Exercise>;
  // The bands the user has.
  bands: OwnedBand[];
}

const Session: React.FC<SessionProps> = ({
  workoutId,
  title,
  strength,
  library,
  bands,
}) => {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const [initial] = useState(() =>
    initialDraft(readStorage(draftKey(workoutId)), strength)
  );
  const [draft, setDraft] = useState(initial.draft);
  const planned = strength.exercises;
  // What the last merge with a changed plan changed, to say so.
  const [planChanges, setPlanChanges] = useState(() =>
    describeChanges(initial.changed, planned, library)
  );
  /*
   * The workout is fetched again when the user comes back to the page, so
   * changes to the plan meanwhile, like over MCP, are merged into the draft
   * then, keeping what the user did. The workout is a new object on every
   * render, so the effect runs on each, and a key of the plan's values
   * guards the merge: only a change to the plan merges.
   */
  const planKey = planned.map(planKeyOf).join(";");
  const mergedKey = useRef(planKey);
  useEffect(() => {
    if (mergedKey.current === planKey) {
      return;
    }
    mergedKey.current = planKey;
    const merged = mergeDraft(draft, strength);
    setDraft(merged.draft);
    setPlanChanges(describeChanges(merged.changed, planned, library));
  }, [planKey, draft, strength, planned, library]);
  const finishStep = planned.length;
  const requested = Number(searchParams.get("step") ?? "0");
  const step =
    Number.isInteger(requested) && requested >= 0
      ? Math.min(requested, finishStep)
      : 0;

  useEffect(() => {
    writeStorage(draftKey(workoutId), JSON.stringify(draft));
  }, [workoutId, draft]);

  useWakeLock(true);
  const save = useMutation(setStrengthLog, {
    onSuccess: async () => {
      writeStorage(draftKey(workoutId), "");
      await invalidateServices(queryClient, [TrainingPlanService]);
      void navigate(`/workouts/${workoutId}`);
    },
  });
  /*
   * Without a connection, like in a basement gym, the save is retried once
   * the phone is back online; the draft is kept on the phone meanwhile.
   */
  const offline = save.isError && isNetworkError(save.error);
  const retry = useRef<() => void>(() => undefined);
  useEffect(() => {
    if (!offline) {
      return undefined;
    }
    const onOnline = () => {
      retry.current();
    };
    globalThis.addEventListener("online", onOnline);
    return () => {
      globalThis.removeEventListener("online", onOnline);
    };
  }, [offline]);

  const goTo = (next: number) => {
    setSearchParams({ step: String(next) });
    // Each step starts at its top, like a new page.
    globalThis.scrollTo({ top: 0 });
  };
  const updateExercise = (index: number, change: Partial<DraftExercise>) => {
    setDraft((previous) => ({
      ...previous,
      exercises: previous.exercises.map((exercise, position) =>
        position === index ? { ...exercise, ...change } : exercise
      ),
    }));
  };

  // Submit saves the debrief.
  const submit = (): void => {
    save.mutate({
      log: {
        effort: draft.effort,
        exercises: [...draft.exercises, ...(draft.unplanned ?? [])]
          .filter(started)
          .map((exercise) => ({
            effort: exercise.effort,
            exerciseId: exercise.exerciseId,
            notes: exercise.notes.trim(),
            sets: exercise.sets.filter((set) => set.done).map(loggedSetOf),
            stiffness: exercise.stiffness ?? Stiffness.UNSPECIFIED,
            volume: exercise.volume,
          })),
        notes: draft.notes.trim(),
      },
      workoutId,
    });
  };

  const current = planned[step];
  const currentDraft = draft.exercises[step];
  const next = nextStep(strength, draft, step);
  const block = roundBlockOf(strength, step);
  /*
   * Moving on before an exercise's sets are ticked off is skipping them:
   * the button says so, and stays quiet, so Done is the button to press. A
   * superset or circuit's Done moves on to the next exercise by itself.
   */
  const setsLeft = currentDraft !== undefined && !finished(currentDraft);
  /*
   * A superset or circuit's Done goes on to the step after its next set,
   * worked out when it's pressed, before the set is ticked off.
   */
  const advance =
    block === undefined || currentDraft === undefined
      ? undefined
      : (): Advance => {
          const target = nextStep(strength, withNextSetDone(draft, step), step);
          return {
            go: () => {
              goTo(target.step);
            },
            label:
              target.step < finishStep
                ? `${planned[target.step]?.exerciseName ?? "the next exercise"}${target.round > 0 ? `, round ${target.round}` : ""}`
                : "the debrief",
          };
        };
  let nextLabel = setsLeft ? "Skip to the debrief" : "Finish";
  if (next.step < finishStep) {
    const round = next.round > 0 ? ` · round ${next.round}` : "";
    nextLabel = `${setsLeft ? "Skip to" : "Next"}: ${planned[next.step]?.exerciseName ?? ""}${round}`;
  }
  return (
    <div className="flex min-h-full flex-col bg-gray-100 font-ui text-gray-900">
      <SessionHeader
        workoutId={workoutId}
        title={title}
        step={step}
        exercises={draft.exercises}
        groups={planned.map((item) => item.group)}
        onStep={goTo}
      />
      <main className="mx-auto flex w-full max-w-lg flex-col gap-4 px-4 pt-4">
        {planChanges.length > 0 && (
          <div
            role="status"
            className="flex items-start gap-2 rounded-lg bg-sky-50 p-3 text-sm text-sky-900 ring-1 ring-sky-200 ring-inset"
          >
            <p className="grow">
              The plan changed: {planChanges.join("; ")}. Sets you've done or
              edited are kept.
            </p>
            <button
              type="button"
              aria-label="Dismiss"
              className="rounded p-0.5 hover:bg-sky-100"
              onClick={() => {
                setPlanChanges([]);
              }}
            >
              <XMarkIcon className="size-5" />
            </button>
          </div>
        )}
        {current !== undefined && currentDraft !== undefined ? (
          <ExerciseStep
            bands={bands}
            planned={current}
            block={roundBlockOf(strength, step)}
            lastOfBlock={roundBlockOf(strength, step)?.last === step}
            easy={isEasyGroup(strength.groups, current.group)}
            exercise={library.get(current.exerciseId)}
            draft={currentDraft}
            step={step}
            roundExercises={
              block === undefined
                ? []
                : planned
                    .slice(block.first, block.last + 1)
                    .map((item, index) => ({
                      done: doneSets(draft.exercises[block.first + index]),
                      name: item.exerciseName,
                    }))
            }
            after={
              block === undefined
                ? ""
                : (planned[block.last + 1]?.exerciseName ?? "")
            }
            onChange={(change) => {
              updateExercise(step, change);
            }}
            advance={advance}
          />
        ) : (
          <FinishStep
            planned={planned}
            library={library}
            draft={draft}
            onChange={(change) => {
              setDraft((previous) => ({ ...previous, ...change }));
            }}
            onStep={goTo}
          />
        )}
        {step === finishStep &&
          (offline ? (
            <p className="rounded-lg bg-amber-50 p-3 text-sm text-amber-900 ring-1 ring-amber-200 ring-inset">
              You're offline. The debrief is kept on this phone, and saved as
              soon as you're back online.
            </p>
          ) : (
            <ErrorText error={save.error} />
          ))}
        {block !== undefined && next.step === block.first && (
          <button
            type="button"
            className="self-center text-sm font-medium text-gray-600 hover:underline"
            onClick={() => {
              goTo(block.last + 1);
            }}
          >
            {`Done with the ${block.group.kind === ExerciseGroupKind.CIRCUIT ? "circuit" : "superset"}`}
          </button>
        )}
        {/*
         * Kept at the bottom of the screen, so the next exercise is a tap
         * away however far the page is scrolled. It's opaque rather than
         * blurring what's under it: phones redo a backdrop blur on every
         * frame of scrolling and of the animation under it.
         */}
        <nav className="sticky bottom-0 -mx-4 flex gap-2 border-t border-gray-200 bg-white px-4 pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
          {step > 0 && (
            <button
              type="button"
              className="flex h-13 items-center justify-center gap-1 rounded-lg bg-white px-4 font-medium text-gray-800 ring-1 ring-gray-300 ring-inset"
              onClick={() => {
                goTo(previousStep(strength, draft, step));
              }}
            >
              <ChevronLeftIcon className="size-5" />
              Back
            </button>
          )}
          {step < finishStep ? (
            <button
              type="button"
              className={`flex h-13 min-w-0 grow items-center justify-center gap-1 rounded-lg px-4 font-medium ${
                setsLeft
                  ? "bg-white text-gray-800 ring-1 ring-gray-300 ring-inset"
                  : "bg-ink text-white"
              }`}
              onClick={() => {
                goTo(next.step);
              }}
            >
              <span className="truncate">{nextLabel}</span>
              <ChevronRightIcon className="size-5 shrink-0" />
            </button>
          ) : (
            <button
              type="button"
              className="flex h-13 grow items-center justify-center rounded-lg bg-ink px-4 font-medium text-white disabled:opacity-50"
              disabled={save.isPending}
              onClick={() => {
                retry.current = () => {
                  submit();
                };
                submit();
              }}
            >
              {save.isPending ? "Saving…" : "Save debrief"}
            </button>
          )}
        </nav>
      </main>
    </div>
  );
};

interface SessionHeaderProps {
  workoutId: string;
  title: string;
  step: number;
  exercises: DraftExercise[];
  // The group of each exercise, to space the groups apart.
  groups: string[];
  onStep: (step: number) => void;
}

// SessionHeader closes the workout, and shows how far through it the user is.
const SessionHeader: React.FC<SessionHeaderProps> = ({
  workoutId,
  title,
  step,
  exercises,
  groups,
  onStep,
}) => (
  <header className="sticky top-0 z-10 border-b border-gray-200 bg-white px-2 pt-2 pb-2.5">
    <div className="mx-auto flex max-w-lg flex-col gap-2">
      <div className="flex items-center gap-1">
        <Link
          to={`/workouts/${workoutId}`}
          aria-label="Close the workout"
          title="Close"
          className="flex size-11 items-center justify-center rounded-md text-gray-600 hover:bg-gray-100"
        >
          <XMarkIcon className="size-6" />
        </Link>
        <span className="min-w-0 grow truncate text-sm font-medium">
          {title}
        </span>
        <span className="pr-2 text-sm text-gray-600 tabular-nums">
          {step < exercises.length
            ? `${step + 1} of ${exercises.length}`
            : "Debrief"}
        </span>
      </div>
      <div className="flex gap-1 px-2">
        {exercises.map((exercise, index) => {
          let color = "bg-gray-200";
          if (index === step) {
            color = "bg-violet-300";
          } else if (finished(exercise)) {
            color = "bg-violet-600";
          }
          return (
            <button
              // Exercises keep their order during the workout.
              // oxlint-disable-next-line no-array-index-key
              key={index}
              type="button"
              aria-label={`Go to exercise ${index + 1}`}
              title={`Exercise ${index + 1}`}
              /*
               * A gap between groups shows where a superset or circuit
               * starts and ends.
               */
              className={`flex h-4 grow items-center ${
                index > 0 && groups[index] !== groups[index - 1] ? "ml-2" : ""
              }`}
              onClick={() => {
                onStep(index);
              }}
            >
              <span className={`h-1 w-full rounded-full ${color}`} />
            </button>
          );
        })}
      </div>
    </div>
  </header>
);

interface ExerciseStepProps {
  // The bands the user has.
  bands: OwnedBand[];
  planned: PlannedExercise;
  // The superset or circuit the exercise is in, if any.
  block: RoundBlock | undefined;
  // Whether the exercise is the last of its superset or circuit.
  lastOfBlock: boolean;
  // Whether the exercise is a warm-up or cool-down.
  easy: boolean;
  // The exercise in the library, undefined if it's missing.
  exercise: Exercise | undefined;
  draft: DraftExercise;
  // The exercise's index in the workout.
  step: number;
  // In a superset or circuit, its exercises, empty otherwise.
  roundExercises: RoundItem[];
  // The exercise after the superset or circuit, empty for the debrief.
  after: string;
  onChange: (change: Partial<DraftExercise>) => void;
  /*
   * In a superset or circuit, what follows a round's set once its rest is
   * over: the next exercise, which Done goes on to.
   */
  advance?: (() => Advance) | undefined;
}

// RoundItem is an exercise of a superset or circuit, in its overview.
interface RoundItem {
  name: string;
  // How many rounds of it are done.
  done: number;
}

// Advance is where a superset or circuit's Done goes, and its name.
interface Advance {
  // A name for it, e.g. "Single-leg hip raise, round 2".
  label: string;
  go: () => void;
}

/**
 * RoundBlock is the exercises of a superset or circuit, done one set of each
 * in order, then again for its rounds.
 */
interface RoundBlock {
  group: ExerciseGroup;
  // The indices of its first and last exercises.
  first: number;
  last: number;
}

// RoundBlockOf returns the superset or circuit an exercise is in, if any.
const roundBlockOf = (
  strength: StrengthWorkout,
  index: number
): RoundBlock | undefined => {
  const name = strength.exercises[index]?.group ?? "";
  const group = roundGroup(strength.groups, name);
  if (group === undefined) {
    return undefined;
  }
  let first = index;
  while (strength.exercises[first - 1]?.group === name) {
    first -= 1;
  }
  let last = index;
  while (strength.exercises[last + 1]?.group === name) {
    last += 1;
  }
  return { first, group, last };
};

/**
 * PreviousStep is the step before one: in a superset or circuit past its
 * first round, from its first exercise, the last exercise of the round
 * before.
 */
const previousStep = (
  strength: StrengthWorkout,
  draft: Draft,
  step: number
): number => {
  const block = roundBlockOf(strength, step);
  if (
    block !== undefined &&
    step === block.first &&
    block.last > block.first &&
    doneSets(draft.exercises[block.first]) > 0
  ) {
    return block.last;
  }
  return step - 1;
};

// WithNextSetDone returns the draft with an exercise's next set ticked off.
const withNextSetDone = (draft: Draft, step: number): Draft => ({
  ...draft,
  exercises: draft.exercises.map((exercise, index) => {
    if (index !== step) {
      return exercise;
    }
    const next = exercise.sets.findIndex((set) => !set.done);
    return {
      ...exercise,
      sets: exercise.sets.map((set, position) =>
        position === next ? { ...set, done: true } : set
      ),
    };
  }),
});

// DoneSets counts the sets of an exercise ticked off.
const doneSets = (exercise: DraftExercise | undefined): number =>
  exercise?.sets.filter((set) => set.done).length ?? 0;

/**
 * NextStep is the step after one: in a superset or circuit, the next
 * exercise of the round, and after its last exercise, its first again until
 * all the rounds are done.
 */
const nextStep = (
  strength: StrengthWorkout,
  draft: Draft,
  step: number
): { step: number; round: number } => {
  const block = roundBlockOf(strength, step);
  if (block === undefined || step < block.last) {
    const next = roundBlockOf(strength, step + 1);
    return {
      round:
        next === undefined
          ? 0
          : Math.min(
              doneSets(draft.exercises[step + 1]) + 1,
              next.group.rounds ?? 1
            ),
      step: step + 1,
    };
  }
  const rounds = block.group.rounds ?? 1;
  const done = doneSets(draft.exercises[block.last]);
  // Once the first exercise has done every round, there's none to go back to.
  if (done < rounds && doneSets(draft.exercises[block.first]) < rounds) {
    // The first exercise is on the round after its last done one.
    return {
      round: Math.min(doneSets(draft.exercises[block.first]) + 1, rounds),
      step: block.first,
    };
  }
  return { round: 0, step: block.last + 1 };
};

/**
 * RoundsRest is the rest after an exercise's set in a superset or circuit:
 * its own rest before the next exercise, or after the round's last
 * exercise, the rest between rounds, but none after the last round.
 */
const roundsRest = (
  planned: PlannedExercise,
  block: RoundBlock,
  lastOfBlock: boolean,
  round: number
): number => {
  if (!lastOfBlock) {
    return planned.restSeconds;
  }
  return round >= (block.group.rounds ?? 1)
    ? 0
    : (block.group.restSeconds ?? 0);
};

/**
 * TapHint says to tick off a set when it's done, and what follows it: the
 * rest, or in a superset or circuit, the next exercise.
 */
const tapHint = (
  planned: PlannedExercise,
  block: RoundBlock | undefined,
  lastOfBlock: boolean,
  round: number
): string => {
  if (
    block !== undefined &&
    lastOfBlock &&
    round >= (block.group.rounds ?? 1)
  ) {
    return "The last round.";
  }
  if (block === undefined) {
    return planned.restSeconds > 0
      ? `Then rest ${formatSeconds(planned.restSeconds)}.`
      : "";
  }
  const rest = lastOfBlock
    ? (block.group.restSeconds ?? 0)
    : planned.restSeconds;
  const then = lastOfBlock
    ? "start the next round"
    : "go on to the next exercise";
  return `Then ${rest > 0 ? `rest ${formatSeconds(rest)} and ` : ""}${then}.`;
};

interface RoundOverviewProps {
  kind: "superset" | "circuit";
  items: RoundItem[];
  // The index of the exercise being done among the items.
  current: number;
  // The round being done, from 1.
  round: number;
  rounds: number;
  // The exercise after the superset or circuit, empty for the debrief.
  after: string;
}

/**
 * RoundOverview lists the exercises of a superset or circuit, ticking off
 * those done this round and marking the one being done, and says what
 * follows once all its rounds are done: Done only ever goes on to the next
 * exercise in it until then, so it's clear what's part of it and what's
 * after it.
 */
const RoundOverview: React.FC<RoundOverviewProps> = ({
  kind,
  items,
  current,
  round,
  rounds,
  after,
}) => {
  const allDone = items.every((item) => item.done >= rounds);
  return (
    <section
      aria-label={`This ${kind}`}
      className="flex flex-col gap-2 rounded-lg border border-violet-200 bg-violet-50 p-3"
    >
      <div className="flex items-baseline justify-between gap-2">
        <h2 className="text-sm font-semibold text-violet-900">This {kind}</h2>
        <span className="text-sm font-medium text-violet-900 tabular-nums">
          {allDone ? "All rounds done" : `Round ${round} of ${rounds}`}
        </span>
      </div>
      <ol className="flex flex-col gap-1">
        {items.map((item, index) => {
          const isCurrent = index === current;
          const doneThisRound = item.done >= round;
          let marker: React.ReactNode = index + 1;
          if (doneThisRound) {
            marker = <CheckIcon className="size-3.5" aria-label="Done" />;
          }
          return (
            <li
              // Exercises keep their order during the workout.
              // oxlint-disable-next-line no-array-index-key
              key={index}
              aria-current={isCurrent ? "step" : undefined}
              className={`flex items-center gap-2 rounded-md px-2 py-1 text-sm ${
                isCurrent
                  ? "bg-white font-semibold text-gray-900 ring-1 ring-violet-300"
                  : "text-gray-700"
              }`}
            >
              <span
                className={`flex size-5 shrink-0 items-center justify-center rounded-full text-xs ${
                  doneThisRound
                    ? "bg-violet-600 text-white"
                    : "bg-white text-violet-800 ring-1 ring-violet-300"
                }`}
              >
                {marker}
              </span>
              <span className="min-w-0 truncate">{item.name}</span>
            </li>
          );
        })}
      </ol>
      <p className="text-xs text-violet-900">
        {rounds > 1 && !allDone
          ? `Each round goes through these in order. After round ${rounds}: `
          : "Then: "}
        {after === "" ? "the debrief" : after}.
      </p>
    </section>
  );
};

interface CurrentSetProps {
  sets: DraftSet[];
  // Whether the sets are rounds of a superset or circuit.
  inRounds: boolean;
  // Whether the exercise is a warm-up or cool-down, rated by stiffness.
  easy: boolean;
  // How long to rest after a set, 0 for no rest timer.
  restSeconds: number;
  // What follows the set, e.g. "Then rest 30 s.", empty if nothing.
  hint: string;
  onSet: (index: number, change: Partial<DraftSet>) => void;
  /*
   * In a superset or circuit, where Done goes once a set is done and its
   * rest is over, so Done is the only button to press.
   */
  advance?: (() => Advance) | undefined;
}

/**
 * CurrentSet shows one set at a time: the next to do, big, with a button to
 * tick it off, then the rest before the one after, counting down. How the
 * set felt is asked right above the button, as in a superset or circuit
 * Done goes on to the next exercise. The sets are listed small above it,
 * to see how far along the exercise is, and to untick one done by mistake.
 */
const CurrentSet: React.FC<CurrentSetProps> = ({
  sets,
  inRounds,
  easy,
  restSeconds,
  hint,
  onSet,
  advance,
}) => {
  const noun = inRounds ? "Round" : "Set";
  // Where Done goes after the rest, in a superset or circuit.
  const [pending, setPending] = useState<Advance>();
  const current = sets.findIndex((set) => !set.done);
  // When the rest after the latest set ends, undefined if not resting.
  const [restUntil, setRestUntil] = useState<number>();
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (restUntil === undefined) {
      return undefined;
    }
    const timer = globalThis.setInterval(() => {
      const time = Date.now();
      setNow(time);
      if (time >= restUntil) {
        setRestUntil(undefined);
        // A buzz says the rest is over, on phones that can.
        globalThis.navigator.vibrate?.([200, 100, 200]);
        pending?.go();
      }
    }, 250);
    return () => {
      globalThis.clearInterval(timer);
    };
  }, [restUntil, pending]);
  // A superset or circuit rests before moving on, even after its last set.
  const resting =
    restUntil !== undefined && (current !== -1 || pending !== undefined);
  const set = sets[current];
  return (
    <div className="flex flex-col gap-3">
      <ol className="flex flex-wrap gap-1.5" aria-label={`${noun}s`}>
        {sets.map((each, index) => (
          <li
            // Sets keep their order.
            // oxlint-disable-next-line no-array-index-key
            key={index}
          >
            <button
              type="button"
              aria-pressed={each.done}
              aria-label={`${noun} ${index + 1}${each.done ? ", done" : ""}`}
              className={`flex h-8 min-w-8 items-center justify-center gap-0.5 rounded-full px-2.5 text-xs font-medium ${pillClass(
                each.done,
                index === current
              )}`}
              onClick={() => {
                onSet(index, { done: !each.done });
                setRestUntil(undefined);
                setPending(undefined);
              }}
            >
              {each.done && <CheckIcon className="size-3.5" />}
              {index + 1}
            </button>
          </li>
        ))}
      </ol>
      {set === undefined ? (
        <p className="rounded-lg bg-violet-50 p-4 text-center font-medium text-violet-900">
          All {inRounds ? "rounds" : "sets"} done.
        </p>
      ) : (
        <div className="flex flex-col items-center gap-3 rounded-lg bg-white p-4 ring-1 ring-gray-200">
          {resting ? (
            <>
              <p className="text-sm font-medium text-gray-600">Rest</p>
              <p className="text-5xl font-semibold tabular-nums">
                {formatClock(Math.max(0, Math.ceil((restUntil - now) / 1000)))}
              </p>
              <p className="text-sm text-gray-600">
                {pending === undefined
                  ? `Then ${noun.toLowerCase()} ${current + 1} of ${sets.length}`
                  : `Then ${pending.label}`}
              </p>
              <button
                type="button"
                className="flex h-12 w-full items-center justify-center rounded-lg bg-white font-medium text-gray-800 ring-1 ring-gray-300 ring-inset"
                onClick={() => {
                  setRestUntil(undefined);
                  pending?.go();
                }}
              >
                Skip the rest
              </button>
            </>
          ) : (
            <>
              <p className="text-sm font-medium text-gray-600">
                {noun} {current + 1} of {sets.length}
              </p>
              <p className="text-center text-3xl font-semibold tabular-nums">
                {formatReps(
                  set.reps,
                  set.holdSeconds,
                  false,
                  set.leftReps,
                  set.leftHoldSeconds
                )}
                {set.weight.value > 0 && ` · ${formatWeight(set.weight)}`}
                {(set.addedWeights ?? [])
                  .filter((added) => added.value > 0)
                  .map(
                    (added) =>
                      ` + ${(added.count ?? 1) > 1 ? `${added.count} × ` : ""}${formatWeight(added)}`
                  )
                  .join("")}
                {(set.band ?? "") !== "" && ` · ${set.band}`}
              </p>
              <div className="flex w-full flex-col gap-1.5">
                <span className="text-sm text-gray-600">
                  {easy ? "How does it feel?" : "How hard was it?"}
                </span>
                <SetRating
                  set={set}
                  easy={easy}
                  onRate={(change) => {
                    onSet(current, change);
                  }}
                />
              </div>
              <button
                type="button"
                className="flex h-14 w-full items-center justify-center gap-1.5 rounded-lg bg-violet-600 text-lg font-semibold text-white"
                onClick={() => {
                  // In a superset or circuit, rest, then the next exercise.
                  const target = advance?.();
                  onSet(current, { done: true });
                  if (target !== undefined) {
                    if (restSeconds > 0) {
                      const time = Date.now();
                      setNow(time);
                      setPending(target);
                      setRestUntil(time + restSeconds * 1000);
                    } else {
                      target.go();
                    }
                    return;
                  }
                  // The last set needs no rest after it.
                  if (restSeconds > 0 && current < sets.length - 1) {
                    const time = Date.now();
                    setNow(time);
                    setRestUntil(time + restSeconds * 1000);
                  }
                }}
              >
                <CheckIcon className="size-5" />
                Done
              </button>
              {hint !== "" && (
                <p className="text-center text-sm text-gray-600">{hint}</p>
              )}
            </>
          )}
        </div>
      )}
    </div>
  );
};

// PillClass styles a set's pill: done, the current one, or still to do.
const pillClass = (done: boolean, current: boolean): string => {
  if (done) {
    return "bg-violet-600 text-white";
  }
  return current
    ? "bg-white text-violet-800 ring-2 ring-violet-600 ring-inset"
    : "bg-white text-gray-600 ring-1 ring-gray-300 ring-inset";
};

// FormatClock formats seconds as minutes and seconds, e.g. "1:05".
const formatClock = (seconds: number): string =>
  `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;

// SetsLabel labels what a planned exercise's sets are of.
const setsLabel = (planned: PlannedExercise): string => {
  if (planned.holdSeconds > 0) {
    return "Sets × time";
  }
  return isOpen(planned) ? "Sets" : "Sets × reps";
};

/**
 * ExerciseStep is one exercise of the workout: what to do, the sets to tick
 * off, how it should feel and how to do it.
 */
const ExerciseStep: React.FC<ExerciseStepProps> = ({
  bands,
  planned,
  block,
  lastOfBlock,
  easy,
  exercise,
  draft,
  step,
  roundExercises,
  after,
  onChange,
  advance,
}) => {
  const [adjusting, setAdjusting] = useState(false);
  const eachSide = exercise?.eachSide ?? false;
  const band = planned.band === "" ? undefined : findBand(bands, planned.band);
  const equipment = exerciseEquipment(planned, exercise, band?.equipment);
  // Sets can be done with another band than planned, or one if none was.
  const banded =
    equipment.some(isBanded) ||
    draft.sets.some((set) => (set.band ?? "") !== "");
  const muscles = useMemo(
    () => workoutMuscles(exercise === undefined ? [] : [exercise]),
    [exercise]
  );
  const allDone = finished(draft);
  const reps = formatReps(
    planned.reps,
    planned.holdSeconds,
    false,
    planned.leftReps,
    planned.leftHoldSeconds
  );
  // Different amounts on each side name the sides instead.
  const uneven = planned.leftReps > 0 || planned.leftHoldSeconds > 0;
  const perSide = eachSide && !uneven;
  const stats: { label: string; value: string; sub: string }[] = [
    block === undefined
      ? {
          label: setsLabel(planned),
          sub: perSide ? "each side" : "",
          // A single set until done needs no count.
          value:
            planned.sets === 1 && isOpen(planned)
              ? "Until done"
              : `${planned.sets} × ${reps}`,
        }
      : {
          label: planned.holdSeconds > 0 ? "Time" : "Reps",
          sub: `${perSide ? "each side, " : ""}once each round`,
          value: isOpen(planned) ? "Until done" : reps,
        },
  ];
  if (planned.restSeconds > 0) {
    stats.push({
      label: "Rest",
      sub: block === undefined ? "between sets" : "before the next exercise",
      value: formatSeconds(planned.restSeconds),
    });
  }
  const roundRest = block?.group.restSeconds ?? 0;
  if (block !== undefined && lastOfBlock && roundRest > 0) {
    stats.push({
      label: "Rest",
      sub: "after each round",
      value: formatSeconds(roundRest),
    });
  }
  const round =
    block === undefined
      ? 0
      : Math.min(doneSets(draft) + 1, block.group.rounds ?? 1);
  const bodyweight = planned.weight === undefined || planned.weight.value === 0;
  // Nor does a warm-up or cool-down without weights, or a band on its own.
  if (!bodyweight || (!easy && planned.band === "")) {
    stats.push({
      label: "Weight",
      sub: weightNote(weightEquipment(planned, exercise), planned.weightCount),
      value: formatWeight(planned.weight),
    });
  }
  for (const added of planned.addedWeights) {
    stats.push({
      label: "Plus",
      sub: weightNote(added.equipment, added.count),
      value: formatWeight(added.weight),
    });
  }
  const total = formatTotal(plannedLoads(planned, exercise));
  if (total !== "") {
    stats.push({ label: "Total", sub: "all the weights", value: total });
  }
  if (planned.band !== "") {
    stats.push({
      label: "Band",
      sub: band === undefined ? "" : formatResistance(band.band),
      value: planned.band,
    });
  }
  if (planned.tempo !== "") {
    stats.push({ label: "Tempo", sub: "", value: planned.tempo });
  }
  const setSet = (index: number, change: Partial<DraftSet>) => {
    onChange({
      sets: draft.sets.map((set, position) =>
        position === index ? { ...set, ...change } : set
      ),
    });
  };

  return (
    <>
      <div className="flex flex-col gap-1">
        {planned.group !== "" && (
          <span className="text-xs font-semibold tracking-wide text-violet-700 uppercase">
            {/* A superset or circuit's round is in its overview below. */}
            {planned.group}
          </span>
        )}
        <h1 className="text-[1.75rem] leading-tight font-semibold text-balance">
          {planned.exerciseName}
        </h1>
      </div>

      {block !== undefined && (
        <RoundOverview
          kind={
            block.group.kind === ExerciseGroupKind.CIRCUIT
              ? "circuit"
              : "superset"
          }
          items={roundExercises}
          current={step - block.first}
          round={round}
          rounds={block.group.rounds ?? 1}
          after={after}
        />
      )}

      {exercise !== undefined && exercise.animations.length > 0 && (
        <AnimationPlayer animations={exercise.animations} />
      )}

      <dl className="grid grid-cols-2 gap-2">
        {stats.map((stat) => (
          <div
            key={stat.label}
            className="flex flex-col gap-0.5 rounded-lg border border-gray-200 bg-white p-3"
          >
            <dt className="text-xs text-gray-500">{stat.label}</dt>
            <dd className="text-[1.375rem] font-semibold tabular-nums">
              {stat.value}
            </dd>
            {stat.sub !== "" && (
              <dd className="text-xs text-gray-600">{stat.sub}</dd>
            )}
          </div>
        ))}
      </dl>
      {equipment.length > 0 && (
        <p className="-mt-2 text-sm text-pretty text-gray-600">
          <span className="font-medium text-gray-800">Equipment:</span>{" "}
          {[
            equipment.map(equipmentLabel).join(", "),
            exercise?.equipmentNotes ?? "",
          ]
            .filter((part) => part !== "")
            .join(" · ")}
        </p>
      )}

      <Card title="How to do it">
        <div className="flex flex-col gap-3">
          {exercise !== undefined && exercise.instructions.length > 0 && (
            <ol className="flex list-decimal flex-col gap-2 pl-5 text-sm leading-relaxed text-gray-700">
              {exercise.instructions.map((instruction) => (
                <li key={instruction}>{instruction}</li>
              ))}
            </ol>
          )}
          <section className="flex flex-col gap-1.5">
            <h3 className="text-xs font-semibold tracking-wide text-gray-500 uppercase">
              How it should feel
            </h3>
            <div className="flex flex-col gap-2.5 text-sm leading-relaxed text-gray-700">
              {planned.targetEffort > 0 && (
                <div className="flex items-center gap-2.5">
                  <div
                    className="grid grow grid-cols-10 gap-0.5"
                    aria-hidden="true"
                  >
                    {EFFORT_SCALE.map((level) => (
                      <span
                        key={level}
                        className={`h-2 rounded-sm ${level <= planned.targetEffort ? "bg-ember" : "bg-gray-200"}`}
                      />
                    ))}
                  </div>
                  <span className="text-sm font-semibold whitespace-nowrap text-gray-900">
                    Effort {planned.targetEffort} of 10
                  </span>
                </div>
              )}
              {exercise !== undefined && exercise.feel !== "" && (
                <p className="whitespace-pre-line">{exercise.feel}</p>
              )}
              {planned.notes !== "" && (
                <p className="whitespace-pre-line">{planned.notes}</p>
              )}
              {planned.targetEffort === 0 &&
                (exercise?.feel ?? "") === "" &&
                planned.notes === "" && (
                  <p className="text-gray-500">
                    No notes on how it should feel.
                  </p>
                )}
            </div>
          </section>
        </div>
      </Card>

      <section className="flex flex-col gap-2">
        <h2 className="text-[0.9375rem] font-semibold">
          {block === undefined ? "Sets" : "Rounds"}
        </h2>
        <CurrentSet
          sets={draft.sets}
          inRounds={block !== undefined}
          easy={easy}
          /*
           * Straight sets rest between sets. A superset or circuit rests
           * before the next exercise, or after the round's last one, but not
           * after the last round.
           */
          restSeconds={
            block === undefined
              ? planned.restSeconds
              : roundsRest(planned, block, lastOfBlock, round)
          }
          hint={allDone ? "" : tapHint(planned, block, lastOfBlock, round)}
          onSet={setSet}
          advance={block === undefined ? undefined : advance}
        />
        <div className="flex justify-end">
          <button
            type="button"
            className="shrink-0 text-sm font-medium text-brand-600"
            onClick={() => {
              setAdjusting((open) => !open);
            }}
          >
            {adjusting ? "Done adjusting" : "Adjust sets"}
          </button>
        </div>
        {adjusting && (
          <AdjustSets
            bands={banded ? bands : undefined}
            sets={draft.sets}
            byTime={planned.holdSeconds > 0}
            eachSide={eachSide}
            onChange={setSet}
            onAddWeight={(kind) => {
              onChange({
                sets: draft.sets.map((set) => withAddedWeight(set, kind)),
              });
            }}
          />
        )}
      </section>

      {(allDone || started(draft)) && (
        <Debrief
          draft={draft}
          easy={easy}
          inRounds={block !== undefined}
          onChange={onChange}
        />
      )}

      {exercise !== undefined &&
        muscles.primary.length + muscles.secondary.length > 0 && (
          <Card title="Muscles">
            <div className="flex flex-col gap-3">
              <BodyMap muscles={muscles} />
              <MuscleChips muscles={muscles} />
            </div>
          </Card>
        )}
    </>
  );
};

interface AdjustSetsProps {
  // The bands the user has, undefined for an exercise without one.
  bands: OwnedBand[] | undefined;
  sets: DraftSet[];
  // Whether the sets are held for a time rather than done for reps.
  byTime: boolean;
  // Whether the exercise is done on each side, which can each differ.
  eachSide: boolean;
  onChange: (index: number, change: Partial<DraftSet>) => void;
  // Adds a kind of weight to every set, to fill in.
  onAddWeight: (equipment: Equipment) => void;
}

/**
 * WithAddedWeight returns a set with a kind of weight on top of its others,
 * 0 until it's filled in. Ankle weights are usually worn on both legs.
 */
const withAddedWeight = (set: DraftSet, equipment: Equipment): DraftSet => {
  const added = set.addedWeights ?? [];
  if (added.some((weight) => weight.equipment === equipment)) {
    return set;
  }
  return {
    ...set,
    addedWeights: [
      ...added,
      {
        count: equipment === Equipment.ANKLE_WEIGHTS ? 2 : 1,
        equipment,
        unit: set.weight.unit,
        value: 0,
      },
    ],
  };
};

interface WeightFieldProps {
  label: string;
  weight: DraftWeight;
  onChange: (weight: DraftWeight) => void;
}

// WeightField edits a weight and its unit.
const WeightField: React.FC<WeightFieldProps> = ({
  label,
  weight,
  onChange,
}) => {
  const unit = weight.unit === WeightUnit.POUNDS ? "lb" : "kg";
  return (
    <label className={labelClass}>
      {label} ({unit})
      <span className="mt-1 flex gap-1">
        <NumberInput
          value={weight.value}
          decimal
          onChange={(value) => {
            onChange({ ...weight, value });
          }}
        />
        <button
          type="button"
          aria-label="Switch between kilograms and pounds"
          title="kg or lb"
          className="shrink-0 rounded-md px-2 text-sm font-medium text-gray-700 ring-1 ring-gray-300 ring-inset"
          onClick={() => {
            onChange({
              ...weight,
              unit:
                weight.unit === WeightUnit.POUNDS
                  ? WeightUnit.KILOGRAMS
                  : WeightUnit.POUNDS,
            });
          }}
        >
          {unit}
        </button>
      </span>
    </label>
  );
};

// MAX_ADDED_WEIGHTS is how many weights the server takes on top of the main.
const MAX_ADDED_WEIGHTS = 3;

/**
 * SideValues returns a set's reps or time on the left and right side: the
 * left side's are the right side's unless they differ.
 */
const sideValues = (set: DraftSet, byTime: boolean): [number, number] => {
  const right = byTime ? set.holdSeconds : set.reps;
  const left = (byTime ? set.leftHoldSeconds : set.leftReps) ?? 0;
  return [left > 0 ? left : right, right];
};

/**
 * SideChange returns the change to a set when one side's reps or time is
 * set to a value. The right side's are the set's reps or time, and the
 * left side's are kept only where they differ from them, so changing one
 * side leaves the other as it was.
 */
const sideChange = (
  set: DraftSet,
  side: "left" | "right",
  value: number,
  byTime: boolean
): Partial<DraftSet> => {
  const [left, right] = sideValues(set, byTime);
  const [newLeft, newRight] = side === "left" ? [value, right] : [left, value];
  const leftValue = newLeft === newRight ? 0 : newLeft;
  return byTime
    ? { holdSeconds: newRight, leftHoldSeconds: leftValue }
    : { leftReps: leftValue, reps: newRight };
};

/**
 * AdjustSets edits the reps or time, weight and band of each set, for sets that
 * didn't go as planned, on each side for an exercise done on each side.
 */
const AdjustSets: React.FC<AdjustSetsProps> = ({
  bands,
  sets,
  byTime,
  eachSide,
  onChange,
  onAddWeight,
}) => {
  // The kinds of weight no set has yet.
  const used = new Set(
    sets.flatMap((set) => [
      set.weight.value > 0 ? set.weight.equipment : undefined,
      ...(set.addedWeights ?? []).map((added) => added.equipment),
    ])
  );
  const full = sets.some(
    (set) => (set.addedWeights ?? []).length >= MAX_ADDED_WEIGHTS
  );
  return (
    <div className="flex flex-col gap-2 rounded-lg border border-gray-200 bg-white p-3">
      {sets.map((set, index) => (
        <div
          // Sets keep their order.
          // oxlint-disable-next-line no-array-index-key
          key={index}
          className={`grid items-end gap-2 ${eachSide ? "grid-cols-[3.5rem_1fr_1fr_1fr]" : "grid-cols-[3.5rem_1fr_1fr]"}`}
        >
          <span className="pb-2 text-sm font-medium">Set {index + 1}</span>
          {eachSide ? (
            (["left", "right"] as const).map((side) => {
              const [left, right] = sideValues(set, byTime);
              return (
                <label key={side} className={labelClass}>
                  {side === "left" ? "Left" : "Right"} ({byTime ? "s" : "reps"})
                  <span className="mt-1 flex">
                    <NumberInput
                      value={side === "left" ? left : right}
                      onChange={(value) => {
                        onChange(index, sideChange(set, side, value, byTime));
                      }}
                    />
                  </span>
                </label>
              );
            })
          ) : (
            <label className={labelClass}>
              {byTime ? "Seconds" : "Reps"}
              <span className="mt-1 flex">
                <NumberInput
                  value={byTime ? set.holdSeconds : set.reps}
                  onChange={(value) => {
                    onChange(
                      index,
                      byTime ? { holdSeconds: value } : { reps: value }
                    );
                  }}
                />
              </span>
            </label>
          )}
          <WeightField
            label="Weight"
            weight={set.weight}
            onChange={(weight) => {
              onChange(index, { weight });
            }}
          />
          {set.addedWeights?.map((added, at) => {
            const count = added.count ?? 1;
            const name = weightName(added.equipment ?? Equipment.UNSPECIFIED);
            const change = (weight: DraftWeight) => {
              onChange(index, {
                addedWeights: (set.addedWeights ?? []).map((other, position) =>
                  position === at ? weight : other
                ),
              });
            };
            return (
              <div
                key={added.equipment}
                className="col-span-full grid grid-cols-[1fr_auto] items-end gap-1 pl-16"
              >
                <WeightField
                  label={
                    count > 1 ? `Plus ${count} ${name}s, each` : `Plus ${name}`
                  }
                  weight={added}
                  onChange={change}
                />
                <button
                  type="button"
                  aria-label={`Use ${count > 1 ? "one" : "two"} ${name}${count > 1 ? "" : "s"}`}
                  title="One or two"
                  className="h-9.5 rounded-md px-2 text-sm font-medium text-gray-700 ring-1 ring-gray-300 ring-inset"
                  onClick={() => {
                    change({ ...added, count: count > 1 ? 1 : 2 });
                  }}
                >
                  × {count}
                </button>
              </div>
            );
          })}
          {bands !== undefined && (
            <label className={`${labelClass} col-span-full pl-16`}>
              Band
              <select
                aria-label={`Band of set ${index + 1}`}
                className={`${inputClass} mt-1 text-base`}
                value={findBand(bands, set.band ?? "")?.band.name ?? set.band}
                onChange={(event) => {
                  onChange(index, { band: event.target.value });
                }}
              >
                <option value="">None</option>
                {/* A band the user no longer lists can still be the set's. */}
                {(set.band ?? "") !== "" &&
                  findBand(bands, set.band ?? "") === undefined && (
                    <option value={set.band}>{set.band}</option>
                  )}
                {bands.map(({ band }) => (
                  <option key={band.name} value={band.name}>
                    {[band.name, formatResistance(band)]
                      .filter((part) => part !== "")
                      .join(" · ")}
                  </option>
                ))}
              </select>
            </label>
          )}
        </div>
      ))}
      {!full && (
        <select
          aria-label="Add a weight to the sets"
          className={`${inputClass} text-base`}
          value=""
          onChange={(event) => {
            const kind = EQUIPMENT_LABELS.find(
              ({ equipment }) => String(equipment) === event.target.value
            );
            if (kind !== undefined) {
              onAddWeight(kind.equipment);
            }
          }}
        >
          <option value="">Add another weight…</option>
          {EQUIPMENT_LABELS.filter(
            ({ equipment, weighted }) => weighted && !used.has(equipment)
          ).map(({ equipment, label }) => (
            <option key={equipment} value={equipment}>
              {label}
            </option>
          ))}
        </select>
      )}
    </div>
  );
};

interface NumberInputProps {
  value: number;
  decimal?: boolean;
  onChange: (value: number) => void;
}

/**
 * NumberInput edits a non-negative number, keeping what's typed until it's a
 * number.
 */
const NumberInput: React.FC<NumberInputProps> = ({
  value,
  decimal = false,
  onChange,
}) => {
  const [text, setText] = useState(String(value));
  return (
    <input
      className={`${inputClass} text-base tabular-nums`}
      inputMode={decimal ? "decimal" : "numeric"}
      value={text}
      onChange={(event) => {
        setText(event.target.value);
        const parsed = Number(event.target.value.replace(",", "."));
        if (
          event.target.value.trim() !== "" &&
          Number.isFinite(parsed) &&
          parsed >= 0
        ) {
          onChange(decimal ? parsed : Math.round(parsed));
        }
      }}
    />
  );
};

interface ChipsProps<Value> {
  options: { value: Value; label: string }[];
  value: Value;
  // The value of no choice, chosen by tapping the chosen chip again.
  none: Value;
  onChange: (value: Value) => void;
  // Tailwind classes laying the chips out, e.g. "grid grid-cols-3".
  layout: string;
}

// Chips picks one of a few options, or none.
const Chips = <Value,>({
  options,
  value,
  none,
  onChange,
  layout,
}: ChipsProps<Value>) => (
  <div className={`gap-1.5 ${layout}`}>
    {options.map((option) => {
      const selected = option.value === value;
      return (
        <button
          key={option.label}
          type="button"
          aria-pressed={selected}
          className={`min-h-11 rounded-full px-3.5 text-sm font-medium whitespace-nowrap ${
            selected
              ? "bg-ink text-white"
              : "bg-white text-gray-800 ring-1 ring-gray-300 ring-inset"
          }`}
          onClick={() => {
            onChange(selected ? none : option.value);
          }}
        >
          {option.label}
        </button>
      );
    })}
  </div>
);

interface SetRatingProps {
  set: DraftSet;
  // Whether the exercise is a warm-up or cool-down, rated by stiffness.
  easy: boolean;
  onRate: (change: Partial<DraftSet>) => void;
}

/**
 * SetRating asks how a set felt: how hard it was, or for a warm-up or
 * cool-down, how stiff the body felt.
 */
const SetRating: React.FC<SetRatingProps> = ({ set, easy, onRate }) =>
  easy ? (
    <Chips
      layout="grid grid-cols-2"
      options={STIFFNESSES.map((entry) => ({
        label: entry.style.label,
        value: entry.stiffness,
      }))}
      value={set.stiffness ?? Stiffness.UNSPECIFIED}
      none={Stiffness.UNSPECIFIED}
      onChange={(stiffness) => {
        onRate({ stiffness });
      }}
    />
  ) : (
    <Chips
      layout="grid grid-cols-3"
      options={EXERCISE_EFFORTS.map((entry) => ({
        label: entry.style.label,
        value: entry.effort,
      }))}
      value={set.effort ?? ExerciseEffort.UNSPECIFIED}
      none={ExerciseEffort.UNSPECIFIED}
      onChange={(effort) => {
        onRate({ effort });
      }}
    />
  );

interface DebriefProps {
  draft: DraftExercise;
  // Whether the exercise is a warm-up or cool-down, rated by stiffness.
  easy: boolean;
  // Whether the exercise is in a superset or circuit, whose sets are rounds.
  inRounds: boolean;
  onChange: (change: Partial<DraftExercise>) => void;
}

/**
 * Debrief asks how each set done of an exercise felt, as sets can feel
 * different, the first too easy and the last too hard: how hard it was,
 * or for a warm-up or cool-down, how stiff the body felt. Then how the
 * reps were overall, and a note.
 */
const Debrief: React.FC<DebriefProps> = ({
  draft,
  easy,
  inRounds,
  onChange,
}) => {
  const rate = (index: number, change: Partial<DraftSet>) => {
    onChange({
      sets: draft.sets.map((set, position) =>
        position === index ? { ...set, ...change } : set
      ),
    });
  };
  const done = draft.sets
    .map((set, index) => ({ index, set }))
    .filter(({ set }) => set.done);
  return (
    <section className="flex flex-col gap-3.5 rounded-lg border-2 border-ink bg-white p-4">
      <h2 className="text-base font-semibold">
        {easy ? "How did it feel?" : "How was it?"}
      </h2>
      {done.map(({ index, set }) => (
        <div key={index} className="flex flex-col gap-1.5">
          {!(easy && done.length === 1) && (
            <span className="text-sm text-gray-600">
              {done.length === 1
                ? "Effort"
                : `${inRounds ? "Round" : "Set"} ${index + 1}`}
            </span>
          )}
          <SetRating
            set={set}
            easy={easy}
            onRate={(change) => {
              rate(index, change);
            }}
          />
        </div>
      ))}
      {!easy && (
        <div className="flex flex-col gap-1.5">
          <span className="text-sm text-gray-600">Reps</span>
          <Chips
            layout="grid grid-cols-3"
            options={EXERCISE_VOLUMES.map((entry) => ({
              label: entry.style.label
                .replace(" reps", "")
                .replace("Reps about", "About"),
              value: entry.volume,
            }))}
            value={draft.volume}
            none={ExerciseVolume.UNSPECIFIED}
            onChange={(volume) => {
              onChange({ volume });
            }}
          />
        </div>
      )}
      <label className="flex flex-col gap-1.5 text-sm text-gray-600">
        {easy ? "Anything tight or sore?" : "A note, if anything stood out"}
        <input
          className={`${inputClass} text-base`}
          value={draft.notes}
          placeholder={
            easy
              ? "E.g. tight left hip, eased after a minute"
              : "E.g. left knee felt the last set"
          }
          onChange={(event) => {
            onChange({ notes: event.target.value });
          }}
        />
      </label>
    </section>
  );
};

interface FinishStepProps {
  planned: PlannedExercise[];
  library: Map<string, Exercise>;
  draft: Draft;
  onChange: (change: Partial<Draft>) => void;
  onStep: (step: number) => void;
}

// FinishStep is the debrief of the whole workout, before saving it.
const FinishStep: React.FC<FinishStepProps> = ({
  planned,
  library,
  draft,
  onChange,
  onStep,
}) => {
  const done = draft.exercises.filter(started).length;
  return (
    <>
      <div className="flex flex-col items-center gap-2 pt-3 text-center">
        <span className="flex size-14 items-center justify-center rounded-full bg-violet-100 text-violet-700">
          <CheckIcon className="size-8" />
        </span>
        <h1 className="text-2xl font-semibold">Workout done</h1>
        <p className="text-sm text-gray-600">
          {done} of {planned.length} exercises
        </p>
      </div>
      <Card title="How hard was the session?">
        <Chips
          layout="flex flex-wrap"
          options={SESSION_EFFORTS.map((entry) => ({
            label: entry.label,
            value: entry.effort,
          }))}
          value={draft.effort}
          none={SessionEffort.UNSPECIFIED}
          onChange={(effort) => {
            onChange({ effort });
          }}
        />
      </Card>
      <Card title="Exercises">
        <ul className="-m-4 divide-y divide-gray-100">
          {planned.map((item, index) => {
            const exercise = draft.exercises[index];
            const styles =
              exercise === undefined
                ? []
                : [
                    ...setFeedbackStyles(
                      exercise.sets.filter((set) => set.done)
                    ),
                    ...feedbackStyles(
                      exercise.effort,
                      exercise.volume,
                      exercise.stiffness
                    ),
                  ];
            const sets = exercise?.sets.filter((set) => set.done).length ?? 0;
            return (
              // Exercises keep their order during the workout.
              // oxlint-disable-next-line no-array-index-key
              <li key={index}>
                <button
                  type="button"
                  className="flex min-h-11 w-full flex-col items-start gap-1.5 px-4 py-2.5 text-left hover:bg-gray-50"
                  onClick={() => {
                    onStep(index);
                  }}
                >
                  <span className="flex w-full items-baseline justify-between gap-3">
                    <span className="text-sm font-medium">
                      {item.exerciseName}
                    </span>
                    <span className="shrink-0 text-xs text-gray-600 tabular-nums">
                      {sets} of {item.sets} sets
                    </span>
                  </span>
                  <span className="flex flex-wrap gap-1">
                    {styles.length === 0 ? (
                      <Badge>Not rated</Badge>
                    ) : (
                      styles.map((style) => (
                        <Badge key={style.label} className={style.badgeClass}>
                          {style.label}
                        </Badge>
                      ))
                    )}
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
        {(draft.unplanned ?? []).length > 0 && (
          <p className="mt-4 text-sm text-gray-600">
            Also logged, though no longer in the plan:{" "}
            {(draft.unplanned ?? [])
              .map(
                (exercise) =>
                  `${library.get(exercise.exerciseId)?.name ?? "an exercise"} (${exercise.sets.filter((set) => set.done).length} sets)`
              )
              .join(", ")}
            .
          </p>
        )}
      </Card>
      <label className="flex flex-col gap-1.5 text-base font-semibold">
        Notes
        <textarea
          rows={3}
          className={`${inputClass} text-base font-normal`}
          value={draft.notes}
          placeholder="How did the session go? Anything that hurt?"
          onChange={(event) => {
            onChange({ notes: event.target.value });
          }}
        />
      </label>
      <p className="text-center text-sm text-gray-600">
        Saving completes the workout, and the next planning session can adjust
        the weights, bands and reps from it.
      </p>
    </>
  );
};

export default StrengthSessionPage;
