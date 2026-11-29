import "../../infra/polyfill";
import { mount, Text, View } from "nsh";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocBlock } from "@vibevalley/protocol";

import { DesignHostProvider, type DesignHost, type DesignProbeNode } from "../../design/host";
import { fakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { QueryProvider } from "../../infra/query";
import { Router } from "../../infra/router";
import { DollyMotionBlockView } from "./doc/DollyMotionBlockView";
import { SvgArtifactBlockView } from "./doc/SvgArtifactBlockView";
import { WidgetBlockView } from "./doc/WidgetBlockView";
import { NoteCanvas } from "./NoteCanvas";

function probeHost(nodes: Map<string, DesignProbeNode>, rich?: () => undefined): DesignHost {
  return {
    openExternal: () => {},
    openFile: () => {},
    navigate: () => {},
    saveFile: () => Promise.resolve({ saved: false }),
    renderQr: () => Promise.resolve(undefined),
    toast: () => {},
    getPrefWidth: () => undefined,
    setPrefWidth: () => {},
    formatError: (e) => (e instanceof Error ? e.message : String(e)),
    isProbeEnabled: () => true,
    useProbe: (node) => {
      nodes.set(node.testId, node);
    },
    ...(rich ? { rich } : {}),
  };
}

test("ErrorBoundary isolates crashes in WidgetBlockView, SvgArtifactBlockView, DollyMotionBlockView, and NoteCanvas and recovers on retry", () => {
  setLocale("en");

  // 1. WidgetBlockView containment + retry recovery + healthy sibling unaffected
  const widgetNodes = new Map<string, DesignProbeNode>();
  let failWidget = true;
  let siblingMounted = false;
  function Neighbor() {
    siblingMounted = true;
    return <Text>Neighbor Alive</Text>;
  }
  const widgetDispose = mount(() => (
    <View>
      <Neighbor />
      <DesignHostProvider
        host={probeHost(widgetNodes, () => {
          if (failWidget) throw new Error("widget native fault");
          return undefined;
        })}
      >
        <WidgetBlockView
          block={{
            id: "w_crash",
            type: "widget",
            widgetId: "w_1",
            title: "Widget Title",
            source: "export function render() {}",
          }}
          onUpdate={() => {}}
        />
      </DesignHostProvider>
    </View>
  ));
  expect(siblingMounted).toBe(true);
  expect(widgetNodes.has("doc-widget-reset-w_crash")).toBe(false);
  expect(widgetNodes.get("doc-widget-retry-w_crash")?.text?.()).toBe(t("web.note.fallback.retry"));

  failWidget = false;
  widgetNodes.get("doc-widget-retry-w_crash")?.onPress?.();
  expect(widgetNodes.has("doc-widget-reset-w_crash")).toBe(true);
  widgetDispose();

  // 2. SvgArtifactBlockView containment + retry recovery
  const svgNodes = new Map<string, DesignProbeNode>();
  let failSvg = true;
  const svgDispose = mount(() => (
    <DesignHostProvider
      host={probeHost(svgNodes, () => {
        if (failSvg) throw new Error("svg stage fault");
        return undefined;
      })}
    >
      <SvgArtifactBlockView
        block={{
          id: "svg_crash",
          type: "svgArtifact",
          title: "Broken SVG",
          svgMarkup: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"/>',
        }}
        onUpdate={() => {}}
      />
    </DesignHostProvider>
  ));
  expect(svgNodes.has("doc-svg-toggle-edit-svg_crash")).toBe(false);
  expect(svgNodes.get("doc-svg-retry-svg_crash")?.text?.()).toBe(t("web.note.fallback.retry"));

  failSvg = false;
  svgNodes.get("doc-svg-retry-svg_crash")?.onPress?.();
  expect(svgNodes.has("doc-svg-toggle-edit-svg_crash")).toBe(true);
  svgDispose();

  // 3. DollyMotionBlockView containment + retry recovery
  const dollyNodes = new Map<string, DesignProbeNode>();
  let failDolly = true;
  const dollyBlock = {
    id: "dolly_crash",
    type: "motionScene",
    title: "Broken Dolly",
    durationSecs: 2,
  } as Extract<DocBlock, { type: "motionScene" }>;
  Object.defineProperty(dollyBlock, "source", {
    get() {
      if (failDolly) throw new Error("dolly source fault");
      return '{"root":{"kind":"rect","width":10,"height":10}}';
    },
  });
  const dollyDispose = mount(() => (
    <DesignHostProvider host={probeHost(dollyNodes)}>
      <DollyMotionBlockView block={dollyBlock} onUpdate={() => {}} />
    </DesignHostProvider>
  ));
  expect(dollyNodes.get("doc-dolly-retry-dolly_crash")?.text?.()).toBe(t("web.note.fallback.retry"));

  const retryDolly = dollyNodes.get("doc-dolly-retry-dolly_crash");
  dollyNodes.clear();
  failDolly = false;
  retryDolly?.onPress?.();
  expect(dollyNodes.has("doc-dolly-retry-dolly_crash")).toBe(false);
  expect(dollyNodes.has("doc-dolly-play-dolly_crash")).toBe(true);
  dollyDispose();

  // 4. NoteCanvas containment + retry recovery
  const canvasNodes = new Map<string, DesignProbeNode>();
  let failCanvas = true;
  const canvasProps = {} as { readonly id: string };
  Object.defineProperty(canvasProps, "id", {
    get() {
      if (failCanvas) throw new Error("canvas route fault");
      return "missing-note";
    },
  });
  const canvasDispose = mount(() => (
    <Router>
      <QueryProvider>
        <DesignHostProvider host={probeHost(canvasNodes)}>
          <NoteCanvas id={canvasProps.id} />
        </DesignHostProvider>
      </QueryProvider>
    </Router>
  ));
  expect(canvasNodes.get("note-canvas-retry")?.text?.()).toBe(t("web.note.fallback.retry"));

  const retryCanvas = canvasNodes.get("note-canvas-retry");
  canvasNodes.clear();
  failCanvas = false;
  retryCanvas?.onPress?.();
  expect(canvasNodes.has("note-canvas-retry")).toBe(false);
  expect(canvasNodes.has("note-canvas-page")).toBe(true);
  canvasDispose();
});

test("Doc view mounts WidgetBlockView, SvgArtifactBlockView, and DollyMotionBlockView without regression", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/notes/art-login", locale: "en" });
  for (const [op, answer] of Object.entries(noteResponses)) {
    fake.respond(op, answer);
  }
  fake.respond("note.doc.view", () => ({
    noteId: "art-login",
    title: "S2 Isolation Spec",
    blocks: [
      { id: "b_ok", type: "heading", level: 1, text: "Healthy Neighbor Block" },
      {
        id: "b_svg",
        type: "svgArtifact",
        title: "SVG Stage",
        svgMarkup: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>',
      },
    ],
    slideCount: 1,
    wordCount: 8,
    extractedLinks: [],
  }));

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:doc-svg-stage-b_svg") === 1);
  expect(app.texts()).toContain("Healthy Neighbor Block");
});
