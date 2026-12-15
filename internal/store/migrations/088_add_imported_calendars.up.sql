-- Calendars users import from iCalendar links, like the appointments of
-- their physiotherapist's booking system or a shared Google Calendar, so
-- their training is planned around them. The server fetches each link
-- every hour and keeps the events of a window around today.

create table imported_calendars (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references users(id) on delete cascade,
  -- The user's name for the calendar, like "Physio".
  name text not null,
  -- The calendar's https link. Links like Google Calendar's secret
  -- address give anyone with them the calendar, so it's a credential.
  url text not null,
  -- When the calendar was last fetched, null if never.
  fetch_time timestamptz,
  -- Why the last fetch failed, empty if it didn't.
  fetch_error text not null default '',
  create_time timestamptz not null default current_timestamp,
  update_time timestamptz not null default current_timestamp
);

create index imported_calendars_user_id on imported_calendars (user_id);

-- The events of the imported calendars, replaced with each fetch. A
-- repeating event has a row per occurrence in the window.
create table calendar_events (
  id uuid primary key default gen_random_uuid(),
  calendar_id uuid not null references imported_calendars(id) on delete cascade,
  user_id uuid not null references users(id) on delete cascade,
  summary text not null,
  location text not null default '',
  start_time timestamptz not null,
  end_time timestamptz not null,
  -- All-day events have dates rather than times: their start and end are
  -- midnights, the end exclusive, in UTC.
  all_day boolean not null default false
);

create index calendar_events_user_id_start_time on calendar_events (user_id, start_time);
create index calendar_events_calendar_id on calendar_events (calendar_id);
