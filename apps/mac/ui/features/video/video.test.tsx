import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { HostVideoProject } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { formatTimecode, groupProjectFiles, slugifyProjectName, stepFrame } from "./model";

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

function sampleProject(root = "/Users/demo/vibevalley-dev/videos/demo-video", name = "Demo Video"): HostVideoProject {
  return {
    root,
    name,
    hasManifest: true,
    engineKind: "standalone",
    width: 960,
    height: 540,
    fps: 30,
    durationSecs: 6,
    entry: "scenes/intro.js",
    activeEntry: "scenes/intro.js",
    audioWav: undefined,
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

test("model formats timecode, steps frames, slugifies names, and groups project files cleanly", () => {
  expect(formatTimecode(0, 30)).toBe("00:00.00");
  expect(formatTimecode(1.5, 30)).toBe("00:01.15");
  expect(Math.abs(stepFrame(0, 1, 30, 3) - 1 / 30)).toBeLessThan(1e-5);
  expect(stepFrame(0, -1, 30, 3)).toBe(0);
  expect(slugifyProjectName("Demo Launch 2026!")).toBe("demo-launch-2026");
  expect(slugifyProjectName("产品发布宣传片")).toBe("产品发布宣传片");

  const grouped = groupProjectFiles(sampleProject().files, "spring");
  expect(grouped.scenes.map((f) => f.path)).toEqual(["scenes/spring.js"]);
  expect(grouped.audio).toHaveLength(0);
});

test("regression: /video creates project by name in default location, renders pure-Rust VvMotionStage, switches scenes, and exports MP4", async () => {
  setLocale("zh");
  const proj = sampleProject();
  const files = new Map<string, string>([
    ["scenes/intro.js", INTRO_JS],
    ["scenes/spring.js", SPRING_JS],
    ["dolly.json", JSON.stringify({ name: proj.name, fps: 30, width: 960, height: 540 })],
  ]);
  let pickFolderCalls = 0;
  let initPayload: { root?: string | null; name?: string | null } | undefined;
  let mp4ExportCount = 0;
  let svgExportCount = 0;
  let writtenPath: string | undefined;

  const fake = fakeHost(scenarios.typical, { route: "/video", locale: "zh" });
  fake.respond("host.videoDefaultRoot", () => ({
    root: "/Users/demo/vibevalley-dev/videos",
    projects: [],
  }));
  fake.respond("host.pickFolder", () => {
    pickFolderCalls += 1;
    return { path: proj.root, name: proj.name, git: false };
  });
  fake.respond("host.videoInit", (payload: { root?: string | null; name?: string | null }) => {
    initPayload = payload;
    return sampleProject(proj.root, payload.name ?? proj.name);
  });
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
  fake.respond("host.videoExportMp4", () => {
    mp4ExportCount += 1;
    return { saved: true, outPath: `${proj.root}/demo-video.mp4`, bytes: 128000, sha256: "c".repeat(64), frames: 180, durationSecs: 6 };
  });
  fake.respond("host.videoExportFrame", () => {
    svgExportCount += 1;
    return { saved: true, outPath: `${proj.root}/frame.svg`, bytes: 512, sha256: "b".repeat(64), frames: 1, durationSecs: null };
  });

  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 860,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: {
      ...fake.options,
      handlers: {
        ...fake.options.handlers,
        "dolly.catalog": () => ({
          ok: true,
          repoRoot: "",
          videosRoot: "/Users/demo/vibevalley-dev/videos",
          engineAvailable: false,
          projects: [],
        }),
        "dolly.perfSnapshot": () => ({
          activeFps: 60,
          responsiveness: {
            status: "healthy",
            activeRoute: "/video",
            hitchCount50ms: 0,
            severeFreezeCount200ms: 0,
            inputToPaint: { count: 2, meanMs: 6.2, p50Ms: 6.0, p95Ms: 8.4, p99Ms: 8.4, maxMs: 8.4 },
            heartbeatStalls: { count: 0, meanMs: 0, p50Ms: 0, p95Ms: 0, p99Ms: 0, maxMs: 0 },
            slowHostOps: { count: 0, meanMs: 0, p50Ms: 0, p95Ms: 0, p99Ms: 0, maxMs: 0 },
            recentOffenders: [],
          },
        }),
      },
    },
  });

  // Name-only creation in default location (never calls pickFolder).
  await fake.pumpUntil(app, () => app.count("id:video-empty-state") === 1);
  await app.press("id:video-empty-new-btn");
  await fake.pumpUntil(app, () => app.count("id:video-new-dialog") === 1);
  await app.type("id:video-new-name-input", "Demo Video");
  await fake.pumpUntil(app, () => app.texts().some((txt) => txt.includes("/Users/demo/vibevalley-dev/videos/demo-video")));
  await app.press("id:video-new-confirm-btn");

  // 3-pane workbench opens with pure-Rust GPUI `VvMotionStage` image (zero WebView).
  await fake.pumpUntil(app, () => app.count("id:video-left-pane") === 1 && app.count("id:motion-stage-image") === 1);
  expect(pickFolderCalls).toBe(0);
  expect(initPayload?.name).toBe("Demo Video");
  expect(initPayload?.root ?? null).toBeNull();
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

  // Create a new scene file directly in the project directory, then export MP4 (primary) and frame SVG (secondary).
  await app.press("id:video-new-scene-btn");
  await fake.pumpUntil(app, () => writtenPath === "scenes/scene-1.js" && app.texts().includes("scenes/scene-1.js"));

  await app.press("id:video-export-mp4-btn");
  await fake.pumpUntil(app, () => mp4ExportCount === 1);

  await app.press("id:video-export-svg-btn");
  await fake.pumpUntil(app, () => svgExportCount === 1);
});

test("regression: /video opens Dolly Studio for P932-asset-code, inspects outline nodes, monitors UI hitches, and exports MP4", async () => {
  setLocale("zh");
  const p932Root = "/Users/demo/dolly/src/projects/P932-asset-code";
  const p932Proj: HostVideoProject = {
    root: p932Root,
    name: "P932-asset-code",
    hasManifest: true,
    engineKind: "dollyTsx",
    width: 1920,
    height: 1080,
    fps: 60,
    durationSecs: 54.0,
    entry: "project.tsx",
    activeEntry: "scenes/S010-intro.tsx",
    audioWav: "/tmp/p932-voice.wav",
    scenes: [
      { id: "S010-intro", label: "S010-intro", file: "scenes/S010-intro.tsx", startSecs: 0, durationSecs: 8.5 },
      { id: "S011-mesh", label: "S011-mesh", file: "scenes/S011-mesh.tsx", startSecs: 8.5, durationSecs: 6.0 },
    ],
    audioTracks: [{ id: "audio-1", label: "voice.mp3", file: "assets/voice.mp3", startSecs: 0, gain: 1 }],
    files: [
      { path: "project.tsx", name: "project.tsx", kind: "Script", bytes: 1103, modifiedMs: SCENARIO_NOW },
      { path: "scenes/S010-intro.tsx", name: "S010-intro.tsx", kind: "Script", bytes: 4200, modifiedMs: SCENARIO_NOW },
      { path: "scenes/S011-mesh.tsx", name: "S011-mesh.tsx", kind: "Script", bytes: 3800, modifiedMs: SCENARIO_NOW },
      { path: "assets/voice.mp3", name: "voice.mp3", kind: "Audio", bytes: 8_000_000, modifiedMs: SCENARIO_NOW },
    ],
  };
  let openCalls = 0;
  let lastSeekFrame: number | null = null;
  let mp4ExportCount = 0;

  const fake = fakeHost(scenarios.typical, { route: "/video", locale: "zh" });
  fake.respond("host.videoDefaultRoot", () => ({
    root: "/Users/demo/vibevalley-dev/videos",
    projects: [],
  }));
  fake.respond("host.videoScan", () => p932Proj);
  fake.respond("host.videoReadFile", (payload: { path: string }) => ({
    path: payload.path,
    content: `// ${payload.path}\nexport default {};\n`,
    bytes: 32,
  }));
  fake.respond("host.videoExportMp4", () => {
    mp4ExportCount += 1;
    return { saved: true, outPath: `${p932Root}/p932-asset-code.mp4`, bytes: 4_500_000, sha256: "d".repeat(64), frames: 3240, durationSecs: 54 };
  });

  const app = await open("../../app/main.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "dark",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: {
      ...fake.options,
      handlers: {
        ...fake.options.handlers,
        "dolly.catalog": () => ({
          ok: true,
          repoRoot: "/Users/demo/dolly",
          videosRoot: "/Users/demo/vibevalley-dev/videos",
          engineAvailable: true,
          projects: [
            {
              name: "P932-asset-code",
              project: "src/projects/P932-asset-code/project.tsx",
              root: p932Root,
              entryPath: `${p932Root}/project.tsx`,
              engineKind: "dollyTsx",
              width: 1920,
              height: 1080,
              fps: 60,
              built: true,
              stale: false,
              isMain: false,
              blurb: "Asset Code GPU motion showcase",
              aspect: "16:9",
              posterPath: null,
              atlasPath: null,
              duration: 54.0,
              thumbsColumns: 4,
              thumbsRows: 3,
              thumbsTimes: [],
            },
          ],
        }),
        "dolly.openProject": () => {
          openCalls += 1;
          return {
            project: "src/projects/P932-asset-code/project.tsx",
            seconds: 54.0,
            frames: 3240,
            fps: 60,
            width: 1920,
            height: 1080,
            kind: "video",
            frame: 0,
            t: 0,
            drawMs: 3.4,
            scenes: [
              { name: "S010-intro", start: 0, duration: 8.5 },
              { name: "S011-mesh", start: 8.5, duration: 6.0 },
            ],
            outline: {
              kind: "video",
              nodes: [
                {
                  id: 1,
                  kind: "Scene",
                  key: "S010-intro",
                  bounds: { x: 0, y: 0, w: 1920, h: 1080 },
                  children: [
                    {
                      id: 2,
                      kind: "Text",
                      key: "headline",
                      bounds: { x: 120, y: 240, w: 960, h: 96 },
                      props: [{ name: "text", value: "Asset Code" }],
                    },
                  ],
                },
              ],
            },
          };
        },
        "dolly.seek": (payload: unknown) => {
          const data = payload as { frame?: number };
          if (typeof data.frame === "number") lastSeekFrame = data.frame;
          return { frame: data.frame ?? 0, t: (data.frame ?? 0) / 60, drawMs: 2.1 };
        },
        "dolly.setLoop": () => ({ loopEnabled: true }),
        "dolly.setMuted": () => ({ muted: false }),
        "dolly.activity": () => ({ looks: [], logs: [] }),
        "dolly.perfSnapshot": () => ({
          activeFps: 59.8,
          responsiveness: {
            status: "degraded",
            activeRoute: "/video",
            hitchCount50ms: 2,
            severeFreezeCount200ms: 0,
            inputToPaint: { count: 8, meanMs: 14.5, p50Ms: 9.2, p95Ms: 64.1, p99Ms: 64.1, maxMs: 64.1 },
            heartbeatStalls: { count: 1, meanMs: 72.0, p50Ms: 72.0, p95Ms: 72.0, p99Ms: 72.0, maxMs: 72.0 },
            slowHostOps: { count: 1, meanMs: 24.0, p50Ms: 24.0, p95Ms: 24.0, p99Ms: 24.0, maxMs: 24.0 },
            recentOffenders: [
              { seq: 1, kind: "sync_host_op", label: "host.videoScan", ms: 24.0, route: "/video", atMs: 1200, severe: false },
              { seq: 2, kind: "input_to_paint", label: "mouse_down", ms: 64.1, route: "/video", atMs: 1850, severe: false },
            ],
          },
        }),
      },
    },
  });

  // Gallery loads P932-asset-code from `dolly.catalog` and opens full native Dolly Studio.
  await fake.pumpUntil(app, () => app.count("id:video-gallery-card-P932-asset-code") === 1);
  await app.press("id:video-empty-recent-P932-asset-code");

  await fake.pumpUntil(
    app,
    () =>
      openCalls === 1 &&
      app.count("id:video-dolly-studio") === 1 &&
      app.count("id:video-dolly-viewport") === 1 &&
      app.count("id:video-dolly-timeline") === 1 &&
      app.count("id:video-metal-badge") === 1,
  );
  expect(app.texts()).toContain("Metal");
  expect(app.texts()).toContain("1920×1080 · 60fps");

  // Jump to S011-mesh via scene track chip -> calls `dolly.seek` at frame 510 (8.5s * 60fps).
  await app.press("id:video-track-scene-S011-mesh");
  await fake.pumpUntil(app, () => lastSeekFrame === 510 && app.texts().some((txt) => txt.includes("00:08.30")));

  // Open Inspector panel -> inspect outline node tree and select headline node #2.
  await app.press("id:video-toggle-editor-btn");
  await fake.pumpUntil(app, () => app.count("id:video-outline-node-2") === 1);
  await app.press("id:video-outline-node-2");
  await fake.pumpUntil(app, () => app.count("id:video-selected-node-card") === 1 && app.texts().includes("Asset Code"));

  // Open UI Responsiveness / Hitch Monitor popover -> verifies detected slowHostOp + input_to_paint offenders.
  await app.press("id:video-perf-badge");
  await fake.pumpUntil(app, () => app.count("id:video-perf-popover") === 1);
  expect(app.texts().some((txt) => txt.includes("host.videoScan"))).toBe(true);
  expect(app.texts().some((txt) => txt.includes("64.1ms"))).toBe(true);

  // Close popover by clicking badge again, then export MP4.
  await app.press("id:video-perf-badge");
  await fake.pumpUntil(app, () => app.count("id:video-perf-popover") === 0);
  await app.press("id:video-export-mp4-btn");
  await fake.pumpUntil(app, () => mp4ExportCount === 1);
});
