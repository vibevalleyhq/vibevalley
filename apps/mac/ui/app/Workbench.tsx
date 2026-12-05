import { effect, ErrorBoundary, Text, untracked, View, type JSX, type ViewRef } from "nsh";
import { z } from "zod";

import { t } from "@vibevalley/i18n";

import { hasOpenModal } from "../design/Dialog";
import { layers } from "../design/layerStack";
import { ToastHost } from "../design/ToastHost";
import { AgentsRoute, GlobalVoiceTrajectory, OrchestratorPage, PendingApprovals, RuntimesPage } from "../features/agent";
import { ChannelSidePane, ChatPage } from "../features/channel";
import { CodePage } from "../features/code";
import { DashboardPage, type DashboardTab } from "../features/dashboard";
import { Follow } from "../features/inbox";
import { IssuesPage, issueSearch } from "../features/issue";
import { LibraryPage } from "../features/media";
import { ContentShell, NotePage, PresenterPage, StandaloneNotePage } from "../features/note";
import { ReposPage } from "../features/repo";
import { SettingsPage } from "../features/setting";
import { Keyed } from "../infra/base/dom";
import { act } from "../infra/bridge";
import { readHostParams } from "../infra/hostParams";
import { ready, useRepos } from "../infra/query";
import { sortRepos } from "../infra/repos";
import { Root } from "../infra/Root";
import { Link, Navigate, Outlet, route, type RouteDefinition, type SearchCheck, Routes, useLocation, useParams } from "../infra/router";
import type { RouterHistory } from "../infra/router/history";
import { safeLastContentPath } from "../infra/state/contentNav";
import { prefsNow } from "../infra/state/prefs";
import { isStorageHydrated } from "../infra/state/storage";
import { defineStored } from "../infra/state/stored";
import { nativeCanvasActive } from "../infra/state/voiceHud";
import { isVdpEnabled, useVdpNode } from "../infra/vdpProbe";
import { WorkbenchDesignHost } from "./DesignHost";
import { places } from "./places";
import { Shell } from "./Shell";

const farmRoute = route("/farm/:repo", { params: z.object({ repo: z.string().min(1) }) });
const standaloneNoteRoute = route("/standalone/note/:id", { params: z.object({ id: z.string().min(1) }) });

function StandaloneNoteRoute() {
  const params = useParams(standaloneNoteRoute);
  return <Keyed key={params().id}>{() => <StandaloneNotePage id={untracked(() => params().id)} />}</Keyed>;
}

function page(path: string, place: string, render: (rest: () => string) => JSX.Element, search?: SearchCheck): RouteDefinition {
  const pattern = route(`${path}/*`, search ? { search } : undefined);
  return {
    path: pattern,
    meta: { place, keepAlive: true },
    component: () => {
      const params = useParams(pattern);
      return render(() => params().rest);
    },
  };
}

/** The repo whose farm was open last (VibeValley's farm/store.ts lastFarm). */
const lastFarm = defineStored("farm.repo", z.string().nullable(), null);

/** The farm is the app's own GPU-painted diorama view: this page asks the shell for it (`openFarm`). */
function Farm(props: { repo: string }) {
  effect(() => {
    if (props.repo) lastFarm.set(props.repo);
    act({ type: "openFarm", repo: props.repo });
  });
  const transparentOverlay = () => readHostParams().globalShell && hasOpenModal();
  return (
    <View testID="farm" class={transparentOverlay() ? "flex-1 bg-transparent" : "flex-1 items-center justify-center bg-page p-6"}>
      <If when={!transparentOverlay()}>
        <Text class="text-sm text-muted">{t("web.base.farm")}</Text>
      </If>
    </View>
  );
}

/** VibeValley's FarmHome: the farm last open, else the repo worked in most recently, else the farm with none. */
function FarmHome() {
  const repos = useRepos();
  const list = () => ready(repos, undefined);
  const known = () => {
    const last = lastFarm.get() ?? undefined;
    return last !== undefined && (list()?.some((p) => p.name === last) ?? true) ? last : undefined;
  };
  return (
    <If when={isStorageHydrated()}>
      <If
        when={known()}
        else={
          <If
            when={list()?.length === 0 || repos.status() === "error"}
            else={<If when={list()}>{(all) => <Navigate href={farmRoute.build({ repo: sortRepos(all())[0]?.name ?? "" })} />}</If>}
          >
            <Farm repo="" />
          </If>
        }
      >
        {(name) => <Navigate href={farmRoute.build({ repo: name() })} />}
      </If>
    </If>
  );
}

function RepoFarm() {
  const params = useParams(farmRoute);
  return <Keyed key={params().repo}>{() => <Farm repo={untracked(() => params().repo)} />}</Keyed>;
}

function MissingPage(props: { invalid?: boolean }) {
  return (
    <View testID="route-missing" class="flex-1 items-center justify-center gap-4 bg-page p-6">
      <Text role="header" class="text-lg font-semibold text-ink">
        {props.invalid === true ? t("web.base.route.invalid") : t("web.base.route.missing")}
      </Text>
      <Link href="/">
        <Text class="text-accent underline">{t("web.base.route.home")}</Text>
      </Link>
    </View>
  );
}

function dashboardTabOf(rest: string): DashboardTab {
  const seg = rest.split("/")[0];
  return seg === "runs" ? "runs" : seg === "retro" ? "retro" : "overview";
}

/** Top-level pages kept mounted (hidden, clocks stopped) after the user leaves them; the oldest shown goes first. */
const KEPT_TOP_LEVEL_ROUTES = 4;

const routes: readonly RouteDefinition[] = [
  {
    path: "/",
    component: () => (
      <If when={isStorageHydrated()}>
        <Navigate href={prefsNow().start === "farm" ? "/farm" : (places[0]?.path ?? "/issues")} />
      </If>
    ),
  },

  { path: "/present", component: PresenterPage },
  { path: standaloneNoteRoute, component: StandaloneNoteRoute },
  {
    layout: () => (
      <Shell>
        <Outlet keepAlive={KEPT_TOP_LEVEL_ROUTES} />
      </Shell>
    ),
    children: [
      { path: "/farm", meta: { skin: "farm" }, component: FarmHome },
      { path: "/farm/", meta: { skin: "farm" }, component: () => <Farm repo="" /> },
      { path: farmRoute, meta: { skin: "farm" }, component: RepoFarm },
      { path: "/workspace", meta: { place: "workspace" }, component: () => <View testID="native-workspace" class="flex-1" /> },
      page("/issues", "issues", (rest) => <IssuesPage rest={rest()} />, issueSearch),
      page("/dashboard", "dashboard", (rest) => <DashboardPage tab={dashboardTabOf(rest())} approvals={PendingApprovals} />),
      page("/runs", "dashboard", () => <DashboardPage tab="runs" approvals={PendingApprovals} />),
      page("/chat", "chat", () => <ChatPage />),
      page("/settings", "settings", (rest) => <SettingsPage rest={rest()} />),
      page("/orchestrator", "team", (rest) => <OrchestratorPage rest={rest()} />),
      page("/agents", "team", (rest) => <AgentsRoute rest={rest()} />),
      page("/runtimes", "runtimes", (rest) => <RuntimesPage rest={rest()} />),
      page("/repos", "workspace", (rest) => <ReposPage rest={rest()} />),
      page("/code", "code", (rest) => <CodePage rest={rest()} />),
      {
        path: "/content",
        component: () => (
          <If when={isStorageHydrated()}>
            <Navigate href={safeLastContentPath()} />
          </If>
        ),
      },
      {
        meta: { keepAlive: true },
        layout: () => (
          <ContentShell>
            <Outlet keepAlive={2} />
          </ContentShell>
        ),
        children: [page("/library", "content", () => <LibraryPage />), page("/notes", "content", (rest) => <NotePage rest={rest()} chat={ChannelSidePane} />)],
      },
    ],
  },
];

function isNativeSurfacePath(pathname: string): boolean {
  return pathname === "/workspace" || pathname === "/code" || pathname.startsWith("/code/") || pathname === "/farm" || pathname.startsWith("/farm/");
}

function WorkbenchSurface() {
  let pageRef: ViewRef | undefined;
  const location = useLocation();
  const transparentOverlay = () => readHostParams().globalShell && hasOpenModal() && (isNativeSurfacePath(location().pathname) || nativeCanvasActive());
  useVdpNode({
    testId: "workbench-page",
    role: "main",
    route: () => location().pathname,
    source: "apps/mac/ui/app/Workbench.tsx:212",
    getRef: () => pageRef,
  });
  // The open dismissable layers, bottom first (`kind:name`), for VDP to check one closes at a time.
  useVdpNode({
    testId: "layer-stack",
    role: "status",
    text: () =>
      layers
        .entries()
        .map((e) => `${e.kind}:${e.name}`)
        .join(" "),
    source: "apps/mac/ui/design/layerStack.ts",
  });
  return (
    <>
      <Follow />
      <View
        testID="workbench-page"
        ref={
          isVdpEnabled()
            ? (node) => {
                pageRef = node;
              }
            : undefined
        }
        class={transparentOverlay() ? "flex-1 bg-transparent" : "flex-1 bg-page"}
      >
        <ErrorBoundary
          fallback={(err, reset) => (
            <View testID="workbench-error-boundary" class="flex-1 items-center justify-center gap-3 bg-page px-6">
              <Text class="text-sm font-semibold text-ink">{err instanceof Error ? err.message : String(err)}</Text>
              <View role="button" testID="workbench-error-reset" onPress={reset} class="rounded-md border border-line bg-side px-3 py-1.5 hover:bg-hover">
                <Text class="text-xs font-medium text-ink">{t("web.base.dashboard.retro.retry")}</Text>
              </View>
            </View>
          )}
        >
          <Routes routes={routes} fallback={() => <MissingPage />} invalid={() => <MissingPage invalid />} />
        </ErrorBoundary>
        <GlobalVoiceTrajectory />
        <ToastHost />
      </View>
    </>
  );
}

export function App(props: { history?: RouterHistory }) {
  return (
    <Root history={props.history}>
      <WorkbenchDesignHost>
        <WorkbenchSurface />
      </WorkbenchDesignHost>
    </Root>
  );
}
