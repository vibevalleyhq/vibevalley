import "./polyfill";
import { host } from "nsh";
import { afterEach, describe, expect, test } from "nsh/test";

import { sampleBoardSlice } from "../fixtures/board";
import { useBridge } from "./bridged";
import { link, setLink, transport } from "./transport";

const origAvailable = Object.getOwnPropertyDescriptor(host, "available");
const origOn = Object.getOwnPropertyDescriptor(host, "on");
const origPost = Object.getOwnPropertyDescriptor(host, "post");
const origConsoleError = console.error;
const origLink = link();

function installMockHost() {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const posts: { name: string; data: unknown }[] = [];

  Object.defineProperty(host, "available", { configurable: true, enumerable: true, writable: true, value: () => true });
  Object.defineProperty(host, "on", {
    configurable: true,
    enumerable: true,
    writable: true,
    value: (event: string, listener: (payload: unknown) => void) => {
      let set = listeners.get(event);
      if (!set) {
        set = new Set();
        listeners.set(event, set);
      }
      set.add(listener);
      return () => {
        set?.delete(listener);
      };
    },
  });
  Object.defineProperty(host, "post", {
    configurable: true,
    enumerable: true,
    writable: true,
    value: (name: string, data: unknown) => {
      posts.push({ name, data });
    },
  });

  const emit = async (event: string, payload: unknown) => {
    await Promise.resolve();
    await Promise.resolve();
    const set = listeners.get(event);
    if (!set) return;
    for (const fn of [...set]) fn(payload);
  };

  return { emit, posts };
}

afterEach(() => {
  setLink(origLink);
  console.error = origConsoleError;
  if (origAvailable) Object.defineProperty(host, "available", origAvailable);
  if (origOn) Object.defineProperty(host, "on", origOn);
  if (origPost) Object.defineProperty(host, "post", origPost);
});

describe("infra/bridged", () => {
  test("hands trusted bridge frames on by reference, never decoding or copying them", async () => {
    const fake = installMockHost();
    const logged: unknown[][] = [];
    console.error = (...args: unknown[]) => {
      logged.push(args);
    };

    useBridge();

    const receivedSlices: unknown[] = [];
    const stopSlice = transport().slice("board", (data) => {
      receivedSlices.push(data);
    });
    const receivedLive: unknown[] = [];
    const stopLive = transport().live((event) => {
      receivedLive.push(event);
    });

    try {
      // The server built every frame from the same generated contract: it arrives as the same object, with nothing logged.
      const validBoard = sampleBoardSlice([], 1);
      await fake.emit("frame:slice:board", { rev: 1, data: validBoard });
      expect(receivedSlices).toHaveLength(1);
      expect(receivedSlices[0]).toBe(validBoard);
      expect(logged).toHaveLength(0);

      const validLive = { type: "notice", at: 1, level: "info", text: "ok" };
      await fake.emit("frame:live", { rev: 1, data: validLive });
      expect(receivedLive).toHaveLength(1);
      expect(receivedLive[0]).toBe(validLive);
      expect(logged).toHaveLength(0);
    } finally {
      stopSlice();
      stopLive();
    }
  });
});
