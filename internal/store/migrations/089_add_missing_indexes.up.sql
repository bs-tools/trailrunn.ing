-- Indexes that were missing, found from the production table statistics
-- and the foreign keys without an index on their columns.
--
-- Every query of a user's workouts finds their plans first, by user, and
-- races are listed by user, but neither table had an index on it: each was
-- read whole every time.
create index training_plans_user_id on training_plans (user_id);
create index races_user_id on races (user_id);

-- Deleting a route, an activity, a workout, a lactate test, a passkey, a
-- report or a user finds the rows that reference it, to set the reference
-- to null or delete them. Without an index on the reference, each delete
-- read the whole referencing table.
create index workouts_route_id on workouts (route_id);
create index races_course_route_id on races (course_route_id);
create index garmin_courses_route_id on garmin_courses (route_id);
create index race_reports_activity_id on race_reports (activity_id);
create index lactate_test_shares_workout_id on lactate_test_shares (workout_id);
create index lactate_test_shares_test_id on lactate_test_shares (test_id);
create index sessions_passkey_id on sessions (passkey_id);
create index api_tokens_user_id on api_tokens (user_id);
create index photo_upload_links_trip_report_id on photo_upload_links (trip_report_id);
create index photo_upload_links_race_report_id on photo_upload_links (race_report_id);
