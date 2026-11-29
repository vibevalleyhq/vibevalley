import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { fakeHost, type FakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { renderTypstSnippet, TYPST_SNIPPETS } from "./doc/TypstBlockView";

async function mountDocNote(configure?: (fake: FakeHost) => void) {
  const fake = fakeHost(scenarios.typical, { route: "/notes/art-login", locale: "en" });
  for (const [op, answer] of Object.entries(noteResponses)) {
    fake.respond(op, answer);
  }
  configure?.(fake);
  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:note-header") === 1);
  return { app, fake };
}

test("renderTypstSnippet decodes valid SVG/PNG results and structured diagnostics", () => {
  expect(TYPST_SNIPPETS.length).toBe(4);
  const ok = renderTypstSnippet("= Theorem", false, () =>
    JSON.stringify({
      ok: true,
      svg: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 60" width="200" height="60"></svg>',
      width: 200,
      height: 60,
      pageCount: 1,
      pngDataUrl: "data:image/png;base64,iVBORw0KGgo=",
      diagnostics: [],
    }),
  );
  expect(ok?.ok).toBe(true);
  expect(ok?.pngDataUrl).toBe("data:image/png;base64,iVBORw0KGgo=");

  const err = renderTypstSnippet("#bad", false, () =>
    JSON.stringify({
      ok: false,
      diagnostics: [{ line: 2, column: 4, message: "unknown variable: bad", hints: [] }],
    }),
  );
  expect(err?.ok).toBe(false);
  expect(err?.diagnostics?.[0]).toEqual({ line: 2, column: 4, message: "unknown variable: bad", hints: [] });
});

test("TypstBlockView split editor renders through BlockItem, inserts snippets, and toggles preview", async () => {
  setLocale("en");
  const { app, fake } = await mountDocNote((f) => {
    f.respond("note.doc.view", () => ({
      noteId: "art-login",
      title: "Typst Spec",
      blocks: [
        { id: "b_h1", type: "heading", level: 1, text: "Typst Spec" },
        { id: "b_typst", type: "typst", title: "Proof", source: "= Theorem\n$ E = m c^2 $" },
      ],
      slideCount: 1,
      wordCount: 8,
      extractedLinks: [],
    }));
  });

  await fake.pumpUntil(app, () => app.count("id:doc-typst-block-b_typst") === 1);
  expect(app.count("id:doc-typst-collapsed-b_typst")).toBe(1);

  await app.press("id:doc-typst-toggle-b_typst");
  await fake.pumpUntil(app, () => app.count("id:doc-typst-split-b_typst") === 1);
  expect(app.count("id:doc-typst-title-b_typst")).toBe(1);
  expect(app.count("id:doc-typst-editor-b_typst")).toBe(1);
  expect(app.count("id:doc-typst-preview-b_typst")).toBe(1);
  expect(app.count("id:doc-typst-snippet-math-b_typst")).toBe(1);
  expect(app.count("id:doc-typst-snippet-table-b_typst")).toBe(1);
  expect(app.count("id:doc-typst-snippet-algo-b_typst")).toBe(1);
  expect(app.count("id:doc-typst-snippet-plot-b_typst")).toBe(1);

  await app.press("id:doc-typst-snippet-table-b_typst");
  await fake.pump(app);
  expect(app.texts().join("\n")).toContain("#table(");

  await app.press("id:doc-typst-toggle-b_typst");
  await fake.pumpUntil(app, () => app.count("id:doc-typst-collapsed-b_typst") === 1);
});

test("NotePage structured export menu runs PDF Doc, PDF Slides, Markdown, and Long PNG exports", async () => {
  setLocale("en");
  const { app, fake } = await mountDocNote((f) => {
    f.respond("note.export.pdf", (p: { id: string; preset?: string }) => ({
      path: `/tmp/exports/${p.id}_${p.preset ?? "doc"}.pdf`,
      url: `/api/v1/note/${p.id}/export.pdf?preset=${p.preset ?? "doc"}`,
      filename: `${p.id}_${p.preset ?? "doc"}.pdf`,
      bytes: 4096,
      pageCount: 3,
      bookmarkCount: 2,
    }));
    f.respond("attachment.create", () => ({
      id: "att_export_1",
      name: "export",
      type: "text/markdown",
      size: 64,
    }));
    f.respond("attachment.file", () => ({
      path: "/tmp/att_export_1",
      type: "application/octet-stream",
      name: "export",
    }));
    f.respond("host.captureWebView", () => ({
      mime: "image/png",
      data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
      width: 1200,
      height: 1800,
    }));
    f.respond("host.saveFile", () => ({ saved: true }));
  });

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export-pdf-doc") === 1);
  expect(app.count("id:note-export-pdf-slides")).toBe(1);
  expect(app.count("id:note-export")).toBe(1);
  expect(app.count("id:note-export-png")).toBe(1);
  expect(app.texts()).toContain(t("web.note.export.pdfDoc"));
  expect(app.texts()).toContain(t("web.note.export.pdfSlides"));
  expect(app.texts()).toContain(t("web.note.export.markdown"));
  expect(app.texts()).toContain(t("web.note.export.longPng"));

  await app.press("id:note-export-pdf-doc");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.export.pdf" && (c.payload as { preset?: string }).preset === "doc"));
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "host.saveFile" && (c.payload as { name?: string }).name === "art-login_doc.pdf"));

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export-pdf-slides") === 1);
  await app.press("id:note-export-pdf-slides");
  await fake.pumpUntil(app, () =>
    fake.calls.some(
      (c) =>
        c.op === "note.export.pdf" &&
        (c.payload as { preset?: string; includeSpeakerNotes?: boolean }).preset === "slides" &&
        (c.payload as { includeSpeakerNotes?: boolean }).includeSpeakerNotes === true,
    ),
  );

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export") === 1);
  await app.press("id:note-export");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.content.get"));

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export-png") === 1);
  await app.press("id:note-export-png");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "host.captureWebView"));
});
