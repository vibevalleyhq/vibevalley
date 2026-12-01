import { computed, Image, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { ModelCapability, ProviderConnection, ProviderConnectionUpdate, ProviderStatus, ProviderUpdate } from "@vibevalley/protocol";

import { providerLogoUrl, useAssetsDir } from "../../design/art";
import { Button } from "../../design/Button";
import { KeyRow, SettingRow, SettingsGroup, SettingsPage } from "../../design/domain/settings";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { SaveBar } from "../../design/KeyField";
import { Banner, Toggle } from "../../design/layout";
import { SkeletonLines } from "../../design/Skeleton";
import { Tag, type TagTone } from "../../design/Tag";
import { TextLink } from "../../design/TextLink";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api, reasonOf } from "../../infra/api";
import { same } from "../../infra/base/same";
import { providerQuery, ready, settingsQuery, useQuery, useQueryClient } from "../../infra/query";
import { useVdpNode } from "../../infra/vdpProbe";
import { editableProviderUpdate, PROVIDER_CATALOG, type ProviderVendorMeta } from "../provider";
import { SettingsReadiness } from "./SettingsReadiness";

const CAP_TONES: Record<ModelCapability, TagTone> = {
  chat: "info",
  asr: "ok",
  tts: "ok",
  realtime: "wait",
  vision: "info",
  image: "neutral",
};

interface ProviderRowItem {
  readonly rowId: string;
  readonly vendor: ProviderVendorMeta;
  readonly isExtra: boolean;
}

function connectionNote(saved: ProviderConnection | undefined): string {
  if (!saved || saved.key.source === null) return t("web.provider.notConfiguredBadge");
  if (saved.verification?.status === "verified") {
    return t("web.provider.verifiedBadge", { n: saved.models.length });
  }
  if (saved.verification?.status === "failed") {
    return t("web.provider.failedBadge");
  }
  if (saved.key.source === "config") {
    return t("web.provider.fromConfigBadge");
  }
  return t("web.provider.unverifiedBadge");
}

/** A key read from startup flags or the environment is not in the field; say so and how to override it. */
function configKeyNote(saved: ProviderConnection | undefined): string | undefined {
  if (saved?.key.source !== "config") return undefined;
  const hint = saved.key.hint;
  return hint ? t("web.provider.keyFromConfig", { hint }) : t("web.provider.keyFromConfigNoHint");
}

function defaultConnectionDraft(rowId: string, vendor: ProviderVendorMeta, name?: string): ProviderConnectionUpdate {
  return {
    id: rowId,
    name: name ?? vendor.name,
    adapter: vendor.adapter,
    enabled: true,
  };
}

function formatContextWindow(tokens: number): string {
  if (tokens >= 1_000_000) {
    const millions = tokens / 1_000_000;
    return Number.isInteger(millions) ? `${millions}M` : `${millions.toFixed(1)}M`;
  }
  if (tokens >= 1_000) {
    return `${Math.round(tokens / 1_000)}k`;
  }
  return String(tokens);
}

function formatModelMeta(model: ProviderConnection["models"][number]): string | undefined {
  const parts: string[] = [];
  if (model.contextWindow !== undefined && model.contextWindow > 0) {
    parts.push(formatContextWindow(model.contextWindow));
  }
  if (model.inputPriceUsd !== undefined || model.outputPriceUsd !== undefined) {
    parts.push(`$${model.inputPriceUsd ?? 0}/$${model.outputPriceUsd ?? 0}`);
  }
  return parts.length > 0 ? parts.join(" · ") : undefined;
}

export function ModelProvidersPage(props: { embedded?: boolean }) {
  useVdpNode({ testId: "settings-providers-page", role: "region" });
  const query = useQuery(providerQuery);
  const body = () => (
    <View testID="model-providers" class="gap-5">
      <SettingsReadiness features={["orchestrator", "call"]} selfHref="/settings/providers" />
      <If
        when={ready(query, undefined)}
        else={
          <If
            when={query.error()}
            else={
              <SettingsGroup testid="providers-loading">
                <View class="gap-3 px-4 py-4">
                  <SkeletonLines rows={["36%", "70%", "54%"]} gap="md" accessibilityLabel={t("web.base.form.asking")} />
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
        {(status) => <ProvidersForm initial={untracked(status)} />}
      </If>
    </View>
  );
  return (
    <If
      when={props.embedded === true}
      else={
        <SettingsPage
          title={t("web.setting.nav.providers")}
          description={t("web.setting.providers.intro")}
          action={<TextLink href="/settings/models">{t("web.setting.nav.models")}</TextLink>}
        >
          {body()}
        </SettingsPage>
      }
    >
      {body()}
    </If>
  );
}

function ProvidersForm(props: { initial: ProviderStatus }) {
  const start = untracked(() => props.initial);
  const base = signal(start);
  const draft = signal<ProviderUpdate>(editableProviderUpdate(start));
  const verifying = signal<string | undefined>(undefined);
  const baseUrlOpen = signal<Record<string, boolean>>({});
  const expanded = signal<ReadonlySet<string>>(new Set());
  const error = signal<string | undefined>(undefined);
  const assetsDir = useAssetsDir();
  const client = useQueryClient();
  const act = createAct((why) => error.set(why));

  const dirty = computed(() => !same(draft(), editableProviderUpdate(base())));

  const accept = (status: ProviderStatus) => {
    base.set(status);
    draft.set(editableProviderUpdate(status));
    error.set(undefined);
    client.setData(providerQuery(), () => ({ value: status }));
  };

  const savedFor = (id: string) => base().connections.find((c) => c.id === id);
  const draftFor = (id: string) => draft().connections.find((c) => c.id === id);

  const upsertDraft = (rowId: string, vendor: ProviderVendorMeta, patch: Partial<ProviderConnectionUpdate>) => {
    const current = draft();
    const existing = current.connections.find((c) => c.id === rowId);
    const nextConn = existing ? { ...existing, ...patch } : { ...defaultConnectionDraft(rowId, vendor), ...patch };
    const connections = existing ? current.connections.map((c) => (c.id === rowId ? nextConn : c)) : [...current.connections, nextConn];
    draft.set({ ...current, connections });
    error.set(undefined);
  };

  const keepKey = (rowId: string, isExtra: boolean) => {
    const current = draft();
    const existing = current.connections.find((c) => c.id === rowId);
    if (!existing) return;
    const { key: _key, ...rest } = existing;
    const saved = savedFor(rowId);
    // Remove newly added empty canonical entry if it was never persisted.
    const connections =
      !isExtra && !saved && rest.baseUrl === undefined
        ? current.connections.filter((c) => c.id !== rowId)
        : current.connections.map((c) => (c.id === rowId ? rest : c));
    draft.set({ ...current, connections });
    error.set(undefined);
  };

  const setBaseUrl = (rowId: string, vendor: ProviderVendorMeta, raw: string) => {
    const trimmed = raw.trim();
    const current = draft();
    const existing = current.connections.find((c) => c.id === rowId);
    const saved = savedFor(rowId);
    if (!trimmed) {
      if (saved?.baseUrl !== undefined) {
        upsertDraft(rowId, vendor, { baseUrl: null });
      } else if (existing) {
        const { baseUrl: _baseUrl, ...rest } = existing;
        draft.set({
          ...current,
          connections: current.connections.map((c) => (c.id === rowId ? rest : c)),
        });
      }
      return;
    }
    upsertDraft(rowId, vendor, { baseUrl: trimmed });
  };

  const addConnection = (vendor: ProviderVendorMeta) => {
    const current = draft();
    const usedIds = new Set<string>([...current.connections.map((c) => c.id), ...base().connections.map((c) => c.id)]);
    let nextIndex = 2;
    while (usedIds.has(`${vendor.adapter}-${nextIndex}`)) {
      nextIndex += 1;
    }
    const newId = `${vendor.adapter}-${nextIndex}`;
    const nextConn = defaultConnectionDraft(newId, vendor, `${vendor.name} #${nextIndex}`);
    draft.set({ ...current, connections: [...current.connections, nextConn] });
    baseUrlOpen.set({ ...baseUrlOpen(), [newId]: true });
    error.set(undefined);
  };

  const removeConnection = (rowId: string) => {
    const current = draft();
    draft.set({ ...current, connections: current.connections.filter((c) => c.id !== rowId) });
    error.set(undefined);
  };

  const persistAndAutoVerify = async (targetIds: readonly string[]) => {
    const saved = await api.provider.update(draft());
    accept(saved);
    let latest = saved;
    for (const id of targetIds) {
      const conn = latest.connections.find((c) => c.id === id);
      if (!conn || !conn.enabled || conn.key.source === null) continue;
      verifying.set(conn.id);
      try {
        latest = await api.provider.verify({ connection: conn.id, revision: latest.revision });
        accept(latest);
      } finally {
        verifying.set(undefined);
      }
    }
    await client.invalidate({ key: settingsQuery().key });
    return latest;
  };

  const saveAll = () => {
    const changedKeys = draft()
      .connections.filter((c) => typeof c.key === "string" && c.key.trim() !== "")
      .map((c) => c.id);
    return act.run(async () => {
      await persistAndAutoVerify(changedKeys);
      toast(t("web.setting.keys.saved"));
    });
  };

  const saveAndVerifyOne = (rowId: string) => {
    const entry = draftFor(rowId);
    const saved = savedFor(rowId);
    const hasPendingChange =
      entry !== undefined &&
      (typeof entry.key === "string" ||
        entry.baseUrl !== saved?.baseUrl ||
        entry.name !== saved?.name ||
        entry.enabled !== saved?.enabled ||
        saved === undefined);
    return act.run(async () => {
      if (dirty() || hasPendingChange) {
        await persistAndAutoVerify([rowId]);
      } else if (saved) {
        verifying.set(saved.id);
        try {
          const verified = await api.provider.verify({ connection: saved.id, revision: base().revision });
          accept(verified);
          await client.invalidate({ key: settingsQuery().key });
        } finally {
          verifying.set(undefined);
        }
      }
    });
  };

  const rows = computed((): readonly ProviderRowItem[] => {
    const conns = draft().connections;
    const savedConns = base().connections;
    const items: ProviderRowItem[] = [];
    for (const vendor of PROVIDER_CATALOG) {
      const matching = conns.filter((c) => c.adapter === vendor.adapter);
      const indexedSuffix = new RegExp(`^${vendor.adapter}-\\d+$`, "u");
      const legacySaved = savedConns.find((c) => c.adapter === vendor.adapter && !indexedSuffix.test(c.id));
      const canonicalId = matching.some((c) => c.id === vendor.id) ? vendor.id : (legacySaved?.id ?? vendor.id);
      items.push({ rowId: canonicalId, vendor, isExtra: false });
      for (const extra of matching) {
        if (extra.id !== canonicalId) {
          items.push({ rowId: extra.id, vendor, isExtra: true });
        }
      }
    }
    return items;
  });

  const isActive = (item: ProviderRowItem) =>
    item.isExtra || savedFor(item.rowId) !== undefined || draftFor(item.rowId) !== undefined || expanded().has(item.rowId);
  const activeRows = computed(() => rows().filter(isActive));
  const idleRows = computed(() => rows().filter((item) => !isActive(item)));

  return (
    <View testID="model-providers-form" class="gap-5">
      <Each of={activeRows()} key={(item) => item.rowId}>
        {(item) => {
          const rowId = () => item().rowId;
          const vendor = () => item().vendor;
          const isExtra = () => item().isExtra;
          const saved = () => savedFor(rowId());
          const entry = () => draftFor(rowId());
          const isVerifying = () => verifying() === rowId();
          const isKeyRemoving = () => entry()?.key === null;
          const hasDraftKey = () => typeof entry()?.key === "string" && entry()!.key!.trim() !== "";
          const hasSavedKey = () => saved()?.key.source !== null && saved()?.key.source !== undefined;
          const canVerify = () => !act.busy() && (hasDraftKey() || (hasSavedKey() && !isKeyRemoving() && entry()?.enabled !== false));
          const showBaseUrl = () => (baseUrlOpen()[rowId()] ?? false) || Boolean(entry()?.baseUrl ?? saved()?.baseUrl);
          const showConnectionName = () => isExtra() || showBaseUrl();
          const verifyLabel = () =>
            isVerifying() ? t("web.provider.verifying") : hasDraftKey() ? t("web.provider.saveAndVerify") : t("web.provider.discover");
          const models = () => saved()?.models ?? [];
          const verification = () => saved()?.verification;
          const hasRowsAfterKey = () => showBaseUrl() || verification()?.status === "failed" || models().length > 0;
          const logoUrl = () => {
            const dir = assetsDir();
            return dir ? providerLogoUrl(dir, vendor().adapter) : undefined;
          };
          const cardTitle = () => entry()?.name || saved()?.name || vendor().name;

          return (
            <SettingsGroup testid={`provider-card-${rowId()}`}>
              <View class="flex-row flex-wrap items-center justify-between gap-2 border-b border-line bg-side/60 px-4 py-2.5">
                <View class="min-w-0 flex-1 flex-row items-center gap-2.5">
                  <If when={logoUrl()}>
                    {(logo) => <Image src={logo()} accessibilityLabel={vendor().name} testID={`provider-logo-${rowId()}`} class="size-6 shrink-0 rounded-md" />}
                  </If>
                  <Text role="header" class="truncate text-sm font-semibold text-ink">
                    {cardTitle()}
                  </Text>
                  <Text testID={`provider-status-${rowId()}`} class="shrink-0 text-2xs text-faint">
                    {connectionNote(saved())}
                  </Text>
                </View>
                <View class="shrink-0 flex-row items-center gap-1.5">
                  <If when={saved() ?? entry()}>
                    <Toggle
                      label={t("web.provider.enabled")}
                      testid={`provider-enabled-${rowId()}`}
                      checked={entry()?.enabled ?? saved()?.enabled ?? true}
                      disabled={act.busy()}
                      onChange={(enabled) => upsertDraft(rowId(), vendor(), { enabled })}
                    />
                  </If>
                  <If when={!isExtra() && (saved() !== undefined || entry() !== undefined)}>
                    <Button
                      size="compact"
                      tone="quiet"
                      icon="add"
                      testID={`provider-add-${vendor().adapter}`}
                      disabled={act.busy()}
                      onPress={() => addConnection(vendor())}
                    >
                      {t("web.provider.addConnection")}
                    </Button>
                  </If>
                  <If when={isExtra()}>
                    <IconButton
                      icon="delete"
                      size={12}
                      tone="danger"
                      testid={`provider-remove-${rowId()}`}
                      label={t("web.provider.removeConnection")}
                      onClick={() => removeConnection(rowId())}
                    />
                  </If>
                  <IconButton
                    icon="settings"
                    size={12}
                    testid={`provider-baseurl-toggle-${rowId()}`}
                    label={t("web.provider.baseUrlToggle")}
                    pressed={showBaseUrl()}
                    onClick={() => baseUrlOpen.set({ ...baseUrlOpen(), [rowId()]: !showBaseUrl() })}
                  />
                </View>
              </View>

              <If when={showConnectionName()}>
                <SettingRow testid={`provider-name-${rowId()}`} label={t("web.provider.connectionName")}>
                  <View class="w-72 max-w-full">
                    <TextInput
                      testID={`provider-name-input-${rowId()}`}
                      accessibilityLabel={t("web.provider.connectionName")}
                      placeholder={t("web.provider.connectionNamePlaceholder")}
                      value={entry()?.name ?? saved()?.name ?? vendor().name}
                      disabled={act.busy()}
                      onInput={(name) => upsertDraft(rowId(), vendor(), { name })}
                    />
                  </View>
                </SettingRow>
              </If>

              <KeyRow
                testid={`provider-key-${rowId()}`}
                label={t("web.provider.apiKey")}
                hint={t(`web.provider.vendorHint.${vendor().adapter}`)}
                status={saved()?.key ?? { source: null }}
                value={typeof entry()?.key === "string" ? entry()!.key! : ""}
                onInput={(val) => (val ? upsertDraft(rowId(), vendor(), { enabled: true, key: val }) : keepKey(rowId(), isExtra()))}
                removing={isKeyRemoving()}
                onRemove={(remove) => (remove ? upsertDraft(rowId(), vendor(), { key: null }) : keepKey(rowId(), isExtra()))}
                placeholder={configKeyNote(saved()) ?? vendor().keyPlaceholder}
                link={{ href: vendor().consoleUrl, label: vendor().consoleLabel }}
                mark={saved()?.key.source === "config"}
                after={
                  <Button
                    size="compact"
                    tone={hasDraftKey() ? "primary" : undefined}
                    testID={`provider-verify-${rowId()}`}
                    icon="refresh"
                    disabled={!canVerify()}
                    tooltip={
                      <If when={!act.busy() && !hasDraftKey() && !hasSavedKey()}>
                        <Bubble text={t("web.provider.verifyNeedsKey")} />
                      </If>
                    }
                    onPress={() => void saveAndVerifyOne(rowId())}
                  >
                    {verifyLabel()}
                  </Button>
                }
                last={!hasRowsAfterKey()}
              />

              <If when={showBaseUrl()}>
                <SettingRow
                  testid={`provider-baseurl-${rowId()}`}
                  label={t("web.provider.baseUrl")}
                  last={verification()?.status !== "failed" && models().length === 0}
                >
                  <View class="w-72 max-w-full">
                    <TextInput
                      testID={`provider-baseurl-input-${rowId()}`}
                      accessibilityLabel={t("web.provider.baseUrl")}
                      class="font-mono"
                      placeholder={t("web.provider.baseUrlPlaceholder", { url: vendor().defaultBaseUrl })}
                      value={typeof entry()?.baseUrl === "string" ? entry()!.baseUrl! : entry()?.baseUrl === null ? "" : (saved()?.baseUrl ?? "")}
                      disabled={act.busy()}
                      onInput={(v) => setBaseUrl(rowId(), vendor(), v)}
                    />
                  </View>
                </SettingRow>
              </If>

              <If when={verification()?.status === "failed" && verification()?.error ? verification() : undefined}>
                {(v) => (
                  <SettingRow testid={`provider-verify-error-${rowId()}`} label={t("web.provider.failedBadge")} last={models().length === 0}>
                    <View class="flex-row items-center gap-1.5 rounded-md bg-bad-soft px-2.5 py-1">
                      <Icon name="warn" size={12} tone="berry" />
                      <Text class="text-xs font-medium text-berry">{v().error ?? ""}</Text>
                    </View>
                  </SettingRow>
                )}
              </If>

              <If when={models().length > 0}>
                <SettingRow testid={`provider-models-${rowId()}`} label={t("web.provider.discoveredModels", { n: models().length })} wide last>
                  <View class="w-full flex-row flex-wrap gap-1.5">
                    <Each of={models()} key={(m) => m.id}>
                      {(model) => {
                        const meta = () => formatModelMeta(model());
                        return (
                          <View testID={`provider-model-chip-${model().id}`} class="flex-row items-center gap-1.5 rounded-md bg-side px-2 py-1">
                            <Text class="font-mono text-xs text-ink">{model().id}</Text>
                            <If when={meta()}>{(hint) => <Text class="font-mono text-2xs text-muted tabular-nums">{hint()}</Text>}</If>
                            <Each of={model().capabilities} key={(c) => c}>
                              {(cap) => <Tag label={t(`web.provider.capability.${cap()}`)} tone={CAP_TONES[cap()]} />}
                            </Each>
                          </View>
                        );
                      }}
                    </Each>
                  </View>
                </SettingRow>
              </If>
            </SettingsGroup>
          );
        }}
      </Each>

      <If when={idleRows().length > 0}>
        <SettingsGroup title={t("web.provider.addProvider")} testid="provider-idle-list">
          <Each of={idleRows()} key={(item) => item.rowId}>
            {(item, i) => {
              const logo = () => {
                const dir = assetsDir();
                return dir ? providerLogoUrl(dir, item().vendor.adapter) : undefined;
              };
              return (
                <View
                  testID={`provider-row-${item().rowId}`}
                  class={`flex-row items-center gap-3 px-4 py-2.5 ${i() < idleRows().length - 1 ? "border-b border-line" : ""}`}
                >
                  <If when={logo()} else={<View class="size-6 shrink-0" />}>
                    {(src) => <Image src={src()} accessibilityLabel={item().vendor.name} class="size-6 shrink-0 rounded-md" />}
                  </If>
                  <View class="min-w-0 flex-1 gap-0.5">
                    <Text class="text-sm font-medium text-ink">{item().vendor.name}</Text>
                    <Text class="truncate text-xs text-muted">{t(`web.provider.vendorHint.${item().vendor.adapter}`)}</Text>
                  </View>
                  <Button
                    size="compact"
                    tone="plain"
                    icon="add"
                    testID={`provider-connect-${item().rowId}`}
                    onPress={() => expanded.set(new Set([...untracked(expanded), item().rowId]))}
                  >
                    {t("web.provider.connect")}
                  </Button>
                </View>
              );
            }}
          </Each>
        </SettingsGroup>
      </If>

      <SaveBar
        dirty={dirty()}
        busy={act.busy()}
        onSave={() => void saveAll()}
        onUndo={() => accept(base())}
        left={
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
        }
      />
    </View>
  );
}
