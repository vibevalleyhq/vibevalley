import "../polyfill";
import { describe, expect, test } from "nsh/test";
import { z } from "zod";

import { createQueryClient, defineQuery } from "./cache";
import { QueryDecodeError } from "./schema";

describe("defineQuery", () => {
  test("with schema decodes valid payloads, fails on invalid payloads without retrying, and validates setData", async () => {
    const client = createQueryClient();
    let calls = 0;
    let payload: unknown = { path: "/tmp/assets" };

    const assetsQuery = defineQuery({
      schema: z.object({ path: z.string() }),
      key: () => ["test", "assets"],
      fetch: () => {
        calls += 1;
        return Promise.resolve(payload);
      },
      retry: 2,
      retryWhen: () => true,
    });

    const first = await client.fetch(assetsQuery());
    expect(first).toEqual({ path: "/tmp/assets" });
    expect(calls).toBe(1);

    client.setData(assetsQuery(), () => ({ value: { path: "/tmp/other" } }));
    expect(client.read(assetsQuery()).record?.value).toEqual({ path: "/tmp/other" });

    payload = { path: 123 };
    let caught: unknown;
    try {
      await client.fetch(assetsQuery(), true);
    } catch (error) {
      caught = error;
    }
    expect(caught instanceof QueryDecodeError).toBe(true);
    expect(calls).toBe(2);

    let writeError: unknown;
    try {
      const invalidWrite = JSON.parse('{"path":42}') as { path: string };
      client.setData(assetsQuery(), () => ({ value: invalidWrite }));
    } catch (error) {
      writeError = error;
    }
    expect(writeError instanceof QueryDecodeError).toBe(true);
    client.dispose();
  });

  test("without schema trusts typed fetch responses, preserves unchanged references, and supports setData", async () => {
    const client = createQueryClient();
    let nextCount = 1;

    const countQuery = defineQuery({
      key: (id: string) => ["test", "count", id],
      fetch: (id) => Promise.resolve({ id, count: nextCount }),
    });

    const first = await client.fetch(countQuery("a"));
    expect(first).toEqual({ id: "a", count: 1 });

    const sameRef = await client.fetch(countQuery("a"), true);
    expect(sameRef === first).toBe(true);

    nextCount = 2;
    const updated = await client.fetch(countQuery("a"), true);
    expect(updated).toEqual({ id: "a", count: 2 });

    client.setData(countQuery("a"), (old) => (old ? { value: { ...old.value, count: 99 } } : undefined));
    expect(client.read(countQuery("a")).record?.value).toEqual({ id: "a", count: 99 });
    client.dispose();
  });

  test("subscribing and unsubscribing W observers triggers O(W) notifications, not O(W^2)", async () => {
    const client = createQueryClient();
    let resolveFetch!: (value: string) => void;
    let fetches = 0;

    const sharedQuery = defineQuery({
      key: () => ["test", "shared-fanout"],
      staleTime: 30_000,
      fetch: () => {
        fetches += 1;
        return new Promise<string>((resolve) => {
          resolveFetch = resolve;
        });
      },
    });

    const W = 150;
    let notifications = 0;
    const handles: ReturnType<typeof client.subscribe>[] = [];

    for (let i = 0; i < W; i++) {
      handles.push(
        client.subscribe(
          sharedQuery(),
          () => {
            notifications += 1;
          },
          { enabled: true, interval: false },
        ),
      );
    }

    // Only observer #1 starts the fetch (1 notification); observers #2..W must not re-notify existing watchers.
    expect(client.read(sharedQuery()).fetching).toBe(true);
    expect(notifications).toBe(1);

    await Promise.resolve();
    await Promise.resolve();
    expect(fetches).toBe(1);

    resolveFetch("ready");
    expect(await client.fetch(sharedQuery())).toBe("ready");
    await Promise.resolve();

    // Fetch settlement notifies each of the W observers once.
    expect(notifications).toBe(1 + W);

    // Unsubscribing all W observers triggers zero extra notifications.
    for (const handle of handles) handle.stop();
    expect(notifications).toBe(1 + W);

    // Subscribing W observers to a fresh populated entry triggers zero notifications and zero refetches.
    const freshHandles: ReturnType<typeof client.subscribe>[] = [];
    for (let i = 0; i < W; i++) {
      freshHandles.push(
        client.subscribe(
          sharedQuery(),
          () => {
            notifications += 1;
          },
          { enabled: true, interval: false },
        ),
      );
    }
    expect(fetches).toBe(1);
    expect(notifications).toBe(1 + W);
    for (const handle of freshHandles) handle.stop();
    expect(notifications).toBe(1 + W);

    client.dispose();
  });

  test("cancelling an in-flight fetch when the last active observer stops notifies remaining disabled observers", () => {
    const client = createQueryClient();
    const pendingQuery = defineQuery({
      key: () => ["test", "cancel-notify"],
      fetch: () => new Promise<string>(() => {}),
    });

    let disabledNotified = 0;
    const disabled = client.subscribe(
      pendingQuery(),
      () => {
        disabledNotified += 1;
      },
      { enabled: false, interval: false },
    );
    expect(disabledNotified).toBe(0);

    const active = client.subscribe(pendingQuery(), () => {}, { enabled: true, interval: false });
    expect(client.read(pendingQuery()).fetching).toBe(true);
    expect(disabledNotified).toBe(1);

    active.stop();
    expect(client.read(pendingQuery()).fetching).toBe(false);
    expect(disabledNotified).toBe(2);

    disabled.stop();
    client.dispose();
  });
});
