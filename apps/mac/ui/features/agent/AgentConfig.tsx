import { computed, effect, Scroll, signal, Text, untracked, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type Agent,
  type InventoryEntry,
  type MCPServer,
  type PersonaMode,
  type SessionOption,
  type RuntimeInfo,
  type RuntimeSupport,
  type Toolset,
  ToolsetValues,
} from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Checkbox } from "../../design/Checkbox";
import { ChipsInput, KeyValueEditor } from "../../design/Chips";
import { RuntimeIcon } from "../../design/domain/RuntimeIcon";
import { Select, TextArea, TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { Toggle } from "../../design/layout";
import { Segmented } from "../../design/Segmented";
import { Tabs } from "../../design/Tabs";
import { Bubble } from "../../design/Tip";
import { sortRuntimes } from "../../infra/agents";
import { api } from "../../infra/api";
import { providerQuery, providerVoicesQuery, ready, runtimesQuery, useQuery, useQueryClient, useRuntimes } from "../../infra/query";
import { Link as A } from "../../infra/router";
import { reportIgnored } from "../../infra/uiLogger";
import { MemoryPanel } from "../memory";
import { type DisplayMachine, useMergedMachines, useSkills } from "../runtime";
import { Labeled } from "./AgentLook";

const noSupport: RuntimeSupport = { steer: false, refused: {}, capabilities: [], inProcess: false };
export const supportOf = (info: RuntimeInfo | undefined) => info?.support ?? noSupport;

type Patch = (a: Agent) => void;
type Tab = "who" | "runtime" | "persona" | "skills" | "tools" | "env" | "memory";

export function ConfigTabs(props: { draft: Agent; runtime?: RuntimeInfo | undefined; patch: Patch; nameTaken: boolean; isNew: boolean }) {
  const tab = signal<Tab>("who");
  const support = computed(() => supportOf(props.runtime));
  const savedTabs: [Tab, string][] = [["memory", t("web.agent.tab.memory")]];
  const tabs = computed<[Tab, string][]>(() => [
    ["who", t("web.agent.tab.who")],
    ["runtime", t("web.agent.tab.runtime")],
    ["persona", t("web.agent.tab.persona")],
    ["skills", t("web.agent.tab.skills")],
    ["tools", t("web.agent.tab.tools")],
    ["env", t("web.agent.tab.env")],
    ...(props.isNew ? [] : savedTabs),
  ]);
  const tabItems = computed(() => tabs().map(([value, label]) => ({ value, label })));
  const envRefused = computed(() => support().refused.env);
  const draft = () => props.draft;
  return (
    <View class="min-h-0 flex-1">
      <Tabs label={t("web.agent.tabs")} value={tab()} onChange={(v) => tab.set(v)} items={tabItems()} class="border-b border-line px-3 py-2" />
      <ScrollBody>
        <If when={tab() === "who"}>
          <Labeled label={t("web.agent.name")} tip={t("web.agent.nameTip")} error={props.nameTaken ? t("web.agent.nameTaken") : undefined}>
            <TextInput
              testID="agent-name"
              accessibilityLabel={t("web.agent.name")}
              value={draft().name}
              onInput={(name) => props.patch({ ...draft(), name })}
            />
          </Labeled>
          <Labeled label={t("web.agent.duty")} tip={t("web.agent.dutyTip")}>
            <TextInput
              testID="agent-duty"
              accessibilityLabel={t("web.agent.duty")}
              placeholder={t("web.agent.roleHint")}
              value={draft().duty}
              onInput={(duty) => props.patch({ ...draft(), duty })}
            />
          </Labeled>
          <Labeled label={t("web.agent.tags")} tip={t("web.agent.tagsTip")}>
            <ChipsInput
              label={t("web.agent.tags")}
              placeholder={t("web.agent.tagsHint")}
              value={draft().tags}
              onChange={(tags) => props.patch({ ...draft(), tags })}
            />
          </Labeled>
          <Toggle
            label={t("web.agent.enabled")}
            hint={t("web.agent.enabledHint")}
            checked={draft().enabled}
            onChange={(enabled) => props.patch({ ...draft(), enabled })}
          />
          <AgentVoiceChoice draft={draft()} patch={props.patch} />
        </If>
        <If when={tab() === "runtime"}>
          <MachineTargetChoice draft={draft()} patch={props.patch} />
          <RuntimeChoice draft={draft()} patch={props.patch} />
          <ModelAndEffort draft={draft()} runtime={props.runtime} patch={props.patch} />
          <Support runtime={draft().runtime} info={props.runtime} />
        </If>
        <If when={tab() === "persona"}>
          <Persona draft={draft()} support={support()} patch={props.patch} />
        </If>
        <If when={tab() === "skills"}>
          <SkillPicker draft={draft()} runtime={props.runtime} patch={props.patch} />
        </If>
        <If when={tab() === "tools"}>
          <Tools draft={draft()} runtime={props.runtime} patch={props.patch} />
        </If>
        <If when={tab() === "env"}>
          <Labeled label={t("web.agent.workdir")} tip={t("web.agent.workdirTip")}>
            <TextInput
              accessibilityLabel={t("web.agent.workdir")}
              class="font-mono"
              placeholder={t("web.agent.workdirHint")}
              value={draft().workdir}
              onInput={(workdir) => props.patch({ ...draft(), workdir })}
            />
          </Labeled>
          <Labeled
            label={t("web.agent.env")}
            hint={envRefused() ?? t("web.agent.envHint")}
            error={envRefused() && Object.keys(draft().env).length > 0 ? envRefused() : undefined}
          >
            <KeyValueEditor value={draft().env} disabled={!!envRefused()} onChange={(env) => props.patch({ ...draft(), env })} />
          </Labeled>
        </If>
        <If when={tab() === "memory"}>
          <MemoryPanel agent={draft().id} />
        </If>
      </ScrollBody>
    </View>
  );
}

function ScrollBody(props: { children: JSX.Element }) {
  return (
    <Scroll class="min-h-0 flex-1" contentClass="gap-4 p-4">
      {props.children}
    </Scroll>
  );
}

function machineOptionLabel(machine: DisplayMachine): string {
  switch (machine.status) {
    case "online":
      return machine.name;
    case "offline":
      return t("web.agent.targetMachineOffline", { name: machine.name });
    case "draining":
      return t("web.agent.targetMachineDraining", { name: machine.name });
  }
}

function AgentVoiceChoice(props: { draft: Agent; patch: Patch }) {
  const providers = useQuery(providerQuery);
  const speech = computed(() => ready(providers, undefined)?.speech);
  const revision = computed(() => ready(providers, undefined)?.revision ?? 0);
  const voices = useQuery(
    () => {
      const s = speech();
      return providerVoicesQuery({ connection: s?.connection ?? "", revision: revision(), limit: 40 });
    },
    { enabled: () => Boolean(speech()?.connection) },
  );
  const options = computed(() => {
    const items = [
      { value: "", label: t("web.agent.voiceNone") },
      ...(ready(voices, undefined)?.voices ?? []).map((v) => ({
        value: v.id,
        label: v.name ? `${v.name} · ${v.id}` : v.id,
      })),
    ];
    const current = props.draft.voice?.trim();
    if (current && !items.some((item) => item.value === current)) {
      items.push({ value: current, label: current });
    }
    return items;
  });
  const setVoice = (next: string) => {
    const { voice: _, ...rest } = props.draft;
    props.patch(next ? { ...rest, voice: next } : rest);
  };
  return (
    <Labeled label={t("web.agent.voice")} tip={t("web.agent.voiceTip")}>
      <View class="gap-1.5">
        <Select
          testid="agent-voice"
          label={t("web.agent.voice")}
          placeholder={t("web.agent.voiceNone")}
          disabled={voices.fetching() || (!speech()?.connection && !props.draft.voice)}
          value={props.draft.voice ?? ""}
          options={options()}
          onChange={setVoice}
        />
        <If when={!speech()?.connection}>
          <View class="flex-row flex-wrap items-center gap-1">
            <Text class="text-xs text-muted">{t("web.agent.voiceNoSpeech")}</Text>
            <A href="/settings/voice" class="rounded-sm px-0.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus">
              <Text class="text-xs text-muted underline hover:text-ink">{t("web.agent.voiceSettingsLink")}</Text>
            </A>
            <Text class="text-xs text-muted">{t("web.agent.voiceSettingsAfter")}</Text>
          </View>
        </If>
      </View>
    </Labeled>
  );
}

function MachineTargetChoice(props: { draft: Agent; patch: Patch }) {
  const machines = useMergedMachines();
  const options = computed(() => {
    const list = machines();
    const mapped = list.map((m) => ({ value: m.id, label: machineOptionLabel(m) }));
    const pinned = props.draft.machineId;
    if (pinned && !list.some((m) => m.id === pinned)) {
      mapped.push({ value: pinned, label: pinned });
    }
    return mapped;
  });
  const setMachineId = (next: string) => {
    const { machineId: _, ...rest } = props.draft;
    props.patch(next ? { ...rest, machineId: next } : rest);
  };
  return (
    <Labeled label={t("web.agent.targetMachine")} tip={t("web.agent.targetMachineTip")}>
      <Select
        testid="agent-machine-id"
        label={t("web.agent.targetMachine")}
        value={props.draft.machineId ?? ""}
        placeholder={t("web.agent.targetMachineAuto")}
        options={options()}
        onChange={setMachineId}
      />
    </Labeled>
  );
}

function RuntimeChoice(props: { draft: Agent; patch: Patch }) {
  const all = useRuntimes();
  const runtimes = computed(() => sortRuntimes(ready(all, [])));
  const pinnedRuntime = computed(() => props.draft.defaultRuntime?.trim() || undefined);
  const pinnedLabel = computed(() => {
    const id = pinnedRuntime();
    if (!id) return undefined;
    return runtimes().find((r) => r.id === id)?.preset.label ?? id;
  });
  const choose = (info: RuntimeInfo) => {
    if (pinnedRuntime() !== undefined) return;
    const f = supportOf(info);
    const cannotTakeSystemPrompt = !!f.refused.appendSystemPrompt || !!f.refused.systemPrompt;
    const d = props.draft;
    // A persona the new runtime can't take as a system prompt goes into each job instead.
    props.patch({
      ...d,
      runtime: info.id,
      model: "",
      effort: "",
      personaMode: d.personaMode !== "prompt" && cannotTakeSystemPrompt ? "prompt" : d.personaMode,
    });
  };
  return (
    <Labeled
      label={t("web.agent.machine")}
      tip={t("web.agent.machineTip")}
      hint={pinnedLabel() ? t("web.agent.runtimePinned", { runtime: pinnedLabel() ?? "" }) : undefined}
    >
      <If when={runtimes().length > 0} else={<Text class="text-xs text-muted">{t("web.agent.readingMachines")}</Text>}>
        <View class="grid gap-1.5 sm:grid-cols-2">
          <Each of={runtimes()} key={(r) => r.id}>
            {(info) => {
              const available = () => info().installation.status === "available";
              const ok = () => available() && info().settings.enabled;
              const active = () => props.draft.runtime === info().id;
              const locked = () => pinnedRuntime() !== undefined && !active();
              const status = () => {
                const inst = info().installation;
                if (inst.status === "unsupported" && inst.signInCommand) return t("web.runtime.quota.signedOut");
                if (inst.status === "unsupported") return inst.reason || t("web.runtime.unsupported");
                return inst.status === "available"
                  ? info().settings.enabled
                    ? (inst.version ?? t("web.agent.available"))
                    : t("web.agent.disabled")
                  : inst.status === "checking"
                    ? t("web.agent.checking")
                    : t("web.agent.notHere");
              };
              return (
                <View
                  role="button"
                  testID={`runtime-${info().id}`}
                  disabled={locked()}
                  accessibilityState={{ selected: active(), disabled: locked() }}
                  accessibilityLabel={info().preset.label}
                  onPress={() => choose(info())}
                  class={`flex-row items-center gap-2 rounded-md border p-2 focus-visible:outline-2 focus-visible:outline-focus ${
                    active() ? "border-accent bg-selected" : locked() ? "border-line opacity-45" : "border-line hover:border-faint hover:bg-hover"
                  }`}
                >
                  <View style={{ opacity: ok() ? 1 : 0.5 }}>
                    <RuntimeIcon runtime={info().id} size={32} />
                  </View>
                  <View class="min-w-0 flex-1">
                    <Text class="truncate text-sm font-medium text-ink">{info().preset.label}</Text>
                    <Text class={`truncate text-xs ${ok() ? "text-muted" : "text-berry"}`}>{status()}</Text>
                  </View>
                </View>
              );
            }}
          </Each>
        </View>
      </If>
    </Labeled>
  );
}

function ModelAndEffort(props: { draft: Agent; runtime?: RuntimeInfo | undefined; patch: Patch }) {
  const client = useQueryClient();
  const probingId = signal<string | undefined>(undefined);
  const attempted = new Set<string>();
  const models = computed(() => props.runtime?.models ?? []);
  const runtimeAvailable = computed(() => props.runtime?.installation.status === "available");
  const isProbing = computed(() => props.runtime !== undefined && probingId() === props.runtime.id);
  const refreshModels = async (id: string, force = false) => {
    if (!force && attempted.has(id)) return;
    if (untracked(probingId) === id) return;
    attempted.add(id);
    probingId.set(id);
    try {
      const got = await api.runtime.refresh({ id });
      client.setData(runtimesQuery(), (all) => (all ? { value: all.value.map((r) => (r.id === got.id ? got : r)) } : undefined));
    } catch (err) {
      reportIgnored("agentConfig.refreshModels", err);
    } finally {
      if (untracked(probingId) === id) probingId.set(undefined);
    }
  };
  effect(() => {
    const rt = props.runtime;
    if (rt && rt.installation.status === "available" && (rt.models?.length ?? 0) === 0 && !attempted.has(rt.id)) {
      void refreshModels(rt.id);
    }
  });
  const fallback = computed(() => props.runtime?.settings.defaultModel || models().find((m) => m.isDefault)?.id || "");
  const model = computed(() => models().find((m) => m.id === (props.draft.model || fallback())));
  const refusedEffort = computed(() => supportOf(props.runtime).refused.effort);
  const levels = computed(() => model()?.effortLevels ?? []);
  const modelOptions = computed(() =>
    models().map((m) => ({
      value: m.id,
      label: m.effortLevels.length > 0 ? t("web.agent.modelLevels", { name: m.name, n: m.effortLevels.length }) : m.name,
    })),
  );
  const effortOptions = computed(() => [
    { value: "", label: t("web.agent.defaultEffort") },
    ...levels().map((l) => ({ value: l, label: l, disabled: !!refusedEffort() })),
  ]);
  return (
    <>
      <Labeled label={t("web.agent.model")} hint={isProbing() ? t("web.agent.loadingModels") : models().length === 0 ? t("web.agent.noModels") : undefined}>
        <View class="gap-1.5">
          <Select
            label={t("web.agent.model")}
            value={props.draft.model}
            placeholder={fallback() ? t("web.agent.runtimeDefaultModel", { model: fallback() }) : t("web.agent.runtimeDefault")}
            options={modelOptions()}
            onChange={(m) => props.patch({ ...props.draft, model: m, effort: "" })}
          />
          <If when={runtimeAvailable() && models().length === 0 && !isProbing() && props.runtime !== undefined}>
            <View class="self-start">
              <Button size="compact" tone="quiet" testID="agent-models-refresh" onPress={() => props.runtime && void refreshModels(props.runtime.id, true)}>
                {t("web.agent.refreshModels")}
              </Button>
            </View>
          </If>
        </View>
      </Labeled>
      <Labeled
        label={t("web.agent.effort")}
        hint={
          refusedEffort() ??
          (levels().length === 0
            ? model()?.name
              ? t("web.agent.noEffortModel", { model: model()?.name ?? "" })
              : t("web.agent.noEffort")
            : t("web.agent.effortDefault"))
        }
      >
        <Segmented
          label={t("web.agent.effort")}
          value={props.draft.effort}
          options={effortOptions()}
          onChange={(effort) => props.patch({ ...props.draft, effort })}
        />
      </Labeled>
    </>
  );
}

/** What it takes comes with runtime.list: until then, nothing is said rather than a guess. */
function Support(props: { runtime: string; info?: RuntimeInfo | undefined }) {
  const support = computed(() => supportOf(props.info));
  const refusedEntries = computed(() => Object.entries(support().refused));
  return (
    <View class="gap-1.5 rounded-lg bg-side p-3">
      <Text role="header" class="text-sm font-semibold text-ink">
        {t("web.agent.can", { runtime: props.info ? props.info.preset.label : props.runtime })}
      </Text>
      <If when={props.info} else={<Text class="text-sm text-ink">{t("web.agent.readingMachines")}</Text>}>
        <View class="flex-row items-start gap-1.5">
          <View class="mt-1">
            <Icon name={support().steer ? "check" : "cross"} size={12} />
          </View>
          <Text class="text-sm text-ink">{support().steer ? t("web.agent.steer") : t("web.agent.noSteer")}</Text>
        </View>
        <Text class="text-sm text-ink">{support().inProcess ? t("web.agent.inProcess") : t("web.agent.ownProcess")}</Text>
        <Each of={refusedEntries()} key={(entry) => entry[0]}>
          {(entry) => (
            <Text class="text-sm text-muted">
              {t("web.agent.refuses")}
              <Text class="font-mono text-ink">{entry()[0]}</Text>
              {t("web.agent.colon")}
              {entry()[1]}
            </Text>
          )}
        </Each>
      </If>
    </View>
  );
}

const personaModes: { value: PersonaMode; label: string; detail: string; option?: SessionOption }[] = [
  { value: "append", label: t("web.agent.persona.append.label"), detail: t("web.agent.persona.append.detail"), option: "appendSystemPrompt" },
  { value: "replace", label: t("web.agent.persona.replace.label"), detail: t("web.agent.persona.replace.detail"), option: "systemPrompt" },
  { value: "prompt", label: t("web.agent.persona.prompt.label"), detail: t("web.agent.persona.prompt.detail") },
];

function Persona(props: { draft: Agent; support: RuntimeSupport; patch: Patch }) {
  const mode = computed(() => personaModes.find((m) => m.value === props.draft.personaMode));
  const modeOptions = computed(() =>
    personaModes.map((m) => ({
      value: m.value,
      label: m.label,
      disabled: !!m.option && !!props.support.refused[m.option],
      title: m.option ? props.support.refused[m.option] : undefined,
    })),
  );
  return (
    <>
      <Labeled label={t("web.agent.tab.persona")} tip={t("web.agent.personaTip")}>
        <TextArea
          testID="agent-persona"
          accessibilityLabel={t("web.agent.tab.persona")}
          rows={9}
          placeholder={t("web.agent.personaHint")}
          value={props.draft.persona}
          onInput={(persona) => props.patch({ ...props.draft, persona })}
        />
      </Labeled>
      <Labeled label={t("web.agent.personaMode")} hint={mode()?.detail}>
        <Segmented
          label={t("web.agent.personaMode")}
          value={props.draft.personaMode}
          options={modeOptions()}
          onChange={(personaMode) => props.patch({ ...props.draft, personaMode })}
        />
      </Labeled>
    </>
  );
}

function SkillPicker(props: { draft: Agent; runtime?: RuntimeInfo | undefined; patch: Patch }) {
  const all = useSkills();
  const toggle = (id: string) => {
    const d = props.draft;
    props.patch({ ...d, skills: d.skills.includes(id) ? d.skills.filter((s) => s !== id) : [...d.skills, id] });
  };
  return (
    <>
      <Labeled
        label={t("web.agent.library")}
        tip={t("web.agent.libraryTip")}
        aside={
          <A href="/settings/skills" class="group flex-row items-center gap-1 rounded-sm px-1 py-0.5 hover:bg-hover">
            <Text class="text-xs text-muted underline group-hover:text-ink">{t("web.agent.manageLibrary")}</Text>
            <Icon name="next" size={12} tone="muted" />
          </A>
        }
      >
        <View class="gap-1.5">
          <Each of={ready(all, [])} key={(s) => s.id}>
            {(s) => {
              const on = () => props.draft.skills.includes(s().id);
              return (
                <View
                  class={`flex-row items-start gap-2.5 rounded-md border p-2.5 ${
                    on() ? "border-accent bg-selected" : "border-line hover:border-faint hover:bg-hover"
                  }`}
                >
                  <Checkbox testid={`skill-${s().id}`} checked={on()} onChange={() => toggle(s().id)} label={s().name} class="mt-0.5" />
                  <View
                    role="button"
                    accessibilityLabel={s().name}
                    onPress={() => toggle(s().id)}
                    class="min-w-0 flex-1 rounded-xs focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <Text class="text-sm font-medium text-ink">
                      {s().name}
                      <If when={s().builtIn === true}>
                        <Text testID="built-in-mark" class="text-xs font-normal text-muted">
                          {` · ${t("web.runtime.library.builtInTag")}`}
                        </Text>
                      </If>
                    </Text>
                    <Text class="text-xs text-muted">{s().description}</Text>
                  </View>
                </View>
              );
            }}
          </Each>
        </View>
      </Labeled>
      <Labeled label={t("web.agent.ownSkills", { runtime: props.runtime?.preset.label ?? props.draft.runtime })} tip={t("web.agent.ownSkillsTip")}>
        <Inventory entries={props.runtime?.skills ?? null} />
      </Labeled>
    </>
  );
}

const workerToolsets: readonly Toolset[] = ToolsetValues.filter((ts) => ts !== "repo" && ts !== "cron" && ts !== "media");

export const defaultToolsets = (role: Agent["role"]): Toolset[] => (role === "orchestrator" ? [...ToolsetValues] : [...workerToolsets]);

const mcpTarget = (s: MCPServer) => (s.type === "stdio" ? [s.command, ...s.args].join(" ") : s.url);

function Tools(props: { draft: Agent; runtime?: RuntimeInfo | undefined; patch: Patch }) {
  const support = computed(() => supportOf(props.runtime));
  const mcpRefused = computed(() => support().refused.mcpServers);
  const toolsRefused = computed(() => support().refused.disallowedTools);
  const roleToolsets = computed(() => (props.draft.role === "orchestrator" ? [...ToolsetValues] : workerToolsets));
  const toggleToolset = (ts: Toolset) => {
    const current = props.draft.toolsets;
    const next = current.includes(ts) ? current.filter((item) => item !== ts) : [...current, ts];
    props.patch({ ...props.draft, toolsets: next });
  };
  const type = signal<"stdio" | "http">("stdio");
  const name = signal("");
  const target = signal("");
  const canAddMcp = computed(() => !mcpRefused() && Boolean(name().trim()) && Boolean(target().trim()));
  const availableTools = computed(() => {
    if (toolsRefused() || !props.runtime?.tools) return undefined;
    const disallowed = new Set(props.draft.disallowedTools);
    return props.runtime.tools.filter((tool) => !disallowed.has(tool.name));
  });
  const add = () => {
    const n = name().trim();
    const wanted = target().trim();
    if (!n || !wanted) return;
    const [command = "", ...args] = wanted.split(/\s+/u);
    const server: MCPServer = type() === "stdio" ? { type: "stdio", name: n, command, args, env: {} } : { type: "http", name: n, url: wanted, headers: {} };
    props.patch({ ...props.draft, mcpServers: [...props.draft.mcpServers.filter((s) => s.name !== n), server] });
    name.set("");
    target.set("");
  };
  return (
    <>
      <Labeled label={t("web.agent.toolsets")} tip={t("web.agent.toolsetsTip")}>
        <View class="flex-row flex-wrap gap-2">
          <Each of={roleToolsets()} key={(ts) => ts}>
            {(ts) => {
              const on = () => props.draft.toolsets.includes(ts());
              return (
                <View
                  class={`flex-row items-center gap-2 rounded-md border px-2.5 py-1.5 ${
                    on() ? "border-accent bg-selected" : "border-line hover:border-faint hover:bg-hover"
                  }`}
                >
                  <Checkbox testid={`toolset-${ts()}`} checked={on()} onChange={() => toggleToolset(ts())} label={t(`web.agent.toolset.${ts()}`)} />
                  <View role="button" accessibilityLabel={t(`web.agent.toolset.${ts()}`)} onPress={() => toggleToolset(ts())}>
                    <Text class="text-xs font-medium text-ink">{t(`web.agent.toolset.${ts()}`)}</Text>
                  </View>
                </View>
              );
            }}
          </Each>
        </View>
      </Labeled>
      <Labeled
        label={t("web.agent.mcp")}
        hint={mcpRefused() ?? t("web.agent.mcpHint")}
        error={mcpRefused() && props.draft.mcpServers.length > 0 ? mcpRefused() : undefined}
      >
        <View class={`gap-1.5 ${mcpRefused() ? "opacity-50" : ""}`}>
          <Each of={props.draft.mcpServers} key={(s) => s.name}>
            {(s) => (
              <View class="min-w-0 flex-row items-center gap-2 rounded-md bg-side px-3 py-2">
                <View class="shrink-0 rounded-sm bg-selected px-1.5 py-0.5">
                  <Text class="font-mono text-2xs font-medium text-ink">{s().type}</Text>
                </View>
                <Text class="max-w-36 shrink-0 truncate text-sm font-medium text-ink">{s().name}</Text>
                <View class="min-w-0 flex-1" tooltip={<Bubble text={mcpTarget(s())} />}>
                  <Text class="truncate font-mono text-xs text-muted">{mcpTarget(s())}</Text>
                </View>
                <View
                  role="button"
                  disabled={!!mcpRefused()}
                  accessibilityLabel={t("web.agent.removeNamed", { name: s().name })}
                  onPress={() => props.patch({ ...props.draft, mcpServers: props.draft.mcpServers.filter((x) => x.name !== s().name) })}
                  class="group shrink-0 rounded-sm px-1.5 py-0.5 hover:bg-hover"
                >
                  <Text class="text-xs text-muted group-hover:text-berry">{t("web.agent.remove")}</Text>
                </View>
              </View>
            )}
          </Each>
          <View class="flex-row flex-wrap items-center gap-1.5">
            <Segmented
              label={t("web.agent.mcpKind")}
              value={type()}
              options={[
                { value: "stdio", label: "stdio" },
                { value: "http", label: "http" },
              ]}
              onChange={(v) => type.set(v)}
            />
            <TextInput
              accessibilityLabel={t("web.agent.mcpName")}
              disabled={!!mcpRefused()}
              placeholder={t("web.agent.name")}
              wide={false}
              class="h-7 w-28"
              value={name()}
              onInput={(v) => name.set(v)}
            />
            <TextInput
              accessibilityLabel={t("web.agent.mcpTarget")}
              disabled={!!mcpRefused()}
              placeholder={type() === "stdio" ? "npx -y @scope/server" : "https://…/mcp"}
              wide={false}
              class="h-7 min-w-40 flex-1 font-mono"
              value={target()}
              onInput={(v) => target.set(v)}
              onSubmit={add}
            />
            <Button disabled={!canAddMcp()} onPress={add}>
              {t("web.agent.add")}
            </Button>
          </View>
        </View>
      </Labeled>
      <Labeled
        label={t("web.agent.disallowed")}
        hint={toolsRefused() ?? t("web.agent.disallowedHint")}
        error={toolsRefused() && props.draft.disallowedTools.length > 0 ? toolsRefused() : undefined}
      >
        <ChipsInput
          label={t("web.agent.disallowed")}
          placeholder={t("web.agent.disallowedExample")}
          disabled={!!toolsRefused()}
          value={props.draft.disallowedTools}
          onChange={(disallowedTools) => props.patch({ ...props.draft, disallowedTools })}
        />
        <If when={availableTools()}>
          {(tools) => (
            <View class="flex-row flex-wrap gap-1 pt-1.5">
              <Each of={tools()} key={(tool) => tool.name}>
                {(tool) => (
                  <View
                    role="button"
                    onPress={() => props.patch({ ...props.draft, disallowedTools: [...props.draft.disallowedTools, tool().name] })}
                    class="group flex-row items-center gap-1 rounded-sm border border-line bg-page px-1.5 py-0.5 hover:bg-hover"
                  >
                    <Icon name="add" size={11} tone="muted" />
                    <Text class="font-mono text-xs text-muted group-hover:text-ink">{tool().name}</Text>
                  </View>
                )}
              </Each>
            </View>
          )}
        </If>
      </Labeled>
      <Labeled label={t("web.agent.ownMcp", { runtime: props.runtime?.preset.label ?? props.draft.runtime })} tip={t("web.agent.ownMcpTip")}>
        <Inventory entries={props.runtime?.mcpServers ?? null} />
      </Labeled>
    </>
  );
}

function Inventory(props: { entries: InventoryEntry[] | null }) {
  return (
    <If when={props.entries} else={<Text class="text-xs text-muted">{t("web.agent.unreported")}</Text>}>
      {(entries) => (
        <If when={entries().length > 0} else={<Text class="text-xs text-muted">{t("web.agent.none")}</Text>}>
          <View class="gap-1">
            <Each of={entries()} key={(e) => e.name}>
              {(e) => (
                <View class="flex-row items-baseline gap-2">
                  <Text class={`font-mono text-sm ${e().enabled === false ? "text-muted line-through" : "text-ink"}`}>{e().name}</Text>
                  <If
                    when={e().description}
                    else={
                      <View class="min-w-0 flex-1">
                        <Text class="truncate text-xs text-muted">{e().description}</Text>
                      </View>
                    }
                  >
                    {(desc) => (
                      <View class="min-w-0 flex-1" tooltip={<Bubble text={desc()} />}>
                        <Text class="truncate text-xs text-muted">{desc()}</Text>
                      </View>
                    )}
                  </If>
                  <If when={e().source}>
                    {(src) => (
                      <View class="max-w-40 shrink-0" tooltip={<Bubble text={src()} />}>
                        <Text class="truncate font-mono text-xs text-faint">{src()}</Text>
                      </View>
                    )}
                  </If>
                </View>
              )}
            </Each>
          </View>
        </If>
      )}
    </If>
  );
}
