import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { MediaImageJob, Note, NoteCover } from "@vibevalley/protocol";

import { fakeHost, type FakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { filterSlashCommands } from "./doc/docOps";

async function mountDocNote(route: string, configure?: (fake: FakeHost) => void) {
  const fake = fakeHost(scenarios.typical, { route, locale: "en" });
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

test("DocCoverBanner adds preset cover, repositions focalY, imports upload/library, and removes cover", async () => {
  setLocale("en");
  let currentCover: NoteCover | undefined;
  const baseGet = noteResponses["note.get"] as (p: unknown) => Note;

  const { app, fake } = await mountDocNote("/notes/art-login", (f) => {
    f.respond("note.get", (p: unknown) => {
      const base = baseGet(p);
      return currentCover ? { ...base, cover: currentCover } : { ...base, cover: undefined };
    });
    f.respond("note.cover.set", (p: { id: string; assetPath?: string; focalY?: number; source?: string; clear?: boolean }) => {
      if (p.clear === true) {
        currentCover = undefined;
        return null;
      }
      if (p.assetPath === undefined && p.focalY !== undefined && currentCover) {
        currentCover = { ...currentCover, focalY: p.focalY, updatedAt: SCENARIO_NOW + 2 };
        return currentCover;
      }
      currentCover = {
        path: `/tmp/${p.id}-cover.webp`,
        url: `/api/v1/note/${p.id}/cover?seq=3`,
        mime: "image/webp",
        seq: 3,
        assetPath: p.assetPath === "preset:morning" ? "asset/cover.webp" : p.assetPath,
        focalY: p.focalY ?? 0.5,
        source: p.source ?? "preset",
        updatedAt: SCENARIO_NOW + 1,
      };
      return currentCover;
    });
    f.respond("host.pickFile", () => ({
      path: "/tmp/picked-cover.png",
      name: "picked-cover.png",
      type: "image/png",
      size: 1200,
    }));
    f.respond("note.asset.import", (p: { id: string; sourcePath?: string; attachmentId?: string; source?: string; focalY?: number }) => {
      currentCover = {
        path: `/tmp/${p.id}-uploaded.png`,
        url: `/api/v1/note/${p.id}/cover?seq=4`,
        mime: "image/png",
        seq: 4,
        assetPath: "asset/cover.png",
        focalY: p.focalY ?? 0.5,
        source: p.source ?? "upload",
        updatedAt: SCENARIO_NOW + 3,
      };
      return {
        note: { ...baseGet({ id: p.id }), cover: currentCover },
        assetPath: "asset/imported.png",
        file: { path: "asset/imported.png", mime: "image/png", size: 1200, hash: "abc", updatedAt: SCENARIO_NOW + 3 },
        cover: currentCover,
      };
    });
    f.respond("library.item.list", () => [
      {
        attachment: { id: "att-lib-1", name: "studio-sketch.png", type: "image/png", size: 4200 },
        origin: "uploaded",
        at: SCENARIO_NOW,
      },
    ]);
  });

  // 1. Add cover via preset
  await fake.pumpUntil(app, () => app.count("id:doc-cover-add") === 1);
  await app.press("id:doc-cover-add");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-preset-morning") === 1);
  await app.press("id:doc-cover-preset-morning");

  await fake.pumpUntil(app, () => app.count("id:doc-cover-strip") === 1);
  const presetCall = fake.calls.findLast((c) => c.op === "note.cover.set");
  expect(presetCall?.payload).toMatchObject({
    id: "art-login",
    assetPath: "preset:morning",
    source: "preset",
    focalY: 0.5,
  });

  // 2. Reposition focalY & save
  await app.press("id:doc-cover-reposition");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-reposition-done") === 1);
  await app.press("id:doc-cover-reposition-done");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-reposition") === 1);

  // 3. Upload cover via host.pickFile -> note.asset.import
  await app.press("id:doc-cover-change");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-upload") === 1);
  await app.press("id:doc-cover-upload");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.asset.import"));
  const uploadImport = fake.calls.findLast((c) => c.op === "note.asset.import");
  expect(uploadImport?.payload).toMatchObject({
    id: "art-login",
    sourcePath: "/tmp/picked-cover.png",
    setAsCover: true,
    source: "upload",
  });

  // 4. Library picker cover import
  await app.press("id:doc-cover-change");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-from-library") === 1);
  await app.press("id:doc-cover-from-library");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-library-item-att-lib-1") === 1);
  await app.press("id:doc-cover-library-item-att-lib-1");
  await fake.pumpUntil(app, () => fake.calls.filter((c) => c.op === "note.asset.import").length === 2);
  const libImport = fake.calls.findLast((c) => c.op === "note.asset.import");
  expect(libImport?.payload).toMatchObject({
    id: "art-login",
    attachmentId: "att-lib-1",
    setAsCover: true,
    source: "library",
  });

  // 5. Remove cover clears strip and restores Add Cover button
  await app.press("id:doc-cover-remove");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-add") === 1);
  const clearCall = fake.calls.findLast((c) => c.op === "note.cover.set");
  expect(clearCall?.payload).toMatchObject({ id: "art-login", clear: true });
});

test("AiImageCard runs non-blocking generation, polls media.job.get, and imports block cleanly", async () => {
  setLocale("en");
  let pollCount = 0;
  let createdJobId = "";
  const baseGet = noteResponses["note.get"] as (p: unknown) => Note;

  const { app, fake } = await mountDocNote("/notes/art-login", (f) => {
    f.respond("media.image.create", (p: { id: string; prompt: string }) => {
      createdJobId = p.id;
      const job: MediaImageJob = {
        kind: "image",
        id: p.id,
        prompt: p.prompt,
        model: "moss-image-base-1.0",
        connection: "moss",
        revision: 1,
        source: { user: {} } as unknown as MediaImageJob["source"],
        phase: "queued",
        phaseText: "Queued",
        problem: "",
        canCancel: true,
        canRetryDownload: false,
        createdAt: SCENARIO_NOW,
        updatedAt: SCENARIO_NOW,
      };
      return job;
    });
    f.respond("media.job.get", (p: { id: string }) => {
      pollCount += 1;
      const ready = pollCount >= 2;
      const job: MediaImageJob = {
        kind: "image",
        id: p.id,
        prompt: "sunlit paper studio",
        model: "moss-image-base-1.0",
        connection: "moss",
        revision: 1,
        source: { user: {} } as unknown as MediaImageJob["source"],
        phase: ready ? "ready" : "generating",
        phaseText: ready ? "Ready" : "Generating",
        problem: "",
        ...(ready ? { attachment: { id: "att-ai-1", name: "moss-ai.png", type: "image/png", size: 2048 } } : {}),
        canCancel: !ready,
        canRetryDownload: false,
        createdAt: SCENARIO_NOW,
        updatedAt: SCENARIO_NOW + pollCount * 500,
      };
      return job;
    });
    f.respond("attachment.file", () => ({
      path: "/tmp/moss-ai.png",
      type: "image/png",
      name: "moss-ai.png",
    }));
    f.respond("note.asset.import", (p: { id: string; mediaJobId?: string; appendMediaBlock?: boolean }) => ({
      note: baseGet({ id: p.id }),
      assetPath: "asset/ai-sunlit.png",
      file: { path: "asset/ai-sunlit.png", mime: "image/png", size: 2048, hash: "def", updatedAt: SCENARIO_NOW + 2000 },
      appendedBlockId: "blk_ai_1",
    }));
  });

  // Open AiImageCard from Cover Picker ("Generate with AI")
  await fake.pumpUntil(app, () => app.count("id:doc-cover-add") === 1);
  await app.press("id:doc-cover-add");
  await fake.pumpUntil(app, () => app.count("id:doc-cover-from-ai") === 1);
  await app.press("id:doc-cover-from-ai");

  await fake.pumpUntil(app, () => app.count("id:doc-ai-image-card") === 1);
  await app.type("id:ai-image-prompt", "sunlit paper studio");
  await app.press("id:ai-image-generate");

  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "media.image.create"));
  expect(createdJobId).not.toBe("");

  // Advance virtual clock to drive media.job.get polling to ready
  const clock = app.clock;
  if (!clock) throw new Error("virtual clock required");
  await clock.fastForward(1_600);
  await fake.pump(app);
  await clock.fastForward(1_600);
  await fake.pumpUntil(app, () => app.count("id:ai-image-ready-stage") === 1);

  // Import as a media block
  await app.press("id:ai-image-import-block");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.asset.import"));
  const importCall = fake.calls.findLast((c) => c.op === "note.asset.import");
  expect(importCall?.payload).toMatchObject({
    id: "art-login",
    mediaJobId: createdJobId,
    appendMediaBlock: true,
    source: "ai",
  });
});

test("/ai-image slash command opens AiImageCard non-blockingly while prose remains editable", async () => {
  setLocale("en");
  expect(filterSlashCommands("ai").some((c) => c.key === "ai-image")).toBe(true);

  const { app, fake } = await mountDocNote("/notes/art-login", (f) => {
    f.respond("note.doc.view", () => ({
      noteId: "art-login",
      title: "Login",
      blocks: [{ id: "b_prose_ai", type: "prose", text: "" }],
      wordCount: 0,
      slideCount: 1,
      toc: [],
      extractedLinks: [],
    }));
  });

  await fake.pumpUntil(app, () => app.count("id:doc-block-input-b_prose_ai") === 1);
  await app.press("id:doc-block-input-b_prose_ai");
  await app.type("id:doc-block-input-b_prose_ai", "/ai");
  await fake.pumpUntil(app, () => app.count("id:doc-slash-item-ai-image") === 1);
  await app.press("id:doc-slash-item-ai-image");
  await fake.pumpUntil(app, () => app.count("id:doc-ai-image-card") === 1);

  // Prose block remains editable while AiImageCard is staged
  await app.type("id:doc-block-input-b_prose_ai", "still typing");
  expect(app.count("id:doc-ai-image-card")).toBe(1);

  await app.press("id:ai-image-dismiss");
  await fake.pumpUntil(app, () => app.count("id:doc-ai-image-card") === 0);
});
