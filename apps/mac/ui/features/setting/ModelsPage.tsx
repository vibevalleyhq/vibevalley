import { computed, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type ProviderBinding,
  type ProviderScene,
  type ProviderScenePolicy,
  type ProviderStatus,
  type ProviderUpdate,
  type WebSearchEngine,
  WebSearchEngineValues,
  type WebSearchUpdate,
} from "@vibevalley/protocol";

import { Button, ButtonLink } from "../../design/Button";
import { KeyRow, SettingRow, SettingsGroup, SettingsPage } from "../../design/domain/settings";
import { Select, TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Banner, Quiet, Toggle } from "../../design/layout";
import { SkeletonLines } from "../../design/Skeleton";
import { Tag } from "../../design/Tag";
import { TextLink } from "../../design/TextLink";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api, reasonOf } from "../../infra/api";
import { same } from "../../infra/base/same";
import { providerQuery, ready, settingsQuery, useQuery, useQueryClient } from "../../infra/query";
import { useVdpNode } from "../../infra/vdpProbe";
import {
  discoveredModelsForCapability,
  editableProviderUpdate,
  encodeBindingValue,
  parseBindingValue,
  requiredCapabilityForScene,
  vendorMeta,
} from "../provider";
import { SettingsReadiness } from "./SettingsReadiness";

type SceneHint =
  | "orchestratorHint"
  | "polishHint"
  | "transcriptionHint"
  | "speechNotice"
  | "speakersHint"
  | "voiceDesignHint"
  | "liveHint"
  | "visionHint"
  | "understandingNotice"
  | "imageNotice";

const SCENE_GROUPS: readonly {
  readonly title: "groupChat" | "groupVoice" | "groupLive" | "groupImage";
  readonly scenes: readonly { readonly scene: ProviderScene; readonly hint?: SceneHint }[];
}[] = [
  {
    title: "groupChat",
    scenes: [
      { scene: "orchestrator", hint: "orchestratorHint" },
      { scene: "polish", hint: "polishHint" },
    ],
  },
  {
    title: "groupVoice",
    scenes: [
      { scene: "transcription", hint: "transcriptionHint" },
      { scene: "speech", hint: "speechNotice" },
      { scene: "speakers", hint: "speakersHint" },
      { scene: "voiceDesign", hint: "voiceDesignHint" },
    ],
  },
  {
    title: "groupLive",
    scenes: [
      { scene: "live", hint: "liveHint" },
      { scene: "vision", hint: "visionHint" },
    ],
  },
  {
    title: "groupImage",
    scenes: [
      { scene: "understanding", hint: "understandingNotice" },
      { scene: "image", hint: "imageNotice" },
    ],
  },
];

/** <group> · <capabilities>, the capabilities every scene in the group needs. */
function sceneGroupTitle(group: (typeof SCENE_GROUPS)[number]): string {
  const caps = [...new Set(group.scenes.map((x) => requiredCapabilityForScene(x.scene)))];
  return t("web.provider.sceneGroupTitle", {
    group: t(`web.provider.${group.title}`),
    capabilities: caps.map((c) => t(`web.provider.capability.${c}`)).join(" / "),
  });
}

export function ModelsPage(props: { embedded?: boolean }) {
  useVdpNode({ testId: "settings-models-page", role: "region" });
  const query = useQuery(providerQuery);
  const body = () => (
    <View class="gap-5">
      <SettingsReadiness features={["orchestrator", "call"]} selfHref="/settings/models" />
      <If
        when={ready(query, undefined)}
        else={
          <If
            when={query.error()}
            else={
              <SettingsGroup testid="models-loading">
                <View class="gap-3 px-4 py-4">
                  <SkeletonLines rows={["40%", "72%", "56%"]} gap="md" accessibilityLabel={t("web.base.form.asking")} />
                </View>
              </SettingsGroup>
            }
          >
            {(err) => (
              <Banner tone="bad" role="alert">
                {reasonOf(err())}
              </Banner>
            )}
          </If>
        }
      >
        {(status) => <ModelsPolicyForm initial={untracked(status)} />}
      </If>
    </View>
  );
  return (
    <If
      when={props.embedded === true}
      else={
        <SettingsPage
          title={t("web.setting.nav.models")}
          description={t("web.setting.models.intro")}
          action={<TextLink href="/settings/providers">{t("web.provider.manageProviders")}</TextLink>}
        >
          {body()}
        </SettingsPage>
      }
    >
      {body()}
    </If>
  );
}

function ModelsPolicyForm(props: { initial: ProviderStatus }) {
  const start = untracked(() => props.initial);
  const base = signal(start);
  const draft = signal<ProviderUpdate>(editableProviderUpdate(start));
  const openFallback = signal<Record<string, boolean>>({});
  const searchBaseUrlOpen = signal(false);
  const error = signal<string | undefined>(undefined);
  const client = useQueryClient();
  const act = createAct((why) => error.set(why));

  const dirty = computed(() => !same(draft(), editableProviderUpdate(base())));
  const chatReady = computed(() => base().chat.ready);
  const chatSource = computed(() => chatSourceText(base()));
  const showSearchKey = () => searchEngine() !== "auto" && searchEngine() !== "searxng";
  const showSearchBaseUrl = () => searchEngine() === "searxng" || searchBaseUrlOpen() || Boolean(draft().webSearch?.baseUrl ?? base().webSearch?.baseUrl);

  const accept = (status: ProviderStatus) => {
    base.set(status);
    draft.set(editableProviderUpdate(status));
    error.set(undefined);
    client.setData(providerQuery(), () => ({ value: status }));
  };

  const upsertScenePolicy = (
    policies: readonly ProviderScenePolicy[],
    scene: ProviderScene,
    patch: { readonly fallbacks?: readonly ProviderBinding[]; readonly webSearch?: boolean | undefined },
  ): ProviderScenePolicy[] => {
    const existing = policies.find((p) => p.scene === scene);
    const fallbacks = patch.fallbacks !== undefined ? [...patch.fallbacks] : [...(existing?.fallbacks ?? [])];
    const webSearch = "webSearch" in patch ? patch.webSearch : existing?.webSearch;
    const rest: ProviderScenePolicy[] = policies.filter((p) => p.scene !== scene);
    if (fallbacks.length > 0 || webSearch === true) {
      return [...rest, { scene, fallbacks, ...(webSearch === true ? { webSearch: true } : {}) }];
    }
    return rest;
  };

  const setSceneBinding = (scene: ProviderScene, raw: string) => {
    const binding = parseBindingValue(raw);
    const current = draft();
    const nextPolicies = binding ? current.scenePolicies : upsertScenePolicy(current.scenePolicies, scene, { fallbacks: [] });
    draft.set({ ...current, [scene]: binding, scenePolicies: nextPolicies });
    error.set(undefined);
    commit();
  };

  const webSearchFor = (scene: ProviderScene): boolean => draft().scenePolicies.find((p) => p.scene === scene)?.webSearch === true;

  const setSceneWebSearch = (scene: ProviderScene, enabled: boolean) => {
    const current = draft();
    draft.set({
      ...current,
      scenePolicies: upsertScenePolicy(current.scenePolicies, scene, { webSearch: enabled ? true : undefined }),
    });
    error.set(undefined);
    commit();
  };

  const fallbacksFor = (scene: ProviderScene): readonly ProviderBinding[] => draft().scenePolicies.find((p) => p.scene === scene)?.fallbacks ?? [];

  const setFallbacks = (scene: ProviderScene, nextFallbacks: readonly ProviderBinding[]) => {
    const current = draft();
    draft.set({ ...current, scenePolicies: upsertScenePolicy(current.scenePolicies, scene, { fallbacks: nextFallbacks }) });
    error.set(undefined);
    commit();
  };

  const searchEngine = (): WebSearchEngine => draft().webSearch?.engine ?? base().webSearch?.engine ?? "auto";

  const commitSearchDraft = (next: WebSearchUpdate) => {
    const current = draft();
    const shouldOmit = base().webSearch === undefined && next.engine === "auto" && next.key === undefined && next.baseUrl === undefined;
    if (shouldOmit) {
      const { webSearch: _ws, ...rest } = current;
      draft.set(rest);
    } else {
      draft.set({ ...current, webSearch: next });
    }
    error.set(undefined);
  };

  const currentSearchBase = (): WebSearchUpdate => {
    const existing = draft().webSearch;
    if (existing !== undefined) return existing;
    const savedSearch = base().webSearch;
    if (savedSearch === undefined) return { engine: "auto" };
    return {
      engine: savedSearch.engine,
      ...(savedSearch.baseUrl !== undefined ? { baseUrl: savedSearch.baseUrl } : {}),
    };
  };

  const setSearchEngine = (engine: WebSearchEngine) => {
    const prev = currentSearchBase();
    const next: WebSearchUpdate = { ...prev, engine };
    commitSearchDraft(next);
    commit();
  };

  const setSearchKey = (raw: string) => {
    const prev = currentSearchBase();
    if (raw) {
      commitSearchDraft({ ...prev, key: raw });
    } else {
      const { key: _k, ...rest } = prev;
      commitSearchDraft(rest);
    }
  };

  const setSearchKeyRemoval = (removing: boolean) => {
    const prev = currentSearchBase();
    if (removing) {
      commitSearchDraft({ ...prev, key: null });
    } else {
      const { key: _k, ...rest } = prev;
      commitSearchDraft(rest);
    }
    commit();
  };

  const setSearchBaseUrl = (raw: string) => {
    const trimmed = raw.trim();
    const prev = currentSearchBase();
    if (!trimmed) {
      if (base().webSearch?.baseUrl !== undefined) {
        commitSearchDraft({ ...prev, baseUrl: null });
      } else {
        const { baseUrl: _b, ...rest } = prev;
        commitSearchDraft(rest);
      }
      return;
    }
    commitSearchDraft({ ...prev, baseUrl: trimmed });
  };

  const addFallback = (scene: ProviderScene, raw: string) => {
    const parsed = parseBindingValue(raw);
    if (!parsed) return;
    const list = fallbacksFor(scene);
    if (list.some((f) => f.connection === parsed.connection && f.model === parsed.model)) return;
    setFallbacks(scene, [...list, parsed]);
  };

  const moveFallback = (scene: ProviderScene, index: number, delta: -1 | 1) => {
    const list = [...fallbacksFor(scene)];
    const target = index + delta;
    if (target < 0 || target >= list.length) return;
    const [item] = list.splice(index, 1);
    if (item !== undefined) list.splice(target, 0, item);
    setFallbacks(scene, list);
  };

  const removeFallback = (scene: ProviderScene, index: number) => {
    setFallbacks(
      scene,
      fallbacksFor(scene).filter((_, i) => i !== index),
    );
  };

  // Every setting saves as it changes (selects and toggles at once, typed fields on blur): no page-level Save.
  const commit = () => {
    if (dirty() && !act.busy()) void save();
  };

  const save = () => {
    const input = draft();
    return act.run(async () => {
      const next = await api.provider.update(input);
      accept(next);
      await client.invalidate({ key: settingsQuery().key });
      toast(t("web.setting.keys.saved"));
    });
  };

  const optionsForScene = (scene: ProviderScene) => {
    const cap = requiredCapabilityForScene(scene);
    const discovered = discoveredModelsForCapability(base(), cap);
    const options = discovered.map((item) => ({
      value: item.value,
      label: item.model,
      group: item.providerName,
    }));
    const currentBinding = draft()[scene] ?? undefined;
    if (currentBinding) {
      const encoded = encodeBindingValue(currentBinding);
      if (!options.some((o) => o.value === encoded)) {
        const conn = base().connections.find((c) => c.id === currentBinding.connection);
        const groupName = conn ? conn.name || vendorMeta(conn.adapter).name : currentBinding.connection;
        options.push({
          value: encoded,
          label: `${currentBinding.model} (${t("web.provider.unverifiedModelTag")})`,
          group: groupName,
        });
      }
    }
    return options;
  };

  const anyPickable = computed(() => SCENE_GROUPS.some((g) => g.scenes.some((x) => optionsForScene(x.scene).length > 0)));

  return (
    <View testID="models-policy-form" class="gap-5">
      <If when={!chatReady()}>
        <SettingsGroup testid="models-empty-cta">
          <SettingRow icon="plug" label={t("web.setting.nav.providers")} hint={t("web.provider.empty")} last>
            <ButtonLink href="/settings/providers" tone="primary" icon="key" testID="models-go-providers">
              {t("web.provider.emptyCta")}
            </ButtonLink>
          </SettingRow>
        </SettingsGroup>
      </If>

      {/* Nothing pickable yet: list what can be routed instead of ten dead rows. Chat may still work off an unlisted key. */}
      <If
        when={anyPickable()}
        else={
          <SettingsGroup testid="models-scene-summary" title={t("web.provider.scenesLater")}>
            <If when={chatReady() ? chatSource() : undefined}>
              {(source) => (
                <SettingRow testid="models-chat-source" label={t("web.provider.use.orchestrator")} hint={t("web.provider.verifyToPick")}>
                  <Text class="text-sm text-ink">{source()}</Text>
                  <TextLink href="/settings/providers" size="sm">
                    {t("web.provider.discover")}
                  </TextLink>
                </SettingRow>
              )}
            </If>
            <View class="flex-row flex-wrap gap-1.5 px-4 py-3" style={{ opacity: chatReady() ? 1 : 0.6 }}>
              <Each of={SCENE_GROUPS.flatMap((g) => g.scenes.map((x) => x.scene))} key={(scene) => scene}>
                {(scene) => <Tag label={t(`web.provider.use.${scene()}`)} tone="neutral" />}
              </Each>
            </View>
          </SettingsGroup>
        }
      >
        <Each of={SCENE_GROUPS} key={(g) => g.title}>
          {(group) => (
            <SettingsGroup title={sceneGroupTitle(group())} testid={`scene-group-${group().title}`}>
              <Each of={group().scenes} key={(entry) => entry.scene}>
                {(entry, idx) => {
                  const scene = () => entry().scene;
                  const label = () => t(`web.provider.use.${scene()}`);
                  const hintText = () => {
                    const h = entry().hint;
                    return h ? t(`web.provider.${h}`) : undefined;
                  };
                  const cap = () => requiredCapabilityForScene(scene());
                  const sceneOptions = () => optionsForScene(scene());
                  const selected = () => encodeBindingValue(draft()[scene()] ?? undefined);
                  const fbs = () => fallbacksFor(scene());
                  const fbExpanded = () => (openFallback()[scene()] ?? false) || fbs().length > 0;
                  const remainingFallbacks = () =>
                    discoveredModelsForCapability(base(), cap())
                      .filter((opt) => opt.value !== selected() && !fbs().some((f) => encodeBindingValue(f) === opt.value))
                      .map((opt) => ({ value: opt.value, label: opt.model, group: opt.providerName }));
                  const isLastRow = () => idx() === group().scenes.length - 1;

                  return (
                    <View testID={`scene-row-${scene()}`} class={isLastRow() ? "" : "border-b border-line"}>
                      <SettingRow
                        label={label()}
                        hint={hintText()}
                        last
                        below={
                          <>
                            <If when={scene() === "orchestrator"}>
                              <Toggle
                                testid="scene-web-search-orchestrator"
                                label={t("web.provider.webSearchToggle")}
                                tip={t("web.provider.webSearchHint")}
                                checked={webSearchFor("orchestrator")}
                                disabled={act.busy()}
                                onChange={(on) => setSceneWebSearch("orchestrator", on)}
                              />
                            </If>
                            <If when={scene() === "speech"}>
                              <TextLink href="/library?make=speech" testid="provider-speech-open">
                                {t("web.provider.openSpeechShort")}
                              </TextLink>
                            </If>
                          </>
                        }
                      >
                        <If
                          when={sceneOptions().length > 0 || Boolean(selected())}
                          else={
                            // Nothing can serve this scene yet: say what to do next instead of a disabled, truncated picker.
                            <ButtonLink href="/settings/providers" size="compact" icon="key" testID={`scene-add-provider-${scene()}`}>
                              {t("web.provider.addProviderFirst")}
                            </ButtonLink>
                          }
                        >
                          <View class="w-56 max-w-full">
                            <Select
                              testid={`scene-select-${scene()}`}
                              label={t("web.provider.modelFor", { use: label() })}
                              placeholder={t("web.provider.unbound")}
                              disabled={act.busy()}
                              value={selected()}
                              options={sceneOptions()}
                              onChange={(val) => setSceneBinding(scene(), val)}
                            />
                          </View>
                        </If>
                        <If when={Boolean(selected())}>
                          <Button
                            size="compact"
                            tone="quiet"
                            testID={`scene-fallback-toggle-${scene()}`}
                            onPress={() => openFallback.set({ ...openFallback(), [scene()]: !fbExpanded() })}
                          >
                            {fbs().length > 0 ? `${t("web.provider.fallbackTitle")} (${fbs().length})` : t("web.provider.addFallback")}
                          </Button>
                        </If>
                      </SettingRow>

                      <If when={Boolean(selected()) && fbExpanded()}>
                        <View testID={`scene-fallbacks-${scene()}`} class="gap-2 border-t border-line bg-side px-4 py-2.5">
                          <View class="flex-row items-center justify-between gap-2">
                            <Text class="text-xs font-medium text-muted">{t("web.provider.fallbackTitle")}</Text>
                            <If when={remainingFallbacks().length > 0}>
                              <View class="w-56 max-w-full">
                                <Select
                                  size="control"
                                  text="xs"
                                  testid={`scene-fallback-add-${scene()}`}
                                  label={t("web.provider.addFallback")}
                                  placeholder={t("web.provider.fallbackSelect")}
                                  disabled={act.busy()}
                                  value=""
                                  options={remainingFallbacks()}
                                  onChange={(val) => addFallback(scene(), val)}
                                />
                              </View>
                            </If>
                          </View>
                          <If when={fbs().length > 0} else={<Quiet>{t("web.provider.fallbackEmpty")}</Quiet>}>
                            <View class="gap-1">
                              <Each of={fbs()} key={(f) => encodeBindingValue(f)}>
                                {(fb, fbIdx) => (
                                  <View
                                    testID={`scene-fallback-item-${scene()}-${fbIdx()}`}
                                    class="flex-row items-center justify-between gap-2 rounded-md bg-page px-2.5 py-1.5"
                                  >
                                    <Text class="font-mono text-xs text-ink">{`${fbIdx() + 1}. ${fb().model} · ${fb().connection}`}</Text>
                                    <View class="flex-row items-center gap-1">
                                      <IconButton
                                        icon="moveUp"
                                        size={12}
                                        label={t("web.provider.moveFallbackUp")}
                                        disabled={act.busy() || fbIdx() === 0}
                                        onClick={() => moveFallback(scene(), fbIdx(), -1)}
                                      />
                                      <IconButton
                                        icon="moveDown"
                                        size={12}
                                        label={t("web.provider.moveFallbackDown")}
                                        disabled={act.busy() || fbIdx() === fbs().length - 1}
                                        onClick={() => moveFallback(scene(), fbIdx(), 1)}
                                      />
                                      <IconButton
                                        icon="delete"
                                        size={12}
                                        tone="danger"
                                        label={t("web.provider.removeFallback")}
                                        disabled={act.busy()}
                                        onClick={() => removeFallback(scene(), fbIdx())}
                                      />
                                    </View>
                                  </View>
                                )}
                              </Each>
                            </View>
                          </If>
                        </View>
                      </If>
                    </View>
                  );
                }}
              </Each>
            </SettingsGroup>
          )}
        </Each>
      </If>

      <SettingsGroup
        testid="models-deep-search-group"
        title={t("web.provider.searchSectionTitle")}
        action={
          <Button size="compact" tone="quiet" testID="deep-search-baseurl-toggle" onPress={() => searchBaseUrlOpen.set(!showSearchBaseUrl())}>
            {t("web.provider.baseUrlToggle")}
          </Button>
        }
      >
        <SettingRow label={t("web.provider.searchEngineLabel")} hint={t("web.provider.searchSectionIntro")} last={!showSearchKey() && !showSearchBaseUrl()}>
          <View class="w-64 max-w-full">
            <Select<WebSearchEngine>
              testid="deep-search-engine"
              label={t("web.provider.searchEngineLabel")}
              value={searchEngine()}
              disabled={act.busy()}
              options={WebSearchEngineValues.map((engine) => ({
                value: engine,
                label: t(`web.provider.searchEngine.${engine}`),
              }))}
              onChange={(engine) => setSearchEngine(engine)}
            />
          </View>
        </SettingRow>
        <If when={showSearchKey()}>
          <KeyRow
            testid="deep-search-key"
            label={t("web.provider.apiKey")}
            status={base().webSearch?.key ?? { source: null }}
            control={{ onBlur: commit }}
            value={typeof draft().webSearch?.key === "string" ? draft().webSearch!.key! : ""}
            onInput={(val) => setSearchKey(val)}
            removing={draft().webSearch?.key === null}
            onRemove={(remove) => setSearchKeyRemoval(remove)}
            last={!showSearchBaseUrl()}
          />
        </If>
        <If when={showSearchBaseUrl()}>
          <SettingRow testid="deep-search-baseurl-row" label={t("web.provider.searchBaseUrl")} last>
            <View class="w-72 max-w-full">
              <TextInput
                testID="deep-search-baseurl"
                accessibilityLabel={t("web.provider.searchBaseUrl")}
                class="font-mono"
                placeholder="https://searx.example.com/search"
                value={
                  typeof draft().webSearch?.baseUrl === "string"
                    ? draft().webSearch!.baseUrl!
                    : draft().webSearch?.baseUrl === null
                      ? ""
                      : (base().webSearch?.baseUrl ?? "")
                }
                disabled={act.busy()}
                onInput={(val) => setSearchBaseUrl(val)}
                onCommit={commit}
              />
            </View>
          </SettingRow>
        </If>
      </SettingsGroup>

      <If when={error()}>
        {(why) => (
          <View class="flex-row items-center gap-1.5 self-start rounded-md bg-bad-soft px-2.5 py-1">
            <Icon name="cross" size={12} />
            <Text testID="provider-error" role="alert" class="min-w-0 text-xs font-medium text-berry">
              {why()}
            </Text>
          </View>
        )}
      </If>
    </View>
  );
}

/** "DeepSeek · 来自启动参数 · 未验证": which connection chat would use when nothing is bound and no model was listed. */
function chatSourceText(status: ProviderStatus): string | undefined {
  const bound = status.orchestrator ? status.connections.find((c) => c.id === status.orchestrator?.connection) : undefined;
  const conn = bound ?? status.connections.find((c) => c.enabled && c.key.source !== null);
  if (!conn || conn.key.source === null) return undefined;
  const parts = [conn.name || vendorMeta(conn.adapter).name, t(`web.base.form.from.${conn.key.source}`)];
  if (conn.verification?.status !== "verified") parts.push(t("web.provider.unverifiedBadge"));
  return parts.join(" · ");
}
