import { expect, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Agent } from "@vibevalley/protocol";

import {
  expandPickedMentions,
  filterIssueMentions,
  formatCommentMentionsForDisplay,
  insertIssueMention,
  issueMentionOptions,
  typedIssueMention,
} from "./mentions";

const sampleAgents: readonly Agent[] = [
  {
    id: "coder-1",
    name: "鲁班",
    code: "LB",
    role: "worker",
    duty: "Rust & UI",
    runtime: "codex",
    enabled: true,
    builtin: false,
    builtInPrompt: false,
    memories: 0,
    skills: [],
  } as unknown as Agent,
  {
    id: "reviewer-1",
    name: "审查官",
    code: "RV",
    role: "worker",
    duty: "Code Review",
    runtime: "claude",
    enabled: true,
    builtin: false,
    builtInPrompt: false,
    memories: 0,
    skills: [],
  } as unknown as Agent,
];

test("typedIssueMention detects @mention query before caret while ignoring emails", () => {
  expect(typedIssueMention("请 @co", 5)).toEqual({ start: 2, query: "co" });
  expect(typedIssueMention("@", 1)).toEqual({ start: 0, query: "" });
  expect(typedIssueMention("foo@bar", 7)).toBeUndefined();
});

test("issue comment mentions filter, insert shown label, expand canonical token, and format display prose", () => {
  setLocale("zh");
  const opts = issueMentionOptions(sampleAgents);
  const filtered = filterIssueMentions(opts, "coder");
  expect(filtered.map((o) => o.token)).toEqual(["@agent:coder-1"]);

  const picked = filtered[0];
  const inserted = insertIssueMention("请 @co", 5, 2, picked.shown);
  expect(inserted.text).toBe("请 @鲁班 ");
  const wire = expandPickedMentions(`${inserted.text}看一下`, [{ shown: picked.shown, token: picked.token }]);
  expect(wire).toBe("请 @agent:coder-1 看一下");

  const rendered = formatCommentMentionsForDisplay(wire, (id) => (id === "coder-1" ? "鲁班" : id));
  expect(rendered).toBe("请 @鲁班 看一下");
});
