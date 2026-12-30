import { WeightUnit } from "gen/plans/v1/equipment_pb";
import type { PlannedExercise, StrengthWorkout } from "gen/plans/v1/plans_pb";
import {
  ExerciseEffort,
  ExerciseVolume,
  SessionEffort,
  Stiffness,
} from "gen/plans/v1/plans_pb";

// DraftWeight is a weight in its unit; a value of 0 is bodyweight.
export interface DraftWeight {
  value: number;
  unit: WeightUnit;
}

// DraftSet is a set of the workout being done.
export interface DraftSet {
  done: boolean;
  /*
   * How hard the set felt, or for a warm-up or cool-down, how stiff. Kept
   * drafts from before sets were rated have neither.
   */
  effort?: ExerciseEffort;
  stiffness?: Stiffness;
  reps: number;
  holdSeconds: number;
  /*
   * For an exercise on each side, the left side's reps or hold when they
   * differ from the right side's, which reps and holdSeconds are then; 0
   * for the same. Kept drafts from before sides could differ have neither.
   */
  leftReps?: number;
  leftHoldSeconds?: number;
  weight: DraftWeight;
  /*
   * The name of the band used, empty for none. Kept drafts from before
   * bands have none.
   */
  band?: string;
}

/**
 * DraftPlan is what an exercise's sets were made from: the planned sets,
 * reps, holds, weight and band, to tell the sets the user edited from those they
 * didn't when the plan changes.
 */
export interface DraftPlan {
  sets: number;
  reps: number;
  holdSeconds: number;
  leftReps: number;
  leftHoldSeconds: number;
  weight: DraftWeight;
  // Kept drafts from before bands have none.
  band?: string;
}

// DraftExercise is what the user did of a planned exercise so far.
export interface DraftExercise {
  exerciseId: string;
  /*
   * The plan the sets were made from. Kept drafts from before plans were
   * kept have none.
   */
  planned?: DraftPlan;
  sets: DraftSet[];
  effort: ExerciseEffort;
  volume: ExerciseVolume;
  // How stiff a warm-up or cool-down exercise felt.
  stiffness: Stiffness;
  notes: string;
}

/**
 * Draft is the log of the workout being done, kept in the browser until it's
 * saved, so reloading the page or the phone locking doesn't lose it.
 */
export interface Draft {
  // What the user did of each planned exercise, in the plan's order.
  exercises: DraftExercise[];
  /*
   * Exercises the user started that are no longer in the plan, kept so
   * they're still logged. Kept drafts from before have none.
   */
  unplanned?: DraftExercise[];
  effort: SessionEffort;
  notes: string;
}

// DraftPlanOf returns the plan of a planned exercise.
export const draftPlanOf = (planned: PlannedExercise): DraftPlan => ({
  band: planned.band,
  holdSeconds: planned.holdSeconds,
  leftHoldSeconds: planned.leftHoldSeconds,
  leftReps: planned.leftReps,
  reps: planned.reps,
  sets: planned.sets,
  weight: {
    unit: planned.weight?.unit ?? WeightUnit.KILOGRAMS,
    value: planned.weight?.value ?? 0,
  },
});

// PlannedSet returns a set of a plan, not done yet.
const plannedSet = (plan: DraftPlan): DraftSet => ({
  band: plan.band ?? "",
  done: false,
  effort: ExerciseEffort.UNSPECIFIED,
  holdSeconds: plan.holdSeconds,
  leftHoldSeconds: plan.leftHoldSeconds,
  leftReps: plan.leftReps,
  reps: plan.reps,
  stiffness: Stiffness.UNSPECIFIED,
  weight: { ...plan.weight },
});

// PlannedSets returns the sets of a planned exercise, none done yet.
export const plannedSets = (planned: PlannedExercise): DraftSet[] => {
  const plan = draftPlanOf(planned);
  return Array.from({ length: plan.sets }, () => plannedSet(plan));
};

// SameWeight reports whether two weights are the same, bodyweight in any unit.
const sameWeight = (one: DraftWeight, other: DraftWeight): boolean =>
  one.value === other.value && (one.value === 0 || one.unit === other.unit);

// SameValues reports whether a set has the values of a plan.
const sameValues = (set: DraftSet, plan: DraftPlan): boolean =>
  set.reps === plan.reps &&
  set.holdSeconds === plan.holdSeconds &&
  (set.leftReps ?? 0) === plan.leftReps &&
  (set.leftHoldSeconds ?? 0) === plan.leftHoldSeconds &&
  (set.band ?? "") === (plan.band ?? "") &&
  sameWeight(set.weight, plan.weight);

// SameSet reports whether two sets are the same, to tell what a merge changed.
const sameSet = (one: DraftSet, other: DraftSet): boolean =>
  one.done === other.done &&
  one.reps === other.reps &&
  one.holdSeconds === other.holdSeconds &&
  (one.leftReps ?? 0) === (other.leftReps ?? 0) &&
  (one.leftHoldSeconds ?? 0) === (other.leftHoldSeconds ?? 0) &&
  (one.band ?? "") === (other.band ?? "") &&
  sameWeight(one.weight, other.weight);

// Started reports whether any set of an exercise is done, or it's rated.
export const started = (exercise: DraftExercise): boolean =>
  exercise.sets.some((set) => set.done) ||
  exercise.effort !== ExerciseEffort.UNSPECIFIED ||
  exercise.volume !== ExerciseVolume.UNSPECIFIED ||
  (exercise.stiffness ?? Stiffness.UNSPECIFIED) !== Stiffness.UNSPECIFIED ||
  exercise.notes.trim() !== "";

// FreshExercise returns an exercise of the plan, nothing done yet.
const freshExercise = (planned: PlannedExercise): DraftExercise => ({
  effort: ExerciseEffort.UNSPECIFIED,
  exerciseId: planned.exerciseId,
  notes: "",
  planned: draftPlanOf(planned),
  sets: plannedSets(planned),
  stiffness: Stiffness.UNSPECIFIED,
  volume: ExerciseVolume.UNSPECIFIED,
});

/**
 * MergeSets returns the sets of an exercise under a new plan: done sets and
 * sets the user edited keep their values, and the rest take the plan's.
 * Sets the plan no longer has are dropped unless done.
 */
const mergeSets = (
  sets: DraftSet[],
  old: DraftPlan | undefined,
  plan: DraftPlan
): DraftSet[] => {
  const merged: DraftSet[] = [];
  for (let index = 0; index < Math.max(sets.length, plan.sets); index++) {
    const set = sets[index];
    /*
     * A set that isn't done was edited if it differs from the plan it was
     * made from. Without that plan, as in drafts kept from before, it's
     * taken as not edited.
     */
    const kept =
      set !== undefined &&
      (set.done || (old !== undefined && !sameValues(set, old)));
    if (kept) {
      merged.push(set);
    } else if (index < plan.sets) {
      merged.push({
        ...plannedSet(plan),
        effort: set?.effort ?? ExerciseEffort.UNSPECIFIED,
        stiffness: set?.stiffness ?? Stiffness.UNSPECIFIED,
      });
    }
  }
  return merged;
};

// MergeResult is a draft merged with the current plan.
export interface MergeResult {
  draft: Draft;
  // The indexes of the planned exercises whose sets the merge changed.
  changed: number[];
}

/**
 * MergeDraft merges a draft with the current plan, keeping what the user
 * did and taking everything else from the plan. A planned exercise matches
 * the nth time it's in the draft by the nth time it's planned, as the
 * server matches logs. Ratings and notes are kept, and exercises the user
 * started that are no longer planned are kept as unplanned, so they're
 * still logged.
 */
export const mergeDraft = (
  draft: Draft,
  strength: StrengthWorkout
): MergeResult => {
  const previous = [...draft.exercises, ...(draft.unplanned ?? [])];
  const used = new Set<number>();
  const changed: number[] = [];
  const exercises = strength.exercises.map((planned, position) => {
    const index = previous.findIndex(
      (exercise, at) =>
        !used.has(at) && exercise.exerciseId === planned.exerciseId
    );
    const exercise = index === -1 ? undefined : previous[index];
    if (exercise === undefined) {
      return freshExercise(planned);
    }
    used.add(index);
    const plan = draftPlanOf(planned);
    const sets = mergeSets(exercise.sets, exercise.planned, plan);
    if (
      sets.length !== exercise.sets.length ||
      sets.some((set, at) => {
        const before = exercise.sets[at];
        return before === undefined || !sameSet(set, before);
      })
    ) {
      changed.push(position);
    }
    return { ...exercise, planned: plan, sets };
  });
  const unplanned = previous.filter(
    (exercise, index) => !used.has(index) && started(exercise)
  );
  return {
    changed,
    draft: {
      effort: draft.effort,
      exercises,
      notes: draft.notes,
      ...(unplanned.length > 0 ? { unplanned } : {}),
    },
  };
};

/**
 * DraftFromLog returns the draft of a workout's log, if it has one, with
 * the sets not yet done still to do, or else of its planned sets.
 */
export const draftFromLog = (strength: StrengthWorkout): Draft => {
  const { log } = strength;
  // The nth time an exercise is logged matches the nth time it's planned.
  const used = new Set<number>();
  const exercises = strength.exercises.map((item) => {
    const index =
      log?.exercises.findIndex(
        (entry, position) =>
          !used.has(position) && entry.exerciseId === item.exerciseId
      ) ?? -1;
    const logged = index === -1 ? undefined : log?.exercises[index];
    if (logged === undefined) {
      return freshExercise(item);
    }
    used.add(index);
    const sets: DraftSet[] = logged.sets.map((set) => ({
      band: set.band,
      done: true,
      effort: set.effort,
      holdSeconds: set.holdSeconds,
      leftHoldSeconds: set.leftHoldSeconds,
      leftReps: set.leftReps,
      reps: set.reps,
      stiffness: set.stiffness,
      weight: {
        unit: set.weight?.unit ?? WeightUnit.KILOGRAMS,
        value: set.weight?.value ?? 0,
      },
    }));
    // Sets that weren't done are still there to do.
    sets.push(...plannedSets(item).slice(sets.length));
    return {
      effort: logged.effort,
      exerciseId: item.exerciseId,
      notes: logged.notes,
      planned: draftPlanOf(item),
      sets,
      stiffness: logged.stiffness,
      volume: logged.volume,
    };
  });
  return {
    effort: log?.effort ?? SessionEffort.UNSPECIFIED,
    exercises,
    notes: log?.notes ?? "",
  };
};

// IsDraft checks that a draft read back from the browser has its shape.
export const isDraft = (value: unknown): value is Draft =>
  typeof value === "object" &&
  value !== null &&
  "exercises" in value &&
  Array.isArray(value.exercises) &&
  value.exercises.every(
    (exercise: unknown) =>
      typeof exercise === "object" &&
      exercise !== null &&
      "exerciseId" in exercise &&
      "sets" in exercise &&
      Array.isArray(exercise.sets)
  );

/**
 * InitialDraft returns the draft to start from: the one kept in the browser,
 * merged with the current plan, else the workout's log, if it has one, or
 * else the planned sets.
 */
export const initialDraft = (
  stored: string | null,
  strength: StrengthWorkout
): MergeResult => {
  if (stored !== null && stored !== "") {
    try {
      const draft: unknown = JSON.parse(stored);
      if (isDraft(draft)) {
        return mergeDraft(draft, strength);
      }
    } catch {
      // A draft that doesn't parse is ignored.
    }
  }
  return { changed: [], draft: draftFromLog(strength) };
};
