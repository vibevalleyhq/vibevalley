import { expect, test } from "nsh/test";

import { LOCAL_USER_PARTICIPANT } from "@vibevalley/protocol";

import { partitionReactions } from "./MessageParts";

test("partitionReactions separates automated agent/session eye acks from human emoji reactions", () => {
  const result = partitionReactions([
    { emoji: "👀", by: ["agent:orchestrator", LOCAL_USER_PARTICIPANT, "s_123"] },
    { emoji: "👍", by: [LOCAL_USER_PARTICIPANT] },
  ]);
  expect(result.handedBy).toEqual(["agent:orchestrator", "s_123"]);
  expect(result.emojis).toEqual([
    { emoji: "👀", by: [LOCAL_USER_PARTICIPANT] },
    { emoji: "👍", by: [LOCAL_USER_PARTICIPANT] },
  ]);

  const onlyAgentAck = partitionReactions([{ emoji: "👀", by: ["agent:orchestrator"] }]);
  expect(onlyAgentAck.handedBy).toEqual(["agent:orchestrator"]);
  expect(onlyAgentAck.emojis).toEqual([]);
});
