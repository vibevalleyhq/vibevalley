import { expect, test } from "nsh/test";

import type { Attachment, Channel, SessionView } from "@vibevalley/protocol";

import type { Intent } from "../../../infra/state/intent";
import { activeChannelStopTarget, draftOf, drafts, pendingLines, rememberAttachment, type Said } from "./composing";

const att = (id: string, name: string): Attachment => ({
  id,
  name,
  type: "image/png",
  size: 1024,
});

const sendingIntent = (key: string, input: Said): Intent<Said, void> => ({
  key,
  input,
  phase: "sending",
});

const failedIntent = (key: string, input: Said, reason: string): Intent<Said, void> => ({
  key,
  input,
  phase: "failed",
  fault: { tag: "Network", reason, retryable: true },
});

test("pendingLines preserves replyTo and resolves remembered attachments until echoed", () => {
  const file = att("att-1", "shot.png");
  rememberAttachment(file);

  const says: Intent<Said, void>[] = [
    sendingIntent("k1", { id: "ch-1", text: "see attached", replyTo: 42, attachments: ["att-1", "att-missing"] }),
    failedIntent("k2", { id: "ch-1", text: "retry me" }, "offline"),
    sendingIntent("k3", { id: "ch-2", text: "other channel" }),
  ];

  const pending = pendingLines(says, "ch-1", []);
  expect(pending).toEqual([
    { key: "k1", text: "see attached", replyTo: 42, attachments: [file], state: "sending" },
    { key: "k2", text: "retry me", attachments: [], state: "failed", reason: "offline" },
  ]);

  // Once the server echoes k1, it drops from pendingLines.
  const afterEcho = pendingLines(says, "ch-1", [{ sendKey: "k1" }]);
  expect(afterEcho).toEqual([{ key: "k2", text: "retry me", attachments: [], state: "failed", reason: "offline" }]);
});

test("regression: activeChannelStopTarget scopes stop to active channel or DM worker without cross-channel misfire", () => {
  const chA = { id: "ch-a", type: "channel", name: "a" } as unknown as Channel;
  const chB = { id: "ch-b", type: "channel", name: "b" } as unknown as Channel;
  const dmWorker = { id: "dm-w1", type: "direct", members: ["user:self", "w1"] } as unknown as Channel;

  const orchBusyInA = {
    id: "orchestrator",
    profile: "orchestrator",
    role: "orchestrator",
    channel: "ch-a",
    phase: { _tag: "working", since: 1 },
  } as unknown as SessionView;
  const workerBusyInDm = { id: "w1", profile: "coder", role: "worker", channel: "dm-w1", phase: { _tag: "working", since: 2 } } as unknown as SessionView;

  expect(activeChannelStopTarget([orchBusyInA], chA, "orchestrator")).toBe("orchestrator");
  expect(activeChannelStopTarget([orchBusyInA], chB, "orchestrator")).toBeUndefined();
  expect(activeChannelStopTarget([orchBusyInA, workerBusyInDm], dmWorker, "orchestrator")).toBe("w1");
});

test("regression: drafts persist picked @mention tokens across channel switches", () => {
  drafts.text("ch-mentions", "@沈括，看看");
  drafts.picked("ch-mentions", [{ shown: "@沈括", token: "@agent:ext-arch" }]);
  drafts.flush();
  expect(draftOf("ch-mentions").picked).toEqual([{ shown: "@沈括", token: "@agent:ext-arch" }]);
  drafts.clear("ch-mentions");
  expect(draftOf("ch-mentions").picked).toEqual([]);
});
