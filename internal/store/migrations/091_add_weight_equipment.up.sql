-- What a planned exercise's weight is, e.g. dumbbells, as the same exercise
-- can be done with different equipment, or with none. Null if not said, for
-- bodyweight and for workouts planned before.
alter table workout_exercises add column weight_equipment equipment;
-- The same for what was planned of a logged exercise.
alter table strength_log_exercises add column planned_weight_equipment equipment;
