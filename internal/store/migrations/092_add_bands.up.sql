-- The resistance band an exercise is planned and done with, by the name the
-- user gave it in their home equipment, so they progress through their bands
-- as they do through weights. A name rather than a reference, like a weight,
-- so the history stays as it was when their equipment changes. Empty if
-- none.
alter table workout_exercises add column band text not null default '';
alter table strength_log_sets add column band text not null default '';
-- Null if the exercise wasn't planned, like the rest of what was planned,
-- and in logs from before.
alter table strength_log_exercises add column planned_band text;
