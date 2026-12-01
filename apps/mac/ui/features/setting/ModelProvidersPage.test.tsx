import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { ProviderConnectionAdapterValues, type ProviderStatus, type ProviderUpdate } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

function emptyProviderStatus(): ProviderStatus {
  return {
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
}

function mountProviderHost(route: string, locale: "en" | "zh", initial?: ProviderStatus) {
  setLocale(locale);
  let current: ProviderStatus = initial ?? emptyProviderStatus();
  const fake = fakeHost(scenarios.typical, { route, locale });
  fake.respond("provider.get", () => current);
  fake.respond("provider.update", (payload: unknown) => {
    const input = payload as ProviderUpdate;
    const prevConns = current.connections;
    current = {
      revision: input.revision + 1,
      connections: input.connections.map((c) => {
        const prev = prevConns.find((p) => p.id === c.id);
        return {
          id: c.id,
          name: c.name,
          adapter: c.adapter,
          enabled: c.enabled,
          key:
            typeof c.key === "string"
              ? { source: "settings", hint: `…${c.key.slice(-4)}` }
              : c.key === null
                ? { source: null }
                : (prev?.key ?? { source: null }),
          ...(typeof c.baseUrl === "string" ? { baseUrl: c.baseUrl } : c.baseUrl === null ? {} : prev?.baseUrl !== undefined ? { baseUrl: prev.baseUrl } : {}),
          models: prev?.models ?? [],
          ...(prev?.verification !== undefined ? { verification: prev.verification } : {}),
        };
      }),
      orchestrator: input.orchestrator,
      polish: input.polish,
      speech: input.speech,
      understanding: input.understanding,
      image: input.image,
      live: input.live,
      speakers: input.speakers,
      voiceDesign: input.voiceDesign,
      transcription: input.transcription,
      vision: input.vision,
      scenePolicies: input.scenePolicies,
      chat: { ready: true },
      ...(input.webSearch !== undefined
        ? {
            webSearch: {
              engine: input.webSearch.engine,
              key:
                typeof input.webSearch.key === "string"
                  ? { source: "settings", hint: `…${input.webSearch.key.slice(-4)}` }
                  : input.webSearch.key === null
                    ? { source: null }
                    : (current.webSearch?.key ?? { source: null }),
              ...(typeof input.webSearch.baseUrl === "string"
                ? { baseUrl: input.webSearch.baseUrl }
                : input.webSearch.baseUrl === null
                  ? {}
                  : current.webSearch?.baseUrl !== undefined
                    ? { baseUrl: current.webSearch.baseUrl }
                    : {}),
            },
          }
        : {}),
    };
    return current;
  });
  return { fake, getCurrent: () => current };
}

test("ModelProvidersPage lists unconfigured providers compactly, connects deepseek, and persists a second connection", async () => {
  const { fake, getCurrent } = mountProviderHost("/settings/providers", "en");

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:model-providers-form") === 1 && app.count("id:provider-row-deepseek") === 1);

  for (const adapter of ProviderConnectionAdapterValues) {
    expect(app.count(`id:provider-card-${adapter}`) + app.count(`id:provider-row-${adapter}`)).toBe(1);
  }

  await app.press("id:provider-connect-deepseek");
  await fake.pumpUntil(app, () => app.count("id:provider-card-deepseek") === 1 && app.count("id:provider-logo-deepseek") === 1);
  await app.type("id:provider-key-deepseek >> id:secret", "sk-primary-1111");
  await app.press("id:provider-add-deepseek");
  await fake.pumpUntil(app, () => app.count("id:provider-card-deepseek-2") === 1);

  expect(app.count("id:provider-name-input-deepseek-2")).toBe(1);
  expect(app.count("id:provider-baseurl-input-deepseek-2")).toBe(1);
  expect(app.count("id:provider-remove-deepseek-2")).toBe(1);

  await app.type("id:provider-baseurl-input-deepseek-2", "https://proxy.example.com/v1");
  await app.type("id:provider-key-deepseek-2 >> id:secret", "sk-backup-2222");
  await fake.pump(app);

  await app.press("id:save");
  await fake.pumpUntil(app, () => getCurrent().connections.length === 2);

  const ids = getCurrent().connections.map((c) => c.id);
  expect(ids).toEqual(["deepseek", "deepseek-2"]);
  expect(getCurrent().connections[1]?.baseUrl).toBe("https://proxy.example.com/v1");
});

test("ModelsPage toggles native webSearch on orchestrator and saves deep search engine config", async () => {
  const initial: ProviderStatus = {
    ...emptyProviderStatus(),
    revision: 1,
    connections: [
      {
        id: "kimi",
        name: "Kimi",
        adapter: "kimi",
        enabled: true,
        key: { source: "settings", hint: "…1234" },
        models: [{ id: "kimi-k2-0905-preview", owner: "moonshot", capabilities: ["chat"], contextWindow: 256000 }],
        verification: { status: "verified", checkedAt: SCENARIO_NOW },
      },
    ],
    chat: { ready: true },
  };
  const { fake, getCurrent } = mountProviderHost("/settings/models", "en", initial);

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:models-policy-form") === 1 && app.count("id:models-deep-search-group") === 1);

  await app.press("id:scene-web-search-orchestrator");
  await fake.pumpUntil(app, () => getCurrent().scenePolicies.find((p) => p.scene === "orchestrator")?.webSearch === true);
  await app.press("id:deep-search-engine-trigger");
  await fake.pumpUntil(app, () => app.count("text:Tavily Web Search") >= 1);
  await app.press("text:Tavily Web Search");
  await fake.pumpUntil(app, () => app.count("id:deep-search-key") === 1);
  await fake.pumpUntil(app, () => getCurrent().webSearch?.engine === "tavily");
  await app.type("id:deep-search-key >> id:secret", "tvly-test-8888");
  // Typed fields save when they are left: there is no Save button on the page.
  expect(app.count("id:save")).toBe(0);
  await app.submit("id:deep-search-key >> id:secret");
  await fake.pumpUntil(app, () => getCurrent().webSearch?.key.hint === "…8888");

  expect(getCurrent().scenePolicies.find((p) => p.scene === "orchestrator")?.webSearch).toBe(true);
  expect(getCurrent().webSearch?.engine).toBe("tavily");
  expect(getCurrent().webSearch?.key.hint).toBe("…8888");
});

test("ModelsPage scene rows: capability in the group heading, switch under the hint, add-provider action where nothing can serve", async () => {
  const initial: ProviderStatus = {
    ...emptyProviderStatus(),
    revision: 1,
    connections: [
      {
        id: "kimi",
        name: "Kimi",
        adapter: "kimi",
        enabled: true,
        key: { source: "settings", hint: "…1234" },
        models: [{ id: "kimi-k2-0905-preview", owner: "moonshot", capabilities: ["chat"] }],
        verification: { status: "verified", checkedAt: SCENARIO_NOW },
      },
    ],
    chat: { ready: true },
  };
  const { fake } = mountProviderHost("/settings/models", "en", initial);
  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:models-policy-form") === 1);

  expect(app.shows("id:scene-group-groupChat >> text:Chat & Text · Chat")).toBe(true);
  expect(app.shows("id:scene-group-groupVoice >> text:Voice & Dictation · ASR / TTS")).toBe(true);

  expect(app.count("id:scene-select-orchestrator-trigger")).toBe(1);
  expect(app.count("id:scene-select-speech-trigger")).toBe(0);
  expect(app.count("id:scene-add-provider-speech")).toBe(1);

  const toggle = app.layout("id:scene-web-search-orchestrator")!;
  const picker = app.layout("id:scene-select-orchestrator-trigger")!;
  expect(toggle.x + toggle.width).toBeLessThan(picker.x);
  const link = app.layout("id:provider-speech-open")!;
  const addProvider = app.layout("id:scene-add-provider-speech")!;
  expect(link.x + link.width).toBeLessThan(addProvider.x);

  await app.press("id:scene-add-provider-speech");
  await fake.pumpUntil(app, () => app.count("id:model-providers-form") === 1);
});

test("ModelProvidersPage card says its key state once, in the heading", async () => {
  const initial: ProviderStatus = {
    ...emptyProviderStatus(),
    revision: 1,
    connections: [{ id: "deepseek", name: "DeepSeek", adapter: "deepseek", enabled: true, key: { source: null }, models: [] }],
  };
  const { fake } = mountProviderHost("/settings/providers", "en", initial);
  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:provider-card-deepseek") === 1);
  expect(app.count("id:provider-status-deepseek")).toBe(1);
  expect(app.count("id:provider-card-deepseek >> id:key-mark-unset")).toBe(0);
});
