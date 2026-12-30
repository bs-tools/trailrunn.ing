-- Weights used on top of the main one, e.g. ankle weights with a dumbbell in
-- one hand, as a list of the equipment, weight and count of each. Null if
-- none, and in logs from before.
alter table workout_exercises add column added_weights jsonb;
alter table strength_log_exercises add column planned_added_weights jsonb;
alter table strength_log_sets add column added_weights jsonb;

-- How many of the main weight are used at once, e.g. 2 dumbbells, for the
-- total. 0 if not said, as in workouts and logs from before.
alter table workout_exercises add column weight_count integer not null default 0;
alter table strength_log_exercises add column planned_weight_count integer;
alter table strength_log_sets add column weight_count integer not null default 0;

-- What the weight of a logged set was, which can differ from the planned
-- one. Null if not said, and in logs from before.
alter table strength_log_sets add column weight_equipment equipment;
