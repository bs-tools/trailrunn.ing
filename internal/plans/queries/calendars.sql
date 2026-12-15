-- name: InsertImportedCalendar :one
insert into imported_calendars (user_id, name, url)
values ($1, $2, $3)
returning *;

-- name: ListImportedCalendars :many
-- Lists the user's imported calendars, with how many events each has.
select c.*, (select count(*) from calendar_events e where e.calendar_id = c.id)::int as event_count
from imported_calendars c
where c.user_id = $1
order by c.create_time, c.id;

-- name: GetImportedCalendar :one
select * from imported_calendars
where id = $1 and user_id = $2;

-- name: ListAllImportedCalendars :many
-- Lists every user's imported calendars, for the scheduled fetch.
select * from imported_calendars
order by user_id, create_time;

-- name: CountImportedCalendars :one
select count(*)::int from imported_calendars
where user_id = $1;

-- name: DeleteImportedCalendar :execrows
delete from imported_calendars
where id = $1 and user_id = $2;

-- name: FinishCalendarFetch :exec
update imported_calendars set
  fetch_time = $3,
  fetch_error = $4,
  update_time = current_timestamp
where id = $1 and user_id = $2;

-- name: DeleteCalendarEvents :exec
delete from calendar_events
where calendar_id = $1;

-- name: InsertCalendarEvents :exec
insert into calendar_events (calendar_id, user_id, summary, location, start_time, end_time, all_day)
select sqlc.arg(calendar_id), sqlc.arg(user_id), unnest(sqlc.arg(summaries)::text[]), unnest(sqlc.arg(locations)::text[]),
  unnest(sqlc.arg(start_times)::timestamptz[]), unnest(sqlc.arg(end_times)::timestamptz[]), unnest(sqlc.arg(all_days)::boolean[]);

-- name: ListCalendarEvents :many
-- Lists the user's events overlapping [start_time, end_time), by start,
-- with the name of their calendar.
select e.*, c.name as calendar_name
from calendar_events e
join imported_calendars c on c.id = e.calendar_id
where e.user_id = sqlc.arg(user_id) and e.start_time < sqlc.arg(end_time) and e.end_time > sqlc.arg(start_time)
order by e.start_time, e.end_time, e.id;

-- name: GetUserTimeZone :one
-- Returns the time zone the user lives in, as GetCalendarFeedUser does:
-- the one they set, or that of their latest activity with a GPS track, or
-- of their latest activity. Empty if none is known.
select coalesce(nullif(u.time_zone, ''), (
  select a.timezone from strava_activities a
  where a.user_id = u.id and a.timezone <> '' and a.min_lat is not null
  order by a.start_time desc
  limit 1
), (
  select a.timezone from strava_activities a
  where a.user_id = u.id and a.timezone <> ''
  order by a.start_time desc
  limit 1
), '')::text as timezone
from users u
where u.id = $1;
