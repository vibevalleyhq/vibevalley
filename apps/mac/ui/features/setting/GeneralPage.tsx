import { computed, host, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type Agent,
  type HostIslandAgentPolicy,
  type HostIslandAgentVisibility,
  HostIslandAgentVisibilityValues,
  type HostIslandCompactStyle,
  HostIslandCompactStyleValues,
  type HostIslandPayload,
  type HostIslandSettings,
  type HostIslandTriggerMode,
  HostIslandTriggerModeValues,
  VibeValleyApiError,
} from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";

import { AgentCodeBadge, AgentFace } from "../../design/domain/Face";
import { SettingRow, SettingsGroup } from "../../design/domain/settings";
import { Toggle } from "../../design/layout";
import { Segmented } from "../../design/Segmented";
import { Tip } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api, reasonOf } from "../../infra/api";
import { ready, useAgents } from "../../infra/query";
import { setStart, StartValues, usePrefs } from "../../infra/state/prefs";
import { LanguageChoice } from "./SettingsForm";

const RING_SWATCHES = ["auto", "leaf", "wheat", "berry", "water"] as const;
type RingSwatch = (typeof RING_SWATCHES)[number];

function triggerLabel(mode: HostIslandTriggerMode): string {
  switch (mode) {
    case "always":
      return t("web.setting.general.islandTriggerAlways");
    case "activeOrWaiting":
      return t("web.setting.general.islandTriggerActive");
    case "alertsOnly":
      return t("web.setting.general.islandTriggerAlerts");
  }
}

function styleLabel(style: HostIslandCompactStyle): string {
  switch (style) {
    case "avatarsAndAction":
      return t("web.setting.general.islandStyleAvatars");
    case "countDots":
      return t("web.setting.general.islandStyleDots");
    case "minimalBar":
      return t("web.setting.general.islandStyleBar");
  }
}

function visibilityLabel(vis: HostIslandAgentVisibility): string {
  switch (vis) {
    case "pinned":
      return t("web.setting.general.islandPolicyPinned");
    case "normal":
      return t("web.setting.general.islandPolicyNormal");
    case "alertsOnly":
      return t("web.setting.general.islandPolicyAlertsOnly");
    case "muted":
      return t("web.setting.general.islandPolicyMuted");
  }
}

function swatchBgClass(swatch: RingSwatch): string {
  switch (swatch) {
    case "auto":
      return "bg-muted";
    case "leaf":
      return "bg-leaf";
    case "wheat":
      return "bg-wheat";
    case "berry":
      return "bg-berry";
    case "water":
      return "bg-water";
  }
}

function swatchLabel(swatch: RingSwatch): string {
  switch (swatch) {
    case "auto":
      return t("web.setting.general.ringAuto");
    case "leaf":
      return t("web.setting.general.ringLeaf");
    case "wheat":
      return t("web.setting.general.ringWheat");
    case "berry":
      return t("web.setting.general.ringBerry");
    case "water":
      return t("web.setting.general.ringWater");
  }
}

function ringBorderClass(tone: string | undefined): string {
  switch (tone) {
    case "wheat":
      return "border-wheat";
    case "berry":
      return "border-berry";
    case "water":
      return "border-water";
    case "leaf":
    default:
      return "border-leaf";
  }
}

function IslandPreviewStrip(props: {
  enabled: boolean;
  style: HostIslandCompactStyle;
  redact: boolean;
  agents: readonly Agent[];
  policies: Readonly<Record<string, HostIslandAgentPolicy>>;
}) {
  const previewAgents = computed(() => {
    const visible = props.agents.filter((a) => props.policies[a.id]?.visibility !== "muted");
    return visible
      .toSorted((a, b) => {
        const ap = props.policies[a.id]?.visibility === "pinned" ? 0 : 1;
        const bp = props.policies[b.id]?.visibility === "pinned" ? 0 : 1;
        return ap - bp;
      })
      .slice(0, 2);
  });

  const actionPreview = () => (props.redact ? t("shared.action.edit_file") : `${t("shared.action.edit_file")} · island.rs`);

  return (
    <View testID="setting-island-preview" class={`items-center justify-center py-1 ${props.enabled ? "" : "opacity-45"}`}>
      <View class="h-7 flex-row items-center rounded-b-xl bg-ink-950 px-3 shadow-raise">
        <If when={props.style === "avatarsAndAction"}>
          <View class="flex-row items-center gap-1.5">
            <View class="flex-row items-center">
              <Each of={previewAgents()} key={(a) => a.id}>
                {(agent) => (
                  <View class={`-mr-1 rounded-full border-2 p-px ${ringBorderClass(props.policies[agent().id]?.ringTone ?? undefined)}`}>
                    <AgentFace agentId={agent().id} look={agent().look} size={16} name={agent().name} />
                  </View>
                )}
              </Each>
              <If when={previewAgents().length === 0}>
                <View class="size-4 rounded-full border-2 border-leaf bg-paper" />
              </If>
            </View>
            <View class="w-12" />
            <Text class="text-2xs font-medium text-cream-100">{actionPreview()}</Text>
          </View>
        </If>
        <If when={props.style === "countDots"}>
          <View class="flex-row items-center gap-1.5">
            <View class="size-1.5 rounded-full bg-leaf" />
            <View class="size-1.5 rounded-full bg-wheat" />
            <Text class="text-2xs font-medium text-cream-100">{`${Math.max(1, previewAgents().length)} ${t("shared.stage.working")}`}</Text>
            <View class="w-10" />
            <Text class="text-2xs font-semibold text-wheat">{`1 ${t("shared.stage.asking")}`}</Text>
          </View>
        </If>
        <If when={props.style === "minimalBar"}>
          <View class="flex-row items-center gap-2">
            <View class="h-1 w-4 rounded-full bg-leaf" />
            <Text class="text-2xs font-semibold text-cream-100">{String(Math.max(1, previewAgents().length))}</Text>
            <View class="w-10" />
            <View class="size-1.5 rounded-full bg-wheat" />
          </View>
        </If>
      </View>
    </View>
  );
}

export function GeneralGroups() {
  const start = usePrefs((p) => p.start);
  const agentsQuery = useAgents();
  const agents = computed(() => ready(agentsQuery, []).filter((a) => a.enabled));

  const islandEnabled = signal(true);
  const triggerMode = signal<HostIslandTriggerMode>("activeOrWaiting");
  const compactStyle = signal<HostIslandCompactStyle>("avatarsAndAction");
  const redactDetails = signal(false);
  const agentPolicies = signal<Record<string, HostIslandAgentPolicy>>({});
  const islandAct = createAct(() => {});
  const islandBusy = islandAct.busy;

  const applyIslandSettings = (data: HostIslandSettings) => {
    islandEnabled.set(data.islandEnabled);
    triggerMode.set(data.islandTriggerMode);
    compactStyle.set(data.islandCompactStyle);
    redactDetails.set(data.islandRedactDetails);
    agentPolicies.set(data.islandAgentPolicies);
  };

  if (host.available()) {
    api.host.info().then(applyIslandSettings, () => {});
  }

  const patchIsland = async (patch: HostIslandPayload, rollback: () => void) => {
    if (untracked(islandBusy)) return;
    if (!host.available()) return;
    await islandAct.run(async () => {
      try {
        applyIslandSettings(await api.host.island(patch));
      } catch (err) {
        if (err instanceof VibeValleyApiError && err.bizCode === BizCode.RouteNotFound) return;
        rollback();
        toast(reasonOf(err), "bad");
      }
    });
  };

  const toggleIsland = (next: boolean) => {
    const prev = untracked(islandEnabled);
    islandEnabled.set(next);
    void patchIsland({ enabled: next }, () => islandEnabled.set(prev));
  };

  const changeTriggerMode = (next: HostIslandTriggerMode) => {
    const prev = untracked(triggerMode);
    triggerMode.set(next);
    void patchIsland({ triggerMode: next }, () => triggerMode.set(prev));
  };

  const changeCompactStyle = (next: HostIslandCompactStyle) => {
    const prev = untracked(compactStyle);
    compactStyle.set(next);
    void patchIsland({ compactStyle: next }, () => compactStyle.set(prev));
  };

  const toggleRedact = (next: boolean) => {
    const prev = untracked(redactDetails);
    redactDetails.set(next);
    void patchIsland({ redactDetails: next }, () => redactDetails.set(prev));
  };

  const updateAgentPolicy = (agentId: string, mutate: (curr: HostIslandAgentPolicy) => HostIslandAgentPolicy) => {
    const prevMap = untracked(agentPolicies);
    const current = prevMap[agentId] ?? {};
    const updated = mutate(current);
    const nextMap: Record<string, HostIslandAgentPolicy> = { ...prevMap, [agentId]: updated };
    agentPolicies.set(nextMap);
    void patchIsland({ agentPolicies: nextMap }, () => agentPolicies.set(prevMap));
  };

  return (
    <>
      <SettingsGroup title={t("web.setting.language.title")} note={t("web.setting.scope.farm")}>
        <SettingRow label={t("web.setting.language.label")} hint={t("web.setting.general.languageHint")} last>
          <LanguageChoice />
        </SettingRow>
      </SettingsGroup>
      <SettingsGroup title={t("web.setting.general.startupTitle")} note={t("web.setting.scope.device")}>
        <SettingRow label={t("web.setting.general.start")} hint={t("web.setting.general.startHint")} last>
          <Segmented
            label={t("web.setting.general.start")}
            testid="start"
            value={start()}
            options={StartValues.map((s) => ({ value: s, label: t(`web.setting.general.starts.${s}`) }))}
            onChange={setStart}
          />
        </SettingRow>
      </SettingsGroup>
      <SettingsGroup title={t("web.setting.general.islandTitle")} note={t("web.setting.scope.device")}>
        <SettingRow label={t("web.setting.general.island")} hint={t("web.setting.general.islandHint")}>
          <Toggle
            bare
            ariaLabel={t("web.setting.general.island")}
            testid="setting-island-switch"
            checked={islandEnabled()}
            disabled={islandBusy()}
            onChange={toggleIsland}
          />
        </SettingRow>
        <SettingRow label={t("web.setting.general.islandTrigger")}>
          <Segmented
            label={t("web.setting.general.islandTrigger")}
            testid="setting-island-trigger"
            value={triggerMode()}
            options={HostIslandTriggerModeValues.map((m) => ({ value: m, label: triggerLabel(m) }))}
            onChange={changeTriggerMode}
          />
        </SettingRow>
        <SettingRow label={t("web.setting.general.islandStyle")}>
          <Segmented
            label={t("web.setting.general.islandStyle")}
            testid="setting-island-style"
            value={compactStyle()}
            options={HostIslandCompactStyleValues.map((s) => ({ value: s, label: styleLabel(s) }))}
            onChange={changeCompactStyle}
          />
        </SettingRow>
        <SettingRow label={t("web.setting.general.islandRedact")} hint={t("web.setting.general.islandRedactHint")}>
          <Toggle
            bare
            ariaLabel={t("web.setting.general.islandRedact")}
            testid="setting-island-redact"
            checked={redactDetails()}
            disabled={islandBusy()}
            onChange={toggleRedact}
          />
        </SettingRow>
        <SettingRow label={t("web.setting.general.islandPreview")} last={agents().length === 0}>
          <IslandPreviewStrip enabled={islandEnabled()} style={compactStyle()} redact={redactDetails()} agents={agents()} policies={agentPolicies()} />
        </SettingRow>
        <If when={agents().length > 0}>
          <View testID="setting-island-agents" class="border-t border-line">
            <View class="gap-0.5 border-b border-line px-4 py-3">
              <Text class="text-sm font-medium text-ink">{t("web.setting.general.islandAgentsTitle")}</Text>
              <Text class="text-xs leading-snug text-muted">{t("web.setting.general.islandAgentsHint")}</Text>
            </View>
            <View class="flex-row items-center justify-between gap-2 border-b border-line bg-side px-4 py-2">
              <Text class="min-w-32 flex-1 text-2xs font-medium text-muted">{t("web.setting.general.islandColAgent")}</Text>
              <View class="flex-row items-center gap-3">
                <Text class="text-2xs font-medium text-muted">{t("web.setting.general.islandColVisibility")}</Text>
                <Text class="w-24 text-center text-2xs font-medium text-muted">{t("web.setting.general.islandColRing")}</Text>
                <Text class="w-14 text-right text-2xs font-medium text-muted">{t("web.setting.general.islandShowEngineBadge")}</Text>
              </View>
            </View>
            <View>
              <Each of={agents()} key={(a) => a.id}>
                {(agent, index) => {
                  const policy = () => agentPolicies()[agent().id] ?? {};
                  const vis = () => policy().visibility ?? "normal";
                  const activeRing = (): RingSwatch => {
                    const rt = policy().ringTone;
                    if (rt === "leaf" || rt === "wheat" || rt === "berry" || rt === "water") return rt;
                    return "auto";
                  };
                  const showBadge = () => policy().showRuntimeBadge ?? true;
                  return (
                    <View
                      testID={`setting-island-agent-${agent().id}`}
                      class={`flex-row flex-wrap items-center justify-between gap-2 px-4 py-2.5 ${
                        index() === agents().length - 1 ? "" : "border-b border-line"
                      }`}
                    >
                      <View class="min-w-32 flex-1 flex-row items-center gap-2">
                        <AgentFace agentId={agent().id} look={agent().look} runtime={agent().runtime} size={24} name={agent().name} />
                        <Text class="truncate text-sm font-medium text-ink">{agent().name}</Text>
                        <AgentCodeBadge code={agent().code} compact />
                      </View>
                      <View class="flex-row flex-wrap items-center gap-3">
                        <Segmented
                          label={`${agent().name} ${t("web.setting.general.islandAgentsTitle")}`}
                          testid={`setting-island-agent-vis-${agent().id}`}
                          value={vis()}
                          options={HostIslandAgentVisibilityValues.map((v) => ({ value: v, label: visibilityLabel(v) }))}
                          onChange={(next) => updateAgentPolicy(agent().id, (curr) => ({ ...curr, visibility: next }))}
                        />
                        <View class="w-24 flex-row items-center justify-center gap-1">
                          <Each of={RING_SWATCHES} key={(s) => s}>
                            {(swatch) => {
                              const selected = () => activeRing() === swatch();
                              return (
                                <Tip text={swatchLabel(swatch())}>
                                  <View
                                    role="button"
                                    testID={`setting-island-agent-ring-${agent().id}-${swatch()}`}
                                    accessibilityLabel={`${agent().name} ${swatchLabel(swatch())}`}
                                    accessibilityState={{ selected: selected() }}
                                    onPress={() =>
                                      updateAgentPolicy(agent().id, (curr) => {
                                        const next: HostIslandAgentPolicy = { ...curr };
                                        if (swatch() === "auto") {
                                          delete next.ringTone;
                                        } else {
                                          next.ringTone = swatch();
                                        }
                                        return next;
                                      })
                                    }
                                    class={`size-3.5 rounded-full border ${swatchBgClass(swatch())} ${
                                      selected() ? "border-ink ring-1 ring-focus" : "border-transparent opacity-70 hover:opacity-100"
                                    }`}
                                  />
                                </Tip>
                              );
                            }}
                          </Each>
                        </View>
                        <View class="w-14 items-end">
                          <Toggle
                            bare
                            ariaLabel={`${agent().name} ${t("web.setting.general.islandShowEngineBadge")}`}
                            testid={`setting-island-agent-badge-${agent().id}`}
                            checked={showBadge()}
                            onChange={(next) => updateAgentPolicy(agent().id, (curr) => ({ ...curr, showRuntimeBadge: next }))}
                          />
                        </View>
                      </View>
                    </View>
                  );
                }}
              </Each>
            </View>
          </View>
        </If>
      </SettingsGroup>
    </>
  );
}
