import "../../../infra/polyfill";
import { afterEach, expect, test } from "nsh/test";

import { issueId } from "@vibevalley/protocol/schema";

import { setCoreBridgeForTest } from "../../../infra/rich";
import { sampleIssue } from "../../issue/model/issue.samples";
import { resolveIssueRef } from "./docOps";

let restore: (() => void) | undefined;
afterEach(() => {
  restore?.();
  restore = undefined;
});

test("regression: resolveIssueRef reads a reference the server's way, so i12 names the issue with id i12, not #12", () => {
  const twelve = { ...sampleIssue(12, "Twelve", "todo", "medium"), id: issueId("x12") };
  const read: string[] = [];
  // What crates/protocol IssueRef::parse answers for these references (pinned by its own Rust tests).
  restore = setCoreBridgeForTest({
    parseIssueRef: (raw) => {
      read.push(raw);
      if (raw === "#12") return { id: "12", number: 12 };
      return raw.trim() === "" ? null : { id: raw.trim() };
    },
  });
  expect(resolveIssueRef([twelve], "i12")).toBeUndefined();
  expect(resolveIssueRef([twelve], "issue-12")).toBeUndefined();
  expect(resolveIssueRef([twelve], "#12")?.id).toBe(twelve.id);
  expect(resolveIssueRef([twelve], "x12")?.id).toBe(twelve.id);
  expect(resolveIssueRef([twelve], " ")).toBeUndefined();
  expect(read).toEqual(["i12", "issue-12", "#12", "x12", " "]);
});
