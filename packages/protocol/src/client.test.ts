import { describe, expect, it } from "vite-plus/test";

import { BizCode } from "./api";
import { formatErrorDiagnostics, reasonOfError, traceIdOfError, VibeValleyApi, VibeValleyApiError } from "./client";
import type { Envelope } from "./endpoint";
import { type Link, trusted } from "./transport";

/** The API over a trusted link whose calls `answer` (op, input, options) with an envelope. */
const over = (answer: Link["call"]) =>
  VibeValleyApi.over(trusted({ call: answer, slice: () => () => {}, live: () => () => {}, subscribe: () => () => {} }).call);
const answering = (envelope: Envelope) => over(() => Promise.resolve(envelope));
const failure = async (envelope: Envelope) => {
  const error = await answering(envelope)
    .server.health.get()
    .catch((e: unknown) => e);
  expect(error).toBeInstanceOf(VibeValleyApiError);
  return error as VibeValleyApiError;
};

describe("the API client over a transport", () => {
  it("calls each op by name with its input, and opens a success envelope as it comes", async () => {
    const calls: [string, unknown][] = [];
    const payload = { ok: true, version: "native" };
    const api = over((op, input) => {
      calls.push([op, input]);
      return Promise.resolve(op === "server.health.get" ? { bizCode: 0, message: "ok", data: payload } : { bizCode: 0, message: "ok" });
    });
    // The transport already holds the answer to its type: the client hands on the same object, not a copy.
    expect(await api.server.health.get()).toBe(payload);
    expect(await api.session.stop({ id: "s1" })).toBeUndefined();
    expect(calls).toEqual([
      ["server.health.get", undefined],
      ["session.stop", { id: "s1" }],
    ]);
  });

  it("turns a six-digit BizCode refusal and its remediation detail into a VibeValleyApiError", async () => {
    const error = await failure({ bizCode: BizCode.IssueNotFound, message: "没有这张工单", error: { next: [{ say: "看工单", run: ["issue", "list"] }] } });
    expect([error.status, error.bizCode, error.tag, error.reason]).toEqual([404, BizCode.IssueNotFound, "Missing", "没有这张工单"]);
    expect(error.error).toEqual({ next: [{ say: "看工单", run: ["issue", "list"] }] });

    const voice = await failure({ bizCode: BizCode.VoiceUnavailable, message: "语音未配置", error: { settings: "models" } });
    expect([voice.status, voice.tag, voice.error]).toEqual([503, "VoiceUnavailable", { settings: "models" }]);
  });

  it("reads a refusal with an unregistered bizCode as an internal error that keeps its message", async () => {
    const error = await failure({ bizCode: 999999, message: "unexpected" });
    expect([error.status, error.bizCode, error.tag, error.reason]).toEqual([500, BizCode.InternalError, "InternalError", "unexpected"]);
  });

  it("regression: per-request cancellation reaches the transport without canceling another request", async () => {
    const signals: (AbortSignal | undefined)[] = [];
    const api = over((_op, _input, options) => {
      const signal = options?.signal;
      signals.push(signal);
      return signal
        ? new Promise((_resolve, reject) => signal.addEventListener("abort", () => reject(signal.reason), { once: true }))
        : Promise.resolve({ bizCode: 0, message: "ok", data: { ok: true, version: "test" } });
    });
    const controller = new AbortController();
    const pending = api.server.health.get({ signal: controller.signal });
    const rejected = expect(pending).rejects.toMatchObject({ name: "AbortError" });
    controller.abort();
    await rejected;
    expect(await api.server.health.get()).toEqual({ ok: true, version: "test" });
    expect(signals).toEqual([controller.signal, undefined]);
  });

  it("propagates Envelope.traceId into VibeValleyApiError, reasonOfError, and formatErrorDiagnostics", async () => {
    const traceId = "01ARZ3NDEKTSV4RRFFQ69G5FAV";
    const error = await failure({ bizCode: BizCode.IssueNotFound, message: "not found", traceId });
    expect(error.traceId).toBe(traceId);
    expect(traceIdOfError(error)).toBe(traceId);
    expect(reasonOfError(error)).toBe(`not found (trace: ${traceId})`);
    const diag = formatErrorDiagnostics(error);
    expect(diag).toContain(`traceId: ${traceId}`);
    expect(diag).toContain(`bizCode: ${BizCode.IssueNotFound}`);
  });
});
