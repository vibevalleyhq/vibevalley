import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { fakeHost, type FakeHost } from "../../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

async function mountVoiceSettings(
  options: { route?: string; locale?: "en" | "zh"; colorScheme?: "light" | "dark"; motion?: "off" | "on" | "system" } = {},
  configure?: (fake: FakeHost) => void,
) {
  const locale = options.locale ?? "en";
  setLocale(locale);
  const fake = fakeHost(scenarios.typical, {
    route: options.route ?? "/settings/voice",
    locale,
    ...(options.motion ? { motion: options.motion } : {}),
  });
  let voiceState = {
    phase: "idle" as "idle" | "connecting" | "live" | "stopping",
    muted: false,
    micLevel: 0,
    problem: null as string | null,
    heard: "",
    said: "",
  };
  fake.respond("host.voiceStart", () => {
    voiceState = {
      phase: "live",
      muted: false,
      micLevel: 0.68,
      problem: null,
      heard: "How many issues?",
      said: "Two issues are in progress.",
    };
    return voiceState;
  });
  fake.respond("host.voiceState", () => voiceState);
  fake.respond("host.voiceMute", (p: { muted: boolean }) => {
    voiceState = { ...voiceState, muted: p.muted, micLevel: p.muted ? 0 : 0.68 };
    return voiceState;
  });
  fake.respond("host.voiceStop", () => {
    voiceState = { phase: "idle", muted: false, micLevel: 0, problem: null, heard: "", said: "" };
    return voiceState;
  });
  configure?.(fake);

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: options.colorScheme ?? "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:voice-config") === 1);
  return { app, fake };
}

test("Voice Stage renders Orb, Waveform, MOSS Live stage, and read-only binding summary without duplicate key/select inputs in Light and Dark themes", async () => {
  for (const colorScheme of ["light", "dark"] as const) {
    const { app, fake } = await mountVoiceSettings({ colorScheme, locale: "en" });
    expect(app.count("id:voice-orb")).toBe(1);
    expect(app.count("id:native-call-waveform")).toBe(1);
    expect(app.count("id:voice-config-group")).toBe(1);
    expect(app.count("id:voice-binding-live")).toBe(1);
    expect(app.count("id:voice-binding-speech")).toBe(1);
    expect(app.count("id:voice-binding-transcription")).toBe(1);
    expect(app.count("id:voice-go-models")).toBe(1);
    // Provider API key and model dropdowns live solely in Models & Voice policy/provider tabs.
    expect(app.count("id:voice-key-row")).toBe(0);
    expect(app.count("id:voice-live-model")).toBe(0);
    expect(app.count("id:voice-speech-model")).toBe(0);
    expect(app.count("id:voice-transcription-model")).toBe(0);

    await app.press("id:native-call-start");
    await fake.pumpUntil(app, () => app.count("id:native-call-heard") === 1);
    expect(app.texts()).toContain("How many issues?");
    expect(app.texts()).toContain("Two issues are in progress.");
    expect(app.count("id:native-call-waveform-bar-0")).toBe(1);
    expect(app.count("id:native-call-waveform-bar-17")).toBe(1);
    expect(app.layout("id:native-call-waveform-bar-17")!.height).toBeGreaterThan(6);

    await app.press("id:native-call-mute");
    await fake.pump(app);
    expect(fake.calls.some((c) => c.op === "host.voiceMute")).toBe(true);
    expect(app.layout("id:native-call-waveform-bar-17")!.height).toBe(4);

    await app.press("id:native-call-stop");
    await fake.pump(app);
    expect(fake.calls.some((c) => c.op === "host.voiceStop")).toBe(true);
  }
});

test("Voice Stage respects reduceMotion off, previews voice catalog, and navigates to Scene Policy via manage link", async () => {
  const { app, fake } = await mountVoiceSettings({ route: "/settings/voice", locale: "en", motion: "off" }, (f) => {
    f.respond("provider.get", () => ({
      revision: 3,
      connections: [{ id: "moss", name: "MOSS", adapter: "moss", enabled: true, key: { source: "settings", hint: "…1234" }, models: [] }],
      orchestrator: null,
      polish: null,
      image: null,
      understanding: null,
      speech: { connection: "moss", model: "moss-tts-1.5-flash" },
      speakers: null,
      voiceDesign: null,
      transcription: { connection: "moss", model: "moss-transcribe-diarize-pro" },
      live: { connection: "moss", model: "moss-live-1.0" },
      vision: null,
      scenePolicies: [],
      chat: { ready: false, missing: "deepseekKey" },
    }));
    f.respond("provider.voice.list", () => ({
      voices: [
        { id: "v-1", name: "Ash" },
        { id: "v-2", name: "Cedar" },
      ],
      hasMore: false,
    }));
  });

  expect(app.count("id:voice-orb")).toBe(1);
  expect(app.count("id:native-call-waveform")).toBe(1);
  await fake.pumpUntil(app, () => app.count("id:voice-catalog-row") === 1 && app.texts().includes("Ash"));
  expect(app.texts()).toContain("MOSS · moss-live-1.0");
  expect(app.texts()).toContain("MOSS · moss-tts-1.5-flash");
  expect(app.texts()).toContain("MOSS · moss-transcribe-diarize-pro");
  expect(app.texts()).toContain("Cedar");

  await app.press("id:native-call-start");
  await fake.pumpUntil(app, () => app.count("id:native-call-heard") === 1);
  const centerHeight = app.layout("id:native-call-waveform-bar-9")!.height;
  const edgeHeight = app.layout("id:native-call-waveform-bar-0")!.height;
  expect(centerHeight).toBeGreaterThan(edgeHeight);

  await app.press("id:voice-go-models");
  await fake.pumpUntil(app, () => app.count("id:model-providers-form") === 1);
});
