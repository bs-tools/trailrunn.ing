/**
 * The parts of Node's test runner the web app's unit tests use. Node's own
 * types would add Node's globals to the whole app, e.g. its setTimeout, so
 * only these are declared.
 */
declare module "node:test" {
  export const describe: (name: string, body: () => void) => void;
  export const it: (name: string, body: () => void | Promise<void>) => void;
}

declare module "node:assert/strict" {
  interface Assert {
    equal: (actual: unknown, expected: unknown, message?: string) => void;
    deepEqual: (actual: unknown, expected: unknown, message?: string) => void;
    ok: (value: unknown, message?: string) => void;
  }
  const assert: Assert;
  export default assert;
}
