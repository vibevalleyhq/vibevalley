import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Attachment, BaseViewSnapshot, Channel, ChatMessage, Issue, IssueId, MessageId, NoteId, SliceBundle } from "@vibevalley/protocol";

import { sampleBoardSlice } from "../../../fixtures/board";
import { fakeHost } from "../../../fixtures/fakeHost";
import { movesFrom } from "../../../fixtures/issueMoves";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

function makeIssue(id: string, number: number): Issue {
  return {
    id: id as IssueId,
    number,
    bodyNoteId: `note_${id}` as Issue["bodyNoteId"],
    title: "Render comment attachments on issue thread",
    description: "Issue thread should render media and file attachments.",
    mandate: { strength: "explicit", maxBotReviewRounds: 0, autoSubmitPr: false },
    status: "todo",
    moves: movesFrom("todo", ["in_progress", "done", "canceled"]),
    priority: "medium",
    deliver: "change",
    questions: [],
    findings: [],
    assignments: [],
    blockedBy: [],
    createdAt: SCENARIO_NOW - 600_000,
    stage: { state: "draft", acts: [] },
  };
}

function makeThreadChannel(issueId: string, channelId: string): Channel {
  return {
    id: channelId,
    name: "#86",
    title: "Render comment attachments on issue thread",
    description: "",
    category: "issues",
    type: "thread",
    default: false,
    notify: "all",
    replies: 0,
    at: SCENARIO_NOW - 300_000,
    subjectKind: "issue",
    subjectId: issueId,
    members: [],
  };
}

function makeComment(
  overrides: Partial<Omit<ChatMessage, "id">> & { id: string; channel: string; number: number; text: string; attachments?: Attachment[] },
): ChatMessage {
  return {
    from: "user",
    name: "User",
    actor: { kind: "user", id: "user" },
    kind: "chat",
    outcome: null,
    spoken: false,
    revision: 1,
    attachments: [],
    embeds: [],
    reactions: [],
    mentions: [],
    at: SCENARIO_NOW - 60_000,
    ...overrides,
    id: overrides.id as MessageId,
  };
}

async function mountIssueThread(messages: ChatMessage[], acceptanceNoteId?: NoteId) {
  setLocale("en");
  const issue = { ...makeIssue("i-thread-att", 86), ...(acceptanceNoteId !== undefined ? { acceptanceNoteId } : {}) };
  const channel = makeThreadChannel(issue.id, "ch-issue-86");
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([issue], 1),
    collab: {
      ...scenarios.empty.state.collab,
      chat: {
        channels: [channel],
        userMentions: [],
      },
    },
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${issue.id}`, locale: "en" });
  fake.respond("issue.history.list", [{ issue, sessions: [], missingSessions: [] }]);
  fake.respond("issue.conversation.get", channel.id);
  fake.respond("channel.message.list", messages);
  if (acceptanceNoteId !== undefined) fake.respond("note.base.view", acceptanceSnapshot(acceptanceNoteId));
  fake.respond("issue.evidence.attach", []);
  fake.respond("attachment.file", (payload: unknown) => {
    const id = (payload as { id?: string } | undefined)?.id ?? "unknown";
    if (id === "att-video") return { path: "/tmp/demo.mp4", type: "video/mp4", name: "demo.mp4" };
    if (id === "att-audio") return { path: "/tmp/note.mp3", type: "audio/mpeg", name: "note.mp3" };
    if (id === "att-pdf") return { path: "/tmp/spec.pdf", type: "application/pdf", name: "spec.pdf" };
    return { path: `/tmp/${id}.png`, type: "image/png", name: `${id}.png` };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-message") === messages.length);
  return { app, fake };
}

test("IssueThread renders image thumbnails, video/audio/file attachments, and opens Lightbox on image click", async () => {
  const comments: ChatMessage[] = [
    makeComment({
      id: "m-media",
      channel: "ch-issue-86",
      number: 1,
      text: "Check the screenshot and media files.",
      attachments: [
        { id: "att-img", name: "screenshot.png", type: "image/png", size: 4096 },
        { id: "att-video", name: "demo.mp4", type: "video/mp4", size: 8192 },
        { id: "att-audio", name: "note.mp3", type: "audio/mpeg", size: 2048 },
        { id: "att-pdf", name: "spec.pdf", type: "application/pdf", size: 1024 },
      ],
    }),
  ];

  const { app, fake } = await mountIssueThread(comments);
  await fake.pumpUntil(app, () => fake.calls.filter((c) => c.op === "attachment.file").length >= 4);
  await fake.pump(app);

  expect(app.count("id:issue-message >> id:issue-message-body")).toBe(1);
  expect(app.count("id:issue-message >> id:attachment-screenshot.png")).toBe(1);
  expect(app.count("id:issue-message >> id:attachment-demo.mp4")).toBe(1);
  expect(app.count("id:issue-message >> id:attachment-note.mp3")).toBe(1);
  expect(app.count("id:issue-message >> id:attachment-note.mp3 >> id:attachment-play")).toBe(1);
  expect(app.count("id:issue-message >> id:attachment-spec.pdf")).toBe(1);

  expect(app.count("id:lightbox")).toBe(0);
  await app.press("id:attachment-screenshot.png");
  expect(app.count("id:lightbox")).toBe(1);
  expect(app.count("id:lightbox-name")).toBe(1);
  expect(app.shows("id:lightbox >> text:screenshot.png")).toBe(true);

  await app.press("id:lightbox-close");
  expect(app.count("id:lightbox")).toBe(0);
});

function acceptanceSnapshot(noteId: NoteId): BaseViewSnapshot {
  return {
    noteId,
    sheets: [{ id: "sheet1", name: "Acceptance", rowCount: 1 }],
    activeSheetId: "sheet1",
    activeViewId: "v_table",
    activeViewKind: "table",
    activeView: { id: "v_table", name: "Table", kind: "table" },
    views: [{ id: "v_table", name: "Table", kind: "table" }],
    columns: [{ id: "c_standard", name: "Standard", kind: "text", isPrimary: true }],
    primaryColumnId: "c_standard",
    rows: [
      {
        id: "r1",
        noteId: "" as NoteId,
        createdAt: SCENARIO_NOW,
        updatedAt: SCENARIO_NOW,
        cells: { c_standard: { _tag: "text", value: "Cards keep 16px gaps" } },
      },
    ],
    groups: [],
    summaries: [],
    totalRows: 1,
  };
}

test("IssueThread lets a pasted screenshot become an acceptance row's before shot", async () => {
  const comments: ChatMessage[] = [
    makeComment({
      id: "m-shot",
      channel: "ch-issue-86",
      number: 1,
      text: "Here is how it looks now.",
      attachments: [{ id: "att-now", name: "now.png", type: "image/png", size: 4096 }],
    }),
  ];
  const { app, fake } = await mountIssueThread(comments, "note_acc_86" as NoteId);
  await fake.pumpUntil(app, () => app.count("id:issue-evidence-before-att-now") === 1);
  await app.press("id:issue-evidence-before-att-now");
  await fake.pumpUntil(app, () => app.count("id:base-row-pick-r1") === 1);
  await app.press("id:base-row-pick-r1");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.evidence.attach"));
  expect(fake.calls.find((c) => c.op === "issue.evidence.attach")?.payload).toEqual({ id: "i-thread-att", row: "r1", side: "before", attachmentId: "att-now" });
});

test("IssueThread omits Markdown box on attachment-only comments", async () => {
  const comments: ChatMessage[] = [
    makeComment({
      id: "m-only-att",
      channel: "ch-issue-86",
      number: 1,
      text: "   \n ",
      attachments: [{ id: "att-only", name: "only-image.png", type: "image/png", size: 1024 }],
    }),
  ];

  const { app, fake } = await mountIssueThread(comments);
  await fake.pumpUntil(app, () => app.count("id:issue-message >> id:attachment-only-image.png") === 1);

  expect(app.count("id:issue-message")).toBe(1);
  expect(app.count("id:issue-message >> id:issue-message-body")).toBe(0);
  expect(app.count("id:issue-message >> id:attachment-only-image.png")).toBe(1);
});

test("IssueThread renders inline Markdown attachment image URLs as clickable thumbnails opening Lightbox and ignores code blocks", async () => {
  const comments: ChatMessage[] = [
    makeComment({
      id: "m-inline-md-img",
      channel: "ch-issue-86",
      number: 1,
      text: [
        "Verified fix:",
        "",
        "![Relative screenshot](/api/v1/attachment/att-rel-1)",
        "![Remote screenshot](http://127.0.0.1:8790/api/v1/attachment/att-http-2)",
        "",
        "Example `![inline-code](/api/v1/attachment/att-code-inline)` should remain code.",
        "",
        "```markdown",
        "![fenced-code](/api/v1/attachment/att-code-fenced)",
        "```",
      ].join("\n"),
      attachments: [{ id: "att-rel-1", name: "rel.png", type: "image/png", size: 2048 }],
    }),
  ];

  const { app, fake } = await mountIssueThread(comments);
  await fake.pumpUntil(app, () => app.count("id:markdown-image-att-rel-1") === 1 && app.count("id:markdown-image-att-http-2") === 1);
  await fake.pump(app);

  // Both relative and HTTP attachment URLs render inline clickable thumbnails inside Markdown.
  expect(app.count("id:issue-message-body >> id:markdown-image-thumb")).toBe(2);
  // Deduplicates attachment already rendered inline via Markdown, avoiding double thumbnail.
  expect(app.count("id:attachment-rel.png")).toBe(0);
  // Code blocks and inline code are never rewritten into thumbnails.
  expect(app.count("id:markdown-image-att-code-inline")).toBe(0);
  expect(app.count("id:markdown-image-att-code-fenced")).toBe(0);
  expect(app.texts().join("\n")).not.toContain("/api/v1/attachment/att-rel-1");

  // Clicking first thumbnail opens Lightbox with both inline images navigable via Next.
  expect(app.count("id:lightbox")).toBe(0);
  await app.press("id:markdown-image-att-rel-1");
  expect(app.count("id:lightbox")).toBe(1);
  expect(app.shows("id:lightbox >> text:Relative screenshot")).toBe(true);

  await app.press("id:lightbox-next");
  expect(app.shows("id:lightbox >> text:Remote screenshot")).toBe(true);

  await app.press("id:lightbox-close");
  expect(app.count("id:lightbox")).toBe(0);
});
