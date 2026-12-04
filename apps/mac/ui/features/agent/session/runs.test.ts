import "../../../infra/polyfill";
import { expect, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { SessionEvent } from "@vibevalley/protocol";

import { setCoreBridgeForTest } from "../../../infra/rich";
import { collapsedStepSummary, collapsedSummaryText } from "./runs";

test("collapsedSummaryText and collapsedStepSummary preserve server text and apply context-update fallback", () => {
  setLocale("zh");
  expect(collapsedSummaryText("")).toBe(t("web.session.trajectory.contextUpdate"));
  expect(collapsedSummaryText(`#general:1 · w1 Ada #4: ${t("web.issue.error.missingApiKey")}`)).toBe(
    `#general:1 · w1 Ada #4: ${t("web.issue.error.missingApiKey")}`,
  );

  const userStep: SessionEvent = { seq: 1, type: "user/message", text: "Fix\n  timeout", time: 1_000, revision: 1 };
  expect(collapsedStepSummary(userStep, userStep.text)).toBe("Fix timeout");

  const restore = setCoreBridgeForTest({
    collapsedStepSummary: () => "帮我把登录超时修一下",
  });
  try {
    expect(collapsedStepSummary(userStep, "raw scaffolding")).toBe("帮我把登录超时修一下");
  } finally {
    restore();
  }
});
