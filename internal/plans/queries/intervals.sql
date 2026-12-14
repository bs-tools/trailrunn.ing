-- name: UpsertIntervalsConnection :one
insert into intervals_connections (
  user_id,
  athlete_id,
  api_key,
  athlete_name,
  zwift_connected,
  zwift_upload_workouts
) values (
  $1, $2, $3, $4, $5, $6
)
on conflict (user_id) do update set
  athlete_id = excluded.athlete_id,
  api_key = excluded.api_key,
  athlete_name = excluded.athlete_name,
  zwift_connected = excluded.zwift_connected,
  zwift_upload_workouts = excluded.zwift_upload_workouts,
  sync_message = '',
  update_time = current_timestamp
returning *;

-- name: GetIntervalsConnection :one
select * from intervals_connections
where user_id = $1;

-- name: ListIntervalsConnections :many
select * from intervals_connections
order by user_id;

-- name: UpdateIntervalsAthlete :exec
update intervals_connections set
  athlete_name = $2,
  zwift_connected = $3,
  zwift_upload_workouts = $4,
  update_time = current_timestamp
where user_id = $1;

-- name: FinishIntervalsSync :exec
update intervals_connections set
  sync_time = $2,
  sync_message = $3,
  update_time = current_timestamp
where user_id = $1;

-- name: DeleteIntervalsConnection :execrows
delete from intervals_connections
where user_id = $1;

-- name: ListIntervalsEvents :many
-- Lists the rides on the user's intervals.icu calendar, with the date of
-- those still in a plan.
select ie.*, w.date as workout_date
from intervals_events ie
left join workouts w on w.id = ie.workout_id
where ie.user_id = $1;

-- name: UpsertIntervalsEvent :exec
-- Records a ride put on the user's intervals.icu calendar, replacing the
-- record of the workout's earlier version: intervals.icu updates events in
-- place, matching them by their uid.
insert into intervals_events (
  user_id,
  workout_id,
  event_id,
  content_hash
) values (
  $1, $2, $3, $4
)
on conflict (workout_id) do update set
  event_id = excluded.event_id,
  content_hash = excluded.content_hash;

-- name: DeleteIntervalsEvent :exec
delete from intervals_events
where id = $1 and user_id = $2;

-- name: DeleteIntervalsEvents :exec
delete from intervals_events
where user_id = $1;
