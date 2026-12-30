/**
 * MIN_COMPRESS_BYTES is the size from which requests are compressed. Smaller
 * ones fit in a packet or so either way.
 */
export const MIN_COMPRESS_BYTES = 1024;

/** Gzip compresses bytes. */
const gzip = async (bytes: Uint8Array<ArrayBuffer>): Promise<ArrayBuffer> => {
  const stream = new Blob([bytes])
    .stream()
    .pipeThrough(new CompressionStream("gzip"));
  return new Response(stream).arrayBuffer();
};

/**
 * CompressRequest returns a fetch's options with the body of a unary RPC
 * compressed with gzip, as browsers only decompress responses on their own.
 * Small bodies, and those of other requests, stay as they are: streaming RPCs
 * compress each message instead. So do all in browsers without
 * CompressionStream, and those that don't get smaller.
 */
export const compressRequest = async (
  init: RequestInit | undefined
): Promise<RequestInit | undefined> => {
  const body = init?.body;
  if (typeof CompressionStream === "undefined") {
    return init;
  }
  if (typeof body !== "string" && !(body instanceof Uint8Array)) {
    return init;
  }
  const headers = new Headers(init?.headers);
  const contentType = headers.get("Content-Type");
  if (
    contentType !== "application/json" &&
    contentType !== "application/proto"
  ) {
    return init;
  }
  const bytes =
    typeof body === "string"
      ? new TextEncoder().encode(body)
      : new Uint8Array(body);
  if (bytes.byteLength < MIN_COMPRESS_BYTES) {
    return init;
  }
  const compressed = await gzip(bytes);
  if (compressed.byteLength >= bytes.byteLength) {
    return init;
  }
  headers.set("Content-Encoding", "gzip");
  return { ...init, body: compressed, headers };
};

/** CompressedFetch is fetch, with the bodies of unary RPCs compressed. */
export const compressedFetch: typeof fetch = async (input, init) =>
  fetch(input, await compressRequest(init));
