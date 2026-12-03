import "../polyfill";
import { effect, signal } from "nsh";
import { afterEach, describe, expect, test } from "nsh/test";

import "@vibevalley/i18n/catalogs";
import { BizCode, type Envelope, type Link } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";
import { resourceTag } from "@vibevalley/protocol/store";

import { link, setLink } from "../transport";
import { createQueryClient, defineQuery } from "./cache";
import { defineEndpointQuery, endpointQuery, mutateEndpoint, useEndpointMutation, useEndpointQuery } from "./endpoint";
import { useQueryClient } from "./solid";

function makeLink(handler: (op: string, payload: unknown, options?: { readonly signal?: AbortSignal }) => Promise<Envelope>): Link {
  return {
    call: handler,
    slice: () => () => {},
    live: () => () => {},
    subscribe: () => () => {},
  };
}

function ok(data: unknown): Envelope {
  return { bizCode: 0, message: "ok", data };
}

async function waitUntil(condition: () => boolean, limit = 50): Promise<void> {
  for (let i = 0; i < limit; i += 1) {
    if (condition()) return;
    await Promise.resolve();
  }
  throw new Error("Timed out waiting for query condition");
}

const initialLink = link();

afterEach(() => {
  setLink(initialLink);
  useQueryClient().clear();
});

describe("infra/query resource tags & endpoint primitives", () => {
  test("QueryClient.invalidateTags invalidates only entries whose tags intersect", async () => {
    const client = createQueryClient();
    const hits = new Map<string, number>();

    const noteItem = defineQuery({
      key: (id: string) => ["test-note", id],
      tags: (id) => [resourceTag.note(id)],
      staleTime: 60_000,
      fetch: (id) => {
        const next = (hits.get(id) ?? 0) + 1;
        hits.set(id, next);
        return Promise.resolve(`${id}:${next}`);
      },
    });
    const noteList = defineQuery({
      key: () => ["test-notes"],
      tags: () => [resourceTag.notes()],
      staleTime: 60_000,
      fetch: () => {
        const next = (hits.get("list") ?? 0) + 1;
        hits.set("list", next);
        return Promise.resolve(next);
      },
    });

    const subA = client.subscribe(noteItem("n1"), () => {}, { enabled: true, interval: false });
    const subB = client.subscribe(noteItem("n2"), () => {}, { enabled: true, interval: false });
    const subList = client.subscribe(noteList(), () => {}, { enabled: true, interval: false });
    await waitUntil(() => hits.get("n1") === 1 && hits.get("n2") === 1 && hits.get("list") === 1);

    await client.invalidateTags([resourceTag.note("n1"), resourceTag.notes()]);
    await waitUntil(() => hits.get("n1") === 2 && hits.get("list") === 2);

    expect(hits.get("n1")).toBe(2);
    expect(hits.get("n2")).toBe(1);
    expect(hits.get("list")).toBe(2);

    subA.stop();
    subB.stop();
    subList.stop();
    client.dispose();
  });

  test("defineEndpointQuery & mutateEndpoint auto-invalidate doc and link queries on commit and skip on refusal", async () => {
    const calls: { op: string; payload: unknown }[] = [];
    let docVersion = 1;
    let shouldFail = false;

    setLink(
      makeLink(async (op, payload) => {
        calls.push({ op, payload });
        if (op === "note.doc.view") {
          return ok({ noteId: "n1", version: docVersion, blocks: [] });
        }
        if (op === "entity.link.list") {
          return ok({ outgoing: [], backlinks: [] });
        }
        if (op === "note.get") {
          const req = payload as { id: string };
          return ok({ id: req.id, title: `Note ${req.id}`, noteType: "doc", version: 1, seq: docVersion, versions: [] });
        }
        if (op === "note.file.write") {
          if (shouldFail) {
            return { bizCode: BizCode.InvalidInput, message: "stale hash" };
          }
          docVersion += 1;
          return ok({ noteId: "n1", seq: docVersion, files: [] });
        }
        return ok(undefined);
      }),
    );

    const client = createQueryClient();
    const docQ = endpointQuery("note.doc.view");
    const linksQ = endpointQuery("entity.link.list");
    const otherNoteQ = defineEndpointQuery("note.get");

    const subDoc = client.subscribe(docQ({ id: noteId("n1") }), () => {}, { enabled: true, interval: false });
    const subLinks = client.subscribe(linksQ({ entityKind: "note", entityId: "n1" }), () => {}, { enabled: true, interval: false });
    const subOther = client.subscribe(otherNoteQ({ id: noteId("n2") }), () => {}, { enabled: true, interval: false });
    await waitUntil(
      () =>
        calls.filter((c) => c.op === "note.doc.view").length === 1 &&
        calls.filter((c) => c.op === "entity.link.list").length === 1 &&
        calls.filter((c) => c.op === "note.get").length === 1,
    );

    await mutateEndpoint(client, "note.file.write", {
      id: noteId("n1"),
      files: [{ path: "structure/doc.json", content: "{}" }],
    });
    await waitUntil(() => calls.filter((c) => c.op === "note.doc.view").length === 2 && calls.filter((c) => c.op === "entity.link.list").length === 2);

    expect(calls.filter((c) => c.op === "note.doc.view")).toHaveLength(2);
    expect(calls.filter((c) => c.op === "entity.link.list")).toHaveLength(2);
    expect(calls.filter((c) => c.op === "note.get")).toHaveLength(1);

    shouldFail = true;
    let refused = false;
    try {
      await mutateEndpoint(client, "note.file.write", {
        id: noteId("n1"),
        files: [{ path: "structure/doc.json", content: "{}" }],
      });
    } catch (err) {
      refused = err instanceof Error && err.message.includes("stale hash");
    }
    expect(refused).toBe(true);
    await waitUntil(() => true);

    expect(calls.filter((c) => c.op === "note.doc.view")).toHaveLength(2);
    expect(calls.filter((c) => c.op === "entity.link.list")).toHaveLength(2);

    subDoc.stop();
    subLinks.stop();
    subOther.stop();
    client.dispose();
  });

  test("useEndpointQuery shares singleton definitions and useEndpointMutation tracks pending, last, error, and invalidation", async () => {
    let title = "Initial";
    let failNext = false;
    const errors: string[] = [];

    setLink(
      makeLink(async (op, payload) => {
        if (op === "note.get") {
          const req = payload as { id: string };
          return ok({ id: req.id, title, noteType: "doc", version: 1, seq: 1, versions: [] });
        }
        if (op === "note.update") {
          if (failNext) {
            return { bizCode: BizCode.InvalidInput, message: "title required" };
          }
          const req = payload as { id: string; title?: string };
          title = req.title ?? title;
          return ok({ id: req.id, title, noteType: "doc", version: 1, seq: 2, versions: [] });
        }
        return ok(undefined);
      }),
    );

    const alive = signal(true);
    const targetId = signal(noteId("n1"));
    let latestTitle = "";
    let rename!: ReturnType<typeof useEndpointMutation<"note.update">>;

    effect(() => {
      if (!alive()) return;
      const q1 = useEndpointQuery("note.get", () => ({ id: targetId() }));
      const q2 = useEndpointQuery("note.get", () => ({ id: targetId() }));
      rename = useEndpointMutation("note.update", {
        toastError: false,
        onError: (reason) => errors.push(reason),
      });
      effect(() => {
        latestTitle = q1.data()?.title ?? q2.data()?.title ?? "";
      });
    });

    await waitUntil(() => latestTitle === "Initial");
    expect(latestTitle).toBe("Initial");

    const updated = await rename.mutate({ id: noteId("n1"), title: "Renamed" });
    await waitUntil(() => latestTitle === "Renamed");
    expect(updated?.title).toBe("Renamed");
    expect(rename.last()?.title).toBe("Renamed");
    expect(rename.error()).toBeUndefined();
    expect(latestTitle).toBe("Renamed");

    failNext = true;
    const failed = await rename.mutate({ id: noteId("n1"), title: "" });
    expect(failed).toBeUndefined();
    expect(rename.error()).toBe("title required");
    expect(errors).toEqual(["title required"]);

    let rethrown = false;
    try {
      await rename.mutateAsync({ id: noteId("n1"), title: "" });
    } catch (err) {
      rethrown = err instanceof Error && err.message.includes("title required");
    }
    expect(rethrown).toBe(true);

    failNext = false;
    const asyncUpdated = await rename.mutateAsync({ id: noteId("n1"), title: "Final" });
    await waitUntil(() => latestTitle === "Final");
    expect(asyncUpdated.title).toBe("Final");
    expect(latestTitle).toBe("Final");

    alive.set(false);
  });

  test("useEndpointMutation aborts in-flight work when reactive scope disposes", async () => {
    let capturedSignal: AbortSignal | undefined;
    let resolveCall!: (env: Envelope) => void;

    setLink(
      makeLink((_op, _payload, options) => {
        capturedSignal = options?.signal;
        return new Promise<Envelope>((resolve) => {
          resolveCall = resolve;
        });
      }),
    );

    const alive = signal(true);
    let mut!: ReturnType<typeof useEndpointMutation<"note.update">>;
    effect(() => {
      if (!alive()) return;
      mut = useEndpointMutation("note.update", { toastError: false });
    });

    const pending = mut.mutate({ id: noteId("n1"), title: "Pending" });
    expect(mut.pending()).toBe(true);
    expect(capturedSignal?.aborted).toBe(false);

    alive.set(false);
    expect(capturedSignal?.aborted).toBe(true);
    resolveCall(ok({ id: "n1", title: "Pending", noteType: "doc", version: 1, seq: 1, versions: [] }));
    expect(await pending).toBeUndefined();
  });
});
