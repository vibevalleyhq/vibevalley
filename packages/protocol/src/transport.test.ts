import { describe, expect, it } from "vite-plus/test";

import { BizCode } from "./api";
import type { Envelope } from "./endpoint";
import { type Link, type Rejection, validated } from "./transport";

/** A raw link: each op answers with `answers[op]`, and the test pushes frames by hand. */
function rawLink(answers: Record<string, Envelope>) {
  const pushes: { slice?: (data: unknown) => void; live?: (event: unknown) => void; sub?: (event: unknown) => void } = {};
  const link: Link = {
    call: (op) => Promise.resolve(answers[op] ?? { bizCode: BizCode.RouteNotFound, message: op }),
    slice: (_kind, on) => {
      pushes.slice = (data) => on(data);
      return () => {};
    },
    live: (on) => {
      pushes.live = (event) => on(event);
      return () => {};
    },
    subscribe: (_name, _payload, on) => {
      pushes.sub = (event) => on(event);
      return () => {};
    },
  };
  return { link, pushes };
}

describe("validated: what wraps a transport from outside the process", () => {
  it("regression: decodes a call's data by its op's generated result, keeping the approval's JSON argument text", async () => {
    const approval = { id: "c1", taskId: "t1", toolCallId: "call1", toolName: "issue_create", reason: "requires review", requestedAtMs: 10 };
    const argumentsJson = '{ "title": "Review", "priority": 1.0, "labels": ["ui"] }';
    const rejections: Rejection[] = [];
    const listing = (args: unknown) =>
      validated(rawLink({ "session.approval.list": { bizCode: 0, message: "ok", data: [{ ...approval, argumentsJson: args }] } }).link, (r) =>
        rejections.push(r),
      ).call("session.approval.list", {});
    expect(await listing(argumentsJson)).toEqual({ bizCode: 0, message: "ok", data: [{ ...approval, argumentsJson }] });
    const wrong = await listing({ title: "Review" });
    expect(wrong.bizCode).toBe(BizCode.InternalError);
    expect(wrong.message).toMatch(/argumentsJson/u);
    expect(rejections.map((r) => [r.stream, r.topic])).toEqual([["call", "session.approval.list"]]);
  });

  it("passes refusals and void answers on untouched", async () => {
    const refusal: Envelope = { bizCode: BizCode.IssueNotFound, message: "missing" };
    const t = validated(rawLink({ "issue.get": refusal, "session.stop": { bizCode: 0, message: "ok" } }).link);
    expect(await t.call("issue.get", { id: "i1" })).toEqual(refusal);
    expect(await t.call("session.stop", { id: "s1" })).toEqual({ bizCode: 0, message: "ok" });
  });

  it("drops and reports slice, live and subscription frames that do not decode, and passes the rest on", () => {
    const { link, pushes } = rawLink({});
    const rejections: Rejection[] = [];
    const t = validated(link, (r) => rejections.push(r));
    const seen: unknown[] = [];
    t.slice("ops", (data) => seen.push(data));
    t.live((event) => seen.push(event));
    t.subscribe(
      "channel.reports",
      {},
      (event) => seen.push(event),
      () => {},
    );

    pushes.slice?.({ seq: "one", crons: "none" });
    pushes.live?.({ type: "nothing-like-it" });
    pushes.sub?.({ _tag: "nope" });
    expect(seen).toEqual([]);
    expect(rejections.map((r) => [r.stream, r.topic])).toEqual([
      ["slice", "ops"],
      ["live", "live"],
      ["subscribe", "channel.reports"],
    ]);

    const notice = { type: "notice", at: 1, level: "info", text: "hello" };
    pushes.live?.(notice);
    expect(seen).toEqual([notice]);
  });
});
