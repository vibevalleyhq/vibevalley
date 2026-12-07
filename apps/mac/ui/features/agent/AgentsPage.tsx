import { Scroll, signal, Text, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";
import { type Agent, DEFAULT_ORCHESTRATOR, type RuntimeInfo, TemplateCategoryValues } from "@vibevalley/protocol";
import { type RoleAvatarId } from "@vibevalley/ui/agent";

import { Button, ButtonLink } from "../../design/Button";
import { AgentCodeBadge, AgentFace, AgentModeBadge, OrchestratorFace } from "../../design/domain/Face";
import { SearchField } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Empty, Toggle } from "../../design/layout";
import { MoreMenu } from "../../design/MoreMenu";
import { Segmented } from "../../design/Segmented";
import { CountPill, Dot } from "../../design/Tag";
import { TextLink } from "../../design/TextLink";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { sortRuntimes, useAgentProblems, useOrchestrators, useWorkAgents } from "../../infra/agents";
import { api } from "../../infra/api";
import { useMinWidth, useWidthBelow } from "../../infra/base/viewport";
import { mutateEndpoint, ready, resourceTag, useAgentTemplates, useQueryClient, useRuntimes, useRuntimesMap } from "../../infra/query";
import { Link as A, useRouter } from "../../infra/router";
import { createMemo } from "../../infra/solid";
import { useVdpNode } from "../../infra/vdpProbe";
import { assignWorkerAvatars, withDefaultWorkerAvatar } from "./AgentLook";
import { AgentPage } from "./AgentPage";
import { orchestratorHref } from "./OrchestratorProfile";
import { agentProblemView, type LocalizedAgentProblem } from "./readiness";
import { useSkills } from "./runtime";
import { type CategoryFilter, categoryLabel, matchesTemplateQuery, TemplateCard, templateCategoryOf } from "./TemplateCard";
import { TemplatesPage } from "./TemplatesPage";

type RoleFilter = "all" | "orchestrator" | "worker";

/** Roster rows that still fit one screen above the template gallery. */
const FEW_PROFILES = 8;

function showsOrchestrators(filter: RoleFilter): boolean {
  switch (filter) {
    case "all":
    case "orchestrator":
      return true;
    case "worker":
      return false;
  }
}

function showsWorkers(filter: RoleFilter): boolean {
  switch (filter) {
    case "all":
    case "worker":
      return true;
    case "orchestrator":
      return false;
  }
}

const EMPTY_ERRORS: readonly LocalizedAgentProblem[] = [];

function profileHaystack(agent: Agent, runtime: RuntimeInfo | undefined): string {
  const modeLabel = agent.mode === "external" ? t("web.agent.mode.external") : t("web.agent.mode.managed");
  return [agent.code, agent.name, agent.duty, agent.runtime, runtime?.preset.label ?? "", agent.model, agent.effort, agent.mode, modeLabel, ...agent.tags]
    .join(" ")
    .toLowerCase();
}

/** `rest` is the path after /agents/. */
export function AgentsRoute(props: { rest: string }) {
  return (
    <If when={props.rest} else={<AgentsPage />}>
      {(id) => (
        <Each of={[id()]} key={(v) => v}>
          {(at) => (
            <If when={at() === "templates"} else={<AgentPage id={decodeURIComponent(at())} />}>
              <TemplatesPage />
            </If>
          )}
        </Each>
      )}
    </If>
  );
}

function AgentsPage() {
  useVdpNode({ testId: "agents-page", role: "region" });
  const router = useRouter();
  const agents = useWorkAgents();
  const orchestrators = useOrchestrators();
  const templates = useAgentTemplates();
  const runtimes = useRuntimes();
  const library = useSkills();
  const problems = useAgentProblems(agents);

  const roleFilter = signal<RoleFilter>("all");
  const category = signal<CategoryFilter>("all");
  const query = signal("");
  const templatesOpen = signal(false);
  const width = signal(0);
  const wide = createMemo(() => width() === 0 || width() >= 720);
  const narrowViewport = useWidthBelow(1060);
  const atLeastSm = useMinWidth(640);
  const atLeastLg = useMinWidth(1024);
  const compactToolbar = createMemo(() => (width() > 0 ? width() < 980 : narrowViewport()));

  const runtimeList = createMemo(() => ready(runtimes, []));
  const sortedRuntimes = createMemo(() => sortRuntimes(runtimeList()));
  const runtimeById = useRuntimesMap();
  const skillMap = createMemo(() => new Map(ready(library, []).map((s) => [s.id, s])));
  const needle = createMemo(() => query().trim().toLowerCase());
  const totalCount = createMemo(() => orchestrators().length + agents().length);

  const orchestratorHaystacks = createMemo(() => {
    const byId = runtimeById();
    return new Map(orchestrators().map((a) => [a.id, profileHaystack(a, byId.get(a.runtime))]));
  });
  const workerHaystacks = createMemo(() => {
    const byId = runtimeById();
    return new Map(agents().map((a) => [a.id, profileHaystack(a, byId.get(a.runtime))]));
  });
  const visibleOrchestrators = createMemo(() => {
    if (!showsOrchestrators(roleFilter())) return [];
    const q = needle();
    if (!q) return orchestrators();
    const hay = orchestratorHaystacks();
    return orchestrators().filter((a) => (hay.get(a.id) ?? "").includes(q));
  });
  const visibleWorkers = createMemo(() => {
    if (!showsWorkers(roleFilter())) return [];
    const q = needle();
    if (!q) return agents();
    const hay = workerHaystacks();
    return agents().filter((a) => (hay.get(a.id) ?? "").includes(q));
  });
  const roleMatchedTemplates = createMemo(() =>
    ready(templates, []).filter(
      (tpl) => (tpl.role === "orchestrator" ? showsOrchestrators(roleFilter()) : showsWorkers(roleFilter())) && matchesTemplateQuery(tpl, needle()),
    ),
  );
  const categoryOptions = createMemo(() => {
    const matched = roleMatchedTemplates();
    const counts = new Map<string, number>();
    for (const tpl of matched) {
      const cat = templateCategoryOf(tpl);
      counts.set(cat, (counts.get(cat) ?? 0) + 1);
    }
    return [
      { value: "all" as const, label: categoryLabel("all"), count: matched.length },
      ...TemplateCategoryValues.map((cat) => ({
        value: cat,
        label: categoryLabel(cat),
        count: counts.get(cat) ?? 0,
      })),
    ];
  });
  const visibleTemplates = createMemo(() =>
    category() === "all" ? roleMatchedTemplates() : roleMatchedTemplates().filter((tpl) => templateCategoryOf(tpl) === category()),
  );

  const hasFilter = createMemo(() => roleFilter() !== "all" || needle().length > 0);
  const noMatches = createMemo(() => hasFilter() && visibleOrchestrators().length === 0 && visibleWorkers().length === 0 && visibleTemplates().length === 0);
  const hasProfileSection = createMemo(
    () => (showsOrchestrators(roleFilter()) && visibleOrchestrators().length > 0) || (showsWorkers(roleFilter()) && visibleWorkers().length > 0),
  );
  const showTemplatesBody = createMemo(() => templatesOpen() || !hasProfileSection() || needle().length > 0);
  // A short roster leaves room under it: preview one row of templates so the first screen also shows what to do next.
  const templateColumns = createMemo(() => (atLeastLg() ? 3 : atLeastSm() ? 2 : 1));
  const templatePreview = createMemo(() =>
    !showTemplatesBody() && visibleOrchestrators().length + visibleWorkers().length <= FEW_PROFILES ? visibleTemplates().slice(0, templateColumns()) : [],
  );
  const roleOptions = createMemo(() => [
    { value: "all" as const, label: t("web.agent.list.all"), count: totalCount() },
    { value: "orchestrator" as const, label: t("web.agent.list.orchestrators"), count: orchestrators().length },
    { value: "worker" as const, label: t("web.agent.list.helpers"), count: agents().length },
  ]);
  const workerErrorsById = createMemo(() => {
    const map = new Map<string, LocalizedAgentProblem[]>();
    const all = problems();
    for (const [id, list] of Object.entries(all)) {
      const errs = list.filter((item) => item.level === "error").map(agentProblemView);
      if (errs.length > 0) map.set(id, errs);
    }
    return map;
  });
  const defaultWorkerAvatars = createMemo(() => assignWorkerAvatars(agents()));

  const clearFilters = () => {
    roleFilter.set("all");
    category.set("all");
    query.set("");
  };

  return (
    <View testID="agents-page" onLayout={(e) => width.set(e.bounds.size.width)} class="h-full min-h-0 flex-1 bg-page">
      <View
        testID="agents-toolbar"
        desktop={{ windowDrag: true }}
        class="h-11 shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-page px-4"
      >
        <View class="min-w-0 shrink flex-row items-center gap-2">
          <Text role="header" class="shrink-0 text-sm font-semibold text-ink">
            {t("web.base.place.team.label")}
          </Text>
          <View class="h-4 w-px shrink-0 bg-line" />
          <Segmented
            testid="agents-role-filter"
            label={t("web.agent.list.filterLabel")}
            value={roleFilter()}
            onChange={(v) => roleFilter.set(v)}
            options={roleOptions()}
          />
        </View>
        <View class="min-w-0 flex-1 flex-row items-center justify-end gap-2">
          <SearchField
            testid="agents-search"
            clearTestid="agents-search-clear"
            clearLabel={t("web.agent.list.clearFilter")}
            value={query()}
            onInput={(v) => query.set(v)}
            placeholder={t("web.agent.list.searchHint")}
            label={t("web.agent.list.search")}
            class={compactToolbar() ? "w-36 min-w-20 shrink" : "w-52 shrink"}
          />
          <If
            when={!compactToolbar()}
            else={
              <MoreMenu
                testid="agents-more"
                label={t("web.agent.templates.open")}
                items={[
                  {
                    key: "templates",
                    label: t("web.agent.templates.open"),
                    icon: "folder",
                    onSelect: () => router.navigate("/agents/templates"),
                  },
                  {
                    key: "new-orchestrator",
                    label: t("web.agent.list.makeOrchestrator"),
                    icon: "add",
                    onSelect: () => router.navigate("/agents/new?role=orchestrator"),
                  },
                ]}
              />
            }
          >
            <ButtonLink
              href="/agents/templates"
              tone="quiet"
              testID="open-templates"
              icon="folder"
              tooltip={<Bubble text={t("web.agent.templates.openLine")} />}
            >
              {t("web.agent.templates.open")}
            </ButtonLink>
            <ButtonLink href="/agents/new?role=orchestrator" tone="quiet" testID="new-orchestrator" icon="add">
              {t("web.agent.list.makeOrchestrator")}
            </ButtonLink>
          </If>
          <ButtonLink href="/agents/new" tone="primary" testID="new-agent" icon="add" class="shrink-0">
            {t("web.agent.list.make")}
          </ButtonLink>
        </View>
      </View>

      <Scroll class="min-h-0 flex-1" contentClass="px-6 py-6 pb-10">
        <View class="mx-auto w-full max-w-230 gap-6">
          <If
            when={!noMatches()}
            else={
              <Empty
                variant="filtered"
                compact
                testid="agents-empty-search"
                icon="search"
                action={
                  <Button testID="agents-clear-filter" size="compact" onPress={clearFilters}>
                    {t("web.agent.list.clearFilter")}
                  </Button>
                }
              >
                {t("web.agent.list.emptySearch")}
              </Empty>
            }
          >
            <If when={showsOrchestrators(roleFilter()) && visibleOrchestrators().length > 0}>
              <GroupSection title={t("web.agent.list.orchestrators")} count={visibleOrchestrators().length} testid="agents-group-orchestrators">
                <View class="overflow-hidden rounded-xl border border-line bg-elevated">
                  <Each of={visibleOrchestrators()} key={(a) => a.id}>
                    {(a, i) => <OrchestratorRow agent={a()} first={i() === 0} wide={wide()} />}
                  </Each>
                </View>
              </GroupSection>
            </If>

            <If when={showsWorkers(roleFilter()) && visibleWorkers().length > 0}>
              {(() => {
                const isWorkerReady = (a: Agent) =>
                  a.mode === "external" ||
                  runtimeById().get(a.runtime)?.installation.status === "available" ||
                  (workerErrorsById().get(a.id)?.length ?? 0) === 0;
                const readyWorkers = () => visibleWorkers().filter(isWorkerReady);
                const unavailableWorkers = () => visibleWorkers().filter((a) => !isWorkerReady(a));
                const showUnavailable = signal(false);
                return (
                  <View class="gap-5">
                    <If when={readyWorkers().length > 0}>
                      <GroupSection title={t("web.agent.list.helpers")} count={readyWorkers().length} testid="agents-group-workers">
                        <View class="overflow-hidden rounded-xl border border-line bg-elevated">
                          <Each of={readyWorkers()} key={(a) => a.id}>
                            {(a, i) => (
                              <WorkerRow
                                agent={a()}
                                defaultAvatar={defaultWorkerAvatars().get(a().id)}
                                runtime={runtimeById().get(a().runtime)}
                                errors={workerErrorsById().get(a().id) ?? EMPTY_ERRORS}
                                first={i() === 0}
                                wide={wide()}
                              />
                            )}
                          </Each>
                        </View>
                      </GroupSection>
                    </If>
                    <If when={unavailableWorkers().length > 0}>
                      <GroupSection
                        title={t("web.agent.list.unavailableHelpers")}
                        count={unavailableWorkers().length}
                        testid="agents-group-unavailable"
                        action={
                          readyWorkers().length > 0 ? (
                            <Button
                              size="compact"
                              tone="quiet"
                              testID="agents-unavailable-toggle"
                              icon={showUnavailable() ? "collapse" : "expand"}
                              onPress={() => showUnavailable.set(!showUnavailable())}
                            >
                              {showUnavailable() ? t("web.agent.templates.hideGallery") : t("web.agent.templates.showGallery")}
                            </Button>
                          ) : undefined
                        }
                      >
                        <If when={readyWorkers().length === 0 || showUnavailable() || needle().length > 0}>
                          <View class="overflow-hidden rounded-xl border border-line bg-elevated">
                            <Each of={unavailableWorkers()} key={(a) => a.id}>
                              {(a, i) => (
                                <WorkerRow
                                  agent={a()}
                                  defaultAvatar={defaultWorkerAvatars().get(a().id)}
                                  runtime={runtimeById().get(a().runtime)}
                                  errors={workerErrorsById().get(a().id) ?? EMPTY_ERRORS}
                                  first={i() === 0}
                                  wide={wide()}
                                />
                              )}
                            </Each>
                          </View>
                        </If>
                      </GroupSection>
                    </If>
                  </View>
                );
              })()}
            </If>

            <If when={ready(templates, []).length > 0}>
              <View testID="agents-templates-gallery" class={hasProfileSection() ? "mt-2 gap-4 border-t border-line pt-7" : "gap-4"}>
                <View class="flex-row flex-wrap items-start justify-between gap-3 px-0.5">
                  <View class="min-w-0 flex-1 gap-1">
                    <View class="flex-row items-center gap-2">
                      <Text role="header" class="text-sm font-semibold text-ink">
                        {t("web.agent.templates.galleryTitle")}
                      </Text>
                      <CountPill count={visibleTemplates().length} />
                    </View>
                    <Text class="text-xs leading-relaxed text-muted">{t("web.agent.templates.galleryIntro")}</Text>
                  </View>
                  <If when={hasProfileSection() && needle().length === 0}>
                    <Button
                      tone="quiet"
                      size="compact"
                      testID="agents-templates-toggle"
                      icon={templatesOpen() ? "collapse" : "expand"}
                      onPress={() => templatesOpen.set(!templatesOpen())}
                    >
                      {templatesOpen() ? t("web.agent.templates.hideGallery") : t("web.agent.templates.showGallery")}
                    </Button>
                  </If>
                </View>
                <If when={templatePreview().length > 0}>
                  <View testID="agents-templates-preview" class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    <Each of={templatePreview()} key={(tpl) => tpl.id}>
                      {(tpl) => <TemplateCard template={tpl()} runtimes={runtimeList()} sortedRuntimes={sortedRuntimes()} skillMap={skillMap()} />}
                    </Each>
                  </View>
                </If>
                <If when={showTemplatesBody()}>
                  <Segmented
                    testid="templates-category-filter"
                    label={t("web.agent.templates.galleryTitle")}
                    value={category()}
                    onChange={(v) => category.set(v)}
                    options={categoryOptions()}
                  />
                  <View class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    <Each of={visibleTemplates()} key={(tpl) => tpl.id}>
                      {(tpl) => <TemplateCard template={tpl()} runtimes={runtimeList()} sortedRuntimes={sortedRuntimes()} skillMap={skillMap()} />}
                    </Each>
                  </View>
                </If>
              </View>
            </If>
          </If>
        </View>
      </Scroll>
    </View>
  );
}

function GroupSection(props: { title: string; count: number; testid: string; action?: JSX.Element | undefined; children: JSX.Element }) {
  return (
    <View testID={props.testid} class="gap-2">
      <View class="flex-row items-center justify-between gap-2 px-0.5">
        <View class="flex-row items-center gap-2">
          <Text role="header" class="text-xs font-semibold text-muted">
            {props.title}
          </Text>
          <If when={props.count > 0}>
            <CountPill count={props.count} />
          </If>
        </View>
        {props.action}
      </View>
      {props.children}
    </View>
  );
}

function RowShell(props: {
  agent: Agent;
  to: string;
  first: boolean;
  wide: boolean;
  muted?: boolean;
  readiness?: JSX.Element;
  runtimePill: JSX.Element;
  action?: JSX.Element;
  children: JSX.Element;
}) {
  return (
    <View
      class={`min-h-14 flex-row items-center gap-4 px-4 py-3 hover:bg-hover ${props.first ? "" : "border-t border-line"} ${
        props.muted === true ? "opacity-65" : ""
      }`}
    >
      <A href={props.to} testID={`agent-card-${props.agent.id}`} accessibilityLabel={props.agent.name} class="min-w-0 flex-1 flex-row items-center gap-3">
        {props.children}
      </A>
      <If when={props.readiness}>
        <View class="shrink-0 flex-row items-center gap-2">{props.readiness}</View>
      </If>
      <If when={props.wide}>
        <View class="w-36 shrink-0 flex-row items-center">{props.runtimePill}</View>
      </If>
      <View class="shrink-0 flex-row items-center justify-end gap-2">
        {props.action}
        <A
          href={props.to}
          accessibilityLabel={props.agent.name}
          class="flex size-6 shrink-0 items-center justify-center rounded-sm hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
        >
          <Icon name="next" size={14} tone="faint" />
        </A>
      </View>
    </View>
  );
}

function OrchestratorRow(props: { agent: Agent; first: boolean; wide: boolean }) {
  const router = useRouter();
  const talking = createAct((msg) => toast(msg, "bad"));
  const isDefault = () => props.agent.id === DEFAULT_ORCHESTRATOR;
  const summary = () => props.agent.model || t("web.agent.list.orchestratorSummary");
  const openDirect = () => {
    const agent = props.agent.id;
    void talking.run(async () => router.navigate(`/chat/${await api.channel.direct.create({ agent })}`));
  };
  return (
    <RowShell
      agent={props.agent}
      to={orchestratorHref(props.agent.id)}
      first={props.first}
      wide={props.wide}
      action={
        <>
          <IconButton
            icon="chat"
            size={14}
            label={t("web.agent.talk")}
            testid={`orchestrator-talk-${props.agent.id}`}
            disabled={talking.busy()}
            onClick={openDirect}
          />
          <View
            testID="orchestrator-always-on"
            accessible
            accessibilityLabel={t("web.agent.list.alwaysOn")}
            tooltip={<Bubble text={t("web.agent.list.alwaysOn")} />}
            class="w-6 shrink-0 items-center justify-center"
          >
            <Icon name="lock" size={13} tone="faint" />
          </View>
        </>
      }
      runtimePill={
        <View tooltip={<Bubble text={summary()} />} class="h-6 max-w-full flex-row items-center gap-1.5 rounded-md border border-line bg-side px-2">
          <Dot tone="leaf" size={6} ring={false} />
          <Text class="min-w-0 truncate text-xs font-medium text-muted">{summary()}</Text>
        </View>
      }
    >
      <View class="size-8 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-line bg-side">
        <OrchestratorFace size={30} agent={props.agent.id} />
      </View>
      <View class="min-w-0 flex-1 gap-0.5">
        <View class="flex-row items-center gap-1.5">
          <AgentCodeBadge code={props.agent.code} compact />
          <Text class="min-w-0 shrink truncate text-sm font-medium text-ink">{props.agent.name}</Text>
          <AgentModeBadge mode={props.agent.mode} compact />
          <If when={isDefault()}>
            <View class="shrink-0 rounded-full bg-hover px-2 py-px">
              <Text class="text-2xs font-medium text-muted">{t("web.agent.list.defaultBadge")}</Text>
            </View>
          </If>
        </View>
        <Text class="truncate text-xs leading-snug text-muted">{props.agent.duty || t("web.agent.list.orchestratorLine")}</Text>
      </View>
    </RowShell>
  );
}

function WorkerRow(props: {
  agent: Agent;
  defaultAvatar?: RoleAvatarId | undefined;
  runtime?: RuntimeInfo | undefined;
  errors: readonly LocalizedAgentProblem[];
  first: boolean;
  wide: boolean;
}) {
  const client = useQueryClient();
  const available = () => props.runtime?.installation.status === "available";
  const act = createAct();
  // The API saves a whole profile, and the cached one may be older than an edit made since (in another window).
  const toggle = () => {
    const { id, enabled } = props.agent;
    return act.run(async () => {
      const latest = (await api.agent.list()).find((a) => a.id === id);
      if (latest) {
        await mutateEndpoint(client, "agent.update", { ...latest, enabled: !enabled });
      } else {
        await client.invalidateTags([resourceTag.agents()]);
      }
    });
  };
  const runtimeLabel = createMemo(() => props.runtime?.preset.label ?? (props.agent.mode === "external" ? t("web.agent.mode.external") : props.agent.runtime));
  const runtimeSpec = createMemo(() => [runtimeLabel(), props.agent.model, props.agent.effort].filter(Boolean).join(" · "));
  const toggleAction = () => (props.agent.enabled ? t("web.agent.list.disable") : t("web.agent.list.enable"));
  const toggleLabel = () => t("web.agent.list.toggle", { act: toggleAction(), name: props.agent.name });
  const isExternal = () => props.agent.mode === "external";
  const displayErrors = () => (isExternal() ? [] : props.errors);
  const fixHref = createMemo(() => displayErrors().find((e) => e.fixHref !== undefined)?.fixHref);
  const displayLook = createMemo(() => withDefaultWorkerAvatar(props.agent, props.defaultAvatar));
  return (
    <RowShell
      agent={props.agent}
      to={`/agents/${encodeURIComponent(props.agent.id)}`}
      first={props.first}
      wide={props.wide}
      muted={!props.agent.enabled}
      readiness={
        <If when={displayErrors().length > 0}>
          <>
            <View
              tooltip={
                <Bubble
                  text={displayErrors()
                    .map((e) => e.text)
                    .join("\n")}
                />
              }
              class="max-w-56 shrink rounded-full bg-bad-soft px-2 py-0.5"
            >
              <Text testID="agent-card-error" class="truncate text-2xs font-medium text-berry">
                {t("web.agent.cannot") + (displayErrors()[0]?.text ?? "")}
              </Text>
            </View>
            <If when={fixHref()}>
              {(href) => (
                <TextLink href={href()} testid={`agent-card-fix-${props.agent.id}`} danger>
                  {t("web.setting.readiness.fix")}
                </TextLink>
              )}
            </If>
          </>
        </If>
      }
      runtimePill={
        // External agents bring their own engine; the mode badge beside the name already says so.
        <If when={!isExternal()}>
          <View tooltip={<Bubble text={runtimeSpec()} />} class="h-6 max-w-full flex-row items-center gap-1.5 rounded-md border border-line bg-side px-2">
            <Dot tone={available() ? "leaf" : "berry"} size={6} ring={false} />
            <Text class="min-w-0 truncate text-xs font-medium text-muted">{runtimeLabel()}</Text>
          </View>
        </If>
      }
      action={
        <View tooltip={<Bubble text={toggleLabel()} />}>
          <Toggle
            bare
            checked={props.agent.enabled}
            disabled={act.busy()}
            ariaLabel={toggleLabel()}
            testid={`toggle-${props.agent.enabled ? "on" : "off"}`}
            onChange={() => void toggle()}
          />
        </View>
      }
    >
      <View class="size-8 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-line bg-side">
        <AgentFace agentId={props.agent.id} name={props.agent.name} runtime={props.agent.runtime} look={displayLook()} size={30} muted={!props.agent.enabled} />
      </View>
      <View class="min-w-0 flex-1 gap-0.5">
        <View class="flex-row items-center gap-1.5">
          <AgentCodeBadge code={props.agent.code} compact />
          <Text class="min-w-0 shrink truncate text-sm font-medium text-ink">{props.agent.name}</Text>
          <AgentModeBadge mode={props.agent.mode} compact />
          <If when={!props.agent.enabled}>
            <View class="shrink-0 rounded-full bg-hover px-2 py-px">
              <Text class="text-2xs font-medium text-faint">{t("web.agent.list.disabledBadge")}</Text>
            </View>
          </If>
        </View>
        <Text class="truncate text-xs leading-snug text-muted">{props.agent.duty || runtimeSpec()}</Text>
      </View>
    </RowShell>
  );
}
