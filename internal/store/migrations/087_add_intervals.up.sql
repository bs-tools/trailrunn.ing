-- intervals.icu, which puts the indoor rides it's given on the rider's
-- Zwift account. Zwift has no open API, but intervals.icu is one of its
-- training partners: it sends the workouts on its calendar for the coming
-- week to Zwift, including on iPads and Apple TVs, where workout files
-- can't be added by hand.

create table intervals_connections (
  user_id uuid primary key references users(id) on delete cascade,
  -- intervals.icu's ID of the athlete, like "i12345".
  athlete_id text not null,
  -- The athlete's API key, from their intervals.icu settings, sent as the
  -- password of HTTP basic authentication.
  api_key text not null,
  -- The athlete's name on intervals.icu, to show which account is
  -- connected.
  athlete_name text not null default '',
  -- Whether the athlete connected Zwift on intervals.icu, and lets it put
  -- workouts on Zwift, as of the last sync.
  zwift_connected boolean not null default false,
  zwift_upload_workouts boolean not null default false,
  -- When the user's rides were last put on intervals.icu, null if never.
  sync_time timestamptz,
  -- What the last sync did or why it failed.
  sync_message text not null default '',
  create_time timestamptz not null default current_timestamp,
  update_time timestamptz not null default current_timestamp
);

-- The rides put on users' intervals.icu calendars.
create table intervals_events (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references users(id) on delete cascade,
  -- Null once the workout is deleted, so it's removed from intervals.icu
  -- too.
  workout_id uuid unique references workouts(id) on delete set null,
  -- intervals.icu's ID of the event.
  event_id bigint not null,
  -- A hash of what was sent, to send the ride again only when it changes.
  content_hash text not null,
  create_time timestamptz not null default current_timestamp
);

create index intervals_events_user_id on intervals_events (user_id);
