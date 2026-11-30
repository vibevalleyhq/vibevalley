import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { fakeHost, type FakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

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

test("NotePage export menu prints PDF Doc and Slides through the browser, and saves HTML, Markdown and a long PNG", async () => {
  setLocale("en");
  const { app, fake } = await mountDocNote((f) => {
    f.respond("note.export.html", (p: { id: string; preset?: string }) => ({
      path: `/tmp/exports/${p.id}_${p.preset ?? "doc"}.html`,
      url: `/api/v1/note/${p.id}/export.html?preset=${p.preset ?? "doc"}`,
      filename: `${p.id}_${p.preset ?? "doc"}.html`,
      bytes: 4096,
    }));
    f.respond("host.openFile", () => undefined);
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
  expect(app.texts()).toContain(t("web.note.export.html"));
  expect(app.texts()).toContain(t("web.note.export.markdown"));
  expect(app.texts()).toContain(t("web.note.export.longPng"));

  await app.press("id:note-export-pdf-doc");
  await fake.pumpUntil(app, () =>
    fake.calls.some(
      (c) =>
        c.op === "note.export.html" &&
        (c.payload as { preset?: string; print?: boolean }).preset === "doc" &&
        (c.payload as { print?: boolean }).print === true,
    ),
  );
  await fake.pumpUntil(app, () =>
    fake.calls.some((c) => c.op === "host.openFile" && (c.payload as { path?: string }).path === "/tmp/exports/art-login_doc.html"),
  );

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export-pdf-slides") === 1);
  await app.press("id:note-export-pdf-slides");
  await fake.pumpUntil(app, () =>
    fake.calls.some(
      (c) =>
        c.op === "note.export.html" &&
        (c.payload as { preset?: string; includeSpeakerNotes?: boolean }).preset === "slides" &&
        (c.payload as { includeSpeakerNotes?: boolean }).includeSpeakerNotes === true,
    ),
  );

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export-html") === 1);
  await app.press("id:note-export-html");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "host.saveFile" && (c.payload as { name?: string }).name?.endsWith(".html") === true));
  expect(fake.calls.some((c) => c.op === "note.export.html" && (c.payload as { print?: boolean }).print === false)).toBe(true);

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export") === 1);
  await app.press("id:note-export");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.content.get"));

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-export-png") === 1);
  await app.press("id:note-export-png");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "host.captureWebView"));
});
