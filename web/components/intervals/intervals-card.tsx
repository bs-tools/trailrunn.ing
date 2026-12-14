import Loading from "@components/loading";
import Card from "@components/ui/card";
import ConfirmButton from "@components/ui/confirm-button";
import QueryError, { ErrorText } from "@components/ui/query-error";
import {
  inputClass,
  labelClass,
  linkClass,
  primaryButton,
} from "@components/ui/styles";
import { useMutation, useQuery } from "@connectrpc/connect-query";
import {
  ArrowPathIcon,
  CheckCircleIcon,
  XCircleIcon,
} from "@heroicons/react/24/outline";
import { useQueryClient } from "@tanstack/react-query";
import {
  connectIntervals,
  disconnectIntervals,
  getIntervalsConnection,
  syncIntervals,
} from "gen/intervals/v1/intervals-IntervalsService_connectquery";
import { IntervalsService } from "gen/intervals/v1/intervals_pb";
import { formatTimestamp } from "helpers/format";
import { invalidateServices } from "helpers/query";
import React, { useState } from "react";

interface StepProps {
  done: boolean;
  label: string;
}

// Step shows whether one of the steps for rides to reach Zwift is done.
const Step: React.FC<StepProps> = ({ done, label }) => (
  <li className="flex items-center gap-1.5">
    {done ? (
      <CheckCircleIcon className="size-4 shrink-0 text-emerald-600" />
    ) : (
      <XCircleIcon className="size-4 shrink-0 text-gray-400" />
    )}
    <span className={done ? "text-gray-800" : "text-gray-500"}>{label}</span>
  </li>
);

/**
 * IntervalsCard connects intervals.icu with an API key, which puts the
 * user's upcoming indoor rides on Zwift: Zwift has no open API, but
 * intervals.icu is one of its partners.
 */
const IntervalsCard: React.FC = () => {
  const queryClient = useQueryClient();
  const [apiKey, setApiKey] = useState("");
  const { isPending, isError, data, error, refetch } = useQuery(
    getIntervalsConnection
  );
  const onSuccess = async () => {
    await invalidateServices(queryClient, [IntervalsService]);
  };
  const connect = useMutation(connectIntervals, {
    onSuccess: async () => {
      setApiKey("");
      await onSuccess();
    },
  });
  const sync = useMutation(syncIntervals, { onSuccess });
  const disconnect = useMutation(disconnectIntervals, { onSuccess });

  const title = "Zwift (via intervals.icu)";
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

  const { connection } = data;
  if (connection === undefined || !connection.connected) {
    return (
      <Card title={title}>
        <form
          className="flex flex-col items-start gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            connect.mutate({ apiKey });
          }}
        >
          <p className="text-sm text-gray-700">
            Put your planned indoor rides on Zwift, on any device, including
            iPad and Apple TV. Zwift only takes workouts from its partners, so
            they go through a free{" "}
            <a
              href="https://intervals.icu"
              target="_blank"
              rel="noreferrer"
              className={linkClass}
            >
              intervals.icu
            </a>{" "}
            account:
          </p>
          <ol className="list-decimal pl-5 text-sm text-gray-700">
            <li>Sign up for intervals.icu.</li>
            <li>
              In its settings, connect Zwift and turn on uploading planned
              workouts.
            </li>
            <li>
              Copy the API key from Developer Settings at the bottom of its
              settings page, and paste it here.
            </li>
          </ol>
          <div className="w-full">
            <label htmlFor="intervals-api-key" className={labelClass}>
              intervals.icu API key
            </label>
            <input
              id="intervals-api-key"
              type="password"
              autoComplete="off"
              className={inputClass}
              value={apiKey}
              onChange={(event) => {
                setApiKey(event.target.value);
              }}
            />
          </div>
          <ErrorText error={connect.error} />
          <button
            type="submit"
            className={primaryButton}
            disabled={connect.isPending || apiKey.trim() === ""}
          >
            {connect.isPending ? "Connecting" : "Connect intervals.icu"}
          </button>
        </form>
      </Card>
    );
  }

  return (
    <Card title={title}>
      <div className="flex flex-col gap-4">
        <p className="text-sm text-gray-700">
          Connected to{" "}
          {connection.athleteName === ""
            ? connection.athleteId
            : connection.athleteName}{" "}
          on intervals.icu. Your indoor rides of the next two weeks go on its
          calendar, and it sends the coming week&apos;s to Zwift, under
          Workouts, Custom Workouts, Intervals.icu.
        </p>
        <ul className="flex flex-col gap-1 text-sm">
          <Step done label="Rides on intervals.icu" />
          <Step
            done={connection.zwiftConnected}
            label="Zwift connected on intervals.icu"
          />
          <Step
            done={connection.zwiftConnected && connection.zwiftUploadWorkouts}
            label="intervals.icu uploads planned workouts to Zwift"
          />
        </ul>
        <p className="text-xs text-gray-600">
          Rides are set relative to your FTP: keep it the same on Zwift and
          intervals.icu.
        </p>
        <div className="text-xs text-gray-600">
          Last updated: {formatTimestamp(connection.syncTime)}
        </div>
        {connection.syncMessage !== "" && (
          <p className="rounded-md bg-gray-50 p-2 text-xs text-gray-700">
            {connection.syncMessage}
          </p>
        )}
        <ErrorText error={sync.error ?? disconnect.error} />
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            className={primaryButton}
            disabled={sync.isPending}
            onClick={() => {
              sync.mutate({});
            }}
          >
            <ArrowPathIcon
              className={`size-4 ${sync.isPending ? "animate-spin" : ""}`}
            />
            {sync.isPending ? "Syncing" : "Sync now"}
          </button>
          <ConfirmButton
            title="Disconnect intervals.icu?"
            message="Upcoming rides are removed from your intervals.icu calendar, and so from Zwift."
            confirmLabel="Disconnect"
            disabled={disconnect.isPending}
            onConfirm={() => {
              disconnect.mutate({});
            }}
          >
            Disconnect
          </ConfirmButton>
        </div>
      </div>
    </Card>
  );
};

export default IntervalsCard;
