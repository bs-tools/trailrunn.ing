import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { compressRequest, MIN_COMPRESS_BYTES } from "helpers/compress";

const json = { "Content-Type": "application/json" };

const gunzip = async (compressed: ArrayBuffer): Promise<string> => {
  const stream = new Blob([compressed]).stream();
  return new Response(
    stream.pipeThrough(new DecompressionStream("gzip"))
  ).text();
};

describe("compressRequest", () => {
  const body = JSON.stringify({ description: "Easy run, é. ".repeat(1000) });
  for (const [name, encoded] of [
    ["a string", body],
    ["bytes", new TextEncoder().encode(body)],
  ] as const) {
    it(`compresses a large body in ${name}, keeping the other options`, async () => {
      const init = {
        body: encoded,
        headers: new Headers(json),
        method: "POST",
      };
      const got = await compressRequest(init);
      const headers = new Headers(got?.headers);
      assert.equal(headers.get("Content-Encoding"), "gzip");
      assert.equal(headers.get("Content-Type"), "application/json");
      assert.equal(got?.method, "POST");
      const compressed = await new Response(got?.body ?? null).arrayBuffer();
      assert.ok(compressed.byteLength < body.length / 2);
      assert.equal(await gunzip(compressed), body);
      // The caller's headers aren't changed.
      assert.equal(init.headers.has("Content-Encoding"), false);
    });
  }

  const others: [string, RequestInit | undefined][] = [
    ["a request without options", undefined],
    ["a request without a body", { headers: json }],
    [
      "a small body",
      { body: "a".repeat(MIN_COMPRESS_BYTES - 1), headers: json },
    ],
    [
      "a streaming RPC",
      {
        body: "a".repeat(MIN_COMPRESS_BYTES),
        headers: { "Content-Type": "application/connect+json" },
      },
    ],
    [
      "a body that doesn't get smaller",
      {
        body: crypto.getRandomValues(new Uint8Array(MIN_COMPRESS_BYTES)),
        headers: { "Content-Type": "application/proto" },
      },
    ],
  ];
  for (const [name, init] of others) {
    it(`leaves ${name} as it is`, async () => {
      assert.equal(await compressRequest(init), init);
    });
  }
});
