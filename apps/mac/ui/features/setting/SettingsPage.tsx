import { computed, effect, keymap, Scroll, signal, Text, untracked, View, type JSX, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { FeatureValues } from "@vibevalley/protocol";

import { ConfirmDialog } from "../../design/ConfirmButton";
import { matchParts, SettingsPage as Page, SettingsSearch, SettingsTarget } from "../../design/domain/settings";
import { SearchField } from "../../design/Field";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { hasDirtySaveBar } from "../../design/KeyField";
import { ActiveBar, PageHeader } from "../../design/layout";
import { openShortcutSheet } from "../../design/ShortcutSheet";
import { Splitter, usePaneWidth } from "../../design/Splitter";
import { matches } from "../../infra/base/search";
import { useMinWidth } from "../../infra/base/viewport";
import { Navigate, useRouter } from "../../infra/router";
import { useVdpNode } from "../../infra/vdpProbe";
import { SkillsPage } from "../agent";
import { ConnectorsPage } from "../connector";
import { PROVIDER_CATALOG } from "../provider";
import { VoiceForm } from "../voice";
import { DataAboutPage } from "./AboutPage";
import { AppearanceGroups } from "./AppearancePage";
import { GeneralGroups } from "./GeneralPage";
import { McpSettingsPage } from "./McpSettingsPage";
import { ModelProvidersPage } from "./ModelProvidersPage";
import { ModelsPage } from "./ModelsPage";
import { ProfileSettingsContent } from "./ProfileSettingsPage";
import { RemoteAccessPage } from "./RemoteAccessPage";
import { GitHub, SettingsForm } from "./SettingsForm";
import { SettingsReadiness } from "./SettingsReadiness";

type Group = "personal" | "general" | "models" | "agent" | "connect" | "system";
type SectionId = "profile" | "general" | "appearance" | "providers" | "models" | "voice" | "memory" | "skills" | "mcp" | "github" | "chat" | "remote" | "about";

interface Section {
  readonly id: SectionId;
  readonly group: Group;
  readonly icon: IconName;
  readonly label: string;
}

interface SettingRowEntry {
  readonly id: string;
  readonly section: SectionId;
  readonly label: string;
  readonly hint: string;
  readonly words: string;
  readonly sectionLabel: string;
  readonly href: string;
}

/** Two levels only: a group in the nav (not clickable) and one page per entry; pages hold no tabs or drill-down cards. */
const allSections = (): readonly Section[] => [
  { id: "profile", group: "personal", icon: "agents", label: t("web.setting.nav.profile") },
  { id: "general", group: "general", icon: "settings", label: t("web.setting.nav.general") },
  { id: "appearance", group: "general", icon: "appearance", label: t("web.setting.nav.appearance") },
  { id: "providers", group: "models", icon: "key", label: t("web.setting.nav.providers") },
  { id: "models", group: "models", icon: "bolt", label: t("web.setting.nav.models") },
  { id: "voice", group: "models", icon: "call", label: t("web.setting.nav.voice") },
  { id: "memory", group: "agent", icon: "memory", label: t("web.setting.nav.memory") },
  { id: "skills", group: "agent", icon: "skill", label: t("web.setting.nav.skills") },
  { id: "mcp", group: "connect", icon: "plug", label: t("web.setting.nav.mcp") },
  { id: "github", group: "connect", icon: "branch", label: "GitHub" },
  { id: "chat", group: "connect", icon: "chat", label: t("web.setting.nav.chat") },
  { id: "remote", group: "connect", icon: "devices", label: t("web.setting.nav.remote") },
  { id: "about", group: "system", icon: "info", label: t("web.setting.nav.dataAbout") },
];

const GROUPS: readonly { readonly id: Group; readonly title: () => string }[] = [
  { id: "personal", title: () => t("web.setting.nav.groupPersonal") },
  { id: "general", title: () => t("web.setting.nav.groupGeneral") },
  { id: "models", title: () => t("web.setting.nav.groupModels") },
  { id: "agent", title: () => t("web.setting.nav.groupAgent") },
  { id: "connect", title: () => t("web.setting.nav.groupConnect") },
  { id: "system", title: () => t("web.setting.nav.groupSystem") },
];

// The catalog below carries these ids too: move a row's page in both places.
function sectionOfRow(rowId: string): SectionId {
  if (rowId.startsWith("profile-")) return "profile";
  if (rowId === "language" || rowId === "startup" || rowId === "island") return "general";
  if (rowId === "theme" || rowId === "motion" || rowId === "scale" || rowId === "mono-font" || rowId === "terminal-font-size") return "appearance";
  if (rowId.startsWith("providers-")) return "providers";
  if (rowId.startsWith("models-")) return "models";
  if (rowId === "voice-live") return "voice";
  if (rowId === "memory-sources") return "memory";
  if (rowId === "skills-catalog") return "skills";
  if (rowId === "mcp" || rowId === "github" || rowId === "remote") return rowId;
  if (rowId === "chat-connectors") return "chat";
  if (rowId === "remote-access") return "remote";
  return "about";
}

const searchCatalog = (): readonly SettingRowEntry[] => {
  const sections = allSections();
  return settingRowCatalog().map((row) => {
    const id = sectionOfRow(row.id);
    return { ...row, section: id, href: `/settings/${id}`, sectionLabel: sections.find((x) => x.id === id)?.label ?? row.sectionLabel };
  });
};

const settingRowCatalog = (): readonly Omit<SettingRowEntry, "section">[] => {
  const generalLabel = t("web.setting.nav.generalAppearance");
  const modelsLabel = t("web.setting.nav.groupModels");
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
    // The field, not fourteen vendor names: "key" lands on the API key input and flashes it.
    {
      id: "providers-api-key",
      label: t("web.provider.apiKey"),
      hint: t("web.setting.pages.providers"),
      words: t("web.setting.words.providerKey"),
      sectionLabel: modelsLabel,
      href: "/settings/providers",
    },
    ...PROVIDER_CATALOG.map((vendor) => ({
      id: `providers-${vendor.adapter}`,
      label: vendor.name,
      hint: t(`web.provider.vendorHint.${vendor.adapter}`),
      words: `${t("web.setting.nav.providers")} ${vendor.adapter} ${vendor.name}`,
      sectionLabel: modelsLabel,
      href: "/settings/providers",
    })),
    {
      id: "voice-live",
      label: t("web.voice.moss.nativeCall"),
      hint: t("web.voice.moss.intro"),
      words: t("web.setting.words.voice"),
      sectionLabel: modelsLabel,
      href: "/settings/voice",
    },
    {
      id: "memory-sources",
      label: t("web.setting.capabilitiesSection.tabMemory"),
      hint: t("web.setting.memory.intro"),
      words: t("web.setting.words.memory"),
      sectionLabel: capabilitiesLabel,
      href: "/settings/memory",
    },
    {
      id: "skills-catalog",
      label: t("web.setting.capabilitiesSection.tabSkills"),
      hint: "",
      words: t("web.setting.words.skills"),
      sectionLabel: capabilitiesLabel,
      href: "/settings/skills",
    },
    {
      id: "mcp",
      label: t("web.setting.nav.mcp"),
      hint: t("web.setting.integrations.mcpHint"),
      words: t("web.setting.words.mcp"),
      sectionLabel: integrationsLabel,
      href: "/settings/mcp",
    },
    {
      id: "github",
      label: "GitHub",
      hint: t("web.setting.integrations.githubHint"),
      words: t("web.setting.words.github"),
      sectionLabel: integrationsLabel,
      href: "/settings/github",
    },
    {
      id: "chat-connectors",
      label: t("web.setting.nav.chat"),
      hint: t("web.setting.integrations.chatHint"),
      words: t("web.setting.words.chat"),
      sectionLabel: integrationsLabel,
      href: "/settings/chat",
    },
    {
      id: "remote-access",
      label: t("web.setting.nav.remote"),
      hint: t("web.setting.integrations.remoteHint"),
      words: t("web.setting.words.remote"),
      sectionLabel: integrationsLabel,
      href: "/settings/remote",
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

function SectionBody(props: { id: SectionId; connectorId: string | undefined }) {
  return (
    <>
      <If when={props.id === "profile"}>
        <Page title={t("web.setting.nav.profile")} description={t("web.setting.pages.profile")}>
          <ProfileSettingsContent />
        </Page>
      </If>
      <If when={props.id === "general"}>
        <Page title={t("web.setting.nav.general")} description={t("web.setting.pages.general")}>
          <GeneralGroups />
        </Page>
      </If>
      <If when={props.id === "appearance"}>
        <Page title={t("web.setting.nav.appearance")} description={t("web.setting.pages.appearance")}>
          <AppearanceGroups />
        </Page>
      </If>
      <If when={props.id === "providers"}>
        <Page title={t("web.setting.nav.providers")} description={t("web.setting.pages.providers")}>
          <ModelProvidersPage embedded />
        </Page>
      </If>
      <If when={props.id === "models"}>
        <Page title={t("web.setting.nav.models")} description={t("web.setting.pages.models")}>
          <ModelsPage embedded />
        </Page>
      </If>
      <If when={props.id === "voice"}>
        <Page title={t("web.setting.nav.voice")} description={t("web.setting.pages.voice")}>
          <SettingsReadiness features={FeatureValues.filter((f) => f === "live" || f === "vision" || f === "call")} collapseSameReason />
          <VoiceForm part="line" />
        </Page>
      </If>
      <If when={props.id === "memory"}>
        <Page title={t("web.setting.nav.memory")} description={t("web.setting.pages.memory")}>
          <SettingsForm part="memory" />
        </Page>
      </If>
      <If when={props.id === "mcp"}>
        <Page title={t("web.setting.nav.mcp")} description={t("web.setting.integrations.mcpHint")}>
          <McpSettingsPage embedded />
        </Page>
      </If>
      <If when={props.id === "github"}>
        <Page title="GitHub" description={t("web.setting.integrations.githubHint")}>
          <GitHub />
        </Page>
      </If>
      <If when={props.id === "chat"}>
        <Page title={t("web.setting.nav.chat")} description={t("web.setting.integrations.chatHint")}>
          <ConnectorsPage id={props.connectorId} basePath="/settings/chat" />
        </Page>
      </If>
      <If when={props.id === "remote"}>
        <Page title={t("web.setting.nav.remote")} description={t("web.setting.integrations.remoteHint")}>
          <RemoteAccessPage embedded />
        </Page>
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
  const md = useMinWidth(768);
  const query = signal("");
  const q = computed(() => query().trim().toLowerCase());
  const parts = computed(() => props.rest.split("/"));
  const sections = allSections();
  const section = computed(() => sections.find((s) => s.id === parts()[0]));
  const skillId = computed(() =>
    parts()[0] === "skills" && parts().length > 1 && parts()[1] !== "" ? decodeURIComponent(parts().slice(1).join("/")) : undefined,
  );
  const connectorId = computed(() =>
    parts()[0] === "chat" && parts().length > 1 && parts()[1] !== "" ? decodeURIComponent(parts().slice(1).join("/")) : undefined,
  );

  const searchHits = computed(() => {
    const term = q();
    if (term === "") return [];
    return searchCatalog().filter((entry) => matches(term, [entry.label, entry.hint, entry.words]));
  });
  const searchNav = computed(() => {
    const hits = searchHits();
    const term = q();
    return GROUPS.map((g) => ({
      id: g.id,
      title: g.title(),
      sections: sections
        .filter((x) => x.group === g.id)
        .map((x) => ({ section: x, hits: hits.filter((h) => h.section === x.id) }))
        .filter((x) => x.hits.length > 0 || matches(term, [x.section.label])),
    })).filter((g) => g.sections.length > 0);
  });
  /** The hits in the order the nav shows them, for ↑↓. */
  const orderedHits = computed(() => searchNav().flatMap((g) => g.sections.flatMap((x) => x.hits)));
  const activeHit = signal(0);
  const target = signal("");
  const pendingHref = signal<{ readonly href: string; readonly label?: string } | undefined>(undefined);

  const navigateSettings = (href: string, label?: string) => {
    const nextSection = href.replace(/^\/settings\//u, "").split("/")[0];
    if (nextSection !== section()?.id && hasDirtySaveBar()) {
      pendingHref.set({ href, ...(label !== undefined ? { label } : {}) });
      return;
    }
    if (label !== undefined) {
      target.set("");
      target.set(label);
    }
    router.navigate(href);
  };

  const openHit = (entry: SettingRowEntry) => {
    navigateSettings(entry.href, entry.label);
  };
  const jumpToFirstHit = () => {
    const hit = orderedHits()[Math.min(activeHit(), orderedHits().length - 1)];
    if (hit !== undefined) openHit(hit);
  };
  const typeQuery = (v: string) => {
    query.set(v);
    activeHit.set(0);
    target.set("");
  };
  const searchFocused = signal(false);
  const moveHit = (step: 1 | -1) => {
    const n = untracked(orderedHits).length;
    if (n > 0) activeHit.set((untracked(activeHit) + step + n) % n);
  };
  effect(() => {
    if (!searchFocused()) return;
    return keymap.bind(
      {
        down: () => moveHit(1),
        up: () => moveHit(-1),
        escape: () => typeQuery(""),
      },
      { when: "always", overFocused: true },
    );
  });

  const groupsShown = computed(() =>
    GROUPS.map((g) => ({ id: g.id, title: g.title(), sections: sections.filter((x) => x.group === g.id) })).filter((g) => g.sections.length > 0),
  );
  const navWidth = usePaneWidth("settingsNav", 224, 184, 320);

  return (
    <If when={section()} else={<Navigate href="/settings/profile" />}>
      {(current) => (
        <SettingsSearch.Provider value={q}>
          <SettingsTarget.Provider value={target}>
            <View class={`h-full min-h-0 flex-1 ${md() ? "flex-row" : ""}`}>
              <View
                testID="settings-nav"
                accessibilityLabel={t("web.setting.nav.label")}
                class={`shrink-0 border-line bg-side ${md() ? "h-full min-h-0 border-r" : "max-h-60 border-b"}`}
                style={md() ? { width: navWidth() } : undefined}
              >
                <If when={md()}>
                  <Splitter pane="settingsNav" side="right" width={navWidth()} min={184} max={320} label={t("web.setting.nav.width")} />
                </If>
                {/* 44pt with a hairline like every page's header, so the bottom edge stays put when the rail switches pages. */}
                <View desktop={{ windowDrag: true }} class="mb-2.5 h-11 shrink-0 justify-center border-b border-line px-2.5">
                  <SearchField
                    testid="settings-search"
                    clearTestid="settings-search-clear"
                    value={query()}
                    onInput={typeQuery}
                    onFocusChange={(focused) => searchFocused.set(focused)}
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
                    <Scroll class={md() ? "min-h-0 flex-1" : "shrink"} contentClass="gap-4 px-2.5 pb-3">
                      <View testID="settings-search-results" accessibilityLabel={t("web.setting.nav.searchResults")} class="gap-4">
                        <If
                          when={searchNav().length > 0}
                          else={
                            <Text testID="settings-search-empty" class="px-2.5 py-2 text-xs text-muted">
                              {t("web.setting.nav.searchEmpty")}
                            </Text>
                          }
                        >
                          <Each of={searchNav()} key={(g) => g.id}>
                            {(g) => (
                              <NavGroup title={sections.filter((x) => x.group === g().id).length > 1 ? g().title : undefined}>
                                <Each of={g().sections} key={(x) => x.section.id}>
                                  {(x) => (
                                    <View class="gap-0.5">
                                      <SectionLink section={x().section} current={x().section.id === current().id} onSelect={navigateSettings} />
                                      <Each of={x().hits} key={(entry) => entry.id}>
                                        {(entry) => (
                                          <SearchHit
                                            entry={entry()}
                                            query={q()}
                                            active={orderedHits()[activeHit()]?.id === entry().id}
                                            onPress={() => openHit(entry())}
                                          />
                                        )}
                                      </Each>
                                    </View>
                                  )}
                                </Each>
                              </NavGroup>
                            )}
                          </Each>
                        </If>
                      </View>
                    </Scroll>
                  }
                >
                  <Scroll class={md() ? "min-h-0 flex-1" : "shrink"} contentClass="gap-4 px-2.5 pb-3">
                    <Each of={groupsShown()} key={(g) => g.id}>
                      {(g) => (
                        // A group holding a single page needs no heading: the entry already names it.
                        <NavGroup title={g().sections.length > 1 ? g().title : undefined}>
                          <Each of={g().sections} key={(x) => x.id}>
                            {(x) => <SectionLink section={x()} current={x().id === current().id} onSelect={navigateSettings} />}
                          </Each>
                        </NavGroup>
                      )}
                    </Each>
                  </Scroll>
                </If>
                <View class="shrink-0 border-t border-line px-2.5 py-2">
                  <View
                    role="button"
                    testID="settings-shortcuts-btn"
                    onPress={() => openShortcutSheet()}
                    class="h-8 cursor-pointer flex-row items-center gap-2.5 rounded-md px-2.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <View class="w-4 shrink-0 items-center justify-center">
                      <Icon name="info" size={14} tone="muted" />
                    </View>
                    <Text class="min-w-0 flex-1 truncate text-sm font-medium text-muted">{t("web.setting.shortcuts")}</Text>
                    <Text class="font-mono text-2xs text-faint">?</Text>
                  </View>
                </View>
              </View>
              <ConfirmDialog
                open={pendingHref() !== undefined}
                onClose={() => pendingHref.set(undefined)}
                question={t("web.setting.unsavedSwitchAsk")}
                confirm={t("web.base.form.undo")}
                testid="settings-unsaved-switch"
                onConfirm={() => {
                  const dest = untracked(pendingHref);
                  pendingHref.set(undefined);
                  if (!dest) return;
                  if (dest.label !== undefined) {
                    target.set("");
                    target.set(dest.label);
                  }
                  router.navigate(dest.href);
                }}
              />
              <View class="min-h-0 min-w-0 flex-1 bg-page">
                <PageHeader testid="settings-header" title={current().label} width="prose" />
                <If
                  when={current().id === "skills"}
                  else={
                    <Scroll
                      testID={`settings-${current().id}`}
                      class="min-h-0 min-w-0 flex-1 bg-page"
                      contentClass={md() ? "px-8 pt-6 pb-10" : "px-5 pt-5 pb-10"}
                    >
                      <Each of={[current()]} key={(x) => x.id}>
                        {(x) => <SectionBody id={x().id} connectorId={connectorId()} />}
                      </Each>
                    </Scroll>
                  }
                >
                  {/* The skills catalog is a master/detail pane that needs the full height, so it skips the page scroll. */}
                  <View testID="settings-skills-page" class={`min-h-0 min-w-0 flex-1 gap-5 bg-page ${md() ? "px-8 pt-6 pb-6" : "px-5 pt-5 pb-6"}`}>
                    <View class="w-full max-w-180 shrink-0">
                      <Text class="text-sm leading-relaxed text-muted">{t("web.setting.pages.skills")}</Text>
                    </View>
                    <View testID="settings-skills" class="min-h-0 flex-1">
                      <SkillsPage id={skillId()} />
                    </View>
                  </View>
                </If>
              </View>
            </View>
          </SettingsTarget.Provider>
        </SettingsSearch.Provider>
      )}
    </If>
  );
}

function SearchHit(props: { entry: SettingRowEntry; query: string; active: boolean; onPress: () => void }) {
  return (
    <View
      role="link"
      testID={`settings-search-hit-${props.entry.id}`}
      accessibilityLabel={`${props.entry.label} · ${props.entry.sectionLabel}`}
      accessibilityState={{ selected: props.active }}
      onPress={() => props.onPress()}
      class={`ml-6.5 rounded-md px-2.5 py-1 focus-visible:outline-2 focus-visible:outline-focus ${props.active ? "bg-hover" : "hover:bg-hover"}`}
    >
      <Text class="line-clamp-2 text-xs leading-snug text-muted">
        <Each of={matchParts(props.entry.label, props.query)} key="index">
          {(part) => <Text class={part().hit ? "font-semibold text-ink" : ""}>{part().text}</Text>}
        </Each>
      </Text>
    </View>
  );
}

function NavGroup(props: { title: string | undefined; children: JSX.Element }) {
  return (
    <View class="gap-1">
      <If when={props.title}>{(title) => <Text class="px-2.5 pt-1 pb-0.5 text-2xs font-semibold text-faint">{title()}</Text>}</If>
      <View class="gap-0.5">{props.children}</View>
    </View>
  );
}

function SectionLink(props: { section: Section; current: boolean; onSelect: (href: string) => void }) {
  const href = () => `/settings/${props.section.id}`;
  let linkRef: ViewRef | undefined;
  useVdpNode({
    testId: `settings-section-${props.section.id}`,
    role: "tab",
    text: () => props.section.label,
    getRef: () => linkRef,
    onPress: () => props.onSelect(href()),
  });

  return (
    <View
      ref={(el) => {
        linkRef = el;
      }}
      role="link"
      testID={`settings-section-${props.section.id}`}
      accessibilityLabel={props.section.label}
      accessibilityState={{ selected: props.current }}
      onPress={() => props.onSelect(href())}
      class={`relative group h-8 cursor-pointer flex-row items-center gap-2.5 rounded-md px-2.5 focus-visible:outline-2 focus-visible:outline-focus ${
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
    </View>
  );
}
