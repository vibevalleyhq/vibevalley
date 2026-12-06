import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import {
  agentParticipant,
  type Channel,
  type Chat,
  type FeedFoldEntry,
  LOCAL_USER_PARTICIPANT,
  type MessageId,
  type SettingsStatus,
  type SliceBundle,
} from "@vibevalley/protocol";

import { fakeHost, type FakeHost } from "../../../fixtures/fakeHost";
import { SCENARIO_NOW, type ScenarioDensity, scenarios } from "../../../fixtures/scenarios";
import { channelTime } from "../../../infra/base/format";
import { setCoreBridgeForTest } from "../../../infra/rich";
import { channelLabel, feedOf, sidebarChannelsOf } from "../model/places";

const min = 60_000;
const day = 24 * 60 * min;

function makeChannel(id: string, more: Partial<Channel> = {}): Channel {
  return {
    id,
    type: "channel",
    default: false,
    category: "",
    notify: "all",
    description: "",
    subjectKind: null,
    replies: 0,
    title: id,
    name: id,
    at: SCENARIO_NOW - 60 * min,
    ...more,
  };
}

function makeDirect(id: string, title: string, peer: string, more: Partial<Channel> = {}): Channel {
  return {
    ...makeChannel(id, more),
    type: "direct",
    peer,
    title,
    name: undefined,
  };
}

async function mountChat(density: ScenarioDensity, configure?: (fake: FakeHost) => void, opts?: { locale?: "zh" | "en"; state?: SliceBundle }) {
  const base = scenarios[density];
  const fixture = opts?.state ? { state: opts.state, responses: base.responses } : base;
  const fake = fakeHost(fixture, { route: "/chat", ...(opts?.locale ? { locale: opts.locale } : {}) });
  configure?.(fake);
  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);
  return { app, fake };
}

test("sidebarChannelsOf keeps the order the collab slice sends and picks open channels and directs by filter", () => {
  // In the order crates/core sort_channels_for_sidebar gives: default, then by recent activity, then archived.
  const chat: Chat = {
    channels: [
      makeChannel("general", { default: true, at: SCENARIO_NOW - 200 * min }),
      makeChannel("t1", { type: "thread", parent: "general", at: SCENARIO_NOW - 1 * min }),
      makeDirect("dm-orc", "全能主助手", "orchestrator", {
        at: SCENARIO_NOW - 50 * min,
        last: { from: "orchestrator", name: "全能主助手", text: "你好", at: SCENARIO_NOW - 2 * min },
      }),
      makeDirect("dm-worker", "小林", agentParticipant("xiaolin"), { at: SCENARIO_NOW - 10 * min }),
      makeChannel("old-group", { at: SCENARIO_NOW - 120 * min }),
      makeChannel("archived-group", { archived: SCENARIO_NOW - 5 * min, at: SCENARIO_NOW - 1 * min }),
    ],
    userMentions: [],
  };

  expect(sidebarChannelsOf(chat, "all").map((c) => c.id)).toEqual(["general", "dm-orc", "dm-worker", "old-group"]);
  expect(sidebarChannelsOf(chat, "group").map((c) => c.id)).toEqual(["general", "old-group"]);
  expect(sidebarChannelsOf(chat, "direct").map((c) => c.id)).toEqual(["dm-orc", "dm-worker"]);
});

test("channelTime formats today, yesterday, same-year dates, and earlier years", () => {
  setLocale("zh");
  const now = new Date(2026, 10, 25, 14, 30).getTime();
  expect(channelTime(undefined, now)).toBe("");
  expect(channelTime(0, now)).toBe("");
  expect(channelTime(new Date(2026, 10, 25, 9, 5).getTime(), now)).toBe("09:05");
  expect(channelTime(new Date(2026, 10, 24, 20, 0).getTime(), now)).toBe(t("web.base.time.yesterday"));
  expect(channelTime(new Date(2026, 10, 20, 10, 0).getTime(), now)).toBe("11/20");
  expect(channelTime(new Date(2025, 11, 31, 10, 0).getTime(), now)).toBe("2025/12/31");
});

test("Sidebar renders a unified chat list without session section, filters channels/directs, and opens new-chat menu", async () => {
  setLocale("zh");
  const base = scenarios.typical;
  const customChat: Chat = {
    userMentions: base.state.collab.chat?.userMentions ?? [],
    channels: [
      makeChannel("general", {
        default: true,
        orchestrator: "orchestrator",
        members: ["orchestrator"],
        unread: 3,
        last: { from: LOCAL_USER_PARTICIPANT, name: "你", text: "看看今日进展", at: SCENARIO_NOW - 3 * min },
      }),
      makeDirect("d-orchestrator", "全能主助手", "orchestrator", {
        at: SCENARIO_NOW - 2 * min,
        last: { from: "orchestrator", name: "全能主助手", text: "我随时待命", at: SCENARIO_NOW - 1 * min },
      }),
      makeDirect("d-xiaolin", "小林", agentParticipant("xiaolin"), {
        at: SCENARIO_NOW - day,
      }),
    ],
  };
  const state: SliceBundle = {
    ...base.state,
    collab: { ...base.state.collab, chat: customChat, channelSummary: { unreadTotal: 3, unreadUnder: { general: 3 } } },
  };
  const { app, fake } = await mountChat("typical", undefined, { state });
  await fake.pumpUntil(app, () => app.count("id:channels-side") === 1);

  expect(app.count("id:side-section-helpers")).toBe(0);
  expect(app.count("id:side-section-channels")).toBe(0);
  expect(app.count("id:side-section-directs")).toBe(0);
  expect(app.count("id:channel-orchestrator-line")).toBe(0);
  expect(app.count("id:channel-row-general")).toBe(1);
  expect(app.count("id:channel-row-d-orchestrator")).toBe(1);
  expect(app.count("id:channel-row-d-xiaolin")).toBe(1);

  await app.press("id:chat-filter-group");
  expect(app.count("id:channel-row-general")).toBe(1);
  expect(app.count("id:channel-row-d-orchestrator")).toBe(0);

  await app.press("id:chat-filter-direct");
  expect(app.count("id:channel-row-general")).toBe(0);
  expect(app.count("id:channel-row-d-orchestrator")).toBe(1);
  expect(app.count("id:channel-row-d-xiaolin")).toBe(1);

  await app.press("id:chat-filter-all");
  expect(app.count("id:channel-row-general")).toBe(1);
  expect(app.count("id:channel-row-d-orchestrator")).toBe(1);

  await app.press("id:chat-new");
  await fake.pumpUntil(app, () => app.count("id:direct-picker") === 1);
  expect(app.count("id:new-channel")).toBe(1);
  expect(app.count("id:direct-picker")).toBe(1);

  await app.press("id:chat-open-runs");
  await fake.pumpUntil(app, () => app.count("id:runs-page") === 1);
  expect(app.count("id:runs-page")).toBe(1);
});

test("Sidebar only renders channel-readiness-alert when orchestrator readiness is missing", async () => {
  setLocale("zh");
  const baseSettings = scenarios.typical.responses["setting.get"] as SettingsStatus;

  const readyChat = await mountChat("typical", (f) => {
    f.respond("setting.get", {
      ...baseSettings,
      readiness: { ...baseSettings.readiness, orchestrator: { ready: true } },
    });
  });
  await readyChat.fake.pumpUntil(readyChat.app, () => readyChat.app.count("id:channels-side") === 1);
  expect(readyChat.app.count("id:channel-readiness-alert")).toBe(0);

  const missingChat = await mountChat(
    "typical",
    (f) => {
      f.respond("setting.get", {
        ...baseSettings,
        readiness: { ...baseSettings.readiness, orchestrator: { ready: false, missing: "deepseekKey" } },
      });
    },
    {
      state: {
        ...scenarios.typical.state,
        collab: {
          ...scenarios.typical.state.collab,
          chat: {
            userMentions: [],
            channels: [
              makeChannel("general", { default: true }),
              makeDirect("d-orchestrator", "全能主助手", "orchestrator", {
                at: SCENARIO_NOW - 2 * min,
                last: { from: "orchestrator", name: "全能主助手", text: "我随时待命", at: SCENARIO_NOW - 1 * min },
              }),
            ],
          },
        },
      },
    },
  );
  await missingChat.fake.pumpUntil(missingChat.app, () => missingChat.app.count("id:channel-readiness-alert") === 1);
  expect(missingChat.app.count("id:orchestrator-fix")).toBe(1);
  // Readiness alert lives inside the main conversation area rather than cramped in the narrow sidebar.
  expect(missingChat.app.count("id:channel-main >> id:channel-readiness-alert")).toBe(1);
  expect(missingChat.app.count("id:channels-side >> id:channel-readiness-alert")).toBe(0);
  // Warning is shown once in the conversation alert banner, not duplicated in the orchestrator DM preview row.
  const warnText = "回不了话：还没填 DeepSeek 的 API 密钥";
  expect(missingChat.app.texts().filter((line) => line === warnText).length).toBe(1);
  expect(missingChat.app.shows("id:channel-row-d-orchestrator >> text:我随时待命")).toBe(true);
  // Rail, sidebar header, and chat tab use unified 频道 terminology.
  expect(missingChat.app.texts()).not.toContain("聊天");
  expect(missingChat.app.texts()).not.toContain("对话");
  expect(missingChat.app.texts().filter((line) => line === "频道").length).toBeGreaterThanOrEqual(2);
});

test("Chat displays server-localized runtime API-key error in channel sidebar preview, thread preview card, and threads list", async () => {
  setLocale("zh");
  const localized = t("web.issue.error.missingApiKey");
  const base = scenarios.typical;
  const general = makeChannel("general", {
    default: true,
    orchestrator: "orchestrator",
    members: ["orchestrator"],
    last: { from: "w1", name: "Ada #4", text: localized, at: SCENARIO_NOW - 2 * min },
  });
  const thread = makeChannel("general:1", {
    type: "thread",
    parent: "general",
    root: "m-root" as MessageId,
    rootNumber: 1,
    title: "Ada #4",
    name: "Ada #4",
    replies: 1,
    last: { from: "w1", name: "Ada #4", text: localized, at: SCENARIO_NOW - min },
  });
  const state: SliceBundle = {
    ...base.state,
    collab: {
      ...base.state.collab,
      chat: {
        userMentions: [],
        channels: [general, thread],
      },
      channelSummary: { unreadTotal: 0, unreadUnder: {} },
    },
  };
  const { app, fake } = await mountChat(
    "typical",
    (f) => {
      f.respond("channel.message.list", [
        {
          id: "m-root",
          channel: "general",
          number: 1,
          from: "orchestrator",
          name: "全能主助手",
          actor: { kind: "agent", role: "orchestrator", id: "orchestrator" },
          kind: "chat",
          text: "已派 Ada 处理 #4",
          at: SCENARIO_NOW - 3 * min,
          attachments: [],
          embeds: [],
          reactions: [],
        },
      ]);
    },
    { locale: "zh", state },
  );
  await fake.pumpUntil(app, () => app.count("id:thread-preview-general:1") === 1);

  expect(app.texts().join("\n")).not.toContain("no API key is set");
  expect(app.shows(`id:channel-row-general >> text:Ada #4: ${localized}`)).toBe(true);
  expect(app.shows(`id:thread-preview-general:1 >> text:${localized}`)).toBe(true);

  await app.press("id:channel-more-menu");
  await fake.pumpUntil(app, () => app.count("id:more-threads") === 1);
  await app.press("id:more-threads");
  await fake.pumpUntil(app, () => app.count("id:thread-general:1") === 1);
  expect(app.texts().join("\n")).not.toContain("no API key is set");
  expect(app.shows(`id:thread-general:1 >> text:${t("shared.join.labeled", { label: "Ada #4", text: localized })}`)).toBe(true);
});

test("feedOf hands Rust each message's fold facts and keeps its rows; without VvCore every message stands alone", () => {
  setLocale("zh");
  const first = {
    id: "m1" as MessageId,
    channel: "general",
    number: 1,
    from: LOCAL_USER_PARTICIPANT,
    name: "你",
    actor: { kind: "user" as const, id: LOCAL_USER_PARTICIPANT, name: "你" },
    kind: "chat" as const,
    text: "第一段",
    at: SCENARIO_NOW - 2 * min,
    revision: 1,
    mentions: [],
    spoken: false,
    reactions: [{ emoji: "👍", by: ["orchestrator"] }],
    attachments: [],
    embeds: [],
    outcome: null,
  };
  const second = { ...first, id: "m2" as MessageId, number: 2, text: "第二段", at: SCENARIO_NOW - min, reactions: [] };
  const third = { ...second, id: "m3" as MessageId, number: 3, text: "第三段", at: SCENARIO_NOW - 30_000 };
  expect(feedOf(undefined, [first, second, third], "", new Date(SCENARIO_NOW)).map((i) => i.continues)).toEqual([false, false, true]);
  let seen: readonly FeedFoldEntry[] = [];
  const restore = setCoreBridgeForTest({
    foldChannelFeed: (entries) => {
      seen = entries;
      return entries.map((_, i) => ({ continues: i === 2, newDay: i === 0 }));
    },
  });
  try {
    const items = feedOf(undefined, [first, second, third], "", new Date(SCENARIO_NOW));
    expect(seen.map((e) => [e.sender, e.hasReactions, e.isReply, e.startsThread])).toEqual([
      [LOCAL_USER_PARTICIPANT, true, false, false],
      [LOCAL_USER_PARTICIPANT, false, false, false],
      [LOCAL_USER_PARTICIPANT, false, false, false],
    ]);
    expect(items.map((i) => [i.continues, i.day !== undefined])).toEqual([
      [false, true],
      [false, false],
      [true, false],
    ]);
  } finally {
    restore();
  }
});

test("Chat does not carry stale cross-page note context pill when navigating from /notes to /chat", async () => {
  setLocale("zh");
  const fake = fakeHost(scenarios.typical, { route: "/notes", locale: "zh" });
  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);
  await app.press("text:频道");
  await fake.pumpUntil(app, () => app.count("id:composer") === 1);
  expect(app.count("id:note-context-pill")).toBe(0);
});

test("Missing orchestrator keys sit inside the composer, retitle its placeholder, and mark @orchestrator unavailable above a narrow menu", async () => {
  setLocale("zh");
  const baseSettings = scenarios.typical.responses["setting.get"] as SettingsStatus;
  const general = makeChannel("general", { default: true, orchestrator: "orchestrator", members: ["orchestrator"] });
  const { app, fake } = await mountChat(
    "typical",
    (f) => {
      f.respond("setting.get", {
        ...baseSettings,
        readiness: { ...baseSettings.readiness, orchestrator: { ready: false, missing: "deepseekKey" } },
      });
    },
    { state: { ...scenarios.typical.state, collab: { ...scenarios.typical.state.collab, chat: { userMentions: [], channels: [general] } } } },
  );
  await fake.pumpUntil(app, () => app.count("id:composer >> id:channel-readiness-alert") === 1);
  expect(app.count("id:composer >> id:orchestrator-fix")).toBe(1);
  expect(app.count(`label:${t("web.channel.sendToPeople", { label: channelLabel(general) })}`)).toBe(1);

  await app.type("id:composer-input", "@");
  await fake.pumpUntil(app, () => app.count("id:mentions") === 1);
  expect(app.count("id:mentions >> id:mention-unavailable")).toBe(1);
  const menu = app.layout("id:mentions");
  const alert = app.layout("id:channel-readiness-alert");
  expect(menu!.width).toBeLessThanOrEqual(360);
  expect(menu!.y + menu!.height).toBeLessThanOrEqual(alert!.y + 8);
});

test("An empty channel shows no row time, a chat tile avatar, and starters that fill the composer", async () => {
  setLocale("zh");
  const general = makeChannel("general", { default: true, orchestrator: "orchestrator", members: ["orchestrator"] });
  const { app, fake } = await mountChat("typical", (f) => f.respond("channel.message.list", []), {
    state: { ...scenarios.typical.state, collab: { ...scenarios.typical.state.collab, chat: { userMentions: [], channels: [general] } } },
  });
  await fake.pumpUntil(app, () => app.count("id:chat-starters") === 1);
  expect(app.count("id:channel-row-general >> id:channel-avatar-tile")).toBe(1);
  expect(app.count("id:channel-row-general >> id:channel-avatar-lead")).toBe(0);
  expect(app.shows(`id:channel-row-general >> text:${channelTime(general.at, SCENARIO_NOW)}`)).toBe(false);

  await app.press("id:chat-starter-starterFix");
  await fake.pumpUntil(app, () => app.value("id:composer-input") === t("web.channel.starterFix"));
  expect(app.value("id:composer-input")).toBe(t("web.channel.starterFix"));
});

test("@ offers teammates with no session here and # offers issues and notes, inserting a reference", async () => {
  setLocale("zh");
  const general = makeChannel("general", { default: true, orchestrator: "orchestrator", members: ["orchestrator"] });
  const { app, fake } = await mountChat("typical", undefined, {
    state: { ...scenarios.typical.state, collab: { ...scenarios.typical.state.collab, chat: { userMentions: [], channels: [general] } } },
  });
  await fake.pumpUntil(app, () => app.count("id:composer-input") === 1);
  const issue = scenarios.typical.state.board.issues[0];

  await app.type("id:composer-input", "@阿");
  await fake.pumpUntil(app, () => app.count("id:mentions") === 1);
  // The menu names people; their `@agent:<id>` token never shows.
  expect(app.texts().some((s) => s.startsWith("@agent:"))).toBe(false);
  expect(app.shows("id:mentions >> text:阿花")).toBe(true);

  await app.press("id:mentions >> text:阿花");
  await fake.pumpUntil(app, () => app.value("id:composer-input") === "@阿花 ");
  await app.type("id:composer-input", `#${issue.number}`);
  await fake.pumpUntil(app, () => app.count(`id:mention-#${issue.number}`) === 1);
  await app.press(`id:mention-#${issue.number}`);
  await fake.pumpUntil(app, () => app.value("id:composer-input") === `@阿花 #${issue.number} `);
});

test("regression: the 工单 tab lists the channel's issues, and the cron empty state's example fills the composer", async () => {
  setLocale("zh");
  const { app, fake } = await mountChat("typical");
  await fake.pumpUntil(app, () => app.count("id:tab-issues") === 1);

  await app.press("id:tab-issues");
  await fake.pumpUntil(app, () => app.count("id:channel-issue-18") === 1);
  expect(app.texts().some((s) => s.includes("@orchestrator"))).toBe(false);

  await app.press("id:channel-row-design");
  await fake.pumpUntil(app, () => app.count("id:tab-crons") === 1);
  await app.press("id:tab-crons");
  await fake.pumpUntil(app, () => app.count("id:cron-example") === 1);
  expect(app.texts().filter((s) => s === t("web.channel.crons.emptyTitle")).length).toBe(1);
  await app.press("id:cron-example");
  await fake.pumpUntil(app, () => app.value("id:composer-input") === t("web.channel.crons.example"));
});

test("regression: clicking an orchestrator in LocalAgentsSection or Members panel opens its direct channel", async () => {
  setLocale("zh");
  const general = makeChannel("general", { default: true, orchestrator: "orchestrator", members: ["orchestrator"] });
  const dm = makeDirect("dm-orc", "全能主助手", "orchestrator", { at: SCENARIO_NOW - min });
  const directCalls: string[] = [];
  const { app, fake } = await mountChat(
    "typical",
    (f) => {
      f.respond("channel.direct.create", (payload: { agent: string }) => {
        directCalls.push(payload.agent);
        return dm.id;
      });
    },
    {
      state: { ...scenarios.typical.state, collab: { ...scenarios.typical.state.collab, chat: { userMentions: [], channels: [general] } } },
    },
  );
  await fake.pumpUntil(app, () => app.count("id:local-agent-orchestrator") === 1);

  await app.press("id:local-agent-orchestrator");
  await fake.pumpUntil(app, () => directCalls.length === 1);
  expect(directCalls).toEqual(["orchestrator"]);
  await fake.setSlice(app, "collab", {
    ...scenarios.typical.state.collab,
    chat: { userMentions: [], channels: [general, dm] },
  });
  await fake.pumpUntil(app, () => app.count("id:channel-row-dm-orc") === 1);

  // Return to #general, open Members panel, and click the orchestrator row to jump into its DM.
  await app.press("id:channel-row-general");
  await fake.pumpUntil(app, () => app.count("id:channel-more-menu") === 1);
  await app.press("id:channel-more-menu");
  await fake.pumpUntil(app, () => app.shows(`text:${t("web.channel.members.open")}`));
  await app.press(`text:${t("web.channel.members.open")}`);
  await fake.pumpUntil(app, () => app.count("id:member-orchestrator-orchestrator") === 1);
  await app.press("id:member-orchestrator-orchestrator");
  await fake.pumpUntil(app, () => directCalls.length === 2);
  expect(directCalls).toEqual(["orchestrator", "orchestrator"]);
});

test("regression: clicking send transforms the send button slot in-place into stop without showing both buttons", async () => {
  setLocale("zh");
  const general = makeChannel("general", { default: true, orchestrator: "orchestrator", members: ["orchestrator"] });
  let sentCount = 0;
  let stoppedAgent: string | undefined;
  const { app, fake } = await mountChat(
    "typical",
    (f) => {
      f.respond("channel.message.send", () => {
        sentCount += 1;
        return {};
      });
      f.respond("session.stop", (payload: { id: string }) => {
        stoppedAgent = payload.id;
        return {};
      });
    },
    {
      state: { ...scenarios.typical.state, collab: { ...scenarios.typical.state.collab, chat: { userMentions: [], channels: [general] } } },
    },
  );
  await fake.pumpUntil(app, () => app.count("id:send") === 1);
  expect(app.count("id:stop")).toBe(0);
  const sendRect = app.layout("id:send")!;

  await app.type("id:composer-input", "帮我检查一下构建状态");
  await fake.pumpUntil(app, () => (app.value("id:composer-input") ?? "").includes("帮我检查"));
  await app.press("id:send");

  // Single primary slot: send morphs immediately in-place into stop (never both side-by-side).
  await fake.pumpUntil(app, () => app.count("id:stop") === 1);
  expect(sentCount).toBe(1);
  expect(app.count("id:send")).toBe(0);
  const stopRect = app.layout("id:stop")!;
  expect(Math.abs(stopRect.x - sendRect.x)).toBeLessThanOrEqual(1);
  expect(Math.abs(stopRect.y - sendRect.y)).toBeLessThanOrEqual(1);

  // Clicking stop dispatches session.stop and restores the send slot.
  await app.press("id:stop");
  await fake.pumpUntil(app, () => stoppedAgent === "orchestrator" && app.count("id:send") === 1);
  expect(app.count("id:stop")).toBe(0);
});

test("regression: opening channel members status panel floats over chat without squeezing message list width", async () => {
  setLocale("zh");
  const general = makeChannel("general", { default: true, orchestrator: "orchestrator", members: ["orchestrator"] });
  const { app, fake } = await mountChat("typical", undefined, {
    state: { ...scenarios.typical.state, collab: { ...scenarios.typical.state.collab, chat: { userMentions: [], channels: [general] } } },
  });
  await fake.pumpUntil(app, () => app.count("id:channel-more-menu") === 1 && app.count("id:composer") === 1);
  const beforeComposer = app.layout("id:composer")!;

  await app.press("id:channel-more-menu");
  await fake.pumpUntil(app, () => app.shows(`text:${t("web.channel.members.open")}`));
  await app.press(`text:${t("web.channel.members.open")}`);
  await fake.pumpUntil(app, () => app.count("id:members-overlay") === 1 && app.count("id:members") === 1);

  const afterComposer = app.layout("id:composer")!;
  expect(Math.abs(afterComposer.width - beforeComposer.width)).toBeLessThanOrEqual(1);
  expect(Math.abs(afterComposer.x - beforeComposer.x)).toBeLessThanOrEqual(1);

  // Dismiss via backdrop without disturbing layout.
  await app.press("id:members-backdrop");
  await fake.pumpUntil(app, () => app.count("id:members-overlay") === 0);
});
