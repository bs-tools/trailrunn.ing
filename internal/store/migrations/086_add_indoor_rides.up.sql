-- Indoor cycling on a smart trainer, as cross-training guided by an app
-- like Zwift, with its structure: steps at powers relative to the rider's
-- FTP, as JSON, a list of blocks, each with its steps and how often
-- they're repeated. Null for rides without structure, which are an easy
-- zone 2 ride, and other workouts.
alter table workouts drop constraint workouts_cross_training_sport_check;
alter table workouts add constraint workouts_cross_training_sport_check
  check (cross_training_sport in ('', 'ski_touring', 'indoor_cycling'));
alter table workouts add column ride_blocks jsonb;
