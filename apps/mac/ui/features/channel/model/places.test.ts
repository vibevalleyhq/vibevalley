import { expect, test } from "nsh/test";

import type { ChatMessage } from "@vibevalley/protocol";

import { firstUnreadId } from "./places";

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
