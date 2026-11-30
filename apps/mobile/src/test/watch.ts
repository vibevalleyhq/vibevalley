// What a test's fake server sends on session.watch: the chat snapshot and the delta one new step makes, in the shapes
// crates/core/src/chat_watch.rs folds. Only the visible steps matter to the phone, so feed and tools stay empty.
import type { ChatProjectionDelta, ChatSessionProjection, SessionEvent } from "@vibevalley/protocol";
import { EMPTY_CHAT } from "@vibevalley/protocol/store";

export const chatOf = (steps: readonly SessionEvent[]): ChatSessionProjection => ({ ...EMPTY_CHAT, visibleSteps: [...steps] });

/** The delta of `step` arriving after `from` visible steps. */
export const appended = (from: number, step: SessionEvent): ChatProjectionDelta => ({
  visible: { from, steps: [step] },
  feed: { from: 0, items: [] },
  tools: { from: 0, entries: [] },
  telemetry: EMPTY_CHAT.telemetry,
});
