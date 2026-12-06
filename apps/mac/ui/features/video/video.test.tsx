import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { HostVideoProject } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { formatTimecode, groupProjectFiles, stepFrame } from "./model";

const INTRO_JS = `function scene(t) {
  const p = dolly.ease("cubicOut", Math.min(1, t / 2.0));
  return {
    width: 960,
    height: 540,
    duration: 3.0,
    background: "var(--vv-page)",
    root: {
      kind: "rect",
      id: "hero",
      x: 60 + p * 200,
      y: 120,
      width: 240,
      height: 120,
      radius: 16,
      fill: "var(--vv-accent)",
      label: "Intro"
    }
  };
}`;

const SPRING_JS = `scene(({ Layout, Rect, useTime, spring }) => {
  const t = useTime();
  const s = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.75, to: 1 }, t);
  return Layout({
    direction: "row",
    gap: 16,
    padding: 24,
    align: "center",
    justify: "center",
    children: [
      Rect({ id: "spring-card", width: 160, height: 84, radius: 12, scale: s, fill: "var(--vv-ok-soft)", stroke: "var(--vv-accent)", label: "Spring" })
    ]
  });
});`;

function sampleProject(root = "/tmp/demo-dolly-video"): HostVideoProject {
  return {
    root,
    name: "Demo Video",
    hasManifest: true,
    width: 960,
    height: 540,
    fps: 30,
    durationSecs: 6,
    entry: "scenes/intro.js",
    activeEntry: "scenes/intro.js",
    scenes: [
      { id: "intro", label: "Intro Card", file: "scenes/intro.js", startSecs: 0, durationSecs: 3 },
      { id: "spring", label: "Spring Trio", file: "scenes/spring.js", startSecs: 3, durationSecs: 3 },
    ],
    audioTracks: [{ id: "audio-1", label: "voiceover.wav", file: "audio/voiceover.wav", startSecs: 0, gain: 1 }],
    files: [
      { path: "dolly.json", name: "dolly.json", kind: "Manifest", bytes: 420, modifiedMs: SCENARIO_NOW },
      { path: "scenes/intro.js", name: "intro.js", kind: "Script", bytes: INTRO_JS.length, modifiedMs: SCENARIO_NOW },
      { path: "scenes/spring.js", name: "spring.js", kind: "Script", bytes: SPRING_JS.length, modifiedMs: SCENARIO_NOW },
      { path: "audio/voiceover.wav", name: "voiceover.wav", kind: "Audio", bytes: 65536, modifiedMs: SCENARIO_NOW },
    ],
  };
}

test("model formats timecode, steps frames, and groups project files cleanly", () => {
  expect(formatTimecode(0, 30)).toBe("00:00.00");
  expect(formatTimecode(1.5, 30)).toBe("00:01.15");
  expect(Math.abs(stepFrame(0, 1, 30, 3) - 1 / 30)).toBeLessThan(1e-5);
  expect(stepFrame(0, -1, 30, 3)).toBe(0);

  const grouped = groupProjectFiles(sampleProject().files, "spring");
  expect(grouped.scenes.map((f) => f.path)).toEqual(["scenes/spring.js"]);
  expect(grouped.audio).toHaveLength(0);
});

test("regression: /video standalone workbench initializes folder, renders pure-Rust VvMotionStage, switches scenes, steps frames, and exports SVG", async () => {
  setLocale("zh");
  const proj = sampleProject();
  const files = new Map<string, string>([
    ["scenes/intro.js", INTRO_JS],
    ["scenes/spring.js", SPRING_JS],
    ["dolly.json", JSON.stringify({ name: proj.name, fps: 30, width: 960, height: 540 })],
  ]);
  let exportCount = 0;
  let writtenPath: string | undefined;

  const fake = fakeHost(scenarios.typical, { route: "/video", locale: "zh" });
  fake.respond("host.pickFolder", () => ({ path: proj.root, name: proj.name, git: false }));
  fake.respond("host.videoInit", () => proj);
  fake.respond("host.videoScan", () => ({
    ...proj,
    files: [
      ...proj.files,
      ...(writtenPath
        ? [{ path: writtenPath, name: writtenPath.split("/").at(-1) ?? writtenPath, kind: "Script" as const, bytes: 200, modifiedMs: SCENARIO_NOW }]
        : []),
    ],
  }));
  fake.respond("host.videoReadFile", (payload: { path: string }) => {
    const content = files.get(payload.path) ?? INTRO_JS;
    return { path: payload.path, content, bytes: content.length };
  });
  fake.respond("host.videoWriteFile", (payload: { path: string; content: string }) => {
    writtenPath = payload.path;
    files.set(payload.path, payload.content);
    return { path: payload.path, bytes: payload.content.length, sha256: "a".repeat(64) };
  });
  fake.respond("host.videoExportFrame", () => {
    exportCount += 1;
    return { saved: true, outPath: `${proj.root}/frame.svg`, bytes: 512, sha256: "b".repeat(64) };
  });

  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 860,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:video-empty-state") === 1);
  await app.press("id:video-empty-new-btn");

  // 3-pane workbench opens with pure-Rust GPUI `VvMotionStage` image (zero WebView).
  await fake.pumpUntil(app, () => app.count("id:video-left-pane") === 1 && app.count("id:motion-stage-image") === 1);
  expect(app.count("id:video-timeline")).toBe(1);
  expect(app.count("id:video-editor-pane")).toBe(1);
  expect(app.texts()).toContain("scenes/intro.js");
  expect(app.texts()).toContain("voiceover.wav");

  // Wait for the transient init toast to auto-dismiss before pressing bottom timeline controls.
  await app.clock?.runFor(5000);
  await fake.pumpUntil(app, () => app.count("id:toast") === 0);

  // Switch scene from timeline track to QuickJS-JIT `spring.js` DSL scene.
  await app.press("id:video-track-scene-spring");
  await fake.pumpUntil(app, () => app.texts().includes("scenes/spring.js") && app.count("id:motion-stage-image") === 1);
  expect(app.count("id:video-scene-error")).toBe(0);

  // Step forward 1 frame & cycle rate to 2x.
  await app.press("id:video-step-fwd-btn");
  await fake.pumpUntil(app, () => app.texts().some((txt) => txt.includes("00:00.01")));
  await app.press("id:video-rate-btn");
  await fake.pumpUntil(app, () => app.texts().includes("2x"));

  // Create a new scene file directly in the project directory and export a deterministic SVG frame.
  await app.press("id:video-new-scene-btn");
  await fake.pumpUntil(app, () => writtenPath === "scenes/scene-1.js" && app.texts().includes("scenes/scene-1.js"));

  await app.press("id:video-export-svg-btn");
  await fake.pumpUntil(app, () => exportCount === 1);
});
