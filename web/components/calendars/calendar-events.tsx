import { useQuery } from "@connectrpc/connect-query";
import { CalendarIcon } from "@heroicons/react/24/outline";
import { listCalendarEvents } from "gen/calendars/v1/calendars-CalendarService_connectquery";
import type { CalendarEvent } from "gen/calendars/v1/calendars_pb";
import { addDays, maxDate, minDate } from "helpers/dates";
import React, { useMemo } from "react";

// The server fetches the calendars hourly, so events are kept 5 minutes.
const EVENTS_STALE_MS = 5 * 60 * 1000;

/**
 * UseCalendarEvents returns the events of the user's imported calendars
 * between two dates by date, an event spanning days on each of them. It's
 * empty while loading or if they fail to load: the events are context,
 * and pages show their own data without them.
 */
export const useCalendarEvents = (
  startDate: string,
  endDate: string
): Map<string, CalendarEvent[]> => {
  const { data } = useQuery(
    listCalendarEvents,
    { endDate, startDate },
    { retry: false, staleTime: EVENTS_STALE_MS }
  );
  return useMemo(() => {
    const byDate = new Map<string, CalendarEvent[]>();
    for (const event of data?.events ?? []) {
      const last = minDate(event.endDate, endDate);
      for (
        let day = maxDate(event.date, startDate);
        day <= last;
        day = addDays(day, 1)
      ) {
        const events = byDate.get(day) ?? [];
        events.push(event);
        byDate.set(day, events);
      }
    }
    return byDate;
  }, [data, startDate, endDate]);
};

// EventTime describes when an event is on a day: its times, or all day.
const eventTime = (event: CalendarEvent): string =>
  event.allDay ? "" : `${event.startLocalTime}–${event.endLocalTime}`;

interface CalendarEventChipProps {
  event: CalendarEvent;
}

/**
 * CalendarEventChip shows an event of an imported calendar in a day of
 * the calendar: when it is and what, muted so workouts stand out.
 */
export const CalendarEventChip: React.FC<CalendarEventChipProps> = ({
  event,
}) => {
  const time = eventTime(event);
  const title = [
    event.summary,
    time,
    event.location,
    `From ${event.calendarName}`,
  ]
    .filter((part) => part !== "")
    .join("\n");
  return (
    <div
      className="flex items-center gap-1 rounded bg-sky-50 px-1 py-0.5 text-[11px] text-sky-900 ring-1 ring-sky-200"
      title={title}
    >
      <CalendarIcon className="size-3 shrink-0" />
      {time !== "" && (
        <span className="shrink-0 tabular-nums">{event.startLocalTime}</span>
      )}
      <span className="truncate">{event.summary}</span>
    </div>
  );
};
