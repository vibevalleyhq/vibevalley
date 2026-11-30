import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

async function feed() {
  setLocale("en");
  return open("./chatFeed.story.tsx", { width: 900, height: 1400, colorScheme: "light", platform: "macos" });
}

test("an edit is one line with its line counts and opens to this edit's own patch", async () => {
  const app = await feed();
  expect(app.count("id:chat-tool-1")).toBe(1);
  expect(app.shows("id:chat-tool-1 >> text:+1")).toBe(true);
  expect(app.shows("id:chat-tool-1 >> text:−1")).toBe(true);
  expect(app.count("id:chat-tool-patch")).toBe(0);
  await app.press("id:chat-tool-toggle-1");
  await app.waitFor("id:chat-tool-patch");
  expect(app.texts()).not.toContain("{}");
});

test("a failed shell command opens as a terminal block with its output and exit code", async () => {
  const app = await feed();
  expect(app.shows(`id:chat-tool-2 >> text:${t("web.shell.chat.toolExit", { code: 101 })}`)).toBe(true);
  // A failure opens by itself.
  expect(app.count("id:chat-tool-terminal")).toBe(1);
  expect(app.shows("id:chat-tool-terminal >> text:$ cargo test -p demo")).toBe(true);
  expect(app.texts()).toContain("error: test failed");
});

test("a subagent folds its steps under one line and opens to its brief, steps and result", async () => {
  const app = await feed();
  expect(app.count("id:chat-subagent-3")).toBe(1);
  expect(app.shows("id:chat-subagent-3 >> text:Find callers")).toBe(true);
  expect(app.shows(`id:chat-subagent-3 >> text:${t("web.shell.chat.activitySteps", { n: 2 })}`)).toBe(true);
  // Its steps are not in the feed on their own.
  expect(app.count("id:chat-tool-4")).toBe(0);
  await app.press("id:chat-subagent-toggle-3");
  await app.waitFor("id:chat-subagent-body-3");
  expect(app.count("id:chat-subagent-steps-3 >> id:chat-tool-4")).toBe(1);
  expect(app.count("id:chat-subagent-steps-3 >> id:chat-tool-5")).toBe(1);
  expect(app.texts()).toContain("List every caller of foo()");
  expect(app.count("id:chat-subagent-result-3")).toBe(1);
});

test("permission cards read as a command line or key/value lines, never raw JSON", async () => {
  const app = await feed();
  expect(app.shows("id:chat-permission-p-bash >> id:chat-permission-command")).toBe(true);
  expect(app.texts().join("\n")).toContain("rm -rf build");
  expect(app.shows("id:chat-permission-p-fetch >> id:chat-permission-fields")).toBe(true);
  expect(app.texts().some((line) => line.includes('{"'))).toBe(false);
  await app.press("id:chat-permission-once-p-bash");
  await app.waitFor("text:p-bash:allowOnce");
});

test("terminal block exposes command copy button, errors classify and retry, and denied tools show Denied", async () => {
  const app = await feed();
  expect(app.count("id:chat-tool-terminal-copy")).toBe(1);
  expect(app.shows(`id:chat-error-category-9 >> text:${t("web.shell.chat.errorCategoryRateLimit")}`)).toBe(true);
  expect(app.count("id:chat-retry-countdown-8")).toBe(1);
  expect(app.shows(`id:chat-permission-resolved-10 >> text:${t("web.shell.chat.permissionDenied")}`)).toBe(true);
  expect(app.shows(`id:chat-tool-11 >> text:${t("web.shell.chat.permissionDenied")}`)).toBe(true);

  await app.press("id:chat-error-retry-9");
  await app.waitFor("text:retry-error");

  await app.type("id:chat-permission-reason-p-fetch", "unsafe url");
  await app.press("id:chat-permission-deny-p-fetch");
  await app.waitFor("text:p-fetch:deny:unsafe url");
});
