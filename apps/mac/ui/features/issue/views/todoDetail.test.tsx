import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Attachment, BaseViewSnapshot, DocView, Issue, Note, NoteId } from "@vibevalley/protocol";

import { withBoardIssues } from "../../../fixtures/board";
import { fakeHost } from "../../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

async function mountTodoIssue(
  overrides?: { attachments?: Attachment[]; description?: string; acceptanceNoteId?: NoteId; title?: string },
  configure?: (fake: ReturnType<typeof fakeHost>, draftTodo: Issue) => void,
) {
  const baseTodo =
    scenarios.typical.state.board.issues.find((i) => i.status === "backlog") ?? scenarios.typical.state.board.issues.find((i) => i.status === "todo");
  if (!baseTodo) throw new Error("typical scenario must include a backlog or todo issue");
  const { refining: _refining, queuedAt: _queuedAt, ...rest } = baseTodo;
  const draftTodo = {
    ...rest,
    ...(overrides?.title !== undefined ? { title: overrides.title } : {}),
    ...(overrides?.description !== undefined ? { description: overrides.description } : {}),
    ...(overrides?.acceptanceNoteId !== undefined
      ? { acceptanceNoteId: overrides.acceptanceNoteId, acceptance: { passed: 1, failed: 0, pending: 1, notApplicable: 0, total: 2 } }
      : {}),
    ...(overrides?.attachments ? { attachments: overrides.attachments } : {}),
    status: "backlog" as const,
    stage: { state: "draft" as const, acts: [] },
  };
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(
      scenarios.typical.state.board,
      scenarios.typical.state.board.issues.map((i) => (i.id === draftTodo.id ? draftTodo : i)),
    ),
  };
  let allowRefine = false;
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${draftTodo.id}` });
  fake.respond("issue.refine", () => (allowRefine ? { ...draftTodo, seq: state.seq + 1 } : { bizCode: 300001, message: "Refine failed" }));
  fake.respond("issue.update", (payload: unknown) => {
    const p = payload as { attachments?: string[] };
    const ids = p.attachments;
    const nextAttachments = ids ? (draftTodo.attachments ?? []).filter((a) => ids.includes(a.id)) : draftTodo.attachments;
    return { ...draftTodo, ...(nextAttachments ? { attachments: nextAttachments } : {}), seq: state.seq + 1 };
  });
  fake.respond("attachment.file", (payload: unknown) => {
    const id = (payload as { id?: string } | undefined)?.id ?? "";
    return { path: `/tmp/${id}.png`, type: "image/png", name: `${id}.png` };
  });
  configure?.(fake, draftTodo);
  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-title") === 1);
  return {
    app,
    fake,
    draftTodo,
    setAllowRefine: (next: boolean) => {
      allowRefine = next;
    },
  };
}

test("TodoDetail clears draft word optimistically on submit and restores on error only if untouched", async () => {
  const { app, fake, setAllowRefine } = await mountTodoIssue();

  // If the draft already has content, open the refine textarea via the quiet toggle; otherwise it is shown immediately.
  if (app.count("id:issue-talk") === 0) {
    await app.press("id:issue-draft-toggle");
    await fake.pumpUntil(app, () => app.count("id:issue-talk") === 1);
  }

  await app.type("id:issue-talk", "Clarify edge cases in parser");
  expect(app.enabled("id:issue-draft")).toBe(true);
  await app.press("id:issue-draft");

  // Cleared synchronously before the server reply is pumped.
  expect(app.value("id:issue-talk")).toBe("");
  expect(fake.calls.some((c) => c.op === "issue.refine")).toBe(true);

  // When the RPC rejects and the input is still empty, restore the failed words.
  await fake.pumpUntil(app, () => app.enabled("id:issue-draft"));
  expect(app.value("id:issue-talk")).toBe("Clarify edge cases in parser");

  // When the user types a follow-up mid-flight, a failure must preserve the newer text.
  await app.press("id:issue-draft");
  expect(app.value("id:issue-talk")).toBe("");
  await app.type("id:issue-talk", "New requirement typed while refining");
  await fake.pumpUntil(app, () => app.enabled("id:issue-draft"));
  expect(app.value("id:issue-talk")).toBe("New requirement typed while refining");

  // Once accepted, the box stays empty.
  setAllowRefine(true);
  await app.press("id:issue-draft");
  expect(app.value("id:issue-talk")).toBe("");
  await fake.pump(app);
  expect(app.value("id:issue-talk")).toBe("");
});

test("TodoDetail renders issue attachments and persists removed attachments on Save", async () => {
  const files: Attachment[] = [
    { id: "att-spec", name: "spec.pdf", type: "application/pdf", size: 2048 },
    { id: "att-log", name: "trace.txt", type: "text/plain", size: 512 },
  ];
  const { app, fake } = await mountTodoIssue({ attachments: files });

  expect(app.count("id:issue-attachments")).toBe(1);
  expect(app.count("id:issue-attachment-item")).toBe(2);
  expect(app.count("id:issue-save")).toBe(0);

  await app.press("id:issue-attachment-remove-att-spec");
  await fake.pumpUntil(app, () => app.count("id:issue-attachment-item") === 1);
  expect(app.count("id:issue-save")).toBe(1);

  await app.press("id:issue-save");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.update"));

  const updateCall = fake.calls.find((c) => c.op === "issue.update");
  expect((updateCall?.payload as { attachments?: string[] } | undefined)?.attachments).toEqual(["att-log"]);
});

test("TodoDetail renders collaborative BlockDoc body with Compare, the embedded acceptance table, and inline title edit", async () => {
  const longTitle =
    "Investigate and redesign the multi-repository draft issue title input so titles over sixty characters wrap cleanly without horizontal clipping";

  const { app, fake } = await mountTodoIssue(
    {
      title: longTitle,
      description: "Render formatted Markdown and interactive Before/After visual comparisons directly on draft issues.",
      acceptanceNoteId: "note_acc_todo" as NoteId,
    },
    (f, draftTodo) => {
      const tableNote: Note = {
        id: "note_acc_todo" as NoteId,
        title: "验收表",
        noteType: "base",
        parentId: draftTodo.bodyNoteId,
        sortOrder: 0,
        inTree: false,
        by: "user",
        byName: "User",
        version: 1,
        seq: 1,
        versions: [],
        at: SCENARIO_NOW - 10_000,
        updated: SCENARIO_NOW - 1_000,
      };
      const table: BaseViewSnapshot = {
        noteId: tableNote.id,
        sheets: [{ id: "sheet1", name: "验收", rowCount: 2 }],
        activeSheetId: "sheet1",
        activeViewId: "v_table",
        activeViewKind: "table",
        activeView: { id: "v_table", name: "表格", kind: "table" },
        views: [{ id: "v_table", name: "表格", kind: "table" }],
        columns: [
          { id: "c_standard", name: "标准", kind: "text", isPrimary: true },
          {
            id: "c_result",
            name: "结果",
            kind: "select",
            options: [
              { value: "pending", label: "待验", color: "stone" },
              { value: "pass", label: "通过", color: "green" },
            ],
          },
        ],
        primaryColumnId: "c_standard",
        rows: [
          {
            id: "r1",
            noteId: "" as NoteId,
            createdAt: SCENARIO_NOW - 10_000,
            updatedAt: SCENARIO_NOW - 10_000,
            cells: { c_standard: { _tag: "text", value: "Markdown headings and Compare slider render by default" }, c_result: { _tag: "text", value: "pass" } },
          },
          {
            id: "r2",
            noteId: "" as NoteId,
            createdAt: SCENARIO_NOW - 10_000,
            updatedAt: SCENARIO_NOW - 10_000,
            cells: { c_standard: { _tag: "text", value: "Editing controls toggle inline cleanly" }, c_result: { _tag: "text", value: "pending" } },
          },
        ],
        groups: [],
        summaries: [],
        totalRows: 2,
      };
      const bodyNote: Note = {
        id: draftTodo.bodyNoteId,
        title: longTitle,
        noteType: "doc",
        sortOrder: 0,
        by: "user",
        byName: "User",
        version: 1,
        seq: 1,
        versions: [],
        at: SCENARIO_NOW - 10_000,
        updated: SCENARIO_NOW - 1_000,
      };
      const docView: DocView = {
        noteId: draftTodo.bodyNoteId,
        title: longTitle,
        blocks: [
          { id: "h1", type: "heading", level: 2, text: "Summary" },
          { id: "p1", type: "prose", text: "Render formatted Markdown and interactive Before/After visual comparisons directly on draft issues." },
          {
            id: "cmp1",
            type: "compare",
            title: "Draft Detail Visual Check",
            beforeLabel: "Before",
            beforeAsset: "att-before",
            afterLabel: "After",
            afterAsset: "att-after",
          },
          { id: "b_acc1", type: "heading", level: 2, text: "验收标准" },
          { id: "b_acc2", type: "baseEmbed", noteId: tableNote.id },
        ],
        wordCount: 16,
        slideCount: 0,
        extractedLinks: [],
      };
      f.respond("note.get", (payload: unknown) => ((payload as { id?: string } | undefined)?.id === tableNote.id ? tableNote : bodyNote));
      f.respond("note.base.view", () => table);
      f.respond("note.doc.view", () => docView);
      f.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
      f.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));
      f.respond("note.suggestion.list", () => []);
    },
  );

  // Collaborative BlockDoc body + Compare block, the body's acceptance table drawn in full with its tally, and a calm action bar.
  await fake.pumpUntil(app, () => app.count("id:note-block-doc-view") === 1 && app.count("id:doc-compare-cmp1") === 1);
  await fake.pumpUntil(app, () => app.count("id:issue-acceptance") === 1 && app.count("id:vv-base-grid-row-r2") === 1);
  expect(app.count("id:issue-acceptance-table")).toBe(1);
  expect(app.count("id:doc-base-embed-b_acc2")).toBe(0);
  expect(app.texts()).toContain(`${t("web.issue.acceptance.passed", { passed: 1, total: 2 })} · ${t("web.issue.acceptance.pending", { n: 1 })}`);
  expect(app.texts()).toContain(longTitle);
  expect(app.count("id:issue-title-input")).toBe(0);
  expect(app.count("id:doc-title-input")).toBe(0);
  expect(app.count("id:issue-talk-card")).toBe(0);
  expect(app.count("id:issue-talk")).toBe(0);
  expect(app.count("id:issue-start")).toBe(0);
  expect(app.count("id:issue-add-compare")).toBe(0);
  expect(app.count("id:issue-trail")).toBe(0);
  expect(app.count("id:issue-copy-id")).toBe(1);
  expect(app.count("id:issue-draft-toggle")).toBe(1);

  const titleBox = app.layout("id:issue-title");
  expect(titleBox).toBeDefined();
  expect(titleBox!.height).toBeGreaterThan(44);
  const triggerBoxBefore = app.layout("id:issue-title-trigger")!;

  // Clicking title toggles inline multiline edit with isomorphic box model (zero vertical jump); Enter commits into preview title.
  await app.press("id:issue-title-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-title-input") === 1);
  const inputBox = app.layout("id:issue-title-input")!;
  expect(Math.abs(inputBox.y - triggerBoxBefore.y)).toBeLessThanOrEqual(1);
  await app.type("id:issue-title-input", " updated");
  await app.keyboard.press("enter");
  await fake.pumpUntil(app, () => app.count("id:issue-title-input") === 0);
  expect(app.texts().join("\n")).toContain("updated");

  // Re-opening title edit and pressing Escape discards unsaved edits.
  await app.press("id:issue-title-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-title-input") === 1);
  await app.type("id:issue-title-input", " discarded");
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:issue-title-input") === 0);
  expect(app.texts().join("\n")).not.toContain("discarded");

  expect(app.count("id:issue-tag-toggle")).toBe(1);
  expect(app.count("id:issue-tag-input")).toBe(0);
  await app.press("id:issue-tag-toggle");
  await fake.pumpUntil(app, () => app.count("id:issue-tag-input") === 1);
  await app.type("id:issue-tag-input", "brand-new-tag");
  await fake.pumpUntil(app, () => app.count("id:tag-create") === 1);
  await app.press("id:issue-tag-toggle");
  await fake.pumpUntil(app, () => app.count("id:issue-tag-input") === 0);

  // Clicking Save triggers lightweight saved status feedback (#136).
  await app.press("id:issue-save");
  await fake.pumpUntil(app, () => app.count("id:issue-save-status") === 1);

  // Clicking the quiet refine toggle reveals the compact refine textarea.
  await app.press("id:issue-draft-toggle");
  await fake.pumpUntil(app, () => app.count("id:issue-talk") === 1);
});

test("TodoDetail displays agent.validate readiness diagnostics and can mount a local repository", async () => {
  const { app, fake } = await mountTodoIssue();
  fake.respond("agent.validate", [
    { id: "ahua", problems: [{ field: "runtime", level: "error", text: "OpenCode 没装" }] },
    { id: "xiaolin", problems: [{ field: "persona", level: "warn", text: "还没写人设" }] },
  ]);
  fake.respond("host.pickFolder", () => ({ path: "/Users/dev/local-repo", name: "local-repo", git: true }));
  fake.respond("repo.mount", () => ({
    name: "local-repo",
    path: "/Users/dev/local-repo",
    git: true,
    external: true,
    maxSessions: 2,
    pullRequest: { available: false, reason: "" },
  }));

  await fake.pumpUntil(app, () => app.count("id:issue-helper") === 1);
  await app.press("id:issue-helper");
  await fake.pump(app);
  await app.press("text:小林");
  await fake.pumpUntil(app, () => app.count("id:issue-helper-status") === 1);
  expect(app.texts()).toContain("还没写人设");

  await app.press("id:mount-local-repo");
  await fake.pump(app);
  expect(fake.calls.some((c) => c.op === "repo.mount")).toBe(true);
});

test("TodoDetail keeps delete out of the inspector: the top bar's more menu asks before it deletes", async () => {
  const baseTodo =
    scenarios.typical.state.board.issues.find((i) => i.status === "backlog") ?? scenarios.typical.state.board.issues.find((i) => i.status === "todo");
  if (!baseTodo) throw new Error("typical scenario must include a backlog or todo issue");
  const tallTodo = {
    ...baseTodo,
    queuedAt: SCENARIO_NOW - 120_000,
    tags: ["UX", "架构", "MCP", "ACP", "存储", "语音", "白板", "Bug", "custom-long-tag-one", "custom-long-tag-two"],
  };
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(
      scenarios.typical.state.board,
      scenarios.typical.state.board.issues.map((i) => (i.id === tallTodo.id ? tallTodo : i)),
    ),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${tallTodo.id}` });
  const app = await open("../../../app/main.tsx", {
    width: 900,
    height: 720,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-title") === 1);

  // At 900x720 with sidebar open, inspector toggles as a drawer; open it if collapsed.
  if (app.count("id:issue-inspector-scroll") === 0 && app.count("id:issue-inspector-toggle") === 1) {
    await app.press("id:issue-inspector-toggle");
    await fake.pumpUntil(app, () => app.count("id:issue-inspector-scroll") === 1);
  }
  expect(app.count("id:issue-remove")).toBe(0);

  await app.press("id:issue-more-menu");
  await fake.pumpUntil(app, () => app.count("id:issue-remove") === 1);
  await app.press("id:issue-remove");
  await fake.pumpUntil(app, () => app.count("id:issue-remove-dialog") === 1);
  setLocale("zh");
  expect(app.texts()).toContain(t("web.issue.todo.removeBody"));
  expect(fake.calls.some((c) => c.op === "issue.delete")).toBe(false);
  await app.press("id:issue-remove-sure");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.delete"));
});

test("TodoDetail truncates long parent trail pill without colliding with #N and omits duplicate calendar icon in DatePropertyEditor", async () => {
  const baseTodo =
    scenarios.typical.state.board.issues.find((i) => i.status === "backlog") ?? scenarios.typical.state.board.issues.find((i) => i.status === "todo");
  if (!baseTodo) throw new Error("typical scenario must include a backlog or todo issue");

  const longParent = {
    ...baseTodo,
    id: "i-long-parent" as typeof baseTodo.id,
    number: 42,
    title: "Extremely long parent issue title designed to overflow breadcrumb pills if min-w-0 and max-w-64 are missing from IssueTrail",
    parent: undefined,
  };
  const childTodo = {
    ...baseTodo,
    id: "i-long-child" as typeof baseTodo.id,
    number: 63,
    title: "Child draft verifying trail layout and date icons",
    parent: longParent.id,
    status: "backlog" as const,
    stage: { state: "draft" as const, acts: [] },
  };
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(scenarios.typical.state.board, [
      longParent,
      childTodo,
      ...scenarios.typical.state.board.issues.filter((i) => i.id !== longParent.id && i.id !== childTodo.id),
    ]),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${childTodo.id}` });
  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:parent-issue") === 1 && app.count("id:issue-copy-id") === 1);

  const parentBox = app.layout("id:parent-issue");
  const copyBox = app.layout("id:issue-copy-id");
  expect(parentBox).toBeDefined();
  expect(copyBox).toBeDefined();
  expect(parentBox!.width).toBeLessThanOrEqual(256);
  const sameRow = Math.abs(parentBox!.y - copyBox!.y) < Math.min(parentBox!.height, copyBox!.height);
  if (sameRow) {
    expect(parentBox!.x + parentBox!.width).toBeLessThanOrEqual(copyBox!.x);
  }

  // Property rows provide the single leading calendar icon; EpochDatePicker omits its own duplicate icon.
  expect(app.count("id:issue-start-at")).toBe(1);
  expect(app.count("id:issue-due-at")).toBe(1);
  expect(app.count("id:issue-start-at-icon")).toBe(0);
  expect(app.count("id:issue-due-at-icon")).toBe(0);
});

test("TodoDetail hides inline new/mount repo links when repo is already bound and tucks them behind secondary affordance", async () => {
  const baseTodo =
    scenarios.typical.state.board.issues.find((i) => i.status === "backlog") ?? scenarios.typical.state.board.issues.find((i) => i.status === "todo");
  if (!baseTodo) throw new Error("typical scenario must include a backlog or todo issue");
  const boundTodo = {
    ...baseTodo,
    repo: "vibevalley",
    status: "backlog" as const,
    stage: { state: "draft" as const, acts: [] },
  };
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(
      scenarios.typical.state.board,
      scenarios.typical.state.board.issues.map((i) => (i.id === boundTodo.id ? boundTodo : i)),
    ),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${boundTodo.id}`, locale: "zh" });
  fake.respond("host.pickFolder", () => ({ path: "/Users/dev/extra-repo", name: "extra-repo", git: true }));
  fake.respond("repo.mount", () => ({
    name: "extra-repo",
    path: "/Users/dev/extra-repo",
    git: true,
    external: true,
    maxSessions: 2,
    pullRequest: { available: false, reason: "" },
  }));

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-repo") === 1);

  // Bound repo keeps inspector uncluttered: inline links are hidden behind repo-actions.
  expect(app.count("id:new-repo")).toBe(0);
  expect(app.count("id:mount-local-repo")).toBe(0);
  expect(app.count("id:repo-actions")).toBe(1);

  // Secondary affordance still offers New repo & Mount local repo on demand.
  await app.press("id:repo-actions");
  await fake.pumpUntil(app, () => app.count("id:new-repo") === 1 && app.count("id:mount-local-repo") === 1);
  await app.press("id:mount-local-repo");
  await fake.pump(app);
  expect(fake.calls.some((c) => c.op === "repo.mount")).toBe(true);
});
