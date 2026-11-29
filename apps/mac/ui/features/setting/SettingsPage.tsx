import { computed, Scroll, signal, Text, View, windowSize, type JSX, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { ConnectorIDValues, FeatureValues } from "@vibevalley/protocol";

import { ButtonLink } from "../../design/Button";
import { SettingsPage as Page, SettingsSearch } from "../../design/domain/settings";
import { SearchField } from "../../design/Field";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { ActiveBar } from "../../design/layout";
import { Segmented } from "../../design/Segmented";
import { Splitter, usePaneWidth } from "../../design/Splitter";
import { Tag, type TagTone } from "../../design/Tag";
import { api } from "../../infra/api";
import { matches } from "../../infra/base/search";
import { useCollabSlice } from "../../infra/frame";
import { defineQuery, ready, retryRead, useQuery } from "../../infra/query";
import { Link as A, Navigate, useRouter } from "../../infra/router";
import { useVdpNode } from "../../infra/vdpProbe";
import { ConnectorsPage } from "../connector";
import { PROVIDER_CATALOG } from "../provider";
import { SkillsPage } from "../runtime";
import { VoiceForm } from "../voice";
import { DataAboutPage } from "./AboutPage";
import { AppearanceGroups } from "./AppearancePage";
import { GeneralGroups } from "./GeneralPage";
import { mcpHostsQuery, McpSettingsPage } from "./McpSettingsPage";
import { ModelProvidersPage } from "./ModelProvidersPage";
import { ModelsPage } from "./ModelsPage";
import { ProfileSettingsContent } from "./ProfileSettingsPage";
import { RemoteAccessPage } from "./RemoteAccessPage";
import { GitHub, SettingsForm } from "./SettingsForm";
import { SettingsReadiness } from "./SettingsReadiness";

type Group = "workspace" | "connect" | "about";
type SectionId = "general" | "models" | "capabilities" | "integrations" | "about";
type ModelsTab = "policy" | "providers" | "voice";
type CapabilitiesTab = "memory" | "skills";
type IntegrationId = "mcp" | "github" | "chat" | "remote";

interface Section {
  readonly id: SectionId;
  readonly group: Group;
  readonly icon: IconName;
  readonly label: string;
}

interface SettingRowEntry {
  readonly id: string;
  readonly label: string;
  readonly hint: string;
  readonly words: string;
  readonly sectionLabel: string;
  readonly href: string;
}

const allSections = (): readonly Section[] => [
  { id: "general", group: "workspace", icon: "settings", label: t("web.setting.nav.generalAppearance") },
  { id: "models", group: "workspace", icon: "bolt", label: t("web.setting.nav.modelsVoice") },
  { id: "capabilities", group: "workspace", icon: "memory", label: t("web.setting.nav.capabilities") },
  { id: "integrations", group: "connect", icon: "plug", label: t("web.setting.nav.integrations") },
  { id: "about", group: "about", icon: "info", label: t("web.setting.nav.dataAbout") },
];

const settingRowCatalog = (): readonly SettingRowEntry[] => {
  const generalLabel = t("web.setting.nav.generalAppearance");
  const modelsLabel = t("web.setting.nav.modelsVoice");
  const capabilitiesLabel = t("web.setting.nav.capabilities");
  const integrationsLabel = t("web.setting.nav.integrations");
  const aboutLabel = t("web.setting.nav.dataAbout");

  return [
    {
      id: "profile-name",
      label: t("web.setting.profile.displayName"),
      hint: t("web.setting.profile.displayNameHint"),
      words: t("web.setting.words.profile"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "profile-tagline",
      label: t("web.setting.profile.tagline"),
      hint: t("web.setting.profile.taglineHint"),
      words: t("web.setting.words.profile"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "profile-avatar",
      label: t("web.setting.profile.avatar"),
      hint: t("web.setting.profile.avatarHint"),
      words: t("web.setting.words.profile"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "language",
      label: t("web.setting.language.label"),
      hint: t("web.setting.general.languageHint"),
      words: t("web.setting.words.general"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "startup",
      label: t("web.setting.general.start"),
      hint: t("web.setting.general.startHint"),
      words: t("web.setting.words.general"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "island",
      label: t("web.setting.general.island"),
      hint: t("web.setting.general.islandHint"),
      words: t("web.setting.words.general"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "theme",
      label: t("web.setting.appearance.theme"),
      hint: t("web.setting.appearance.themeHint"),
      words: t("web.setting.words.appearance"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "motion",
      label: t("web.setting.appearance.motion"),
      hint: t("web.setting.appearance.motionHint"),
      words: t("web.setting.words.appearance"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "scale",
      label: t("web.setting.appearance.scale"),
      hint: t("web.setting.appearance.scaleHint"),
      words: t("web.setting.words.appearance"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "mono-font",
      label: t("web.setting.appearance.monoFontRow"),
      hint: t("web.setting.appearance.monoFontHint"),
      words: t("web.setting.words.appearance"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "terminal-font-size",
      label: t("web.setting.appearance.terminalFontSize"),
      hint: t("web.setting.appearance.terminalFontSizeHint"),
      words: t("web.setting.words.appearance"),
      sectionLabel: generalLabel,
      href: "/settings/general",
    },
    {
      id: "models-policy",
      label: t("web.setting.nav.models"),
      hint: t("web.setting.models.intro"),
      words: t("web.setting.words.models"),
      sectionLabel: modelsLabel,
      href: "/settings/models",
    },
    {
      id: "models-orchestrator",
      label: t("web.provider.use.orchestrator"),
      hint: t("web.provider.orchestratorHint"),
      words: t("web.setting.words.models"),
      sectionLabel: modelsLabel,
      href: "/settings/models",
    },
    {
      id: "models-speech",
      label: t("web.provider.use.speech"),
      hint: t("web.provider.speechNotice"),
      words: t("web.setting.words.models"),
      sectionLabel: modelsLabel,
      href: "/settings/models",
    },
    {
      id: "models-image",
      label: t("web.provider.use.image"),
      hint: t("web.provider.imageNotice"),
      words: t("web.setting.words.models"),
      sectionLabel: modelsLabel,
      href: "/settings/models",
    },
    {
      id: "models-deep-search",
      label: t("web.provider.searchSectionTitle"),
      hint: t("web.provider.searchSectionIntro"),
      words: `${t("web.setting.words.models")} ${t("web.provider.searchSectionTitle")} ${t("web.provider.webSearchToggle")} deep search tavily exa brave bocha searxng web search`,
      sectionLabel: modelsLabel,
      href: "/settings/models",
    },
    ...PROVIDER_CATALOG.map((vendor) => ({
      id: `providers-${vendor.adapter}`,
      label: vendor.name,
      hint: t(`web.provider.vendorHint.${vendor.adapter}`),
      words: `${t("web.setting.words.providers")} ${t("web.setting.words.voice")} ${vendor.adapter} ${vendor.name}`,
      sectionLabel: modelsLabel,
      href: "/settings/models/providers",
    })),
    {
      id: "voice-live",
      label: t("web.voice.moss.nativeCall"),
      hint: t("web.voice.moss.intro"),
      words: t("web.setting.words.voice"),
      sectionLabel: modelsLabel,
      href: "/settings/models/voice",
    },
    {
      id: "memory-sources",
      label: t("web.setting.capabilitiesSection.tabMemory"),
      hint: t("web.setting.memory.intro"),
      words: t("web.setting.words.memory"),
      sectionLabel: capabilitiesLabel,
      href: "/settings/capabilities/memory",
    },
    {
      id: "skills-catalog",
      label: t("web.setting.capabilitiesSection.tabSkills"),
      hint: "",
      words: t("web.setting.words.skills"),
      sectionLabel: capabilitiesLabel,
      href: "/settings/capabilities/skills",
    },
    {
      id: "mcp",
      label: t("web.setting.nav.mcp"),
      hint: t("web.setting.integrations.mcpHint"),
      words: t("web.setting.words.mcp"),
      sectionLabel: integrationsLabel,
      href: "/settings/integrations/mcp",
    },
    {
      id: "github",
      label: "GitHub",
      hint: t("web.setting.integrations.githubHint"),
      words: t("web.setting.words.github"),
      sectionLabel: integrationsLabel,
      href: "/settings/integrations/github",
    },
    {
      id: "chat-connectors",
      label: t("web.setting.nav.chat"),
      hint: t("web.setting.integrations.chatHint"),
      words: t("web.setting.words.chat"),
      sectionLabel: integrationsLabel,
      href: "/settings/integrations/chat",
    },
    {
      id: "remote-access",
      label: t("web.setting.nav.remote"),
      hint: t("web.setting.integrations.remoteHint"),
      words: t("web.setting.words.remote"),
      sectionLabel: integrationsLabel,
      href: "/settings/integrations/remote",
    },
    {
      id: "about-version",
      label: t("web.setting.about.version"),
      hint: t("web.setting.about.versionHint"),
      words: t("web.setting.words.about"),
      sectionLabel: aboutLabel,
      href: "/settings/about",
    },
    {
      id: "about-update",
      label: t("web.setting.about.update"),
      hint: t("web.setting.about.updateHint"),
      words: t("web.setting.words.about"),
      sectionLabel: aboutLabel,
      href: "/settings/about",
    },
    {
      id: "about-cli",
      label: t("web.setting.about.cli"),
      hint: t("web.setting.about.cliHint", { command: "vibevalley" }),
      words: t("web.setting.words.about"),
      sectionLabel: aboutLabel,
      href: "/settings/about",
    },
    {
      id: "data-storage",
      label: t("web.setting.data.backend"),
      hint: t("web.setting.data.backendHint"),
      words: t("web.setting.words.data"),
      sectionLabel: aboutLabel,
      href: "/settings/about",
    },
    {
      id: "data-paths",
      label: t("web.setting.about.home"),
      hint: t("web.setting.about.homeHint"),
      words: t("web.setting.words.data"),
      sectionLabel: aboutLabel,
      href: "/settings/about",
    },
  ];
};

function legacyRedirect(parts: readonly string[]): string | undefined {
  const head = parts[0];
  const restTail = parts.slice(1).join("/");
  const tail = restTail !== "" ? `/${restTail}` : "";
  switch (head) {
    case "profile":
    case "appearance":
      return "/settings/general";
    case "providers":
      return "/settings/models/providers";
    case "voice":
      return "/settings/models/voice";
    case "memory":
      return "/settings/capabilities/memory";
    case "skills":
      return `/settings/capabilities/skills${tail}`;
    case "mcp":
      return "/settings/integrations/mcp";
    case "github":
      return "/settings/integrations/github";
    case "chat":
      return `/settings/integrations/chat${tail}`;
    case "remote":
      return "/settings/integrations/remote";
    case "data":
      return "/settings/about";
    default:
      return undefined;
  }
}

const integrationGithubQuery = defineQuery({
  key: () => ["github"],
  fetch: (_: void, context) => api.github.get(context),
  ...retryRead,
});

const integrationRemoteQuery = defineQuery({
  key: () => ["remote", "status"],
  fetch: (_: void, context) => api.remote.status(context),
  ...retryRead,
});

function ModelsVoiceSection(props: { tab: ModelsTab }) {
  const router = useRouter();
  return (
    <Page title={t("web.setting.nav.modelsVoice")} description={t("web.setting.modelsVoice.intro")}>
      <Segmented<ModelsTab>
        label={t("web.setting.nav.modelsVoice")}
        testid="models-subtab"
        value={props.tab}
        options={[
          { value: "policy", label: t("web.setting.modelsVoice.tabPolicy"), icon: "bolt" },
          { value: "providers", label: t("web.setting.modelsVoice.tabProviders"), icon: "key" },
          { value: "voice", label: t("web.setting.modelsVoice.tabVoice"), icon: "call" },
        ]}
        onChange={(tab) => {
          switch (tab) {
            case "policy":
              router.navigate("/settings/models");
              break;
            case "providers":
              router.navigate("/settings/models/providers");
              break;
            case "voice":
              router.navigate("/settings/models/voice");
              break;
          }
        }}
      />
      <If when={props.tab === "policy"}>
        <ModelsPage embedded />
      </If>
      <If when={props.tab === "providers"}>
        <ModelProvidersPage embedded />
      </If>
      <If when={props.tab === "voice"}>
        <SettingsReadiness features={FeatureValues.filter((f) => f === "live" || f === "vision" || f === "call")} collapseSameReason />
        <VoiceForm part="line" />
      </If>
    </Page>
  );
}

function CapabilitiesJumpButtons() {
  return (
    <View class="flex-row flex-wrap items-center gap-2">
      <ButtonLink href="/runtimes" tone="plain" size="compact" icon="runtimes" testID="capabilities-go-runtimes">
        {t("web.setting.capabilitiesSection.jumpRuntimes")}
      </ButtonLink>
      <ButtonLink href="/agents" tone="plain" size="compact" icon="agents" testID="capabilities-go-agents">
        {t("web.setting.capabilitiesSection.jumpAgents")}
      </ButtonLink>
    </View>
  );
}

function CapabilitiesSubtab(props: { tab: CapabilitiesTab }) {
  const router = useRouter();
  return (
    <Segmented<CapabilitiesTab>
      label={t("web.setting.nav.capabilities")}
      testid="capabilities-subtab"
      value={props.tab}
      options={[
        { value: "memory", label: t("web.setting.capabilitiesSection.tabMemory"), icon: "memory" },
        { value: "skills", label: t("web.setting.capabilitiesSection.tabSkills"), icon: "skill" },
      ]}
      onChange={(tab) => router.navigate(tab === "skills" ? "/settings/capabilities/skills" : "/settings/capabilities/memory")}
    />
  );
}

function IntegrationsOverview(props: { md: boolean }) {
  const mcp = useQuery(() => mcpHostsQuery("stdio"));
  const gh = useQuery(integrationGithubQuery);
  const remote = useQuery(integrationRemoteQuery);
  const collab = useCollabSlice();

  const cards = computed(
    (): readonly {
      readonly id: IntegrationId;
      readonly icon: IconName;
      readonly title: string;
      readonly hint: string;
      readonly tone: TagTone;
      readonly statusLabel: string;
    }[] => {
      const mcpRes = ready(mcp, undefined);
      const mcpInstalled = mcpRes ? mcpRes.hosts.filter((h) => h.status.kind === "installed").length : 0;
      const mcpTotal = mcpRes ? mcpRes.hosts.length : 0;

      const ghRes = ready(gh, undefined);

      const connectors = collab()?.connectors;
      const chatConnected = ConnectorIDValues.filter((id) => connectors?.find((c) => c.id === id)?.state === "connected").length;

      const remoteRes = ready(remote, undefined);
      const remoteDevices = remoteRes ? remoteRes.devices.filter((d) => d.revokedAt === undefined).length : 0;

      return [
        {
          id: "mcp",
          icon: "plug",
          title: t("web.setting.nav.mcp"),
          hint: t("web.setting.integrations.mcpHint"),
          tone: mcpRes && mcpInstalled > 0 ? "ok" : "neutral",
          statusLabel: mcpRes ? t("web.setting.integrations.readyCount", { installed: mcpInstalled, total: mcpTotal }) : "…",
        },
        {
          id: "github",
          icon: "branch",
          title: "GitHub",
          hint: t("web.setting.integrations.githubHint"),
          tone: ghRes && ghRes.authMode !== "none" ? "ok" : "neutral",
          statusLabel: ghRes ? t(`web.setting.github.mode.${ghRes.authMode}`) : "…",
        },
        {
          id: "chat",
          icon: "chat",
          title: t("web.setting.nav.chat"),
          hint: t("web.setting.integrations.chatHint"),
          tone: chatConnected > 0 ? "ok" : "neutral",
          statusLabel:
            chatConnected > 0
              ? t("web.setting.integrations.readyCount", { installed: chatConnected, total: ConnectorIDValues.length })
              : t("web.setting.integrations.chatReady"),
        },
        {
          id: "remote",
          icon: "devices",
          title: t("web.setting.nav.remote"),
          hint: t("web.setting.integrations.remoteHint"),
          tone: remoteRes?.enabled === true ? "ok" : "neutral",
          statusLabel: remoteRes
            ? remoteRes.enabled
              ? t("web.setting.integrations.remoteEnabled", { n: remoteDevices })
              : t("web.setting.integrations.remoteDisabled")
            : "…",
        },
      ];
    },
  );

  return (
    <View testID="integrations-overview" class={props.md ? "grid grid-cols-2 gap-3" : "gap-3"}>
      <Each of={cards()} key={(c) => c.id}>
        {(card) => (
          <View testID={`integration-card-${card().id}`} class="justify-between gap-3 rounded-xl border border-line bg-elevated p-4">
            <View class="gap-2">
              <View class="flex-row items-center justify-between gap-2">
                <View class="min-w-0 flex-1 flex-row items-center gap-2">
                  <View class="size-7 shrink-0 items-center justify-center rounded-md bg-hover">
                    <Icon name={card().icon} size={14} tone="ink" />
                  </View>
                  <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{card().title}</Text>
                </View>
                <Tag tone={card().tone} label={card().statusLabel} />
              </View>
              <Text class="text-xs leading-relaxed text-muted">{card().hint}</Text>
            </View>
            <View class="flex-row items-center justify-end">
              <ButtonLink href={`/settings/integrations/${card().id}`} tone="plain" size="compact" testID={`integration-open-${card().id}`}>
                {t("web.setting.integrations.configure")}
              </ButtonLink>
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}

function IntegrationsSection(props: { active: IntegrationId | undefined; connectorId: string | undefined; md: boolean }) {
  const router = useRouter();
  return (
    <Page title={t("web.setting.nav.integrations")} description={t("web.setting.integrations.intro")}>
      <If when={props.active} else={<IntegrationsOverview md={props.md} />}>
        {(id) => (
          <View class="gap-5">
            <View class="flex-row flex-wrap items-center gap-3">
              <ButtonLink href="/settings/integrations" tone="plain" size="compact" icon="back" testID="integrations-back">
                {t("web.setting.integrations.back")}
              </ButtonLink>
              <Segmented<IntegrationId>
                label={t("web.setting.nav.integrations")}
                testid="integrations-subtab"
                value={id()}
                options={[
                  { value: "mcp", label: t("web.setting.nav.mcp"), icon: "plug" },
                  { value: "github", label: "GitHub", icon: "branch" },
                  { value: "chat", label: t("web.setting.nav.chat"), icon: "chat" },
                  { value: "remote", label: t("web.setting.nav.remote"), icon: "devices" },
                ]}
                onChange={(next) => router.navigate(`/settings/integrations/${next}`)}
              />
            </View>
            <If when={id() === "mcp"}>
              <McpSettingsPage embedded />
            </If>
            <If when={id() === "github"}>
              <GitHub />
            </If>
            <If when={id() === "chat"}>
              <ConnectorsPage id={props.connectorId} basePath="/settings/integrations/chat" />
            </If>
            <If when={id() === "remote"}>
              <RemoteAccessPage embedded />
            </If>
          </View>
        )}
      </If>
    </Page>
  );
}

function SectionBody(props: { id: SectionId; modelsTab: ModelsTab; integrationId: IntegrationId | undefined; connectorId: string | undefined; md: boolean }) {
  return (
    <>
      <If when={props.id === "general"}>
        <Page title={t("web.setting.nav.generalAppearance")} description={t("web.setting.generalAppearance.intro")}>
          <ProfileSettingsContent />
          <GeneralGroups />
          <AppearanceGroups />
        </Page>
      </If>
      <If when={props.id === "models"}>
        <ModelsVoiceSection tab={props.modelsTab} />
      </If>
      <If when={props.id === "capabilities"}>
        <Page title={t("web.setting.nav.capabilities")} description={t("web.setting.capabilitiesSection.intro")} action={<CapabilitiesJumpButtons />}>
          <CapabilitiesSubtab tab="memory" />
          <View testID="settings-memory">
            <SettingsForm part="memory" />
          </View>
        </Page>
      </If>
      <If when={props.id === "integrations"}>
        <IntegrationsSection active={props.integrationId} connectorId={props.connectorId} md={props.md} />
      </If>
      <If when={props.id === "about"}>
        <DataAboutPage />
      </If>
    </>
  );
}

/** `rest` is the path after /settings/. */
export function SettingsPage(props: { rest: string }) {
  useVdpNode({ testId: "settings-nav", role: "navigation" });
  const router = useRouter();
  /** Tailwind's md (48rem): narrower, the list sits over the section. */
  const md = computed(() => windowSize().width >= 768);
  const query = signal("");
  const q = computed(() => query().trim().toLowerCase());
  const parts = computed(() => props.rest.split("/"));
  const redirectTarget = computed(() => legacyRedirect(parts()));
  const sections = allSections();
  const section = computed(() => sections.find((s) => s.id === parts()[0]));
  const modelsTab = computed((): ModelsTab => {
    if (parts()[0] !== "models") return "policy";
    const sub = parts()[1];
    if (sub === "providers" || sub === "voice") return sub;
    return "policy";
  });
  const capabilitiesTab = computed((): CapabilitiesTab => (parts()[0] === "capabilities" && parts()[1] === "skills" ? "skills" : "memory"));
  const skillId = computed(() =>
    parts()[0] === "capabilities" && parts()[1] === "skills" && parts().length > 2 && parts()[2] !== ""
      ? decodeURIComponent(parts().slice(2).join("/"))
      : undefined,
  );
  const integrationId = computed((): IntegrationId | undefined => {
    if (parts()[0] !== "integrations") return undefined;
    const sub = parts()[1];
    if (sub === "mcp" || sub === "github" || sub === "chat" || sub === "remote") return sub;
    return undefined;
  });
  const connectorId = computed(() =>
    parts()[0] === "integrations" && parts()[1] === "chat" && parts().length > 2 && parts()[2] !== ""
      ? decodeURIComponent(parts().slice(2).join("/"))
      : undefined,
  );

  const searchHits = computed(() => {
    const term = q();
    if (term === "") return [];
    return settingRowCatalog().filter((entry) => matches(term, [entry.label, entry.hint, entry.words]));
  });

  const jumpToFirstHit = () => {
    const first = searchHits()[0];
    if (first !== undefined) router.navigate(first.href);
  };

  const workspaceShown = computed(() => sections.filter((s) => s.group === "workspace"));
  const connectShown = computed(() => sections.filter((s) => s.group === "connect"));
  const aboutShown = computed(() => sections.filter((s) => s.group === "about"));
  const navWidth = usePaneWidth("settingsNav", 224, 184, 320);

  return (
    <If when={!redirectTarget()} else={<Navigate href={redirectTarget()!} />}>
      <If when={section()} else={<Navigate href="/settings/general" />}>
        {(current) => (
          <SettingsSearch.Provider value={q}>
            <View class={`h-full min-h-0 flex-1 ${md() ? "flex-row" : ""}`}>
              <View
                testID="settings-nav"
                accessibilityLabel={t("web.setting.nav.label")}
                class={`shrink-0 border-line bg-side ${md() ? "h-full min-h-0 border-r" : "max-h-60 border-b"}`}
                style={md() ? { width: navWidth() } : undefined}
              >
                <View desktop={{ windowDrag: true }} class="h-3 shrink-0" />
                <If when={md()}>
                  <Splitter pane="settingsNav" side="right" width={navWidth()} min={184} max={320} label={t("web.setting.nav.width")} />
                </If>
                <View class="shrink-0 px-2.5 pt-1 pb-2.5">
                  <SearchField
                    testid="settings-search"
                    clearTestid="settings-search-clear"
                    value={query()}
                    onInput={(v) => query.set(v)}
                    onSubmit={jumpToFirstHit}
                    onKeyPress={(key) => {
                      if (key === "enter" || key === "Enter" || key === "return") jumpToFirstHit();
                    }}
                    placeholder={t("web.setting.nav.search")}
                    label={t("web.setting.nav.search")}
                  />
                </View>
                <If
                  when={q() === ""}
                  else={
                    <Scroll class={md() ? "min-h-0 flex-1" : "shrink"} contentClass="gap-1.5 px-2.5 pb-3">
                      <View testID="settings-search-results" class="gap-1">
                        <Text class="px-2.5 pt-1 pb-0.5 text-2xs font-semibold text-faint">{t("web.setting.nav.searchResults")}</Text>
                        <If
                          when={searchHits().length > 0}
                          else={
                            <Text testID="settings-search-empty" class="px-2.5 py-2 text-xs text-muted">
                              {t("web.setting.nav.searchEmpty")}
                            </Text>
                          }
                        >
                          <Each of={searchHits()} key={(entry) => entry.id}>
                            {(entry) => (
                              <View
                                role="link"
                                testID={`settings-search-hit-${entry().id}`}
                                accessibilityLabel={`${entry().label} · ${entry().sectionLabel}`}
                                onPress={() => router.navigate(entry().href)}
                                class="gap-0.5 rounded-md px-2.5 py-1.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                              >
                                <Text class="truncate text-sm font-medium text-ink">{entry().label}</Text>
                                <Text class="truncate text-2xs text-faint">{entry().sectionLabel}</Text>
                              </View>
                            )}
                          </Each>
                        </If>
                      </View>
                    </Scroll>
                  }
                >
                  <Scroll class={md() ? "min-h-0 flex-1" : "shrink"} contentClass="gap-4 px-2.5 pb-3">
                    <NavGroup title={t("web.setting.nav.groupWorkspace")}>
                      <Each of={workspaceShown()} key={(s) => s.id}>
                        {(s) => <SectionLink section={s()} current={s().id === current().id} />}
                      </Each>
                    </NavGroup>
                    <NavGroup title={t("web.setting.nav.groupConnect")}>
                      <Each of={connectShown()} key={(s) => s.id}>
                        {(s) => <SectionLink section={s()} current={s().id === current().id} />}
                      </Each>
                    </NavGroup>
                  </Scroll>
                  <View class="shrink-0 border-t border-line px-2.5 py-2.5">
                    <Text class="px-2.5 pt-0.5 pb-1 text-2xs font-semibold text-faint">{t("web.setting.nav.groupAbout")}</Text>
                    <View class="gap-0.5">
                      <Each of={aboutShown()} key={(s) => s.id}>
                        {(s) => <SectionLink section={s()} current={s().id === current().id} />}
                      </Each>
                    </View>
                  </View>
                </If>
              </View>
              <If
                when={current().id === "capabilities" && capabilitiesTab() === "skills"}
                else={
                  <Scroll
                    testID={`settings-${current().id}`}
                    class="min-h-0 min-w-0 flex-1 bg-page"
                    contentClass={md() ? "px-8 pt-7 pb-10" : "px-5 pt-5 pb-10"}
                  >
                    <Each of={[current()]} key={(s) => s.id}>
                      {(s) => <SectionBody id={s().id} modelsTab={modelsTab()} integrationId={integrationId()} connectorId={connectorId()} md={md()} />}
                    </Each>
                  </Scroll>
                }
              >
                <View testID="settings-capabilities" class={`min-h-0 min-w-0 flex-1 gap-5 bg-page ${md() ? "px-8 pt-7 pb-6" : "px-5 pt-5 pb-6"}`}>
                  <View class="w-full max-w-180 shrink-0 gap-5">
                    <View class="flex-row items-start justify-between gap-4">
                      <View class="min-w-0 flex-1 gap-1">
                        <Text role="header" class="text-xl font-semibold text-ink">
                          {t("web.setting.nav.capabilities")}
                        </Text>
                        <Text class="text-xs leading-relaxed text-muted">{t("web.setting.capabilitiesSection.intro")}</Text>
                      </View>
                      <View class="shrink-0 flex-row items-center gap-2 pt-0.5">
                        <CapabilitiesJumpButtons />
                      </View>
                    </View>
                    <CapabilitiesSubtab tab="skills" />
                  </View>
                  <View testID="settings-skills" class="min-h-0 flex-1">
                    <SkillsPage id={skillId()} />
                  </View>
                </View>
              </If>
            </View>
          </SettingsSearch.Provider>
        )}
      </If>
    </If>
  );
}

function NavGroup(props: { title: string; children: JSX.Element }) {
  return (
    <View class="gap-1">
      <Text class="px-2.5 pt-1 pb-0.5 text-2xs font-semibold text-faint">{props.title}</Text>
      <View class="gap-0.5">{props.children}</View>
    </View>
  );
}

function SectionLink(props: { section: Section; current: boolean }) {
  const router = useRouter();
  let linkRef: ViewRef | undefined;
  useVdpNode({
    testId: `settings-section-${props.section.id}`,
    role: "tab",
    text: () => props.section.label,
    getRef: () => linkRef,
    onPress: () => router.navigate(`/settings/${props.section.id}`),
  });

  return (
    <A
      ref={(el) => {
        linkRef = el;
      }}
      href={`/settings/${props.section.id}`}
      testID={`settings-section-${props.section.id}`}
      accessibilityLabel={props.section.label}
      accessibilityState={{ selected: props.current }}
      class={`relative group h-8 flex-row items-center gap-2.5 rounded-md px-2.5 focus-visible:outline-2 focus-visible:outline-focus ${
        props.current ? "bg-selected" : "bg-transparent hover:bg-hover"
      }`}
    >
      <If when={props.current}>
        <ActiveBar />
      </If>
      <View class="w-4 shrink-0 items-center justify-center">
        <Icon name={props.section.icon} size={14} tone={props.current ? "ink" : "muted"} />
      </View>
      <Text class={`min-w-0 flex-1 truncate text-sm font-medium ${props.current ? "text-ink" : "text-muted group-hover:text-ink"}`}>{props.section.label}</Text>
    </A>
  );
}
