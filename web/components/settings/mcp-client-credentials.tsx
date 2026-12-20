import Loading from "@components/loading";
import { CopyField } from "@components/ui/misc";
import QueryError from "@components/ui/query-error";
import { ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/react-query";
import React, { useState } from "react";

/**
 * GeminiEnterpriseRedirectURI is where Gemini Enterprise's OAuth flow returns
 * to, the one redirect URI the server allows on that shared host.
 */
const geminiEnterpriseRedirectURI =
  "https://vertexaisearch.cloud.google.com/oauth-redirect";

/**
 * RegisterClient registers an OAuth client with the server's dynamic client
 * registration endpoint, returning its client ID. The server encodes the
 * registration in the ID instead of storing it, so registering again returns
 * the same ID and writes nothing.
 */
const registerClient = async (
  name: string,
  redirectURI: string
): Promise<string> => {
  const response = await fetch("/oauth/register", {
    body: JSON.stringify({ client_name: name, redirect_uris: [redirectURI] }),
    headers: { "Content-Type": "application/json" },
    method: "POST",
  });
  const body: unknown = await response.json();
  const field = (key: string): string | undefined => {
    if (typeof body !== "object" || body === null || !(key in body)) {
      return undefined;
    }
    const value: unknown = Reflect.get(body, key);
    return typeof value === "string" ? value : undefined;
  };
  const clientID = field("client_id");
  if (!response.ok || clientID === undefined) {
    throw new Error(
      field("error_description") ?? `registering failed: ${response.status}`
    );
  }
  return clientID;
};

interface CredentialsProps {
  // Origin is the server's origin, like https://trailrunn.ing.
  origin: string;
}

/**
 * Credentials registers Gemini Enterprise's client, and shows what to enter
 * in its form.
 */
const Credentials: React.FC<CredentialsProps> = ({ origin }) => {
  const { isPending, isError, data, error, refetch } = useQuery({
    queryFn: () =>
      registerClient("Gemini Enterprise", geminiEnterpriseRedirectURI),
    queryKey: ["oauth-client", geminiEnterpriseRedirectURI],
    staleTime: Infinity,
  });
  if (isPending) {
    return <Loading />;
  }
  if (isError) {
    return (
      <QueryError
        error={ConnectError.from(error)}
        onRetry={() => {
          void refetch();
        }}
      />
    );
  }
  const fields: { label: string; value: string }[] = [
    { label: "Client ID", value: data },
    { label: "Authorization URL", value: `${origin}/oauth/authorize` },
    { label: "Token URL", value: `${origin}/oauth/token` },
  ];
  return (
    <div className="flex flex-col gap-3">
      {fields.map((field) => (
        <div key={field.label} className="flex flex-col gap-1">
          <span className="text-xs font-medium text-gray-600">
            {field.label}
          </span>
          <CopyField value={field.value} />
        </div>
      ))}
      <ul className="list-disc space-y-1 pl-5">
        <li>
          Client secret: anything, like{" "}
          <code className="rounded bg-gray-100 px-1">none</code>. It isn&apos;t
          checked: the client proves itself with PKCE instead.
        </li>
        <li>Turn on PKCE. Leave the scopes and extra parameters empty.</li>
        <li>HTTP basic authentication works either on or off.</li>
      </ul>
    </div>
  );
};

interface McpClientCredentialsProps {
  // Origin is the server's origin, like https://trailrunn.ing.
  origin: string;
}

/**
 * McpClientCredentials explains what to enter in MCP clients that ask for
 * a client ID and secret instead of registering themselves, like Gemini
 * Enterprise's admin console. It registers the client only when opened.
 */
const McpClientCredentials: React.FC<McpClientCredentialsProps> = ({
  origin,
}) => {
  const [open, setOpen] = useState(false);
  return (
    <details
      className="rounded-md border border-gray-200 p-3"
      onToggle={(event) => {
        setOpen(event.currentTarget.open);
      }}
    >
      <summary className="cursor-pointer font-medium text-gray-900">
        If your client asks for a client ID and secret
      </summary>
      <div className="mt-3 flex flex-col gap-3">
        <p>
          Most clients register themselves, but some, like Gemini
          Enterprise&apos;s admin console, ask you for a client ID and secret.
          For Gemini Enterprise, enter the endpoint above as the server URL, and
          these:
        </p>
        {open && <Credentials origin={origin} />}
      </div>
    </details>
  );
};

export default McpClientCredentials;
