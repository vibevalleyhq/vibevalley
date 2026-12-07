import { cleanup, colorScheme, computed, effect, host, keymap, Scroll, signal, Text, token, untracked, View } from "nsh";
import { Editor } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { type HostVideoProject, type HostVideoProjectFile, type HostVideoProjectSummary, type HostVideoSceneEntry, reportIgnored } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Dialog } from "../../design/Dialog";
import { TextInput } from "../../design/Field";
import { IconButton } from "../../design/IconButton";
import { toast } from "../../design/toasts";
import { api, reasonOf } from "../../infra/api";
import { useActive } from "../../infra/base/activity";
import { useInterval } from "../../infra/base/timer";
import { inspectDolly, nativeMotionStageComponent } from "../../infra/rich";
import { useLocation } from "../../infra/router";
import { useVdpNode } from "../../infra/vdpProbe";
import {
  type DollyActivityLog,
  type DollyActivityLook,
  type DollyCatalogProject,
  dollyClient,
  type DollyOpenResult,
  type DollyOutlineNode,
  type DollyZoomMode,
  NativeDollyMiniWave,
  NativeDollyTimeline,
  NativeDollyViewport,
} from "./dollyClient";
import { DollyGallery } from "./DollyGallery";
import { DollyInspector, type DollyInspectorTab } from "./DollyInspector";
import {
  clampTime,
  defaultNewSceneSource,
  editorLanguageFor,
  formatTimecode,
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

export function VideoPage(_props: { readonly rest: string }) {
  useVdpNode({ testId: "video-page", role: "region" });

  const project = signal<HostVideoProject | null>(null);
  const catalogProjects = signal<readonly DollyCatalogProject[]>([]);
  const defaultVideosRoot = signal<string>("");
  const workspaceProjects = signal<readonly HostVideoProjectSummary[]>([]);
  const activeFile = signal<string | null>(null);
  const savedSource = signal("");
  const draftSource = signal("");
  const filterQuery = signal("");
  const loading = signal(false);
  const saving = signal(false);
  const exporting = signal(false);
  const editorOpen = signal(false);
  const inspectorTab = signal<DollyInspectorTab>("inspector");

  const newDialogOpen = signal(false);
  const newProjectName = signal("");
  const customParentDir = signal<string | null>(null);

  // Playback & Studio state (Rust PlaybackEngine drives `dollyTsx`; local timer drives standalone DSL).
  const playing = signal(false);
  const currentTime = signal(0);
  const currentFrame = signal(0);
  const totalFrames = signal(60);
  const studioFps = signal(60);
  const studioDuration = signal(10);
  const rate = signal<PlaybackRate>(1);
  const looping = signal(true);
  const loopStart = signal<number | null>(null);
  const loopEnd = signal<number | null>(null);
  const muted = signal(false);
  const soundMixing = signal(false);
  const hasSound = signal(false);
  const soundLaneCount = signal(1);
  const timelineZoom = signal(1.0);
  const zoomMode = signal<DollyZoomMode>("fit");
  const showBoxes = signal(false);
  const showSafe = signal(false);
  const studioOpening = signal(false);
  const targetWidth = signal(1920);
  const lastDrawMs = signal<number | null>(null);

  const outlineNodes = signal<readonly DollyOutlineNode[]>([]);
  const selectedNodeId = signal<number | null>(null);
  const activityLooks = signal<readonly DollyActivityLook[]>([]);
  const activityLogs = signal<readonly DollyActivityLog[]>([]);

  const isDark = computed(() => colorScheme() === "dark");
  const isDollyTsx = computed(() => project()?.engineKind === "dollyTsx");
  const timelineHeightClass = computed(() => {
    const lanes = soundLaneCount();
    if (lanes >= 3) return "h-64 w-full";
    if (lanes === 2) return "h-56 w-full";
    if (lanes === 1) return "h-48 w-full";
    return "h-40 w-full";
  });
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
    if (isDollyTsx()) return studioFps();
    const raw = project()?.fps;
    return raw !== undefined && Number.isFinite(raw) && raw > 0 ? raw : 30;
  });

  const durationSecs = computed(() => {
    if (isDollyTsx()) return studioDuration();
    const fromRust = inspection()?.durationSecs;
    if (fromRust !== undefined && Number.isFinite(fromRust) && fromRust > 0) return fromRust;
    const fromProj = project()?.durationSecs;
    return fromProj !== undefined && Number.isFinite(fromProj) && fromProj > 0 ? fromProj : 3;
  });

  const refreshCatalogAndRoot = async () => {
    try {
      const [rootRes, catRes] = await Promise.all([
        api.host.videoDefaultRoot().catch((err: unknown) => {
          reportIgnored("video.defaultRoot", err);
          return null;
        }),
        dollyClient.catalog(),
      ]);
      if (rootRes) {
        defaultVideosRoot.set(rootRes.root);
        workspaceProjects.set(rootRes.projects);
      }
      if (catRes?.ok === true) {
        catalogProjects.set(catRes.projects);
        if (!untracked(defaultVideosRoot) && catRes.videosRoot) {
          defaultVideosRoot.set(catRes.videosRoot);
        }
      }
    } catch {
      // Non-fatal in minimal test environments.
    }
  };

  const refreshActivity = async () => {
    const res = await dollyClient.activity();
    if (!res) return;
    activityLooks.set(res.looks ?? []);
    activityLogs.set(res.logs ?? []);
  };

  const applyOpenResult = (res: DollyOpenResult) => {
    const nextFps = res.fps > 0 ? res.fps : 60;
    const nextFrames = res.frames > 0 ? res.frames : Math.max(1, Math.round(res.seconds * nextFps));
    studioFps.set(nextFps);
    totalFrames.set(nextFrames);
    studioDuration.set(res.seconds > 0 ? res.seconds : nextFrames / nextFps);
    currentFrame.set(res.frame ?? 0);
    currentTime.set(res.t ?? 0);
    lastDrawMs.set(res.drawMs ?? null);
    outlineNodes.set(res.outline?.nodes ?? []);
    selectedNodeId.set(null);
  };

  const loadFile = async (root: string, relPath: string, resetTime = true) => {
    try {
      const res = await api.host.videoReadFile({ root, path: relPath });
      activeFile.set(res.path);
      savedSource.set(res.content);
      draftSource.set(res.content);
      if (resetTime) {
        currentTime.set(0);
        currentFrame.set(0);
      }
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const openProjectRoot = async (root: string, opts?: { readonly atSecs?: number; readonly projectSpec?: string }) => {
    loading.set(true);
    try {
      if (untracked(isDollyTsx) && untracked(playing)) {
        await dollyClient.pause();
      }
      const snap = await api.host.videoScan({ root });
      project.set(snap);
      rememberVideoProject(snap.root, snap.name);
      playing.set(false);
      loopStart.set(null);
      loopEnd.set(null);
      timelineZoom.set(1.0);
      selectedNodeId.set(null);

      if (snap.engineKind === "dollyTsx") {
        // Dolly Studio layout: keep full-bleed viewport unobstructed by default.
        editorOpen.set(false);
        studioOpening.set(true);
        soundMixing.set(true);
        hasSound.set(false);
        studioFps.set(snap.fps > 0 ? snap.fps : 60);
        studioDuration.set(snap.durationSecs > 0 ? snap.durationSecs : 10);
        totalFrames.set(Math.max(1, Math.round((snap.durationSecs > 0 ? snap.durationSecs : 10) * (snap.fps > 0 ? snap.fps : 60))));
        currentTime.set(opts?.atSecs ?? 0);
        currentFrame.set(Math.round((opts?.atSecs ?? 0) * (snap.fps > 0 ? snap.fps : 60)));

        const entryRel = snap.activeEntry ?? snap.entry ?? snap.files.find(isEditableSceneFile)?.path ?? null;
        if (entryRel) {
          void loadFile(snap.root, entryRel, false);
        }

        try {
          const opened = await dollyClient.openProject({
            project: opts?.projectSpec ?? snap.root,
            width: untracked(targetWidth),
            at: opts?.atSecs ?? null,
          });
          applyOpenResult(opened);
          void dollyClient.setLoop({ enabled: untracked(looping), clearRange: true });
          void dollyClient.setMuted(untracked(muted));
          void refreshActivity();
        } catch (err) {
          soundMixing.set(false);
          toast(reasonOf(err), "bad");
        } finally {
          studioOpening.set(false);
        }
      } else {
        editorOpen.set(true);
        currentTime.set(0);
        currentFrame.set(0);
        const preferred = snap.activeEntry ?? snap.files.find(isEditableSceneFile)?.path ?? null;
        if (preferred) {
          await loadFile(snap.root, preferred);
        } else {
          activeFile.set(null);
          savedSource.set("");
          draftSource.set("");
        }
      }
    } catch (err) {
      toast(reasonOf(err), "bad");
    } finally {
      loading.set(false);
    }
  };

  const openCatalogProject = (item: DollyCatalogProject, atSecs?: number) => {
    void openProjectRoot(item.root, {
      atSecs,
      projectSpec: item.engineKind === "dollyTsx" ? item.project : undefined,
    });
  };

  const backToGallery = () => {
    if (untracked(isDollyTsx)) {
      void dollyClient.pause();
    }
    playing.set(false);
    project.set(null);
    activeFile.set(null);
    void refreshCatalogAndRoot();
  };

  // Discover catalog & default workspace root on entering `/video`.
  let hydratedOnEnter = false;
  effect(() => {
    if (hydratedOnEnter || !onVideoRoute()) return;
    hydratedOnEnter = true;
    void refreshCatalogAndRoot();
    const last = untracked(() => lastVideoProjectRoot.get());
    if (last && !untracked(project)) {
      void openProjectRoot(last);
    }
  });

  // Pause native Dolly playback whenever navigating away from `/video`.
  effect(() => {
    if (!onVideoRoute() && untracked(isDollyTsx) && untracked(playing)) {
      playing.set(false);
      void dollyClient.pause();
    }
  });

  // Subscribe to native Rust `PlaybackEngine` push events (zero JS interval for Dolly TSX!).
  effect(() => {
    if (!onVideoRoute() || !host.available()) return;
    const offTick = dollyClient.onFrameTick((tick) => {
      if (tick === null || typeof tick.frame !== "number") return;
      currentFrame.set(tick.frame);
      if (typeof tick.t === "number" && Number.isFinite(tick.t)) {
        currentTime.set(tick.t);
      }
      if (typeof tick.drawMs === "number" && Number.isFinite(tick.drawMs)) {
        lastDrawMs.set(tick.drawMs);
      }
      if (typeof tick.playing === "boolean") {
        playing.set(tick.playing);
      }
    });
    const offAudio = dollyClient.onAudioReady((info) => {
      soundMixing.set(false);
      hasSound.set(info?.hasSound === true);
      const layers = (info?.waveLayers ?? []).filter((l) => l === "voice" || l === "music" || l === "effects");
      soundLaneCount.set(layers.length > 0 ? layers.length : info?.hasSound === true ? 1 : 0);
    });
    const offReload = dollyClient.onProjectReloaded((res) => {
      if (res !== null && typeof res.frames === "number") {
        applyOpenResult(res);
      }
    });
    cleanup(() => {
      offTick();
      offAudio();
      offReload();
    });
  });

  // Standalone DSL playback loop (pure-Rust `VvMotionStage`, only used for non-`dollyTsx` projects).
  const standalonePlaying = computed(() => playing() && onVideoRoute() && !isDollyTsx());
  let standaloneLastMs = Date.now();
  effect(() => {
    if (!standalonePlaying()) return;
    standaloneLastMs = Date.now();
    const wav = untracked(project)?.audioWav;
    if (wav && untracked(rate) === 1) {
      void api.host.playAudio({ path: wav, position: untracked(currentTime) }).catch((err: unknown) => reportIgnored("video.playAudio", err));
    }
    cleanup(() => {
      if (wav) {
        void api.host.stopAudio().catch((err: unknown) => reportIgnored("video.stopAudio", err));
      }
    });
  });
  useInterval(
    () => {
      const wav = untracked(project)?.audioWav;
      const now = Date.now();
      const dt = Math.min(0.1, Math.max(0, (now - standaloneLastMs) / 1000));
      standaloneLastMs = now;
      const dur = untracked(durationSecs);
      let next = untracked(currentTime) + dt * untracked(rate);
      if (next >= dur) {
        if (untracked(looping)) {
          next = dur > 0 ? next % dur : 0;
          if (wav && untracked(rate) === 1) {
            void api.host.playAudio({ path: wav, position: next }).catch((err: unknown) => reportIgnored("video.loopPlayAudio", err));
          }
        } else {
          next = dur;
          playing.set(false);
        }
      }
      currentTime.set(next);
    },
    FRAME_TICK_MS,
    standalonePlaying,
  );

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
      void refreshCatalogAndRoot();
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
      editorOpen.set(true);
      rememberVideoProject(snap.root, snap.name);
      void refreshCatalogAndRoot();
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
      if (refreshed.engineKind === "dollyTsx") {
        const reloaded = await dollyClient.reload();
        if (reloaded) applyOpenResult(reloaded);
      }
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

  const saveFramePng = async () => {
    try {
      const res = await dollyClient.saveFramePng();
      toast(t("web.video.inspector.exportedToast", { path: res.path }));
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const copyFramePng = async () => {
    try {
      await dollyClient.copyFramePng();
      toast(t("web.video.studio.copiedFrameToast"));
    } catch (err) {
      toast(reasonOf(err), "bad");
    }
  };

  const seekDollyFrame = (frame: number, fetchOutline = false) => {
    const maxFrame = Math.max(0, untracked(totalFrames) - 1);
    const clamped = Math.max(0, Math.min(maxFrame, Math.round(frame)));
    const curFps = Math.max(1, untracked(fps));
    currentFrame.set(clamped);
    currentTime.set(clamped / curFps);
    void dollyClient.seek({ frame: clamped, fetchOutline }).then((res) => {
      if (!res) return;
      if (typeof res.drawMs === "number") lastDrawMs.set(res.drawMs);
      if (res.outline?.nodes) outlineNodes.set(res.outline.nodes);
    });
  };

  const seekTo = (nextSecs: number) => {
    const clamped = clampTime(nextSecs, untracked(durationSecs));
    currentTime.set(clamped);
    if (untracked(isDollyTsx)) {
      const targetFrame = Math.round(clamped * untracked(fps));
      seekDollyFrame(targetFrame, true);
      return;
    }
    const wav = untracked(project)?.audioWav;
    if (wav && untracked(playing) && untracked(rate) === 1) {
      void api.host.playAudio({ path: wav, position: clamped }).catch((err: unknown) => reportIgnored("video.seekPlayAudio", err));
    }
  };

  const togglePlay = () => {
    if (untracked(isDollyTsx)) {
      if (untracked(playing)) {
        playing.set(false);
        void dollyClient.pause().then((res) => {
          if (res?.outline?.nodes) outlineNodes.set(res.outline.nodes);
        });
      } else {
        playing.set(true);
        void dollyClient.play();
      }
      return;
    }
    const dur = untracked(durationSecs);
    if (!untracked(playing) && untracked(currentTime) >= dur - 0.01) {
      currentTime.set(0);
    }
    playing.set(!untracked(playing));
  };

  const replay = () => {
    if (untracked(isDollyTsx)) {
      seekDollyFrame(0, false);
      playing.set(true);
      void dollyClient.play();
      return;
    }
    currentTime.set(0);
    playing.set(true);
  };

  const handleStepFrame = (delta: number) => {
    if (untracked(isDollyTsx)) {
      if (untracked(playing)) {
        playing.set(false);
        void dollyClient.pause();
      }
      seekDollyFrame(untracked(currentFrame) + delta, true);
      return;
    }
    playing.set(false);
    currentTime.set(stepFrame(untracked(currentTime), delta, untracked(fps), untracked(durationSecs)));
  };

  const toggleLoop = () => {
    const next = !untracked(looping);
    looping.set(next);
    if (untracked(isDollyTsx)) {
      void dollyClient.setLoop({ enabled: next, start: untracked(loopStart), end: untracked(loopEnd) });
    }
  };

  const clearLoopRange = () => {
    loopStart.set(null);
    loopEnd.set(null);
    if (untracked(isDollyTsx)) {
      void dollyClient.setLoop({ enabled: untracked(looping), clearRange: true });
    }
  };

  const toggleMute = () => {
    const next = !untracked(muted);
    muted.set(next);
    if (untracked(isDollyTsx)) {
      void dollyClient.setMuted(next);
    }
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

  // Keyboard shortcuts while on `/video`: Cmd+S saves; Space/Left/Right control Dolly Studio playback.
  effect(() => {
    if (!onVideoRoute()) return;
    const offSave = keymap.bind(
      "mod+s",
      () => {
        if (untracked(dirty)) void saveCurrentFile();
      },
      { when: "always" },
    );
    const offSpace = keymap.bind(
      "space",
      () => {
        if (untracked(project) && !untracked(newDialogOpen)) togglePlay();
      },
      { when: "notEditing" },
    );
    const offLeft = keymap.bind(
      "left",
      () => {
        if (untracked(project) && !untracked(newDialogOpen)) handleStepFrame(-1);
      },
      { when: "notEditing" },
    );
    const offRight = keymap.bind(
      "right",
      () => {
        if (untracked(project) && !untracked(newDialogOpen)) handleStepFrame(1);
      },
      { when: "notEditing" },
    );
    return () => {
      offSave();
      offSpace();
      offLeft();
      offRight();
    };
  });

  const NativeMotionStage = nativeMotionStageComponent();

  return (
    <View testID="video-page" class="min-h-0 min-w-0 flex-1 flex-col bg-page">
      <VideoTopBar
        active={onVideoRoute()}
        project={project()}
        recent={knownProjects()}
        activeFile={activeFile()}
        dirty={dirty()}
        saving={saving()}
        exporting={exporting()}
        editorOpen={editorOpen()}
        zoomMode={zoomMode()}
        showBoxes={showBoxes()}
        showSafe={showSafe()}
        onBackToGallery={backToGallery}
        onOpenFolder={() => void pickAndOpenFolder()}
        onNewProject={openNewProjectDialog}
        onInitManifest={() => void initCurrentManifest()}
        onSelectRecent={(root) => void openProjectRoot(root)}
        onRefresh={() => {
          const proj = untracked(project);
          if (!proj) {
            void refreshCatalogAndRoot();
          } else if (proj.engineKind === "dollyTsx") {
            void dollyClient.reload().then((res) => {
              if (res) applyOpenResult(res);
            });
          } else {
            void openProjectRoot(proj.root);
          }
        }}
        onReveal={() => {
          const r = untracked(project)?.root;
          if (r) void api.host.reveal(r);
        }}
        onSave={() => void saveCurrentFile()}
        onExportMp4={() => void exportProjectMp4()}
        onExportSvg={() => void exportCurrentFrameSvg()}
        onSaveFramePng={() => void saveFramePng()}
        onCopyFramePng={() => void copyFramePng()}
        onZoomModeChange={(mode) => zoomMode.set(mode)}
        onToggleBoxes={() => showBoxes.set(!untracked(showBoxes))}
        onToggleSafe={() => showSafe.set(!untracked(showSafe))}
        onToggleEditor={() => editorOpen.set(!untracked(editorOpen))}
      />

      <If
        when={project()}
        else={
          <DollyGallery
            projects={catalogProjects()}
            recent={knownProjects()}
            activeRoot={null}
            dark={isDark()}
            loading={loading()}
            onOpenCatalogProject={openCatalogProject}
            onOpenRecentRoot={(root) => void openProjectRoot(root)}
            onNewProject={openNewProjectDialog}
            onOpenFolder={() => void pickAndOpenFolder()}
            onRefreshCatalog={() => void refreshCatalogAndRoot()}
          />
        }
      >
        {(proj) => (
          <If
            when={isDollyTsx()}
            else={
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
                    continuousTimeline={false}
                    scenes={proj().scenes}
                    audioTracks={proj().audioTracks}
                    onTogglePlay={togglePlay}
                    onReplay={replay}
                    onStepFrame={handleStepFrame}
                    onSeek={seekTo}
                    onCycleRate={cycleRate}
                    onToggleLoop={toggleLoop}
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
            }
          >
            {/* Full Native Dolly Studio Workspace */}
            <View testID="video-dolly-studio" class="min-h-0 min-w-0 flex-1 flex-row">
              <View class="min-h-0 min-w-0 flex-1 flex-col bg-page">
                <View testID="video-stage-viewport" class="min-h-0 flex-1 overflow-hidden bg-side">
                  <NativeDollyViewport
                    testID="video-dolly-viewport"
                    showBoxes={showBoxes()}
                    showIds={showBoxes()}
                    showSafe={showSafe()}
                    opening={studioOpening()}
                    dark={isDark()}
                    selectedId={selectedNodeId()}
                    zoomMode={zoomMode()}
                    onSelect={({ id }) => {
                      selectedNodeId.set(id);
                      if (id !== null) {
                        editorOpen.set(true);
                        inspectorTab.set("inspector");
                      }
                    }}
                    onTargetWidth={({ width }) => {
                      if (width > 0 && width !== untracked(targetWidth)) {
                        targetWidth.set(width);
                        void dollyClient.seek({ width, fetchOutline: false });
                      }
                    }}
                    onResetZoom={() => zoomMode.set("fit")}
                    class="h-full w-full"
                  />
                </View>

                <View testID="video-studio-transport" class="shrink-0 flex-col border-t border-line bg-elevated">
                  <View class="h-9 flex-row items-center justify-between gap-2 border-b border-line px-3">
                    <View class="flex-row items-center gap-1">
                      <IconButton
                        testid="video-play-btn"
                        icon={playing() ? "stop" : "play"}
                        label={playing() ? t("web.video.timeline.pause") : t("web.video.timeline.play")}
                        size={14}
                        onClick={togglePlay}
                      />
                      <IconButton testid="video-replay-btn" icon="refresh" label={t("web.video.timeline.replay")} size={14} onClick={replay} />
                      <IconButton
                        testid="video-step-back-btn"
                        icon="previous"
                        label={t("web.video.timeline.stepBack")}
                        size={14}
                        onClick={() => handleStepFrame(-1)}
                      />
                      <IconButton
                        testid="video-step-fwd-btn"
                        icon="next"
                        label={t("web.video.timeline.stepForward")}
                        size={14}
                        onClick={() => handleStepFrame(1)}
                      />
                      <Button size="compact" tone={looping() ? "plain" : "quiet"} testID="video-loop-btn" onPress={toggleLoop}>
                        {t("web.video.timeline.loop")}
                      </Button>
                      <If when={loopStart() !== null && loopEnd() !== null}>
                        <Button size="compact" tone="quiet" testID="video-clear-loop-btn" onPress={clearLoopRange}>
                          {t("web.video.studio.clearLoop")}
                        </Button>
                      </If>
                      <Button size="compact" tone={muted() ? "quiet" : "plain"} icon="audio" testID="video-mute-btn" onPress={toggleMute}>
                        {muted() ? t("web.video.studio.muted") : t("web.video.studio.sound")}
                      </Button>
                      <If when={hasSound()}>
                        <View class="h-5 w-20 overflow-hidden rounded border border-line bg-side px-1">
                          <NativeDollyMiniWave layer="master" color={token("accent")} class="h-full w-full" />
                        </View>
                      </If>
                    </View>

                    <View class="flex-row items-center gap-2">
                      <Text testID="video-timecode" class="font-mono text-xs font-medium text-ink tabular-nums">
                        {`${formatTimecode(currentTime(), fps())} / ${formatTimecode(durationSecs(), fps())}`}
                      </Text>
                      <Text class="font-mono text-2xs text-muted tabular-nums">{`F${currentFrame()}/${totalFrames()}`}</Text>
                      <If when={lastDrawMs() !== null}>
                        <View class="rounded bg-side px-1.5 py-0.5">
                          <Text class="font-mono text-2xs text-faint tabular-nums">{`${(lastDrawMs() ?? 0).toFixed(1)}ms`}</Text>
                        </View>
                      </If>
                    </View>

                    <View class="flex-row items-center gap-1">
                      <Button
                        size="compact"
                        tone="quiet"
                        testID="video-tl-zoom-out"
                        onPress={() => timelineZoom.set(Math.max(1, Number((untracked(timelineZoom) / 1.5).toFixed(2))))}
                      >
                        -
                      </Button>
                      <Text class="w-10 text-center font-mono text-2xs text-muted tabular-nums">{`${timelineZoom().toFixed(1)}x`}</Text>
                      <Button
                        size="compact"
                        tone="quiet"
                        testID="video-tl-zoom-in"
                        onPress={() => timelineZoom.set(Math.min(64, Number((untracked(timelineZoom) * 1.5).toFixed(2))))}
                      >
                        +
                      </Button>
                    </View>
                  </View>

                  <If when={proj().scenes.length > 0}>
                    <View class="h-7 flex-row items-center gap-2 border-b border-line bg-side px-3">
                      <Text class="shrink-0 text-2xs font-medium text-faint">{t("web.video.timeline.sceneTrack")}</Text>
                      <Scroll horizontal class="min-w-0 flex-1">
                        <View class="flex-row items-center gap-1">
                          <Each of={proj().scenes} key={(s) => s.id}>
                            {(scene) => {
                              const active = () => currentTime() >= scene().startSecs - 0.02 && currentTime() < scene().startSecs + scene().durationSecs;
                              return (
                                <View
                                  role="button"
                                  testID={`video-track-scene-${scene().id}`}
                                  onPress={() => handleSelectScene(scene())}
                                  class={`cursor-pointer rounded border px-2 py-0.5 ${active() ? "border-accent bg-ok-soft" : "border-line bg-page hover:bg-hover"}`}
                                >
                                  <Text class={`font-mono text-2xs ${active() ? "font-semibold text-accent" : "text-ink"}`}>{scene().label}</Text>
                                </View>
                              );
                            }}
                          </Each>
                        </View>
                      </Scroll>
                    </View>
                  </If>

                  <NativeDollyTimeline
                    testID="video-dolly-timeline"
                    frame={currentFrame()}
                    totalFrames={totalFrames()}
                    fps={fps()}
                    playing={playing()}
                    muted={muted()}
                    loopEnabled={looping()}
                    loopStart={loopStart()}
                    loopEnd={loopEnd()}
                    soundMixing={soundMixing()}
                    dark={isDark()}
                    zoom={timelineZoom()}
                    onScrubStart={() => void dollyClient.scrubStart()}
                    onSeek={({ frame }) => seekDollyFrame(frame, false)}
                    onScrubEnd={({ frame }) => {
                      void dollyClient.scrubEnd(frame);
                      void dollyClient.outline(frame).then((o) => {
                        if (o?.nodes) outlineNodes.set(o.nodes);
                      });
                    }}
                    onSetLoopRange={({ start, end, enabled }) => {
                      loopStart.set(start);
                      loopEnd.set(end);
                      looping.set(enabled);
                      void dollyClient.setLoop({ enabled, start, end });
                    }}
                    onZoomChange={({ zoom }) => timelineZoom.set(zoom)}
                    onSelectProblem={() => {
                      editorOpen.set(true);
                      inspectorTab.set("activity");
                      void refreshActivity();
                    }}
                    class={timelineHeightClass()}
                  />
                </View>
              </View>

              <If when={editorOpen()}>
                <DollyInspector
                  tab={inspectorTab()}
                  onTabChange={(next) => inspectorTab.set(next)}
                  outlineNodes={outlineNodes()}
                  selectedNodeId={selectedNodeId()}
                  onSelectNode={(id) => selectedNodeId.set(id)}
                  files={proj().files}
                  activeFile={activeFile()}
                  draftSource={draftSource()}
                  dirty={dirty()}
                  onSelectFile={handleSelectFile}
                  onDraftChange={(val) => draftSource.set(val)}
                  onSave={() => void saveCurrentFile()}
                  looks={activityLooks()}
                  logs={activityLogs()}
                  onSeekSeconds={seekTo}
                  onRefreshActivity={() => void refreshActivity()}
                />
              </If>
            </View>
          </If>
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
