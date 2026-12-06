import { cleanup, colorScheme, computed, effect, keymap, signal, Text, untracked, View } from "nsh";
import { Editor } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostVideoProject, HostVideoProjectFile, HostVideoSceneEntry } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { toast } from "../../design/toasts";
import { api, reasonOf } from "../../infra/api";
import { useActive } from "../../infra/base/activity";
import { inspectDolly, nativeMotionStageComponent } from "../../infra/rich";
import { useLocation } from "../../infra/router";
import { useVdpNode } from "../../infra/vdpProbe";
import {
  clampTime,
  defaultNewSceneSource,
  editorLanguageFor,
  isEditableSceneFile,
  isPreviewableSceneFile,
  lastVideoProjectRoot,
  nextSceneFileName,
  PLAYBACK_RATES,
  type PlaybackRate,
  recentVideoProjects,
  rememberVideoProject,
  stepFrame,
} from "./model";
import { VideoLeftPane } from "./VideoLeftPane";
import { VideoTimeline } from "./VideoTimeline";
import { VideoTopBar } from "./VideoTopBar";

const FRAME_TICK_MS = 33;

export function VideoPage(_props: { readonly rest: string }) {
  useVdpNode({ testId: "video-page", role: "region" });

  const project = signal<HostVideoProject | null>(null);
  const activeFile = signal<string | null>(null);
  const savedSource = signal("");
  const draftSource = signal("");
  const filterQuery = signal("");
  const loading = signal(false);
  const saving = signal(false);
  const exporting = signal(false);
  const editorOpen = signal(true);

  const playing = signal(false);
  const currentTime = signal(0);
  const rate = signal<PlaybackRate>(1);
  const looping = signal(true);

  const isDark = computed(() => colorScheme() === "dark");
  const dirty = computed(() => activeFile() !== null && draftSource() !== savedSource());

  const routeActive = useActive();
  const location = useLocation();
  const onVideoRoute = computed(() => routeActive() && (location().pathname === "/video" || location().pathname.startsWith("/video/")));

  const previewable = computed(() => isPreviewableSceneFile(activeFile(), project()?.files ?? []));
  const inspection = computed(() => (previewable() ? inspectDolly(draftSource(), untracked(currentTime), isDark()) : undefined));

  const fps = computed(() => {
    const raw = project()?.fps;
    return raw !== undefined && Number.isFinite(raw) && raw > 0 ? raw : 30;
  });

  const durationSecs = computed(() => {
    const fromRust = inspection()?.durationSecs;
    if (fromRust !== undefined && Number.isFinite(fromRust) && fromRust > 0) return fromRust;
    const fromProj = project()?.durationSecs;
    return fromProj !== undefined && Number.isFinite(fromProj) && fromProj > 0 ? fromProj : 3;
  });

  const loadFile = async (root: string, relPath: string) => {
    try {
      const res = await api.host.videoReadFile({ root, path: relPath });
      activeFile.set(res.path);
      savedSource.set(res.content);
      draftSource.set(res.content);
      currentTime.set(0);
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const openProjectRoot = async (root: string) => {
    loading.set(true);
    try {
      const snap = await api.host.videoScan({ root });
      project.set(snap);
      rememberVideoProject(snap.root, snap.name);
      playing.set(false);
      currentTime.set(0);
      const preferred = snap.activeEntry ?? snap.files.find(isEditableSceneFile)?.path ?? null;
      if (preferred) {
        await loadFile(snap.root, preferred);
      } else {
        activeFile.set(null);
        savedSource.set("");
        draftSource.set("");
      }
    } catch (err) {
      toast(reasonOf(err), "bad");
    } finally {
      loading.set(false);
    }
  };

  // Auto-reopen the last local video project directory when navigating to `/video`.
  let hydratedLastRoot = false;
  effect(() => {
    if (hydratedLastRoot || !onVideoRoute()) return;
    hydratedLastRoot = true;
    const last = untracked(() => lastVideoProjectRoot.get());
    if (last && !untracked(project)) {
      void openProjectRoot(last);
    }
  });

  // Playback loop driven purely in-process; VvMotionStage evaluates frames in Rust with zero WebView.
  effect(() => {
    if (!playing() || !onVideoRoute()) return;
    let lastMs = Date.now();
    const timer = setInterval(() => {
      const now = Date.now();
      const dt = Math.min(0.1, Math.max(0, (now - lastMs) / 1000));
      lastMs = now;
      const dur = untracked(durationSecs);
      let next = untracked(currentTime) + dt * untracked(rate);
      if (next >= dur) {
        if (untracked(looping)) {
          next = dur > 0 ? next % dur : 0;
        } else {
          next = dur;
          playing.set(false);
        }
      }
      currentTime.set(next);
    }, FRAME_TICK_MS);
    cleanup(() => clearInterval(timer));
  });

  const pickAndOpenFolder = async () => {
    try {
      const folder = await api.host.pickFolder();
      if (!folder) return;
      await openProjectRoot(folder.path);
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const pickAndInitProject = async () => {
    try {
      const folder = await api.host.pickFolder();
      if (!folder) return;
      loading.set(true);
      const snap = await api.host.videoInit({ root: folder.path, name: folder.name });
      project.set(snap);
      rememberVideoProject(snap.root, snap.name);
      toast(t("web.video.inspector.initedToast", { name: snap.name }));
      if (snap.activeEntry) {
        await loadFile(snap.root, snap.activeEntry);
      }
    } catch (err) {
      toast(reasonOf(err), "bad");
    } finally {
      loading.set(false);
    }
  };

  const initCurrentManifest = async () => {
    const proj = untracked(project);
    if (!proj) return;
    try {
      const snap = await api.host.videoInit({ root: proj.root, name: proj.name });
      project.set(snap);
      toast(t("web.video.inspector.initedToast", { name: snap.name }));
      if (snap.activeEntry) {
        await loadFile(snap.root, snap.activeEntry);
      }
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const saveCurrentFile = async () => {
    const proj = untracked(project);
    const file = untracked(activeFile);
    if (!proj || !file || !untracked(dirty)) return;
    saving.set(true);
    try {
      const content = untracked(draftSource);
      await api.host.videoWriteFile({ root: proj.root, path: file, content });
      savedSource.set(content);
      toast(t("web.video.inspector.savedToast", { path: file }));
      const refreshed = await api.host.videoScan({ root: proj.root });
      project.set(refreshed);
    } catch (err) {
      toast(reasonOf(err), "bad");
    } finally {
      saving.set(false);
    }
  };

  const createNewScene = async () => {
    const proj = untracked(project);
    if (!proj) return;
    const relPath = nextSceneFileName(proj);
    const stem =
      relPath
        .split("/")
        .at(-1)
        ?.replace(/\.[^.]+$/u, "") ?? "Scene";
    try {
      await api.host.videoWriteFile({ root: proj.root, path: relPath, content: defaultNewSceneSource(stem) });
      const refreshed = await api.host.videoScan({ root: proj.root });
      project.set(refreshed);
      await loadFile(proj.root, relPath);
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const exportCurrentFrameSvg = async () => {
    const proj = untracked(project);
    const entry = untracked(activeFile) ?? proj?.activeEntry;
    if (!proj || !entry) return;
    exporting.set(true);
    try {
      if (untracked(dirty)) {
        await saveCurrentFile();
      }
      const res = await api.host.videoExportFrame({
        root: proj.root,
        entry,
        timeSecs: untracked(currentTime),
        dark: untracked(isDark),
      });
      if (res.saved && res.outPath) {
        toast(t("web.video.inspector.exportedToast", { path: res.outPath }));
      }
    } catch (err) {
      toast(reasonOf(err), "bad");
    } finally {
      exporting.set(false);
    }
  };

  const togglePlay = () => {
    const dur = untracked(durationSecs);
    if (!untracked(playing) && untracked(currentTime) >= dur - 0.01) {
      currentTime.set(0);
    }
    playing.set(!untracked(playing));
  };

  const replay = () => {
    currentTime.set(0);
    playing.set(true);
  };

  const seekTo = (nextSecs: number) => {
    currentTime.set(clampTime(nextSecs, untracked(durationSecs)));
  };

  const handleStepFrame = (delta: number) => {
    playing.set(false);
    currentTime.set(stepFrame(untracked(currentTime), delta, untracked(fps), untracked(durationSecs)));
  };

  const cycleRate = () => {
    const idx = PLAYBACK_RATES.indexOf(untracked(rate));
    rate.set(PLAYBACK_RATES[(idx + 1) % PLAYBACK_RATES.length] ?? 1);
  };

  const handleSelectFile = (file: HostVideoProjectFile) => {
    const proj = untracked(project);
    if (!proj || !isEditableSceneFile(file)) return;
    void loadFile(proj.root, file.path);
  };

  const handleSelectScene = (scene: HostVideoSceneEntry) => {
    const proj = untracked(project);
    if (!proj) return;
    if (untracked(activeFile) !== scene.file) {
      void loadFile(proj.root, scene.file);
    } else {
      currentTime.set(0);
    }
  };

  // Keyboard shortcuts while on `/video`: Cmd+S saves current file to disk.
  effect(() => {
    if (!onVideoRoute()) return;
    return keymap.bind(
      "mod+s",
      () => {
        if (untracked(dirty)) void saveCurrentFile();
      },
      { when: "always" },
    );
  });

  const NativeMotionStage = nativeMotionStageComponent();

  return (
    <View testID="video-page" class="min-h-0 min-w-0 flex-1 flex-col bg-page">
      <VideoTopBar
        project={project()}
        recent={recentVideoProjects()}
        activeFile={activeFile()}
        dirty={dirty()}
        saving={saving()}
        exporting={exporting()}
        editorOpen={editorOpen()}
        onOpenFolder={() => void pickAndOpenFolder()}
        onNewProject={() => void pickAndInitProject()}
        onInitManifest={() => void initCurrentManifest()}
        onSelectRecent={(root) => void openProjectRoot(root)}
        onRefresh={() => {
          const r = untracked(project)?.root;
          if (r) void openProjectRoot(r);
        }}
        onReveal={() => {
          const r = untracked(project)?.root;
          if (r) void api.host.reveal(r);
        }}
        onSave={() => void saveCurrentFile()}
        onExportSvg={() => void exportCurrentFrameSvg()}
        onToggleEditor={() => editorOpen.set(!untracked(editorOpen))}
      />

      <If
        when={project()}
        else={
          <View testID="video-empty-state" class="min-h-0 flex-1 items-center justify-center p-8">
            <View class="w-full max-w-lg items-center gap-4 rounded-xl border border-line bg-surface p-8">
              <View class="h-12 w-12 items-center justify-center rounded-xl bg-ok-soft">
                <Icon name="play" size={22} tone="accent" />
              </View>
              <View class="items-center gap-1.5">
                <Text class="text-center text-base font-semibold text-ink">{t("web.video.empty.title")}</Text>
                <Text class="text-center text-xs leading-relaxed text-muted">{t("web.video.empty.body")}</Text>
              </View>
              <View class="flex-row flex-wrap items-center justify-center gap-2 pt-1">
                <Button size="compact" tone="plain" icon="folder" testID="video-empty-open-btn" disabled={loading()} onPress={() => void pickAndOpenFolder()}>
                  {t("web.video.empty.openFolder")}
                </Button>
                <Button size="compact" tone="quiet" icon="add" testID="video-empty-new-btn" disabled={loading()} onPress={() => void pickAndInitProject()}>
                  {t("web.video.empty.newProject")}
                </Button>
              </View>

              <If when={recentVideoProjects().length > 0}>
                <View class="mt-2 w-full gap-1.5 border-t border-line pt-4">
                  <Text class="text-2xs font-medium text-faint">{t("web.video.empty.recent")}</Text>
                  <Each of={recentVideoProjects()} key={(item) => item.root}>
                    {(item) => (
                      <View
                        role="button"
                        testID={`video-empty-recent-${item().name}`}
                        onPress={() => void openProjectRoot(item().root)}
                        class="cursor-pointer flex-row items-center gap-2 rounded-md border border-line bg-page px-3 py-2 hover:bg-hover"
                      >
                        <Icon name="folder" size={14} tone="muted" />
                        <View class="min-w-0 flex-1">
                          <Text class="truncate text-xs font-medium text-ink">{item().name}</Text>
                          <Text class="truncate font-mono text-2xs text-faint">{item().root}</Text>
                        </View>
                      </View>
                    )}
                  </Each>
                </View>
              </If>
            </View>
          </View>
        }
      >
        {(proj) => (
          <View class="min-h-0 min-w-0 flex-1 flex-row">
            <VideoLeftPane
              files={proj().files}
              activeFile={activeFile()}
              query={filterQuery()}
              onQueryChange={(q) => filterQuery.set(q)}
              onSelectFile={handleSelectFile}
              onNewScene={() => void createNewScene()}
            />

            <View class="min-h-0 min-w-0 flex-1 flex-col bg-page">
              <View testID="video-stage-viewport" class="min-h-0 flex-1 items-center justify-center overflow-hidden bg-side p-5">
                <View class="w-full max-w-4xl items-center justify-center rounded-xl border border-line bg-page p-4">
                  <If
                    when={previewable() && draftSource().trim().length > 0}
                    else={
                      <View class="h-60 items-center justify-center">
                        <Text class="text-xs text-muted">{activeFile() ?? t("web.video.left.emptyFiles")}</Text>
                      </View>
                    }
                  >
                    {NativeMotionStage ? (
                      <NativeMotionStage source={draftSource()} timeSecs={currentTime()} height={360} />
                    ) : (
                      <Text testID="video-stage-fallback" class="text-xs text-muted">{`${proj().name} · ${activeFile()}`}</Text>
                    )}
                  </If>
                </View>
              </View>

              <VideoTimeline
                currentTime={currentTime()}
                durationSecs={durationSecs()}
                fps={fps()}
                playing={playing()}
                looping={looping()}
                rate={rate()}
                activeFile={activeFile()}
                scenes={proj().scenes}
                audioTracks={proj().audioTracks}
                onTogglePlay={togglePlay}
                onReplay={replay}
                onStepFrame={handleStepFrame}
                onSeek={seekTo}
                onCycleRate={cycleRate}
                onToggleLoop={() => looping.set(!untracked(looping))}
                onSelectScene={handleSelectScene}
              />
            </View>

            <If when={editorOpen()}>
              <View testID="video-editor-pane" class="h-full w-96 shrink-0 flex-col border-l border-line bg-elevated">
                <View class="h-9 shrink-0 flex-row items-center justify-between border-b border-line px-3">
                  <View class="min-w-0 flex-row items-center gap-2">
                    <Text class="text-xs font-semibold text-ink">{t("web.video.inspector.editorTitle")}</Text>
                    <If when={inspection()}>
                      {(info) => (
                        <View class={`rounded px-1.5 py-0.5 ${info().ok ? "bg-ok-soft" : "bg-bad-soft"}`}>
                          <Text class={`text-2xs font-medium ${info().ok ? "text-accent" : "text-berry"}`}>
                            {info().ok ? t("web.video.inspector.nodes", { n: info().nodeCount }) : t("web.video.inspector.invalid")}
                          </Text>
                        </View>
                      )}
                    </If>
                  </View>
                  <Text class="text-2xs text-faint">{t("web.video.inspector.saveHint")}</Text>
                </View>

                <If when={inspection()?.ok === false && inspection()?.error}>
                  {(err) => (
                    <View testID="video-scene-error" class="border-b border-line bg-bad-soft px-3 py-2">
                      <Text class="font-mono text-2xs text-berry">{err()}</Text>
                    </View>
                  )}
                </If>

                <View class="min-h-0 flex-1 p-2">
                  <Editor
                    testID="video-source-editor"
                    value={draftSource()}
                    language={editorLanguageFor(activeFile())}
                    minRows={16}
                    maxRows={40}
                    lineNumbers
                    folding={false}
                    scrollBeyondLastLine={false}
                    softWrap
                    onChange={(e) => draftSource.set(e.value)}
                    class="h-full w-full rounded-md border border-line bg-page"
                  />
                </View>
              </View>
            </If>
          </View>
        )}
      </If>
    </View>
  );
}
