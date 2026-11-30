import { readFileSync } from "node:fs";

import { describe, expect, test } from "vite-plus/test";
import { z } from "zod";

import type { BoardSlice, ChatMessage as Message, SliceKind } from "../index";
import { ChatMessage, ChatProjectionDelta, ChatSessionProjection, SessionId } from "../schema";
import { applyChatDelta, applySessionWatchEvent, createSliceStore, EMPTY_CHAT, EMPTY_SESSION_WATCH_STATE, mergeChannelMessages, type SliceMap } from "./index";

describe("client SliceStore & SessionWatch reducer", () => {
  test("createSliceStore refcounts subscriptions, preserves snapshot on refresh, and reconnects active channels", () => {
    const callbacks = new Map<SliceKind, ((data: unknown) => void)[]>();
    let stops = 0;
    const store = createSliceStore(() => ({
      slice: <K extends SliceKind>(kind: K, on: (data: SliceMap[K]) => void) => {
        const list = callbacks.get(kind) ?? [];
        list.push(on as (data: unknown) => void);
        callbacks.set(kind, list);
        return () => {
          stops += 1;
        };
      },
    }));

    expect(store.link()).toBe("connecting");
    let linkTicks = 0;
    const stopLink = store.subscribeLink(() => {
      linkTicks += 1;
    });

    let boardTicks = 0;
    const unsub1 = store.subscribe("board", () => {
      boardTicks += 1;
    });
    const unsub2 = store.subscribe("board", () => {});
    expect(callbacks.get("board")?.length).toBe(1);

    const frame1 = { seq: 1, issues: [], notes: [] } as unknown as BoardSlice;
    callbacks.get("board")?.[0]?.(frame1);
    expect(store.get("board")).toBe(frame1);
    expect(store.link()).toBe("open");
    expect(boardTicks).toBe(1);
    expect(linkTicks).toBe(1);

    // Refresh reconnects without clearing cached snapshot
    store.refresh("board");
    expect(store.get("board")).toBe(frame1);
    expect(callbacks.get("board")?.length).toBe(2);

    // reconnectAll resets link and re-subscribes active channels
    store.reconnectAll();
    expect(store.link()).toBe("connecting");
    expect(store.get("board")).toBeUndefined();
    expect(callbacks.get("board")?.length).toBe(3);

    unsub1();
    expect(stops).toBe(2);
    unsub2();
    expect(stops).toBe(3);
    stopLink();
  });

  test("applying the server's deltas to its snapshot gives the projection Rust folded (crates/core chat_watch golden)", () => {
    const golden = z
      .object({ snapshot: ChatSessionProjection, deltas: z.array(ChatProjectionDelta), final: ChatSessionProjection })
      .parse(JSON.parse(readFileSync(new URL("../../../../crates/protocol/golden/chat_watch.json", import.meta.url), "utf8")));
    expect(golden.deltas.length).toBeGreaterThan(10);
    expect(golden.deltas.reduce(applyChatDelta, golden.snapshot)).toEqual(golden.final);
  });

  test("merging the batches a channel follower receives gives the messages Rust merged (crates/core channel_messages golden)", () => {
    const golden = z
      .object({ batches: z.array(z.array(ChatMessage)), final: z.array(ChatMessage) })
      .parse(JSON.parse(readFileSync(new URL("../../../../crates/protocol/golden/channel_messages.json", import.meta.url), "utf8")));
    expect(golden.batches.length).toBeGreaterThan(10);
    expect(golden.batches.reduce<Message[]>(mergeChannelMessages, [])).toEqual(golden.final);
  });

  test("applySessionWatchEvent takes the server's state, snapshot and deltas as they come", () => {
    const sid = SessionId.parse("sess-1");
    const step = { seq: 1, revision: 1, time: 5, type: "user/message", text: "hi" } as const;
    const s1 = applySessionWatchEvent(EMPTY_SESSION_WATCH_STATE, { kind: "history", session: sid, projection: { ...EMPTY_CHAT, visibleSteps: [step] } });
    expect(s1.chat.visibleSteps).toEqual([step]);
    const later = { ...step, seq: 2, text: "again" };
    const s2 = applySessionWatchEvent(s1, {
      kind: "event",
      session: sid,
      event: later,
      delta: { visible: { from: 1, steps: [later] }, feed: { from: 0, items: [] }, tools: { from: 0, entries: [] }, telemetry: EMPTY_CHAT.telemetry },
    });
    expect(s2.chat.visibleSteps.map((s) => s.seq)).toEqual([1, 2]);
    expect(applySessionWatchEvent(s2, { kind: "missing", session: sid }).missing).toBe(true);
  });
});
