import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { fakeHost } from "../../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

test("Channel composer dictates speech via host.asr* and sends dictated message", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/chat", locale: "en" });
  let step = 0;
  let active = false;
  fake.respond("host.asrStart", () => {
    active = true;
    step = 0;
    return { phase: "listening", micLevel: 0.55, text: "", partial: "Check", problem: null };
  });
  fake.respond("host.asrState", () => {
    if (!active) return { phase: "idle", micLevel: 0, text: "Check the logs", partial: "", problem: null };
    step++;
    return {
      phase: "listening",
      micLevel: step % 2 === 0 ? 0.72 : 0.4,
      text: "Check",
      partial: "the logs",
      problem: null,
    };
  });
  fake.respond("host.asrStop", () => {
    active = false;
    return { phase: "idle", micLevel: 0, text: "Check the logs", partial: "", problem: null };
  });
  fake.respond("channel.message.send", () => null);

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:composer-dictate") === 1);

  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.count("id:composer-dictating") === 1);
  expect(app.count("id:composer-waveform")).toBe(1);
  expect(app.value("id:composer-input")).toBe("Check");

  await app.press("id:composer-dictate");
  await fake.pump(app);
  expect(app.count("id:composer-dictating")).toBe(0);
  expect(app.value("id:composer-input")).toBe("Check the logs");

  await app.press("id:send");
  await fake.pump(app);
  const sent = fake.calls.findLast((c) => c.op === "channel.message.send");
  expect(sent).toBeDefined();
  expect((sent!.payload as { text: string }).text).toBe("Check the logs");
});

test("Composer surfaces ASR refusal cleanly when voice transcription is unconfigured", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/chat", locale: "en" });
  fake.respond("host.asrStart", () => ({
    bizCode: 100004,
    message: "Bind an enabled connection to MOSS Live or Speech Transcription in AI services first",
    data: null,
  }));

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:composer-dictate") === 1);

  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.count("id:chat-problem") === 1);
  expect(app.texts().some((line) => line.includes("MOSS Live"))).toBe(true);
});

test("Composer distinguishes transcribing vs polishing phases and supports one-click revert to raw transcript", async () => {
  setLocale("zh");
  const fake = fakeHost(scenarios.typical, { route: "/chat", locale: "zh" });
  let phase: "listening" | "finishing" | "polishing" | "idle" = "listening";
  fake.respond("host.asrStart", () => {
    phase = "listening";
    return { phase: "listening", micLevel: 0.45, text: "呃那个", partial: "", problem: null };
  });
  fake.respond("host.asrStop", () => {
    phase = "finishing";
    return { phase: "finishing", micLevel: 0, text: "呃那个 我想看一下日志", partial: "", problem: null };
  });
  fake.respond("host.asrState", () => {
    if (phase === "finishing") {
      return { phase: "finishing", micLevel: 0, text: "呃那个 我想看一下日志", partial: "", problem: null };
    }
    if (phase === "polishing") {
      return { phase: "polishing", micLevel: 0, text: "呃那个 我想看一下日志", partial: "", problem: null };
    }
    if (phase === "idle") {
      return {
        phase: "idle",
        micLevel: 0,
        text: "我想看一下日志。",
        partial: "",
        rawText: "呃那个 我想看一下日志",
        problem: null,
      };
    }
    return { phase: "listening", micLevel: 0.5, text: "呃那个", partial: "我想看", problem: null };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:composer-dictate") === 1);

  // Pre-existing prefix to verify anchor splicing works across polish & raw revert.
  await app.type("id:composer-input", "备注：");
  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.count("id:composer-dictating") === 1);
  expect(app.count("id:composer-dictate-timer")).toBe(1);
  expect(app.texts()).toContain("0:00");
  expect(app.count("id:composer-waveform")).toBe(1);

  // Stop recording -> enters "识别中…" (finishing).
  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.texts().includes("识别中…"));
  expect(app.texts()).not.toContain("润色中…");

  // Transitions to "润色中…" (polishing).
  phase = "polishing";
  await fake.pumpUntil(app, () => app.texts().includes("润色中…"), 500);
  expect(app.texts()).not.toContain("识别中…");

  // Polishing finishes -> polished text applied and one-click revert pill appears.
  phase = "idle";
  await fake.pumpUntil(app, () => app.count("id:composer-dictate-revert") === 1, 500);
  expect(app.count("id:composer-dictating")).toBe(0);
  expect(app.value("id:composer-input")).toBe("备注：我想看一下日志。");

  // One-click revert restores the unpolished raw transcript while keeping the prefix.
  await app.press("id:composer-dictate-revert");
  await fake.pump(app);
  expect(app.value("id:composer-input")).toBe("备注：呃那个 我想看一下日志");
  expect(app.count("id:composer-dictate-revert")).toBe(0);
});

test("Composer hides raw revert when transcript is unchanged and clears revert on manual edit", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/chat", locale: "en" });
  let unchanged = true;
  fake.respond("host.asrStart", () => ({ phase: "listening", micLevel: 0.3, text: "Hello", partial: "", problem: null }));
  fake.respond("host.asrStop", () => {
    if (unchanged) {
      return { phase: "idle", micLevel: 0, text: "Hello", partial: "", rawText: "Hello", problem: null };
    }
    return { phase: "idle", micLevel: 0, text: "Hello, world.", partial: "", rawText: "um hello world", problem: null };
  });
  fake.respond("channel.message.send", () => null);

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:composer-dictate") === 1);

  // Unchanged polish result does not show revert button.
  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.count("id:composer-dictating") === 1);
  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.count("id:composer-dictating") === 0);
  expect(app.count("id:composer-dictate-revert")).toBe(0);

  // Send clears the composer, then a changed polish result shows revert and manual editing clears it.
  unchanged = false;
  await app.press("id:send");
  await fake.pumpUntil(app, () => app.value("id:composer-input") === "");
  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.count("id:composer-dictating") === 1);
  await app.press("id:composer-dictate");
  await fake.pumpUntil(app, () => app.count("id:composer-dictate-revert") === 1);
  expect(app.value("id:composer-input")).toBe("Hello, world.");

  await app.type("id:composer-input", "Hello, world!");
  await fake.pump(app);
  expect(app.count("id:composer-dictate-revert")).toBe(0);
});

test("Composer recording strip renders rolling multi-bar waveform, live timer, and stop button in Light, Dark, and reduceMotion", async () => {
  setLocale("en");
  for (const variant of [
    { colorScheme: "light" as const, motion: "system" as const },
    { colorScheme: "dark" as const, motion: "system" as const },
    { colorScheme: "dark" as const, motion: "off" as const },
  ]) {
    const fake = fakeHost(scenarios.typical, { route: "/chat", locale: "en", motion: variant.motion });
    let level = 0.0;
    fake.respond("host.asrStart", () => {
      level = 0.85;
      return { phase: "listening", micLevel: level, text: "", partial: "", problem: null };
    });
    fake.respond("host.asrState", () => ({ phase: "listening", micLevel: level, text: "", partial: "", problem: null }));
    fake.respond("host.asrStop", () => ({ phase: "idle", micLevel: 0, text: "", partial: "", problem: null }));

    const app = await open("../../../app/main.tsx", {
      width: 1200,
      height: 820,
      colorScheme: variant.colorScheme,
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });
    await fake.pumpUntil(app, () => app.count("id:composer-dictate") === 1);

    await app.press("id:composer-dictate");
    await fake.pumpUntil(app, () => app.count("id:composer-dictating") === 1);
    expect(app.count("id:composer-dictate-timer")).toBe(1);
    expect(app.texts()).toContain("0:00");
    expect(app.count("id:composer-waveform-bar-0")).toBe(1);
    expect(app.count("id:composer-waveform-bar-31")).toBe(1);

    const stripBox = app.layout("id:composer-dictating");
    const stopBox = app.layout("id:composer-dictate");
    const timerBox = app.layout("id:composer-dictate-timer");
    expect(stripBox).not.toBeNull();
    expect(stopBox).not.toBeNull();
    expect(timerBox).not.toBeNull();
    expect(timerBox!.x).toBeLessThan(stopBox!.x);

    if (variant.motion !== "off") {
      const clock = app.clock;
      if (!clock) throw new Error("composerAsr.test.tsx requires a virtual clock");
      // Advance clock with silence (0.0), pump it, then advance with speech (0.72) and verify rolling bars + timer 0:02.
      level = 0.0;
      await clock.fastForward(160);
      await fake.pump(app);
      await clock.fastForward(80);
      level = 0.72;
      await clock.fastForward(2_000);
      await fake.pump(app);
      await clock.fastForward(80);
      await fake.pumpUntil(app, () => app.texts().includes("0:02"));
      const quietBar = app.layout("id:composer-waveform-bar-30");
      const activeBar = app.layout("id:composer-waveform-bar-31");
      expect(quietBar).not.toBeNull();
      expect(activeBar).not.toBeNull();
      expect(quietBar!.height).toBe(3);
      expect(activeBar!.height).toBeGreaterThan(8);
    } else {
      // With reduceMotion off, waveform renders static quantized envelope without rolling timer.
      expect(app.layout("id:composer-waveform-bar-16")!.height).toBeGreaterThan(app.layout("id:composer-waveform-bar-0")!.height);
    }

    await app.press("id:composer-dictate");
    await fake.pumpUntil(app, () => app.count("id:composer-dictating") === 0);
  }
});
