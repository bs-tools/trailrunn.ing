import Loading from "@components/loading";
import Card from "@components/ui/card";
import ConfirmButton from "@components/ui/confirm-button";
import QueryError, { ErrorText } from "@components/ui/query-error";
import {
  ghostDangerButton,
  inputClass,
  labelClass,
  primaryButton,
  secondaryButton,
} from "@components/ui/styles";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import { ArrowPathIcon, TrashIcon } from "@heroicons/react/24/outline";
import { useQueryClient } from "@tanstack/react-query";
import {
  createImportedCalendar,
  deleteImportedCalendar,
  listImportedCalendars,
  syncImportedCalendars,
} from "gen/calendars/v1/calendars-CalendarService_connectquery";
import { CalendarService } from "gen/calendars/v1/calendars_pb";
import { formatTimestamp } from "helpers/format";
import { invalidateServices } from "helpers/query";
import React, { useState } from "react";

/**
 * ImportedCalendarsCard imports the user's other calendars, like their
 * physio or massage appointments, from their iCalendar links, so their
 * events show on the training calendar and agents plan around them.
 */
const ImportedCalendarsCard: React.FC = () => {
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const { isPending, isError, data, error, refetch } = useQuery(
    listImportedCalendars
  );
  const onSuccess = async () => {
    await invalidateServices(queryClient, [CalendarService]);
  };
  const create = useMutation(createImportedCalendar, {
    onSuccess: async () => {
      setName("");
      setUrl("");
      await onSuccess();
    },
  });
  const remove = useMutation(deleteImportedCalendar, { onSuccess });
  const sync = useMutation(syncImportedCalendars, { onSuccess });

  const title = "Other calendars";
  if (isPending) {
    return (
      <Card title={title}>
        <Loading />
      </Card>
    );
  }
  if (isError) {
    return (
      <Card title={title}>
        <QueryError
          error={error}
          onRetry={() => {
            void refetch();
          }}
        />
      </Card>
    );
  }

  const { calendars } = data;
  return (
    <Card title={title}>
      <div className="flex flex-col gap-4">
        <p className="text-sm text-gray-700">
          Show appointments like physio or massage on your training calendar, so
          you, and AI agents planning your training, can fit workouts around
          them. Paste a calendar&apos;s iCal link: in Google Calendar, it&apos;s
          the &quot;Secret address in iCal format&quot; in the calendar&apos;s
          settings; booking systems call it a calendar subscription or sync
          link. Calendars are fetched again every hour.
        </p>
        {calendars.length > 0 && (
          <ul className="flex flex-col divide-y divide-gray-100">
            {calendars.map((calendar) => (
              <li
                key={calendar.id}
                className="flex items-start justify-between gap-2 py-2"
              >
                <div className="min-w-0 text-sm">
                  <div className="font-medium text-gray-900">
                    {calendar.name}
                  </div>
                  <div className="text-xs text-gray-600">
                    {calendar.host} · {calendar.eventCount}{" "}
                    {calendar.eventCount === 1 ? "event" : "events"} · updated{" "}
                    {formatTimestamp(calendar.fetchTime)}
                  </div>
                  {calendar.fetchError !== "" && (
                    <p className="mt-1 text-xs text-red-700">
                      {calendar.fetchError}
                    </p>
                  )}
                </div>
                <ConfirmButton
                  className={ghostDangerButton}
                  title={`Remove ${calendar.name}?`}
                  message="Its events are removed from your training calendar. The calendar itself isn't changed."
                  confirmLabel="Remove"
                  disabled={remove.isPending}
                  onConfirm={() => {
                    remove.mutate({ id: calendar.id });
                  }}
                >
                  <TrashIcon className="size-4" />
                  <span className="sr-only">Remove {calendar.name}</span>
                </ConfirmButton>
              </li>
            ))}
          </ul>
        )}
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            create.mutate({ name, url });
          }}
        >
          <div>
            <label htmlFor="calendar-name" className={labelClass}>
              Name
            </label>
            <input
              id="calendar-name"
              className={inputClass}
              placeholder="Physio"
              maxLength={100}
              value={name}
              onChange={(event) => {
                setName(event.target.value);
              }}
            />
          </div>
          <div>
            <label htmlFor="calendar-url" className={labelClass}>
              iCal link
            </label>
            <input
              id="calendar-url"
              type="url"
              autoComplete="off"
              className={inputClass}
              placeholder="https://… or webcal://…"
              value={url}
              onChange={(event) => {
                setUrl(event.target.value);
              }}
            />
          </div>
          <ErrorText error={create.error ?? remove.error ?? sync.error} />
          <div className="flex flex-wrap gap-2">
            <button
              type="submit"
              className={primaryButton}
              disabled={
                create.isPending || name.trim() === "" || url.trim() === ""
              }
            >
              {create.isPending ? "Adding" : "Add calendar"}
            </button>
            {calendars.length > 0 && (
              <button
                type="button"
                className={secondaryButton}
                disabled={sync.isPending}
                onClick={() => {
                  sync.mutate({});
                }}
              >
                <ArrowPathIcon
                  className={`size-4 ${sync.isPending ? "animate-spin" : ""}`}
                />
                {sync.isPending ? "Updating" : "Update now"}
              </button>
            )}
          </div>
        </form>
      </div>
    </Card>
  );
};

export default ImportedCalendarsCard;
