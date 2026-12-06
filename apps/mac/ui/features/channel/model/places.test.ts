import { expect, test } from "nsh/test";

import type { Chat, ChatMessage } from "@vibevalley/protocol";

import { firstUnreadId, latestHandedByMessage, linkedMessages } from "./places";

const message = (number: number, from = "agent:orchestrator") => ({ id: `m${number}`, number, from }) as unknown as ChatMessage;

test("regression: a reply that lands while the channel is open gets no new-messages line", () => {
  const before = [message(1, "user:self"), message(2)];
  // Opened having read everything, then the assistant answers on screen.
  expect(firstUnreadId([...before, message(3)], 2, 2)).toBeUndefined();
  // Opened with #3 unread: the line goes over it, and not over #4 that came later.
  expect(firstUnreadId([...before, message(3), message(4)], 2, 3)).toBe("m3");
  // The user's own words are never "new".
  expect(firstUnreadId([message(1, "user:self")], 0, 1)).toBeUndefined();
});

test("regression: linkedMessages resolves both absolute URLs and relative /chat/...?m=N links from Copy link", () => {
  const chId = "01a249c5-881e-746f-869f-d493f4cceeac";
  const chat = {
    channels: [
      { id: "general", default: true, type: "channel", name: "general", title: "general" },
      { id: chId, default: false, type: "channel", name: "backend-arch", title: "backend-arch" },
    ],
  } as unknown as Chat;

  expect(linkedMessages(`see /chat/${chId}?m=14 and /chat?m=3`, chat, "127.0.0.1:8790")).toEqual([
    { channel: chId, number: 14 },
    { channel: "general", number: 3 },
  ]);
  expect(linkedMessages(`https://127.0.0.1:8790/chat/${chId}?m=21`, chat, "127.0.0.1:8790")).toEqual([{ channel: chId, number: 21 }]);
});

test("latestHandedByMessage keeps automated ack receipts only on each participant's newest acked message", () => {
  const msg = (id: string, by: readonly string[]) => ({ id, number: 1, from: "user:self", reactions: [{ emoji: "👀", by }] }) as unknown as ChatMessage;
  const map = latestHandedByMessage([
    msg("m1", ["agent:orchestrator", "user:self"]),
    msg("m2", ["agent:orchestrator", "agent:reviewer"]),
    msg("m3", ["agent:orchestrator"]),
  ]);
  expect(map.get("m1")).toBeUndefined();
  expect(map.get("m2")).toEqual(["agent:reviewer"]);
  expect(map.get("m3")).toEqual(["agent:orchestrator"]);
});
