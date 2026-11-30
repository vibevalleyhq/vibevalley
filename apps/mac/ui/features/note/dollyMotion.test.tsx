import "../../infra/polyfill";
import { describe, expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { LOCAL_USER_PARTICIPANT, type DocBlock, type Note } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { fakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { buildDollyWebViewHtml, detectUnsupportedDollyConstruct, DOLLY_TEMPLATES } from "./dolly/dollyWebRuntime";

describe("dollyWebRuntime: 2D + SVG subset, CSP, size budget, and 3D/Metal guard", () => {
  test("rejects 3D and Metal constructs while allowing valid 2D JSON and @dolly/2d scripts", () => {
    for (const bad of [
      '{"root":{"kind":"node3d"}}',
      '{"root":{"kind":"camera3d"}}',
      "scene(({ dolly3d }) => dolly3d())",
      '{"renderer":"dolly-3d","root":{"kind":"node"}}',
      '{"renderer":"dolly-raster","root":{"kind":"node"}}',
      "const shader = 'blur.metal';",
      "enable VideoToolbox export",
      '{"root":{"kind":"mesh"}}',
    ]) {
      expect(detectUnsupportedDollyConstruct(bad)).toBeDefined();
      const res = buildDollyWebViewHtml({ source: bad, dark: false });
      expect(res.valid).toBe(false);
      expect(res.error).toBeDefined();
      expect(res.html).toContain("connect-src 'none'");
    }

    for (const tpl of DOLLY_TEMPLATES) {
      const res = buildDollyWebViewHtml({
        source: tpl.source,
        durationSecs: tpl.durationSecs,
        dark: false,
      });
      expect(res.valid).toBe(true);
      expect(res.error).toBeUndefined();
      expect(res.html).toContain("connect-src 'none'");
      expect(res.html).toContain("PingFang SC");
      expect(res.html).not.toContain("https://");
      expect(new TextEncoder().encode(res.html).length).toBeLessThan(16 * 1024);
    }

    const flowRes = buildDollyWebViewHtml({ source: DOLLY_TEMPLATES[0].source, dark: true });
    expect(flowRes.markers.length).toBeGreaterThanOrEqual(4);
    expect(flowRes.durationSecs).toBe(3);
  });
});

describe("DollyMotionBlockView: native transport controls, guard banner, and template editing", () => {
  test("renders transport controls, applies templates, and surfaces 3D/Metal guard banner", async () => {
    setLocale("en");
    const docNote: Note = {
      id: noteId("note-dolly-doc"),
      title: "Dolly Motion Doc",
      noteType: "doc",
      sortOrder: 1,
      by: LOCAL_USER_PARTICIPANT,
      byName: "You",
      version: 1,
      seq: 1,
      versions: [],
      at: SCENARIO_NOW - 60_000,
      updated: SCENARIO_NOW - 60_000,
    };

    const blocks: DocBlock[] = [
      {
        id: "ms_1",
        type: "motionScene",
        title: "Flow Demo",
        durationSecs: 3,
        posterTimeSecs: 0.5,
        height: 220,
        autoplay: false,
        loopPlayback: true,
        source: DOLLY_TEMPLATES[0].source,
      },
      {
        id: "ms_bad",
        type: "motionScene",
        title: "Blocked 3D",
        durationSecs: 2,
        posterTimeSecs: 0,
        height: 180,
        source: '{"root":{"kind":"camera3d"}}',
      },
    ];

    const fake = fakeHost(scenarios.typical, { route: `/notes/${docNote.id}`, locale: "en" });
    for (const [op, answer] of Object.entries(noteResponses)) {
      fake.respond(op, answer);
    }
    fake.respond("note.get", () => docNote);
    fake.respond("note.list", () => [docNote]);
    fake.respond("note.doc.view", () => ({
      noteId: docNote.id,
      title: docNote.title,
      slideCount: 1,
      wordCount: 8,
      extractedLinks: [],
      blocks,
    }));

    const app = await open("../../app/main.tsx", {
      width: 1280,
      height: 800,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });

    await fake.pumpUntil(app, () => app.count("id:doc-dolly-block-ms_1") === 1);
    expect(app.count("id:doc-dolly-webview-ms_1")).toBe(1);
    expect(app.count("id:doc-dolly-play-ms_1")).toBe(1);
    expect(app.count("id:doc-dolly-scrub-ms_1")).toBe(1);
    expect(app.count("id:doc-dolly-invalid-ms_1")).toBe(0);
    expect(app.count("id:doc-dolly-invalid-ms_bad")).toBe(1);
    expect(app.texts()).toContain("0.5s / 3.0s");
    expect(app.texts()).toContain("Only 2D + SVG subset is supported; 3D and Metal constructs are blocked");

    await app.press("id:doc-dolly-play-ms_1");
    expect(app.texts()).toContain("Pause");

    await app.press("id:doc-dolly-rate-ms_1");
    expect(app.texts()).toContain("2x");

    await app.press("id:doc-dolly-toggle-edit-ms_1");
    expect(app.count("id:doc-dolly-editor-panel-ms_1")).toBe(1);

    await app.press("id:doc-dolly-template-spring-ms_1");
    await fake.pumpUntil(app, () => app.texts().some((txt) => txt.includes("scene(({")));
    expect(app.texts()).toContain("0.5s / 2.5s");
  });
});

describe("PresenterPage: embed and motionScene slide rendering", () => {
  test("renders embed and motionScene blocks inside PresenterSlideBlock", async () => {
    setLocale("en");
    const presNote: Note = {
      id: noteId("note-pres-dolly"),
      title: "Motion & Embed Deck",
      noteType: "doc",
      sortOrder: 1,
      by: LOCAL_USER_PARTICIPANT,
      byName: "You",
      version: 1,
      seq: 1,
      versions: [],
      at: SCENARIO_NOW - 60_000,
      updated: SCENARIO_NOW - 60_000,
    };

    const fake = fakeHost(scenarios.typical, { route: `/present?note=${presNote.id}&v=1`, locale: "en" });
    for (const [op, answer] of Object.entries(noteResponses)) {
      fake.respond(op, answer);
    }
    fake.respond("note.get", () => presNote);
    fake.respond("note.list", () => [presNote]);
    fake.respond("note.doc.view", () => ({
      noteId: presNote.id,
      title: presNote.title,
      slideCount: 1,
      wordCount: 12,
      extractedLinks: [],
      blocks: [
        { id: "h1", type: "heading", level: 1, text: "Stage Overview" },
        {
          id: "emb_s1",
          type: "embed",
          url: "https://vibevalley.dev",
          mode: "card",
          meta: {
            provider: "web",
            canonicalUrl: "https://vibevalley.dev",
            title: "VibeValley Docs",
          },
        },
        {
          id: "ms_s1",
          type: "motionScene",
          title: "Flow Pulse",
          durationSecs: 3,
          posterTimeSecs: 1,
          height: 220,
          source: DOLLY_TEMPLATES[0].source,
        },
      ],
    }));

    const app = await open("../../app/main.tsx", {
      width: 1280,
      height: 800,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });

    await fake.pumpUntil(app, () => app.count("id:presenter-block-motionScene-ms_s1") === 1);
    expect(app.count("id:presenter-block-embed-emb_s1")).toBe(1);
    expect(app.count("id:doc-embed-emb_s1")).toBe(1);
    expect(app.count("id:doc-dolly-block-ms_s1")).toBe(1);
    expect(app.count("id:doc-dolly-webview-ms_s1")).toBe(1);
  });
});
