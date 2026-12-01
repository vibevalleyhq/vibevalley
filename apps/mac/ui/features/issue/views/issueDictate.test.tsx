import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { fakeHost } from "../../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

test("Issue comment box dictates at the caret via host.asr*, shows time and level, and stops", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/issues/i18", locale: "en" });
  let active = false;
  fake.respond("host.asrStart", () => {
    active = true;
    return { phase: "listening", micLevel: 0.55, text: "", partial: "check", problem: null };
  });
  fake.respond("host.asrState", () =>
    active
      ? { phase: "listening", micLevel: 0.6, text: "check", partial: "the logs", problem: null }
      : { phase: "idle", micLevel: 0, text: "check the logs", partial: "", problem: null },
  );
  fake.respond("host.asrStop", () => {
    active = false;
    return { phase: "idle", micLevel: 0, text: "check the logs", partial: "", problem: null };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 950,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-comment-dictate") === 1);
  expect(app.count("id:issue-comment-dictate-timer")).toBe(0);

  await app.type("id:issue-comment-input", "Note:");
  await app.press("id:issue-comment-dictate");
  await fake.pumpUntil(app, () => app.count("id:issue-comment-dictate-timer") === 1);
  expect(app.count("id:issue-comment-dictate-waveform")).toBe(1);
  await fake.pumpUntil(app, () => app.value("id:issue-comment-input") === "Note: check the logs");

  await app.press("id:issue-comment-dictate");
  await fake.pumpUntil(app, () => app.count("id:issue-comment-dictate-timer") === 0);
  expect(app.value("id:issue-comment-input")).toBe("Note: check the logs");
  expect(fake.calls.some((c) => c.op === "host.asrStop")).toBe(true);
});
