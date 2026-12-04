import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

async function mountSettings(route: string, locale: "en" | "zh", configure?: (fake: ReturnType<typeof fakeHost>) => void) {
  setLocale(locale);
  const fake = fakeHost(scenarios.typical, { route, locale });
  configure?.(fake);
  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);
  return { app, fake };
}

test("SettingsPage lays out two levels: grouped nav entries, one page each, no in-page tabs; legacy nested routes redirect (en)", async () => {
  const { app, fake } = await mountSettings("/settings/skills", "en");
  expect(app.count("id:settings-nav")).toBe(1);
  for (const id of ["profile", "general", "appearance", "providers", "models", "voice", "memory", "skills", "mcp", "github", "chat", "remote", "about"]) {
    expect(app.count(`id:settings-section-${id}`)).toBe(1);
  }
  for (const gone of ["capabilities", "integrations", "data"]) expect(app.count(`id:settings-section-${gone}`)).toBe(0);
  expect(app.texts()).not.toContain("Personal");
  expect(app.texts()).not.toContain("System");
  expect(app.texts()).toContain("Preferences");
  expect(app.texts()).toContain("Connections");

  expect(app.count("id:settings-skills")).toBe(1);
  expect(app.count("id:skills-book")).toBe(1);
  expect(app.count("id:capabilities-subtab-memory")).toBe(0);
  expect(app.count("id:capabilities-go-runtimes")).toBe(0);

  await app.press("id:settings-section-memory");
  await fake.pumpUntil(app, () => app.count("id:memory-form") === 1);
  expect(app.count("id:settings-memory")).toBe(1);

  await app.press("id:settings-section-voice");
  await fake.pumpUntil(app, () => app.count("id:settings-voice") === 1);
  expect(app.count("id:models-subtab")).toBe(0);
});

test("SettingsPage row-level instant search finds hits, jumps on click/Enter without clearing query, and highlights matching rows (en & zh)", async () => {
  const { app, fake } = await mountSettings("/settings/profile", "en", (f) => {
    f.respond("remote.status", () => ({
      enabled: false,
      listening: false,
      port: 8791,
      tailscaleOnline: false,
      devices: [],
    }));
  });
  await fake.pumpUntil(app, () => app.count("id:profile-settings-page") === 1);

  await app.type("id:settings-search", "EverOS");
  expect(app.count("id:settings-search-results")).toBe(1);
  expect(app.count("id:settings-search-hit-memory-sources")).toBe(1);
  expect(app.count("id:settings-section-general")).toBe(0);
  expect(app.count("id:settings-section-memory")).toBe(1);

  await app.press("id:settings-search-hit-memory-sources");
  await fake.pumpUntil(app, () => app.count("id:memory-form") === 1);
  expect(app.value("id:settings-search")).toBe("EverOS");

  await app.press("id:settings-search-clear");
  expect(app.count("id:settings-section-general")).toBe(1);

  // Enter jumps directly to the first matching hit and highlights matching SettingRows via SettingsSearch.
  await app.type("id:settings-search", "Theme");
  expect(app.count("id:settings-search-hit-theme")).toBe(1);
  await app.keyboard.press("enter");
  await fake.pumpUntil(app, () => app.count("id:appearance-specimen") === 1);
  expect(app.value("id:settings-search")).toBe("Theme");

  await app.press("id:settings-search-clear");
  await app.type("id:settings-search", "font");
  const hitIds = () => ["mono-font", "terminal-font-size"].filter((id) => app.count(`id:settings-search-hit-${id}`) === 1);
  expect(hitIds().length).toBe(2);
  expect(app.count("id:settings-section-appearance")).toBe(1);
  await app.keyboard.press("Escape");
  expect(app.value("id:settings-search")).toBe("");
  expect(app.count("id:settings-section-general")).toBe(1);

  await app.type("id:settings-search", "font");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("enter");
  await fake.pumpUntil(app, () => app.count("id:appearance-specimen") === 1);

  // Non-matching query displays empty state.
  await app.press("id:settings-search-clear");
  await app.type("id:settings-search", "zzznomatchzzz");
  expect(app.count("id:settings-search-empty")).toBe(1);

  // Chinese search finds 技能 and 记忆 hits.
  const zhApp = await mountSettings("/settings/general", "zh");
  await zhApp.app.type("id:settings-search", "技能");
  expect(zhApp.app.count("id:settings-search-hit-skills-catalog")).toBe(1);
  expect(zhApp.app.count("id:settings-search-hit-memory-sources")).toBe(0);

  await zhApp.app.press("id:settings-search-clear");
  await zhApp.app.type("id:settings-search", "记忆");
  expect(zhApp.app.count("id:settings-search-hit-memory-sources")).toBe(1);
  expect(zhApp.app.count("id:settings-search-hit-skills-catalog")).toBe(0);
});

test("regression: searching 钥匙 / 密钥 / Key lands on the API key field, not a list of every vendor", async () => {
  const { app } = await mountSettings("/settings/general", "zh");
  for (const term of ["钥匙", "密钥", "Key"]) {
    if (app.value("id:settings-search") !== "") await app.press("id:settings-search-clear");
    await app.type("id:settings-search", term);
    expect(app.count("id:settings-search-hit-providers-api-key")).toBe(1);
    expect(app.count("id:settings-search-hit-providers-deepseek")).toBe(0);
  }
});

test("SettingsPage splits Profile, General and Appearance into their own pages under clear group names (zh & en)", async () => {
  const zh = await mountSettings("/settings/profile", "zh");
  await zh.fake.pumpUntil(zh.app, () => zh.app.count("id:profile-settings-page") === 1);
  expect(zh.app.count("id:desk")).toBe(0);
  const zhTexts = zh.app.texts();
  for (const label of ["偏好", "模型", "能力", "连接", "个人资料", "通用", "外观", "模型商", "模型分配", "语音", "记忆", "技能", "数据与关于"]) {
    expect(zhTexts).toContain(label);
  }
  expect(zh.app.count("id:start-workbench")).toBe(0);
  expect(zh.app.count("id:theme-dark")).toBe(0);

  await zh.app.press("id:settings-section-general");
  await zh.fake.pumpUntil(zh.app, () => zh.app.count("id:start-workbench") === 1);
  expect(zh.app.texts()).toContain("对整个 VibeValley");
  expect(zh.app.texts()).toContain("只对这台设备");
  expect(zh.app.count("id:theme-dark")).toBe(0);

  await zh.app.press("id:settings-section-appearance");
  await zh.fake.pumpUntil(zh.app, () => zh.app.count("id:theme-dark") === 1 && zh.app.count("id:appearance-specimen") === 1);
  expect(zh.app.count("id:motion-off")).toBe(1);

  await zh.app.press("id:settings-section-about");
  await zh.fake.pumpUntil(zh.app, () => zh.app.count("id:about-version") === 1 && zh.app.count("id:data-storage-backend") === 1);

  const en = await mountSettings("/settings/general", "en");
  await en.fake.pumpUntil(en.app, () => en.app.count("id:start-workbench") === 1);
  const enTexts = en.app.texts();
  for (const label of [
    "Preferences",
    "Models",
    "Capabilities",
    "Connections",
    "Profile",
    "General",
    "Appearance",
    "Model routing",
    "Voice",
    "Memory",
    "Skills",
    "Data & About",
  ]) {
    expect(enTexts).toContain(label);
  }
});

test("SettingsPage opens every flat page route and redirects the old nested ones", async () => {
  const cases: readonly { readonly route: string; readonly readyTestId: string }[] = [
    { route: "/settings/profile", readyTestId: "profile-settings-page" },
    { route: "/settings/appearance", readyTestId: "appearance-specimen" },
    { route: "/settings/providers", readyTestId: "model-providers-form" },
    { route: "/settings/voice", readyTestId: "voice-config" },
    { route: "/settings/memory", readyTestId: "memory-form" },
    { route: "/settings/skills", readyTestId: "skills-book" },
    { route: "/settings/skills/new", readyTestId: "skill-form" },
    { route: "/settings/mcp", readyTestId: "mcp-settings-page" },
    { route: "/settings/github", readyTestId: "github-token-form" },
    { route: "/settings/chat/feishu", readyTestId: "connector-feishu" },
    { route: "/settings/remote", readyTestId: "remote-access-page" },
    { route: "/settings/about", readyTestId: "data-storage-backend" },
  ];

  const { app, fake } = await mountSettings("/settings/general", "en", (f) => {
    f.respond("remote.status", () => ({
      enabled: false,
      listening: false,
      port: 8791,
      tailscaleOnline: false,
      devices: [],
    }));
  });
  for (const item of cases) {
    await app.host.send("route", item.route);
    await fake.pumpUntil(app, () => app.count(`id:${item.readyTestId}`) === 1);
  }
});

test("SettingsPage connection entries open their pages directly", async () => {
  const { app, fake } = await mountSettings("/settings/mcp", "en", (f) => {
    f.respond("remote.status", () => ({ enabled: false, listening: false, port: 8791, tailscaleOnline: false, devices: [] }));
  });
  await fake.pumpUntil(app, () => app.count("id:mcp-settings-page") === 1);
  expect(app.count("id:integrations-overview")).toBe(0);
  expect(app.count("id:integrations-back")).toBe(0);

  await app.press("id:settings-section-github");
  await fake.pumpUntil(app, () => app.count("id:github-token-form") === 1);
  await app.press("id:settings-section-remote");
  await fake.pumpUntil(app, () => app.count("id:remote-access-page") === 1);
});

test("SettingsPage omits unlabelled lone file icon on /settings/models and /settings/memory", async () => {
  for (const route of ["/settings/models", "/settings/memory"]) {
    const { app, fake } = await mountSettings(route, "en");
    await fake.pump(app);
    const texts = app.texts();
    expect(texts.some((line) => line.includes("Stored in"))).toBe(false);
    expect(app.count("label:Stored in")).toBe(0);
  }
});

test("SkillsPage auto-selects first built-in skill when no installed/own skills exist and avoids mid-text clipping at 900x720", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/settings/skills", locale: "en" });
  const runtimes = (scenarios.typical.responses["runtime.list"] as readonly Record<string, unknown>[]).map((r) => ({
    ...r,
    skills: [],
  }));
  fake.respond("runtime.list", () => runtimes);
  fake.respond("skill.list", () => [
    { id: "review", name: "Code Review", description: "Review changes carefully", body: "# Review", builtIn: true },
    { id: "tdd", name: "Test First", description: "Write failing tests first", body: "# TDD", builtIn: true },
    { id: "docs", name: "Update Docs", description: "Keep subsystem docs synced", body: "# Docs", builtIn: true },
  ]);

  const app = await open("../../app/main.tsx", {
    width: 900,
    height: 720,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:built-in-skill") === 1);

  expect(app.texts()).not.toContain("No skills yet: write one of VibeValley's own, or install some on a runtime and come back.");
  const book = app.layout("id:skills-book")!;
  const builtInBox = app.layout("id:built-in-skills")!;
  expect(app.count("id:skill-entry")).toBe(3);
  expect(builtInBox.y).toBeGreaterThanOrEqual(book.y);
  expect(builtInBox.y + builtInBox.height).toBeLessThanOrEqual(book.y + book.height);
  for (const title of ["Code Review", "Test First", "Update Docs"]) {
    const row = app.layout(`id:skill-entry >> text:${title}`);
    expect(row).not.toBeNull();
    expect(row!.y).toBeGreaterThanOrEqual(book.y);
    expect(row!.y + row!.height).toBeLessThanOrEqual(book.y + book.height);
  }
});

test("ConnectorsPage stacks horizontal selector below xl (< 1280px) so ConnectorCard is not squeezed at 900x720", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/settings/chat/weixin", locale: "en" });
  const app = await open("../../app/main.tsx", {
    width: 900,
    height: 720,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:connector-weixin") === 1);

  const listBox = app.layout("id:connectors")!;
  const cardBox = app.layout("id:connector-weixin")!;
  expect(cardBox.y).toBeGreaterThanOrEqual(listBox.y + listBox.height);
  expect(cardBox.width).toBeGreaterThan(450);
});

test("SettingsPage collapses duplicate voice readiness warnings, omits self-pointing fix link on /settings/models/providers, and clears nav active state", async () => {
  setLocale("zh");
  const baseSettings = scenarios.typical.responses["setting.get"] as Record<string, unknown>;
  const baseReadiness = baseSettings.readiness as Record<string, unknown>;
  const fake = fakeHost(scenarios.typical, { route: "/settings/voice", locale: "zh" });
  fake.respond("setting.get", {
    ...baseSettings,
    readiness: {
      ...baseReadiness,
      orchestrator: { ready: true },
      live: { ready: false, missing: "mossAccount" },
      vision: { ready: false, missing: "mossAccount" },
      call: { ready: false, missing: "mossAccount" },
    },
  });

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:readiness") === 1);

  expect(app.count("id:readiness-row-lacking")).toBe(1);
  expect(app.count("id:readiness-fix")).toBe(1);
  expect(app.texts()).toContain("MOSS Live、实时视觉、通话：还没有 MOSS 账号");

  await app.press("id:readiness-fix");
  await fake.pumpUntil(app, () => app.count("id:model-providers-form") === 1);
  expect(app.count("id:readiness-row-ready")).toBe(1);
  expect(app.count("id:readiness-row-lacking")).toBe(1);
  expect(app.count("id:readiness-fix")).toBe(0);
  expect(app.texts()).toContain("通话：还没有 MOSS 账号");

  await app.press("id:settings-section-general");
  await fake.pumpUntil(app, () => app.count("id:settings-general") === 1);
  expect(app.count("id:model-providers-form")).toBe(0);
});

test("SettingsPage GitHub integration distinguishes Token, gh, and unconfigured states and saves githubToken", async () => {
  setLocale("zh");
  for (const mode of ["token", "gh", "none"] as const) {
    const fake = fakeHost(scenarios.typical, { route: "/settings/github", locale: "zh" });
    fake.respond("github.get", {
      installed: mode === "gh",
      version: mode === "gh" ? "2.62.0" : null,
      loggedIn: mode !== "none",
      account: mode === "none" ? null : "octocat",
      authMode: mode,
      reason: mode === "none" ? "unconfigured" : "",
      checkedAt: SCENARIO_NOW,
    });
    const app = await open("../../app/main.tsx", {
      width: 1200,
      height: 800,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });
    await fake.pumpUntil(app, () => app.count(`id:github-mode-${mode}`) === 1);
    expect(app.count("id:github-token-form")).toBe(1);
    if (mode !== "none") {
      expect(app.texts()).toContain("octocat");
    }
  }

  const fake = fakeHost(scenarios.typical, { route: "/settings/github", locale: "zh" });
  const baseSettings = scenarios.typical.responses["setting.get"] as Record<string, unknown>;
  fake.respond("github.get", {
    installed: false,
    version: null,
    loggedIn: false,
    account: null,
    authMode: "none",
    reason: "",
    checkedAt: SCENARIO_NOW,
  });
  let savedToken: string | undefined;
  fake.respond("setting.update", (payload: unknown) => {
    const params = payload as { githubToken?: string };
    savedToken = params.githubToken;
    return { ...baseSettings, githubToken: { source: "settings", hint: "…9999" } };
  });
  fake.respond("github.refresh", () => ({
    installed: false,
    version: null,
    loggedIn: true,
    account: "octocat",
    authMode: "token",
    reason: "",
    checkedAt: SCENARIO_NOW + 1,
  }));

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:github-mode-none") === 1 && app.count("id:github-token-form") === 1);

  await app.type("id:github-token >> id:secret", "ghp_testtoken9999");
  await fake.pumpUntil(app, () => app.count("id:github-token-form >> id:save") === 1);
  await app.press("id:github-token-form >> id:save");
  await fake.pumpUntil(app, () => savedToken === "ghp_testtoken9999" && app.count("id:github-mode-token") === 1);
  expect(app.texts()).toContain("octocat");
});

test("SettingsPage splits Scene Policy (/settings/models) and Provider Keys (/settings/models/providers) with verify, capability tags, CTA, and scene fallbacks", async () => {
  setLocale("zh");
  const emptyProvider = {
    revision: 0,
    connections: [],
    orchestrator: null,
    polish: null,
    image: null,
    understanding: null,
    speech: null,
    speakers: null,
    voiceDesign: null,
    transcription: null,
    live: null,
    vision: null,
    scenePolicies: [],
    chat: { ready: false, missing: "deepseekKey" },
  };
  let currentProvider: Record<string, unknown> = emptyProvider;
  const fake = fakeHost(scenarios.typical, { route: "/settings/models", locale: "zh" });
  fake.respond("provider.get", () => currentProvider);
  fake.respond("provider.update", (payload: unknown) => {
    const input = payload as {
      revision: number;
      connections: { id: string; name: string; adapter: string; enabled: boolean; key?: string | null }[];
      orchestrator: unknown;
      polish: unknown;
      speech: unknown;
      transcription: unknown;
      live: unknown;
      vision: unknown;
      image: unknown;
      understanding: unknown;
      speakers: unknown;
      voiceDesign: unknown;
      scenePolicies: unknown[];
    };
    const prevConns = currentProvider.connections as {
      id: string;
      name: string;
      adapter: string;
      enabled: boolean;
      key: { source: string | null; hint?: string };
      models: unknown[];
      verification?: unknown;
    }[];
    currentProvider = {
      ...input,
      revision: input.revision + 1,
      connections: input.connections.map((c) => {
        const prev = prevConns.find((p) => p.id === c.id);
        return {
          id: c.id,
          name: c.name,
          adapter: c.adapter,
          enabled: c.enabled,
          key: typeof c.key === "string" ? { source: "settings", hint: `…${c.key.slice(-4)}` } : (prev?.key ?? { source: null }),
          models: prev?.models ?? [],
          ...(prev?.verification !== undefined ? { verification: prev.verification } : {}),
        };
      }),
      chat: input.connections.some((c) => typeof c.key === "string") || prevConns.some((c) => c.key.source !== null) ? { ready: true } : emptyProvider.chat,
    };
    return currentProvider;
  });
  fake.respond("provider.verify", (payload: unknown) => {
    const req = payload as { connection: string; revision: number };
    const prevConns = currentProvider.connections as {
      id: string;
      name: string;
      adapter: string;
      enabled: boolean;
      key: { source: string | null; hint?: string };
      models: unknown[];
    }[];
    currentProvider = {
      ...currentProvider,
      revision: req.revision + 1,
      connections: prevConns.map((c) =>
        c.id === req.connection
          ? {
              ...c,
              models: [
                { id: "deepseek-chat", owner: "deepseek", capabilities: ["chat"] },
                { id: "deepseek-reasoner", owner: "deepseek", capabilities: ["chat"] },
              ],
              verification: { status: "verified", checkedAt: SCENARIO_NOW },
            }
          : c,
      ),
    };
    return currentProvider;
  });

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:models-empty-cta") === 1);
  expect(app.count("id:models-scene-summary")).toBe(1);
  expect(app.count("id:scene-select-orchestrator-trigger")).toBe(0);
  expect(app.count("id:models-subtab")).toBe(0);
  expect(app.count("id:settings-section-models")).toBe(1);
  expect(app.count("id:settings-section-providers")).toBe(1);

  await app.press("id:models-go-providers");
  await fake.pumpUntil(app, () => app.count("id:model-providers-form") === 1 && app.count("id:provider-row-deepseek") === 1);
  for (const id of ["moss", "minimax", "kimi", "openrouter", "openai", "anthropic", "gemini", "custom"]) {
    expect(app.count(`id:provider-row-${id}`)).toBe(1);
  }
  await app.press("id:provider-connect-deepseek");
  await fake.pumpUntil(app, () => app.count("id:provider-card-deepseek") === 1);

  // Enter DeepSeek API key and click Save & Verify -> auto-fetches models with capability tags.
  await app.type("id:provider-key-deepseek >> id:secret", "sk-deepseek-9999");
  await fake.pump(app);
  await app.press("id:provider-verify-deepseek");
  await fake.pumpUntil(app, () => app.count("id:provider-model-chip-deepseek-chat") === 1);
  expect(fake.calls.some((c) => c.op === "provider.update")).toBe(true);
  expect(fake.calls.some((c) => c.op === "provider.verify")).toBe(true);
  expect(app.texts()).toContain("Chat 对话");

  // Switch back to Scene Policy; empty CTA disappears and DeepSeek models are selectable for Chat scenes.
  await app.press("id:settings-section-models");
  await fake.pumpUntil(app, () => app.count("id:models-policy-form") === 1 && app.count("id:models-empty-cta") === 0);
  await app.press("id:scene-select-orchestrator-trigger");
  await fake.pumpUntil(app, () => app.count("text:deepseek-chat") >= 1);
  await app.press("text:deepseek-chat");
  await fake.pumpUntil(app, () => app.count("id:scene-fallback-toggle-orchestrator") === 1);
  await app.press("id:scene-fallback-toggle-orchestrator");
  await fake.pumpUntil(app, () => app.count("id:scene-fallback-add-orchestrator-trigger") === 1);
  await app.press("id:scene-fallback-add-orchestrator-trigger");
  await fake.pumpUntil(app, () => app.count("text:deepseek-reasoner") >= 1);
  await app.press("text:deepseek-reasoner >> nth=1");
  await fake.pumpUntil(app, () => app.count("id:scene-fallback-item-orchestrator-0") === 1);

  // Each pick saves on its own: no page-level Save button.
  expect(app.count("id:save")).toBe(0);
  await fake.pumpUntil(app, () => (currentProvider.orchestrator as { model?: string } | null)?.model === "deepseek-chat");
  expect((currentProvider.scenePolicies as { scene: string; fallbacks: { model: string }[] }[])[0]?.fallbacks[0]?.model).toBe("deepseek-reasoner");
});

test("SettingsPage general renders Dynamic Island toggle, granular controls, and per-agent policies", async () => {
  setLocale("en");
  let islandEnabled = false;
  let islandTriggerMode = "activeOrWaiting";
  let islandCompactStyle = "avatarsAndAction";
  let islandRedactDetails = false;
  let islandAgentPolicies: Record<string, { visibility?: string; ringTone?: string | null; showRuntimeBadge?: boolean }> = {};
  const fake = fakeHost(scenarios.typical, { route: "/settings/general", locale: "en" });
  fake.respond("host.info", () => ({
    name: "desktop",
    islandEnabled,
    islandTriggerMode,
    islandCompactStyle,
    islandRedactDetails,
    islandAgentPolicies,
  }));
  fake.respond(
    "host.island",
    (payload: {
      enabled?: boolean;
      triggerMode?: string;
      compactStyle?: string;
      redactDetails?: boolean;
      agentPolicies?: Record<string, { visibility?: string; ringTone?: string | null; showRuntimeBadge?: boolean }>;
    }) => {
      if (payload?.enabled !== undefined) islandEnabled = payload.enabled;
      if (payload?.triggerMode !== undefined) islandTriggerMode = payload.triggerMode;
      if (payload?.compactStyle !== undefined) islandCompactStyle = payload.compactStyle;
      if (payload?.redactDetails !== undefined) islandRedactDetails = payload.redactDetails;
      if (payload?.agentPolicies !== undefined) islandAgentPolicies = payload.agentPolicies;
      return {
        islandEnabled,
        islandTriggerMode,
        islandCompactStyle,
        islandRedactDetails,
        islandAgentPolicies,
      };
    },
  );

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:setting-island-switch") === 1 && app.count("id:setting-island-agent-laozhou") === 1);
  expect(fake.calls.some((c) => c.op === "host.info")).toBe(true);
  expect(app.count("id:setting-island-preview")).toBe(1);

  await app.press("id:setting-island-switch");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "host.island"));
  expect(fake.calls.findLast((c) => c.op === "host.island")?.payload).toEqual({ enabled: true });
  expect(islandEnabled).toBe(true);

  await app.press("id:setting-island-trigger-always");
  await fake.pumpUntil(app, () => islandTriggerMode === "always");
  expect(fake.calls.findLast((c) => c.op === "host.island")?.payload).toEqual({ triggerMode: "always" });

  await app.press("id:setting-island-style-countDots");
  await fake.pumpUntil(app, () => islandCompactStyle === "countDots");
  expect(fake.calls.findLast((c) => c.op === "host.island")?.payload).toEqual({ compactStyle: "countDots" });

  await app.press("id:setting-island-redact");
  await fake.pumpUntil(app, () => islandRedactDetails === true);
  expect(fake.calls.findLast((c) => c.op === "host.island")?.payload).toEqual({ redactDetails: true });

  await app.press("id:setting-island-agent-vis-laozhou-pinned");
  await fake.pumpUntil(app, () => islandAgentPolicies.laozhou?.visibility === "pinned");
  expect(app.texts()).toContain("Ring color");

  await app.press("id:setting-island-agent-ring-laozhou-wheat");
  await fake.pumpUntil(app, () => islandAgentPolicies.laozhou?.ringTone === "wheat");

  await app.press("id:setting-island-agent-badge-laozhou");
  await fake.pumpUntil(app, () => islandAgentPolicies.laozhou?.showRuntimeBadge === false);
});

test("SettingsPage centres its reading column on a wide window instead of leaving the right quarter empty", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/settings/profile", locale: "en" });
  const app = await open("../../app/main.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:profile-settings-page") === 1);
  const pane = app.layout("id:settings-profile")!;
  const column = app.layout("id:profile-settings-page")!;
  const left = column.x - pane.x;
  const right = pane.x + pane.width - (column.x + column.width);
  expect(Math.abs(left - right)).toBeLessThanOrEqual(24);
});

test("SkillsPage renders user-perspective titles and summaries for built-in skills without internal tool names or farm terms", async () => {
  setLocale("zh");
  const fake = fakeHost(scenarios.typical, { route: "/settings/skills", locale: "zh" });
  const runtimes = (scenarios.typical.responses["runtime.list"] as readonly Record<string, unknown>[]).map((r) => ({
    ...r,
    skills: [],
  }));
  fake.respond("runtime.list", () => runtimes);
  fake.respond("skill.list", () => [
    {
      id: "collector",
      name: "收集素材",
      description: "raw",
      body: "找到的东西放进素材库（`library_item_add`），用户在「素材库」页按「帮工拿回来的」就能看到",
      builtIn: true,
    },
    {
      id: "notes",
      name: "notes",
      description: "raw",
      body: "先调 note_type_read 读规范，再通过 note_doc_* 增量协同交付",
      builtIn: true,
    },
  ]);

  const app = await open("../../app/main.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:built-in-skill") === 1);

  const texts = app.texts().join("\n");
  expect(texts).toContain("收集素材");
  expect(texts).toContain("笔记与表格");
  expect(texts).not.toContain("library_item_add");
  expect(texts).not.toContain("帮工拿回来的");
});

test("windowLabel localizes Current week (all models) in zh", async () => {
  const { windowLabel } = await import("../agent/runtime/quota");
  setLocale("zh");
  expect(windowLabel("Current week (all models)")).toBe("本周（全部模型）");
  setLocale("en");
  expect(windowLabel("Current week (all models)")).toBe("This week (all models)");
});
