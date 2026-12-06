import { cleanup, colorScheme, computed, effect, keymap, nativeComponent, signal, Text, untracked, View } from "nsh";
import { Editor } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostVideoProject, HostVideoProjectFile, HostVideoProjectSummary, HostVideoSceneEntry } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Dialog } from "../../design/Dialog";
import { TextInput } from "../../design/Field";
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
  mergeVideoProjects,
  nextSceneFileName,
  PLAYBACK_RATES,
  type PlaybackRate,
  recentVideoProjects,
  rememberVideoProject,
  slugifyProjectName,
  stepFrame,
} from "./model";
import { VideoLeftPane } from "./VideoLeftPane";
import { VideoTimeline } from "./VideoTimeline";
import { VideoTopBar } from "./VideoTopBar";

const FRAME_TICK_MS = 33;

interface DollyViewportProps {
  readonly active: boolean;
  readonly projectRoot: string;
  readonly timeSecs: number;
  readonly fps: number;
  readonly playing: boolean;
  readonly revision: number;
  readonly zoomMode: string;
}

const NativeDollyViewport = nativeComponent<DollyViewportProps>("vv.dolly-viewport", {
  props: ["active", "projectRoot", "timeSecs", "fps", "playing", "revision", "zoomMode"],
});

export function VideoPage(_props: { readonly rest: string }) {
  useVdpNode({ testId: "video-page", role: "region" });

  const project = signal<HostVideoProject | null>(null);
  const defaultVideosRoot = signal<string>("");
  const workspaceProjects = signal<readonly HostVideoProjectSummary[]>([]);
  const activeFile = signal<string | null>(null);
  const savedSource = signal("");
  const draftSource = signal("");
  const filterQuery = signal("");
  const loading = signal(false);
  const saving = signal(false);
  const exporting = signal(false);
  const editorOpen = signal(true);
  const saveRevision = signal(0);

  const newDialogOpen = signal(false);
  const newProjectName = signal("");
  const customParentDir = signal<string | null>(null);

  const playing = signal(false);
  const currentTime = signal(0);
  const rate = signal<PlaybackRate>(1);
  const looping = signal(true);

  const isDark = computed(() => colorScheme() === "dark");
  const isDollyTsx = computed(() => project()?.engineKind === "dollyTsx");
  const dirty = computed(() => activeFile() !== null && draftSource() !== savedSource());
  const knownProjects = computed(() => mergeVideoProjects(workspaceProjects(), recentVideoProjects()));

  const newProjectTargetPath = computed(() => {
    const parent = (customParentDir() ?? defaultVideosRoot()).replace(/\/+$/u, "");
    const slug = slugifyProjectName(newProjectName());
    return parent ? `${parent}/${slug}` : slug;
  });

  const routeActive = useActive();
  const location = useLocation();
  const onVideoRoute = computed(() => routeActive() && (location().pathname === "/video" || location().pathname.startsWith("/video/")));

  const previewable = computed(() => isDollyTsx() || isPreviewableSceneFile(activeFile(), project()?.files ?? []));
  const inspection = computed(() => (!isDollyTsx() && previewable() ? inspectDolly(draftSource(), untracked(currentTime), isDark()) : undefined));

  const fps = computed(() => {
    const raw = project()?.fps;
    return raw !== undefined && Number.isFinite(raw) && raw > 0 ? raw : 30;
  });

  const durationSecs = computed(() => {
    if (isDollyTsx()) {
      const fromProj = project()?.durationSecs;
      return fromProj !== undefined && Number.isFinite(fromProj) && fromProj > 0 ? fromProj : 10;
    }
    const fromRust = inspection()?.durationSecs;
    if (fromRust !== undefined && Number.isFinite(fromRust) && fromRust > 0) return fromRust;
    const fromProj = project()?.durationSecs;
    return fromProj !== undefined && Number.isFinite(fromProj) && fromProj > 0 ? fromProj : 3;
  });

  const refreshDefaultRoot = async () => {
    try {
      const res = await api.host.videoDefaultRoot();
      defaultVideosRoot.set(res.root);
      workspaceProjects.set(res.projects);
    } catch {
      // Non-fatal in environments without videoDefaultRoot.
    }
  };

  const loadFile = async (root: string, relPath: string, resetTime = true) => {
    try {
      const res = await api.host.videoReadFile({ root, path: relPath });
      activeFile.set(res.path);
      savedSource.set(res.content);
      draftSource.set(res.content);
      if (resetTime) {
        currentTime.set(0);
      }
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

  // Discover default workspace videos root and reopen last local project on entering `/video`.
  let hydratedOnEnter = false;
  effect(() => {
    if (hydratedOnEnter || !onVideoRoute()) return;
    hydratedOnEnter = true;
    void refreshDefaultRoot();
    const last = untracked(() => lastVideoProjectRoot.get());
    if (last && !untracked(project)) {
      void openProjectRoot(last);
    }
  });

  // Playback loop driven purely in-process; VvMotionStage evaluates frames in Rust/Metal with zero WebView.
  effect(() => {
    if (!playing() || !onVideoRoute()) return;
    const wav = untracked(project)?.audioWav;
    if (wav && untracked(rate) === 1) {
      void api.host.playAudio({ path: wav, position: untracked(currentTime) }).catch(() => {});
    }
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
          if (wav && untracked(rate) === 1) {
            void api.host.playAudio({ path: wav, position: next }).catch(() => {});
          }
        } else {
          next = dur;
          playing.set(false);
        }
      }
      currentTime.set(next);
    }, FRAME_TICK_MS);
    cleanup(() => {
      clearInterval(timer);
      if (wav) {
        void api.host.stopAudio().catch(() => {});
      }
    });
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

  const openNewProjectDialog = () => {
    newProjectName.set("");
    customParentDir.set(null);
    newDialogOpen.set(true);
    if (!untracked(defaultVideosRoot)) {
      void refreshDefaultRoot();
    }
  };

  const pickCustomParentFolder = async () => {
    try {
      const folder = await api.host.pickFolder();
      if (!folder) return;
      customParentDir.set(folder.path);
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const confirmNewProject = async () => {
    const cleanName = untracked(newProjectName).trim();
    if (!cleanName || untracked(loading)) return;
    loading.set(true);
    try {
      const overrideParent = untracked(customParentDir);
      const explicitRoot = overrideParent ? `${overrideParent.replace(/\/+$/u, "")}/${slugifyProjectName(cleanName)}` : undefined;
      const snap = await api.host.videoInit(explicitRoot ? { name: cleanName, root: explicitRoot } : { name: cleanName });
      newDialogOpen.set(false);
      project.set(snap);
      rememberVideoProject(snap.root, snap.name);
      void refreshDefaultRoot();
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
      saveRevision.set(untracked(saveRevision) + 1);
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

  const exportProjectMp4 = async () => {
    const proj = untracked(project);
    if (!proj || untracked(exporting)) return;
    exporting.set(true);
    try {
      if (untracked(dirty)) {
        await saveCurrentFile();
      }
      const res = await api.host.videoExportMp4({
        root: proj.root,
        dark: untracked(isDark),
      });
      if (res.saved && res.outPath) {
        toast(t("web.video.inspector.exportedMp4Toast", { frames: res.frames ?? 0, path: res.outPath }));
      }
    } catch (err) {
      toast(reasonOf(err), "bad");
    } finally {
      exporting.set(false);
    }
  };

  const exportCurrentFrameSvg = async () => {
    const proj = untracked(project);
    const entry = untracked(activeFile) ?? proj?.activeEntry;
    if (!proj || !entry || untracked(exporting)) return;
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
    const clamped = clampTime(nextSecs, untracked(durationSecs));
    currentTime.set(clamped);
    const wav = untracked(project)?.audioWav;
    if (wav && untracked(playing) && untracked(rate) === 1) {
      void api.host.playAudio({ path: wav, position: clamped }).catch(() => {});
    }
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
    void loadFile(proj.root, file.path, !untracked(isDollyTsx));
  };

  const handleSelectScene = (scene: HostVideoSceneEntry) => {
    const proj = untracked(project);
    if (!proj) return;
    if (untracked(isDollyTsx)) {
      seekTo(scene.startSecs);
      if (scene.file && untracked(activeFile) !== scene.file) {
        void loadFile(proj.root, scene.file, false);
      }
      return;
    }
    if (untracked(activeFile) !== scene.file) {
      void loadFile(proj.root, scene.file, true);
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
        recent={knownProjects()}
        activeFile={activeFile()}
        dirty={dirty()}
        saving={saving()}
        exporting={exporting()}
        editorOpen={editorOpen()}
        onOpenFolder={() => void pickAndOpenFolder()}
        onNewProject={openNewProjectDialog}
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
        onExportMp4={() => void exportProjectMp4()}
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
                <Button size="compact" tone="plain" icon="add" testID="video-empty-new-btn" disabled={loading()} onPress={openNewProjectDialog}>
                  {t("web.video.empty.newProject")}
                </Button>
                <Button size="compact" tone="quiet" icon="folder" testID="video-empty-open-btn" disabled={loading()} onPress={() => void pickAndOpenFolder()}>
                  {t("web.video.empty.openFolder")}
                </Button>
              </View>

              <If when={knownProjects().length > 0}>
                <View class="mt-2 w-full gap-1.5 border-t border-line pt-4">
                  <Text class="text-2xs font-medium text-faint">{t("web.video.empty.recent")}</Text>
                  <Each of={knownProjects()} key={(item) => item.root}>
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
              <If
                when={isDollyTsx()}
                else={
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
                }
              >
                <View testID="video-stage-viewport" class="min-h-0 flex-1 overflow-hidden bg-side p-3">
                  <NativeDollyViewport
                    testID="video-dolly-viewport"
                    active={onVideoRoute()}
                    projectRoot={proj().root}
                    timeSecs={currentTime()}
                    fps={fps()}
                    playing={playing()}
                    revision={saveRevision()}
                    zoomMode="fit"
                    class="h-full w-full"
                  />
                </View>
              </If>

              <VideoTimeline
                currentTime={currentTime()}
                durationSecs={durationSecs()}
                fps={fps()}
                playing={playing()}
                looping={looping()}
                rate={rate()}
                activeFile={activeFile()}
                continuousTimeline={isDollyTsx()}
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
                  {(errMsg) => (
                    <View testID="video-scene-error" class="shrink-0 border-b border-line bg-bad-soft px-3 py-2">
                      <Text class="font-mono text-2xs leading-snug text-berry">{errMsg()}</Text>
                    </View>
                  )}
                </If>

                <View class="min-h-0 flex-1">
                  <Editor
                    testID="video-source-editor"
                    value={draftSource()}
                    language={editorLanguageFor(activeFile())}
                    lineNumbers
                    softWrap
                    class="h-full w-full"
                    onChange={(e) => draftSource.set(e.value)}
                  />
                </View>
              </View>
            </If>
          </View>
        )}
      </If>

      <Dialog
        open={newDialogOpen()}
        onClose={() => newDialogOpen.set(false)}
        title={t("web.video.newDialog.title")}
        size="sm"
        testid="video-new-dialog"
        footer={
          <View class="flex-row items-center justify-end gap-2">
            <Button size="compact" tone="quiet" testID="video-new-cancel-btn" onPress={() => newDialogOpen.set(false)}>
              {t("web.video.newDialog.cancel")}
            </Button>
            <Button
              size="compact"
              tone="plain"
              icon="add"
              testID="video-new-confirm-btn"
              disabled={newProjectName().trim().length === 0 || loading()}
              onPress={() => void confirmNewProject()}
            >
              {t("web.video.newDialog.create")}
            </Button>
          </View>
        }
      >
        <View class="gap-4">
          <View class="gap-1.5">
            <Text class="text-xs font-medium text-ink">{t("web.video.newDialog.nameLabel")}</Text>
            <TextInput
              testID="video-new-name-input"
              autoFocus
              value={newProjectName()}
              placeholder={t("web.video.newDialog.namePlaceholder")}
              onInput={(value) => newProjectName.set(value)}
              onSubmit={() => void confirmNewProject()}
            />
          </View>

          <View class="gap-1.5">
            <View class="flex-row items-center justify-between">
              <Text class="text-xs font-medium text-ink">{t("web.video.newDialog.locationLabel")}</Text>
              <View class="flex-row items-center gap-2">
                <If when={customParentDir() !== null}>
                  <Button size="compact" tone="quiet" testID="video-new-reset-folder-btn" onPress={() => customParentDir.set(null)}>
                    {t("web.video.newDialog.resetFolder")}
                  </Button>
                </If>
                <Button size="compact" tone="quiet" icon="folder" testID="video-new-change-folder-btn" onPress={() => void pickCustomParentFolder()}>
                  {t("web.video.newDialog.changeFolder")}
                </Button>
              </View>
            </View>
            <View class="rounded-md border border-line bg-side px-2.5 py-2">
              <Text testID="video-new-path-preview" class="truncate font-mono text-2xs text-muted">
                {newProjectTargetPath()}
              </Text>
            </View>
          </View>
        </View>
      </Dialog>
    </View>
  );
}
