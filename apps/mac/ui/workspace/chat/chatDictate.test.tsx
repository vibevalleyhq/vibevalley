import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import "@vibevalley/i18n/catalogs";

type App = Awaited<ReturnType<typeof open>>;

async function until(app: App, done: () => boolean, rounds = 40) {
  for (let i = 0; i < rounds && !done(); i++) await app.wait(80);
  expect(done()).toBe(true);
}

test("Workspace chat box dictates at the caret via host.asr*, shows time and level, and stops", async () => {
  const app = await open("./chatDictate.story.tsx", { width: 720, height: 320, colorScheme: "light", platform: "macos" });
  await app.waitFor("id:chat-dictate");
  expect(app.count("id:chat-dictate-timer")).toBe(0);

  await app.type("id:chat-composer-input", "Please");
  await app.press("id:chat-dictate");
  await app.waitFor("id:chat-dictate-timer");
  expect(app.count("id:chat-dictate-waveform")).toBe(1);
  await until(app, () => app.value("id:chat-composer-input") === "Please check the logs");

  await app.press("id:chat-dictate");
  await until(app, () => app.count("id:chat-dictate-timer") === 0);
  expect(app.value("id:chat-composer-input")).toBe("Please check the logs");

  await app.press("id:chat-send");
  await until(app, () => app.value("id:chat-composer-input") === "");
});
