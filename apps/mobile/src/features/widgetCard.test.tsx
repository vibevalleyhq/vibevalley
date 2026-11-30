import { expect, open, test, type StubResponse } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { splitMarkdownWidgetBlocks } from "../design/WidgetCard";
import { PROFILE_STORAGE_KEY, TEST_HARNESS_TOKEN_KEY } from "../infra/storage";
import { emptyBoardSummary } from "../test/board";

const BASE = "http://127.0.0.1:8891";
const TOKEN = "vv_dev_mobile_widget_token";
const NOW = 1_764_000_000_000;

function harnessStorage(): Record<string, string> {
  return {
    [PROFILE_STORAGE_KEY]: JSON.stringify({
      baseUrl: BASE,
      deviceName: "iPhone",
      serverName: "Lucas MacBook Pro",
    }),
    [TEST_HARNESS_TOKEN_KEY]: TOKEN,
  };
}

function sseResponse(events: readonly { readonly id?: string; readonly data: unknown }[]): StubResponse {
  const body = events.map((ev) => `${ev.id !== undefined ? `id: ${ev.id}\n` : ""}data: ${JSON.stringify(ev.data)}\n\n`).join("");
  return {
    status: 200,
    headers: { "content-type": "text/event-stream", "x-test-hold-open": "1" },
    body,
  };
}

function okEnvelope(data: unknown): StubResponse {
  return {
    status: 200,
    headers: { "content-type": "application/json" },
    body: { bizCode: 0, message: "ok", data },
  };
}

test("splitMarkdownWidgetBlocks extracts fenced widget blocks while preserving other code blocks", () => {
  const md = [
    "Intro text",
    "",
    "```rust",
    "fn main() {}",
    "```",
    "",
    "```widget",
    "export function render(state) {",
    "  return vv.ui.Card({ title: 'Build Health', children: [vv.ui.Metric({ label: 'Pass', value: '100%' })] });",
    "}",
    "```",
    "",
    "Footer text",
  ].join("\n");

  const segments = splitMarkdownWidgetBlocks(md);
  expect(segments.length).toBe(3);
  expect(segments[0]?.kind).toBe("markdown");
  expect(segments[1]?.kind).toBe("widget");
  if (segments[1]?.kind === "widget") {
    expect(segments[1].title).toBe("Build Health");
    expect(segments[1].unsafeReasons).toEqual([]);
  }
  expect(segments[2]?.kind).toBe("markdown");
});

test("IssuesTab and ChannelsTab render fenced widget blocks as native WidgetCard with Preview/Source toggle", async () => {
  setLocale("en");
  const widgetFence = [
    "Check widget:",
    "",
    "```widget",
    "export function render(state) {",
    "  return vv.ui.Card({ title: 'Latency Probe', children: [vv.ui.Metric({ label: 'P95', value: '12ms' })] });",
    "}",
    "```",
  ].join("\n");

  const app = await open("../../App.story.tsx", {
    platform: "macos",
    locale: "en-US",
    width: 390,
    height: 844,
    storage: harnessStorage(),
    network: {
      [`GET ${BASE}/api/v1/slice/inbox`]: sseResponse([{ id: "1", data: { seq: 1, call: "idle", callReason: "", items: [] } }]),
      [`GET ${BASE}/api/v1/slice/collab`]: sseResponse([
        {
          id: "2",
          data: {
            seq: 2,
            channelSummary: { unreadTotal: 0, unreadUnder: {} },
            connectors: [],
            chat: {
              userMentions: [],
              channels: [
                {
                  id: "ch-1",
                  type: "channel",
                  default: true,
                  category: "",
                  notify: "all",
                  name: "general",
                  description: "",
                  replies: 1,
                  title: "general",
                  subjectKind: null,
                  at: NOW,
                },
              ],
            },
          },
        },
      ]),
      [`GET ${BASE}/api/v1/slice/sessions`]: sseResponse([{ id: "3", data: { seq: 3, machines: [], sessions: [] } }]),
      [`GET ${BASE}/api/v1/slice/board`]: sseResponse([
        {
          id: "4",
          data: {
            seq: 4,
            boardSummary: emptyBoardSummary,
            issues: [
              {
                id: "issue-w1",
                number: 186,
                bodyNoteId: "note_issue-w1",
                title: "QuickJS Widget Issue",
                description: widgetFence,
                mandate: { strength: "explicit", maxBotReviewRounds: 2, autoSubmitPr: false },
                repo: "vibevalley",
                assignments: [],
                priority: "high",
                createdAt: NOW,
                blockedBy: [],
                status: "todo",
                moves: [{ to: "in_progress", does: "track" }],
                deliver: "change",
                findings: [],
                questions: [],
                criteria: [],
                checks: [],
                stage: { state: "draft", acts: [] },
              },
            ],
          },
        },
      ]),
      [`POST ${BASE}/api/v1/channel/message/list`]: okEnvelope([
        {
          id: "msg-w1",
          number: 1,
          channel: "ch-1",
          from: "orch",
          actor: { kind: "agent", id: "orch", role: "orchestrator", name: "Orchestrator" },
          name: "Orchestrator",
          kind: "chat",
          text: widgetFence,
          mentions: [],
          outcome: null,
          spoken: false,
          at: NOW,
          revision: 1,
          reactions: [],
          attachments: [],
          embeds: [],
        },
      ]),
      [`GET ${BASE}/api/v1/subscribe/channel.follow*`]: sseResponse([]),
    },
  });

  // 1. ChannelsTab renders native WidgetCard inside channel message.
  await app.press("id:tab-channels");
  await app.waitFor("id:channel-row-ch-1");
  await app.press("id:channel-row-ch-1");
  await app.waitFor("id:mobile-widget-card");
  expect(app.texts()).toContain("Latency Probe");
  expect(app.texts().join("\n")).toContain("vv.ui.Card");

  await app.press("id:mobile-widget-toggle-mode");
  expect(app.texts()).toContain(t("web.note.widget.modePreview"));

  // 2. IssuesTab renders native WidgetCard inside issue description.
  await app.press("id:tab-issues");
  await app.waitFor("id:issue-row-issue-w1");
  await app.press("id:issue-row-issue-w1");
  await app.waitFor("id:issue-detail-description >> id:mobile-widget-card");
});
