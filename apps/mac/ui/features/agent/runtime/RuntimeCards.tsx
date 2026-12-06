import { computed, signal, Text, View, type InputRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { type RuntimeCapability, RuntimeCapabilityValues, type RuntimeInfo, type RuntimeSettings, type UsageWindow } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { KeyValueEditor } from "../../../design/Chips";
import { OpenTerminal } from "../../../design/domain/OpenTerminal";
import { SettingRow, SettingsGroup } from "../../../design/domain/settings";
import { Select, TextInput } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { Quiet } from "../../../design/layout";
import { Segmented } from "../../../design/Segmented";
import { createAct } from "../../../infra/act";
import { api, background } from "../../../infra/api";
import { useNow, variant } from "../../../infra/base/dom";
import { momentText, roughSpanText, yuan } from "../../../infra/base/format";
import { same } from "../../../infra/base/same";
import { createEffect, untrack } from "../../../infra/solid";
import { type Quota, quotaLevel, quotaOf, windowLabel } from "./quota";

export { InventoryCard, mcpEntryDescription, mcpHostOf } from "./RuntimeInventoryCard";
export { RuntimeRunStatsCard } from "./RuntimeRunStatsCard";

const quotaTone = {
  plenty: { bar: "bg-accent", box: "bg-ok-soft", text: "text-ok-ink" },
  low: { bar: "bg-wheat", box: "bg-warn-soft", text: "text-warn-ink" },
  gold: { bar: "bg-wheat", box: "bg-warn-soft", text: "text-warn-ink" },
  empty: { bar: "bg-berry", box: "bg-bad-soft", text: "text-berry" },
  unknown: { bar: "bg-idle", box: "bg-hover", text: "text-muted" },
};

export const capabilityLabel: Record<RuntimeCapability, string> = {
  listModels: t("web.runtime.capability.listModels"),
  accountUsage: t("web.runtime.capability.accountUsage"),
  checkUpdate: t("web.runtime.capability.checkUpdate"),
  upgrade: t("web.runtime.capability.upgrade"),
  skills: t("web.runtime.capability.skills"),
  mcpServers: t("web.runtime.capability.mcpServers"),
  tools: t("web.runtime.capability.tools"),
  compact: t("web.runtime.capability.compact"),
  codeMode: t("web.runtime.capability.codeMode"),
};

/** Quota progress bar rendered as crisp segmented cells matching Linear's usage meters. */
function Stamina(props: { quota: Quota; cells?: number; height: number }) {
  const cells = () => props.cells ?? 10;
  const lit = () => Math.round(props.quota.fill * cells());
  return (
    <View
      role="progressbar"
      accessibilityLabel={props.quota.text}
      accessibilityValue={{ min: 0, max: 100, now: Math.round(props.quota.fill * 100) }}
      class="min-w-0 flex-1 flex-row gap-0.5 rounded-full bg-hover p-0.5"
      style={{ height: props.height }}
    >
      <Each of={Array.from({ length: cells() }, (_, i) => i)} key={(i) => i}>
        {(i) => <View class={`flex-1 rounded-full ${i() < lit() ? quotaTone[props.quota.level].bar : "bg-side"}`} />}
      </Each>
    </View>
  );
}

export function Usage(props: { info: RuntimeInfo; terminalDirectory?: string | undefined }) {
  const quota = () => quotaOf(props.info);
  return (
    <If
      when={
        props.info.installation.status === "unsupported" && props.info.installation.signInCommand ? ({ status: "login_required" } as const) : props.info.usage
      }
      else={
        <View class="px-4 py-3.5">
          <Quiet>
            {!props.info.support.capabilities.includes("accountUsage")
              ? t("web.runtime.noUsage")
              : props.info.installation.status === "available"
                ? t("web.runtime.usageUnavailable")
                : t("web.runtime.afterInstall")}
          </Quiet>
        </View>
      }
    >
      {(usage) => (
        <If
          when={usage().status !== "login_required"}
          else={
            <View class="flex-row flex-wrap items-center justify-between gap-3 px-4 py-3">
              <View class="min-w-0 flex-1 flex-row items-center gap-2">
                <Icon name="warn" size={14} tone="warn-ink" />
                <Text class="min-w-0 flex-1 text-xs leading-relaxed text-warn-ink">{t("web.runtime.signedOut", { runtime: props.info.preset.label })}</Text>
              </View>
              <If when={props.terminalDirectory}>
                {(cwd) => (
                  <Button
                    size="compact"
                    testID="runtime-sign-in-terminal"
                    onPress={() => background(api.host.openTerminal({ cwd: cwd(), title: props.info.preset.label }))}
                  >
                    {t("web.runtime.signInTerminal")}
                  </Button>
                )}
              </If>
            </View>
          }
        >
          <If
            when={variant(usage(), "status", "unavailable")}
            else={
              <View>
                <If when={variant(usage(), "status", "balance")}>
                  {(u) => {
                    const budget = () => props.info.settings.dailyBudget ?? 0;
                    const spent = () => props.info.spentToday ?? 0;
                    const burnPct = () => (budget() > 0 ? Math.min(100, Math.round((spent() / budget()) * 100)) : 0);
                    return (
                      <View class="gap-2 px-4 py-3">
                        <View class="flex-row flex-wrap items-center justify-between gap-4">
                          <View class="min-w-0 flex-1 gap-0.5">
                            <Text class={`text-sm font-medium ${!u().available ? "text-berry" : "text-ink"}`}>
                              {t("web.runtime.balance", { provider: u().provider, enough: u().available })}
                            </Text>
                            <Text class="text-xs text-muted tabular-nums">
                              {budget() > 0
                                ? t("web.runtime.spentTodayBudget", { spent: yuan(spent()), budget: yuan(budget()) })
                                : t("web.runtime.spentToday", { spent: yuan(spent()) })}
                            </Text>
                          </View>
                          <View class="shrink-0 rounded-md border border-line bg-side px-2.5 py-1">
                            <Text class="text-sm font-semibold text-ink tabular-nums">{quota().short || "—"}</Text>
                          </View>
                        </View>
                        <If when={budget() > 0}>
                          <View testID="runtime-daily-budget-bar" class="h-1.5 w-full overflow-hidden rounded-full bg-hover">
                            <View
                              class={`h-full rounded-full ${burnPct() >= 100 ? "bg-berry" : burnPct() >= 80 ? "bg-wheat" : "bg-leaf"}`}
                              style={{ width: `${burnPct()}%` }}
                            />
                          </View>
                        </If>
                      </View>
                    );
                  }}
                </If>
                <If when={variant(usage(), "status", "ok")}>
                  {(u) => (
                    <>
                      <If when={u().subscription}>
                        <View class={`flex-row items-center justify-between gap-4 px-4 py-3 ${u().windows.length > 0 ? "border-b border-line" : ""}`}>
                          <Text class="text-xs font-medium text-muted">{t("web.runtime.subscription", { tier: u().subscription ?? "" })}</Text>
                          <View class={`rounded-full px-2 py-0.5 ${quotaTone[quota().level].box}`}>
                            <Text class={`text-2xs font-medium tabular-nums ${quotaTone[quota().level].text}`}>{quota().short || "—"}</Text>
                          </View>
                        </View>
                      </If>
                      <Each of={u().windows} key={(w) => w.label}>
                        {(w, i) => <Window window={w()} last={i() === u().windows.length - 1} />}
                      </Each>
                    </>
                  )}
                </If>
              </View>
            }
          >
            {(u) => (
              <View class="px-4 py-3.5">
                <Quiet>{t("web.runtime.unreadable", { why: u().reason })}</Quiet>
              </View>
            )}
          </If>
        </If>
      )}
    </If>
  );
}

const pct = (n: number) => String(Math.round(n * 100) / 100);

function Window(props: { window: UsageWindow; last: boolean }) {
  const now = useNow();
  const used = () => Math.max(0, Math.min(100, props.window.usedPercent));
  const left = () => Math.max(0, Math.min(100, 100 - used()));
  const level = () => quotaLevel(left());
  const label = () => windowLabel(props.window.label);
  const resetCountdown = () => {
    const at = props.window.resetsAt;
    if (at === undefined || at === null) return undefined;
    const ms = at - now();
    return ms > 0 ? roughSpanText(ms) : undefined;
  };
  return (
    <View class={`gap-2 px-4 py-3 ${props.last ? "" : "border-b border-line"}`}>
      <View class="min-w-0 flex-row items-baseline gap-2">
        <Text class="truncate text-sm font-medium text-ink">{label()}</Text>
        <If when={props.window.resetsAt}>
          {(at) => (
            <Text class="shrink-0 text-xs text-faint tabular-nums">
              {t("web.runtime.resets", { moment: resetCountdown() ? `${resetCountdown()} · ${momentText(at())}` : momentText(at()) })}
            </Text>
          )}
        </If>
      </View>
      {/* Unified with quotaOf: fill consistently represents remaining share (0..1); low remaining (<15%) highlights berry. */}
      <View testID={`runtime-quota-row-${props.window.label}`} class="flex-row items-center gap-3">
        <Stamina
          quota={{
            level: level(),
            fill: left() / 100,
            short: `${pct(left())}%`,
            text: t("web.runtime.windowUsedAndLeft", { label: label(), used: pct(used()), left: pct(left()) }),
          }}
          height={8}
        />
        <Text class={`shrink-0 text-right text-xs font-medium tabular-nums ${level() === "empty" ? "text-berry" : "text-ink"}`}>
          {t("web.runtime.usedAndLeft", { used: pct(used()), left: pct(left()) })}
        </Text>
      </View>
    </View>
  );
}

export function SupportCard(props: { info: RuntimeInfo }) {
  const support = () => props.info.support;
  const refused = computed(() => Object.entries(support().refused));
  const capabilitySet = computed(() => new Set(support().capabilities));
  return (
    <SettingsGroup title={t("web.runtime.can")}>
      <View class="gap-1.5 border-b border-line px-3.5 py-3">
        <View class="flex-row items-start gap-2">
          <View class="mt-0.5 shrink-0">
            <Icon name={support().steer ? "check" : "cross"} size={12} tone={support().steer ? "leaf" : "muted"} />
          </View>
          <Text class="min-w-0 flex-1 text-xs leading-relaxed text-ink">{support().steer ? t("web.runtime.steer") : t("web.runtime.noSteer")}</Text>
        </View>
        <Text class="text-xs text-muted">{support().inProcess ? t("web.runtime.inProcess") : t("web.runtime.ownProcess")}</Text>
      </View>
      <View class="gap-1.5 border-b border-line px-3.5 py-3">
        <Text class="text-2xs font-semibold text-faint">{t("web.runtime.refused")}</Text>
        <If when={refused().length > 0} else={<Text class="text-xs text-muted">{t("web.runtime.acceptsAll")}</Text>}>
          <Each of={refused()} key={(entry) => entry[0]}>
            {(entry) => (
              <Text class="text-xs text-ink">
                <Text class="font-mono">{entry()[0]}</Text> <Text class="text-muted">{entry()[1]}</Text>
              </Text>
            )}
          </Each>
        </If>
      </View>
      <View class="gap-2 px-3.5 py-3">
        <Text class="text-2xs font-semibold text-faint">{t("web.runtime.queries")}</Text>
        <View class="flex-row flex-wrap gap-1.5">
          <Each of={RuntimeCapabilityValues} key={(c) => c}>
            {(c) => (
              <View class={`rounded-md px-2 py-0.5 ${capabilitySet().has(c()) ? "bg-selected" : "bg-hover"}`}>
                <Text class={`text-2xs ${capabilitySet().has(c()) ? "font-medium text-ink" : "text-faint line-through"}`}>{capabilityLabel[c()]}</Text>
              </View>
            )}
          </Each>
        </View>
      </View>
    </SettingsGroup>
  );
}

/** The text is kept as typed, the number follows it (empty or 0 means none). */
function NumberInput(props: {
  value?: number | undefined;
  onChange: (n: number | undefined) => void;
  placeholder: string;
  label: string;
  testid?: string;
  class?: string;
}) {
  const format = (v: number | undefined) => (v != null && v !== 0 ? String(v) : "");
  const text = signal(untrack(() => format(props.value)));
  let lastExternal = untrack(() => props.value);
  createEffect(() => {
    const cur = props.value;
    if (cur === lastExternal) return;
    lastExternal = cur;
    text.set(format(cur));
  });
  return (
    <TextInput
      testID={props.testid}
      accessibilityLabel={props.label}
      class={`font-mono ${props.class ?? ""}`}
      placeholder={props.placeholder}
      value={text()}
      onInput={(typed) => {
        text.set(typed);
        const n = Number(typed.trim());
        const next = typed.trim() && Number.isFinite(n) && n > 0 ? n : undefined;
        lastExternal = next;
        props.onChange(next);
      }}
    />
  );
}

export function SettingsCard(props: { info: RuntimeInfo; onSaved: (got: RuntimeInfo) => void; pathRef: (node: InputRef) => void }) {
  const draft = signal<RuntimeSettings>(untrack(() => props.info.settings));
  // The settings as the server has them now replace the draft; a refetch with the same settings leaves it.
  let saved = untrack(() => props.info.settings);
  createEffect(
    () => props.info.settings,
    (now) => {
      if (!same(now, saved)) {
        saved = now;
        draft.set(now);
      }
    },
  );
  const dirty = computed(() => !same(draft(), props.info.settings));
  const models = computed(() => props.info.models ?? []);
  const model = computed(() => {
    const wanted = draft().defaultModel || models().find((m) => m.isDefault)?.id;
    return models().find((m) => m.id === wanted);
  });
  const refusedEffort = computed(() => props.info.support.refused.effort);
  const refusedEnv = computed(() => props.info.support.refused.env);
  const effortHint = computed(() => refusedEffort() ?? ((model()?.effortLevels.length ?? 0) > 0 ? undefined : t("web.runtime.noEffort")));
  const modelOptions = computed(() => models().map((m) => ({ value: m.id, label: m.name })));
  const effortOptions = computed(() => [
    { value: "", label: t("web.runtime.default") },
    ...(model()?.effortLevels ?? []).map((l) => ({ value: l, label: l, disabled: !!refusedEffort() })),
  ]);
  const saving = createAct();
  const save = () => {
    const id = props.info.id;
    const body = draft();
    const onSaved = props.onSaved;
    return saving.run(async () => onSaved(await api.runtime.setting.update({ id, ...body })));
  };
  const budgeted = () => props.info.id === "pi" || props.info.id === "vivian";
  const resolvedCommand = () => (props.info.installation.status === "available" ? props.info.installation.command : undefined);
  const resolvedFolder = () => {
    const cmd = resolvedCommand();
    return cmd !== undefined && cmd.startsWith("/") ? cmd.slice(0, cmd.lastIndexOf("/")) || "/" : undefined;
  };
  const binPathHint = () => {
    const cmd = resolvedCommand();
    return cmd ? t("web.runtime.binPathResolved", { path: cmd }) : t("web.runtime.binPathHint");
  };
  return (
    <SettingsGroup
      title={t("web.runtime.settings")}
      action={
        <If when={dirty()}>
          <View class="flex-row items-center gap-1.5">
            <Button size="compact" tone="quiet" testID="discard" onPress={() => draft.set(props.info.settings)}>
              {t("web.runtime.discard")}
            </Button>
            <Button size="compact" tone="primary" testID="save" disabled={saving.busy()} onPress={() => void save()}>
              {t("web.runtime.save")}
            </Button>
          </View>
        </If>
      }
    >
      <SettingRow label={t("web.runtime.binPath")} hint={binPathHint()}>
        <View class="flex-row items-center gap-2">
          <View class="w-60 max-w-full">
            <TextInput
              accessibilityLabel={t("web.runtime.binPath")}
              ref={props.pathRef}
              testID="runtime-bin-path"
              class="font-mono"
              placeholder={t("web.runtime.auto")}
              value={draft().binPath}
              onInput={(binPath) => draft.set({ ...draft(), binPath })}
            />
          </View>
          <If when={resolvedFolder()}>{(cwd) => <OpenTerminal cwd={cwd()} title={props.info.preset.label} testid="runtime-terminal" />}</If>
        </View>
      </SettingRow>
      <SettingRow label={t("web.runtime.defaultModel")} hint={t("web.runtime.defaultModelHint")}>
        <Select
          label={t("web.runtime.defaultModel")}
          class="w-60 max-w-full"
          placeholder={t("web.runtime.ownDefault")}
          value={draft().defaultModel}
          options={modelOptions()}
          onChange={(defaultModel) => draft.set({ ...draft(), defaultModel, defaultEffort: "" })}
        />
      </SettingRow>
      <SettingRow label={t("web.runtime.defaultEffort")} hint={effortHint()}>
        <If when={(model()?.effortLevels.length ?? 0) > 0} else={<Text class="text-xs text-faint">—</Text>}>
          <Segmented
            label={t("web.runtime.defaultEffort")}
            value={draft().defaultEffort}
            options={effortOptions()}
            onChange={(defaultEffort) => draft.set({ ...draft(), defaultEffort })}
          />
        </If>
      </SettingRow>
      <SettingRow label={t("web.runtime.maxWorking")} hint={t("web.runtime.maxWorkingHint")}>
        <View class="w-40 max-w-full">
          <NumberInput
            label={t("web.runtime.maxWorking")}
            testid="max-working"
            placeholder={t("web.runtime.noLimit")}
            value={draft().maxWorking}
            onChange={(n) => {
              const { maxWorking: _, ...rest } = draft();
              draft.set(n === undefined ? rest : { ...rest, maxWorking: n });
            }}
          />
        </View>
      </SettingRow>
      <If when={budgeted()}>
        <SettingRow label={t("web.runtime.budget")} hint={t("web.runtime.budgetHint", { spent: yuan(props.info.spentToday ?? 0), pi: props.info.id === "pi" })}>
          <View class="w-40 max-w-full">
            <NumberInput
              label={t("web.runtime.budgetLabel")}
              placeholder={t("web.runtime.unlimited")}
              value={draft().dailyBudget}
              onChange={(n) => {
                const { dailyBudget: _, ...rest } = draft();
                draft.set(n === undefined ? rest : { ...rest, dailyBudget: n });
              }}
            />
          </View>
        </SettingRow>
      </If>
      <SettingRow label={t("web.runtime.env")} hint={refusedEnv() ?? t("web.runtime.envHint")} wide last>
        <View class="w-full">
          <KeyValueEditor value={draft().env} disabled={!!refusedEnv()} onChange={(env) => draft.set({ ...draft(), env })} />
        </View>
      </SettingRow>
    </SettingsGroup>
  );
}

export function ModelsCard(props: { info: RuntimeInfo }) {
  const models = computed(() => props.info.models ?? []);
  const hasEffort = computed(() => models().some((m) => m.effortLevels.length > 0));
  return (
    <SettingsGroup title={t("web.runtime.models")} note={props.info.models ? t("web.runtime.modelCount", { n: props.info.models.length }) : undefined}>
      <If
        when={props.info.models && props.info.models.length > 0}
        else={
          <View class="px-4 py-3.5">
            <Quiet>{props.info.installation.status === "available" ? t("web.runtime.noModels") : t("web.runtime.afterInstall")}</Quiet>
          </View>
        }
      >
        <View testID="runtime-models" accessibilityLabel={t("web.runtime.models")}>
          <View class="flex-row items-center justify-between gap-4 border-b border-line bg-side px-4 py-2">
            <Text class="text-2xs font-semibold text-faint">{t("web.runtime.models")}</Text>
            <If when={hasEffort()}>
              <Text class="text-2xs font-semibold text-faint">{t("web.runtime.effort")}</Text>
            </If>
          </View>
          <Each of={models()} key={(m) => m.id}>
            {(m, i) => (
              <View class={`min-h-11 flex-row items-center justify-between gap-4 px-4 py-2.5 ${i() === models().length - 1 ? "" : "border-b border-line"}`}>
                <View class="min-w-0 flex-1 flex-row items-center gap-2">
                  <Text class="truncate font-mono text-xs text-ink">{m().id}</Text>
                  <If when={m().isDefault}>
                    <View class="shrink-0 rounded-full bg-ok-soft px-2 py-px">
                      <Text class="text-2xs font-medium text-ok-ink">{t("web.runtime.default")}</Text>
                    </View>
                  </If>
                </View>
                <If when={hasEffort()}>
                  <Text class="shrink-0 text-xs text-muted">{m().effortLevels.join(" · ") || "—"}</Text>
                </If>
              </View>
            )}
          </Each>
        </View>
      </If>
    </SettingsGroup>
  );
}
