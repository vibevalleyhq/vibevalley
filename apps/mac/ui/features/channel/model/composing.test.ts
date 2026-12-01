import { expect, test } from "nsh/test";

import type { Attachment } from "@vibevalley/protocol";

import type { Intent } from "../../../infra/state/intent";
import { pendingLines, rememberAttachment, type Said } from "./composing";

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
