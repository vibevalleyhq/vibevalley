import { describe, expect, test } from "vite-plus/test";

import { VibeValleyApiError } from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";

import { createActionCore, sameFormValue } from "./action";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeTestHost(opts?: { concurrency?: "drop" | "restart"; offline?: boolean }) {
  let pending = false;
  let error: string | undefined;
  const errors: string[] = [];
  const core = createActionCore({
    pending: () => pending,
    setPending: (next) => {
      pending = next;
    },
    error: () => error,
    setError: (next) => {
      error = next;
    },
    isOffline: () => opts?.offline === true,
    offlineMessage: "Offline",
    concurrency: opts?.concurrency,
    onError: (reason) => errors.push(reason),
  });
  return { core, errors, isPending: () => pending, getError: () => error };
}

describe("createActionCore", () => {
  test("guards against re-entrant runs in drop mode and tracks pending/error/reset", async () => {
    const { core, errors } = makeTestHost();
    const first = deferred<string>();

    const p1 = core.execute(() => first.promise);
    expect(core.pending()).toBe(true);

    let secondRan = false;
    const p2 = core.execute(async () => {
      secondRan = true;
      return "second";
    });
    expect(await p2).toBeUndefined();
    expect(secondRan).toBe(false);

    first.resolve("ok");
    expect(await p1).toBe("ok");
    expect(core.pending()).toBe(false);
    expect(core.error()).toBeUndefined();

    const refusal = new VibeValleyApiError(400, "InvalidInput", "Name is required", undefined, undefined, BizCode.InvalidInput, "trc_123");
    const failed = await core.execute(async () => {
      throw refusal;
    });
    expect(failed).toBeUndefined();
    expect(core.pending()).toBe(false);
    expect(core.error()).toBe("Name is required (trace: trc_123)");
    expect(errors).toEqual(["Name is required (trace: trc_123)"]);

    core.reset();
    expect(core.error()).toBeUndefined();
  });

  test("aborts previous run in restart mode and suppresses AbortError", async () => {
    const { core, errors } = makeTestHost({ concurrency: "restart" });
    let firstSignal: AbortSignal | undefined;
    const first = deferred<string>();

    const p1 = core.execute((signal) => {
      firstSignal = signal;
      return first.promise;
    });
    expect(core.pending()).toBe(true);

    const p2 = core.execute(async () => "latest");
    expect(firstSignal?.aborted).toBe(true);
    first.reject(new DOMException("Aborted", "AbortError"));

    expect(await p1).toBeUndefined();
    expect(await p2).toBe("latest");
    expect(core.pending()).toBe(false);
    expect(core.error()).toBeUndefined();
    expect(errors).toEqual([]);
  });

  test("short-circuits when offline", async () => {
    const { core, errors } = makeTestHost({ offline: true });
    const res = await core.execute(async () => "never");
    expect(res).toBeUndefined();
    expect(core.error()).toBe("Offline");
    expect(errors).toEqual(["Offline"]);
  });

  test("sameFormValue compares nested objects, arrays, and sets structurally", () => {
    expect(sameFormValue({ a: 1, b: ["x", "y"] }, { a: 1, b: ["x", "y"] })).toBe(true);
    expect(sameFormValue({ a: 1, b: ["x", "y"] }, { a: 1, b: ["x", "z"] })).toBe(false);
    expect(sameFormValue(new Set(["a", "b"]), new Set(["b", "a"]))).toBe(true);
  });
});
