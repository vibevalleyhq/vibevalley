import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocBlock } from "@vibevalley/protocol";

import { fakeHost, type FakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

const SAMPLE_SVG =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 200"><rect data-node="gateway" data-step="1" x="24" y="64" width="150" height="60" rx="10" fill="var(--vv-surface)" stroke="var(--vv-line)" stroke-width="1.5"/><rect data-node="outbox" data-step="2" x="240" y="64" width="160" height="60" rx="10" fill="var(--vv-surface)" stroke="var(--vv-accent)" stroke-width="2"/></svg>';

const SAMPLE_WIDGET_SPEC = [
  JSON.stringify({ op: "state_init", state: { turbo: false, tone: "accent", selectedNode: "gateway" } }),
  JSON.stringify({
    op: "set_node",
    root: true,
    node: { id: "sw_turbo", kind: "switch", bind: "turbo", label: "Turbo Mode" },
  }),
  JSON.stringify({ op: "done" }),
].join("\n");

async function mountBlocks(blocks: readonly DocBlock[], configure?: (fake: FakeHost) => void) {
  const fake = fakeHost(scenarios.typical, { route: "/notes/art-login", locale: "en" });
  for (const [op, answer] of Object.entries(noteResponses)) {
    fake.respond(op, answer);
  }
  fake.respond("note.doc.view", () => ({
    noteId: "art-login",
    title: "Issue #196 Spec",
    blocks,
    slideCount: 1,
    wordCount: 24,
    extractedLinks: [],
  }));
  configure?.(fake);
  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:note-header") === 1);
  return { app, fake };
}

test("SvgArtifactBlockView renders stepper, annotation card, linked GenUI widget, and source editor", async () => {
  setLocale("en");
  const { app, fake } = await mountBlocks([
    { id: "b_h1", type: "heading", level: 1, text: "Stage" },
    {
      id: "b_svg",
      type: "svgArtifact",
      title: "Outbox Pipeline",
      svgMarkup: SAMPLE_SVG,
      steps: [
        { step: 1, title: "Ingress", summary: "Boundary decode", focusNodes: ["gateway"] },
        { step: 2, title: "Outbox Tx", summary: "Atomic write", focusNodes: ["outbox"] },
      ],
      annotations: [
        {
          nodeId: "gateway",
          title: "Gateway Node",
          detail: "Decodes once at boundary",
          badge: "HTTP/IPC",
          link: "/notes/art-login",
          statePatchJson: '{"turbo":false}',
        },
        {
          nodeId: "outbox",
          title: "Outbox Node",
          detail: "Writes DB and outbox atomically",
          badge: "WAL",
          statePatchJson: '{"turbo":true}',
        },
      ],
      widgetSpec: SAMPLE_WIDGET_SPEC,
    },
  ]);

  await fake.pumpUntil(app, () => app.count("id:doc-svg-stage-b_svg") === 1);
  expect(app.count("id:doc-svg-step-b_svg-0")).toBe(1);
  expect(app.count("id:doc-svg-step-b_svg-1")).toBe(1);
  expect(app.count("id:doc-svg-step-b_svg-2")).toBe(1);
  expect(app.count("id:doc-svg-annotation-b_svg")).toBe(1);
  expect(app.count("id:doc-svg-widget-b_svg")).toBe(1);
  expect(app.texts()).toContain(t("web.note.svgStage.selectNodeHint"));

  await app.press("id:doc-svg-step-b_svg-2");
  await fake.pump(app);
  const step2Texts = app.texts().join("\n");
  expect(step2Texts).toContain("Outbox Node");
  expect(step2Texts).toContain("Writes DB and outbox atomically");

  await app.press("id:doc-svg-node-chip-b_svg-gateway");
  await fake.pump(app);
  const gwTexts = app.texts().join("\n");
  expect(gwTexts).toContain("Gateway Node");
  expect(gwTexts).toContain("HTTP/IPC");

  await app.press("id:doc-svg-toggle-edit-b_svg");
  await fake.pumpUntil(app, () => app.count("id:doc-svg-editor-b_svg") === 1);
  expect(app.count("id:doc-svg-source-input-b_svg")).toBe(1);
  expect(app.count("id:doc-svg-widget-input-b_svg")).toBe(1);
});

test("RichEmbedBlockView renders Twitter zero-WebView card, click-to-load facades, max 2 players, and bookmark/prose upgrades", async () => {
  setLocale("en");

  const { app, fake } = await mountBlocks(
    [
      {
        id: "b_tw",
        type: "embed",
        url: "https://x.com/lucasay/status/1900000000000001",
        mode: "card",
        meta: {
          provider: "twitter",
          canonicalUrl: "https://x.com/lucasay/status/1900000000000001",
          authorName: "Lucas",
          authorHandle: "@lucasay",
          description: "Zero background WebViews for Papertrails!",
          statsLabel: "42 likes",
          publishedAt: "2026-11-28",
        },
      },
      {
        id: "b_yt1",
        type: "embed",
        url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
        mode: "player",
        meta: {
          provider: "youtube",
          canonicalUrl: "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
          embedUrl: "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
          title: "Video One",
        },
      },
      {
        id: "b_yt2",
        type: "embed",
        url: "https://www.youtube.com/watch?v=9bZkp7q19f0",
        mode: "player",
        meta: {
          provider: "youtube",
          canonicalUrl: "https://www.youtube.com/watch?v=9bZkp7q19f0",
          embedUrl: "https://www.youtube-nocookie.com/embed/9bZkp7q19f0",
          title: "Video Two",
        },
      },
      {
        id: "b_bili",
        type: "embed",
        url: "https://www.bilibili.com/video/BV1xx411c7mD?p=2",
        mode: "player",
        meta: {
          provider: "bilibili",
          canonicalUrl: "https://www.bilibili.com/video/BV1xx411c7mD?p=2",
          embedUrl: "https://player.bilibili.com/player.html?bvid=BV1xx411c7mD&page=2&t=0&high_quality=1&autoplay=0",
          bvid: "BV1xx411c7mD",
          durationSecs: 125,
          title: "Bilibili Three",
        },
      },
      {
        id: "b_web",
        type: "embed",
        url: "https://vibevalley.dev",
        mode: "card",
        meta: {
          provider: "web",
          canonicalUrl: "https://vibevalley.dev",
          siteName: "VibeValley",
          title: "VibeValley Workbench",
          description: "Local-first AI engineering workbench",
        },
      },
      {
        id: "b_bm",
        type: "bookmark",
        url: "https://github.com/rust-lang/rust",
        title: "Rust",
        description: "Systems programming language",
      },
      {
        id: "b_url",
        type: "prose",
        text: "",
      },
    ],
    (f) => {
      f.respond("note.embed.unfurl", (req: { url: string }) => ({
        provider: req.url.includes("youtube") ? "youtube" : "web",
        canonicalUrl: req.url,
        embedUrl: req.url.includes("youtube") ? "https://www.youtube-nocookie.com/embed/abc123XYZ_-" : undefined,
        title: "Unfurled Title",
        siteName: "Unfurled Site",
      }));
    },
  );

  await fake.pumpUntil(app, () => app.count("id:doc-embed-twitter-b_tw") === 1);
  // Zero WebViews on initial mount (all video embeds start as privacy facades).
  expect(app.count("id:doc-embed-webview-b_yt1")).toBe(0);
  expect(app.count("id:doc-embed-facade-b_yt1")).toBe(1);
  expect(app.count("id:doc-embed-facade-b_bili")).toBe(1);
  expect(app.count("id:doc-embed-card-b_web")).toBe(1);
  expect(app.texts()).toContain(t("web.note.embed.facadeNotice"));

  // Load 3 video players sequentially -> max 2 concurrent players enforced (b_yt1 evicted when b_bili loads).
  await app.press("id:doc-embed-load-b_yt1");
  await fake.pumpUntil(app, () => app.count("id:doc-embed-player-b_yt1") === 1);
  expect(app.count("id:doc-embed-facade-b_yt1")).toBe(0);

  await app.press("id:doc-embed-load-b_yt2");
  await fake.pumpUntil(app, () => app.count("id:doc-embed-player-b_yt2") === 1);
  expect(app.count("id:doc-embed-player-b_yt1")).toBe(1);

  await app.press("id:doc-embed-load-b_bili");
  await fake.pumpUntil(app, () => app.count("id:doc-embed-player-b_bili") === 1);
  expect(app.count("id:doc-embed-player-b_yt2")).toBe(1);
  expect(app.count("id:doc-embed-player-b_yt1")).toBe(0);
  expect(app.count("id:doc-embed-facade-b_yt1")).toBe(1);

  await app.press("id:doc-embed-unload-b_bili");
  await fake.pumpUntil(app, () => app.count("id:doc-embed-facade-b_bili") === 1);
  expect(app.count("id:doc-embed-player-b_yt2")).toBe(1);

  // Refresh web card metadata via note.embed.unfurl.
  await app.press("id:doc-embed-refresh-b_web");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.embed.unfurl"));

  // Upgrade BookmarkBlockView to RichEmbedBlockView.
  await app.press("id:doc-bookmark-upgrade-b_bm");
  await fake.pumpUntil(app, () => app.count("id:doc-embed-b_bm") === 1);

  // Type standalone URL into prose block -> quick-convert action strip appears -> convert to embed player.
  await app.press("id:doc-block-input-b_url");
  await app.type("id:doc-block-input-b_url", "https://www.youtube.com/watch?v=abc123XYZ_-");
  await fake.pumpUntil(app, () => app.count("id:doc-prose-embed-strip-b_url") === 1);
  await app.press("id:doc-prose-embed-player-b_url");
  await fake.pumpUntil(app, () => app.count("id:doc-embed-b_url") === 1);
});
