import { computed, effect, nativeComponent, Scroll, signal, Text, untracked, View, type Accessor, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { createLogger, LOCAL_USER_PARTICIPANT, type Note, type NoteId, type NotePresence, type WhiteboardMeetingTemplateId } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { TextInput } from "../../design/Field";
import { useDesignHost } from "../../design/host";
import { IconButton } from "../../design/IconButton";
import { Dot } from "../../design/Tag";
import { toast } from "../../design/toasts";
import { tone } from "../../design/tone";
import { createAct } from "../../infra/act";
import { api } from "../../infra/api";
import { asJsonObject, encodeJsonFile, jsonNum, jsonStr, parseJsonObject, type JsonObject } from "../../infra/base/json";
import { useSessionsSlice } from "../../infra/frame";
import { readHostParams } from "../../infra/hostParams";
import { useLiveVoice } from "../../infra/liveVoice";
import { openVoiceHud, voiceHudOpen, voiceHudState } from "../../infra/state/voiceHud";
import { isVdpEnabled, useVdpNode, VdpAnchor } from "../../infra/vdpProbe";
import { CollaboratorCursor, filterRemotePresences } from "./PresenceBadges";
import { type NotePresenceHandle, useNotePresence } from "./store";
import { saveTextFile, useNoteDirectory } from "./views/noteFiles";

const BOARD_FILE_PATH = "structure/board.json";

interface NativeBoardElementBounds {
  readonly id: string;
  readonly x: number;
  readonly y: number;
  readonly w: number;
  readonly h: number;
  readonly container: boolean;
}

interface NativeBoardMetaEvent {
  readonly ready: boolean;
  readonly error?: string | undefined;
  readonly isBlank: boolean;
  readonly elements: readonly NativeBoardElementBounds[];
}

interface WhiteboardViewportProps {
  readonly active: boolean;
  readonly noteId: string;
  readonly title: string;
  readonly seq: number;
  readonly reloadKey: number;
  readonly version?: number | undefined;
  readonly readOnly: boolean;
  readonly livePhase: string;
  readonly liveMuted: boolean;
  readonly liveLabel: string;
  readonly askLabel: string;
}

interface WhiteboardViewportEvents {
  readonly openChat: { readonly noteId: string; readonly selectedIds: readonly string[] };
  readonly startLiveVoice: { readonly noteId: string };
  readonly boardSelection: { readonly selectedIds: readonly string[] };
  readonly viewportChange: { readonly panX: number; readonly panY: number; readonly zoom: number };
  readonly boardMeta: NativeBoardMetaEvent;
}

const NativeWhiteboardViewport = nativeComponent<WhiteboardViewportProps, WhiteboardViewportEvents>("vv.whiteboard-viewport", {
  props: ["active", "noteId", "title", "seq", "reloadKey", "version", "readOnly", "livePhase", "liveMuted", "liveLabel", "askLabel"],
  events: ["openChat", "startLiveVoice", "boardSelection", "viewportChange", "boardMeta"],
});

const STARTER_TEMPLATES: readonly { readonly id: WhiteboardMeetingTemplateId; readonly dot: "water" | "leaf" | "wheat" | "berry" }[] = [
  { id: "architecture", dot: "water" },
  { id: "kickoff", dot: "leaf" },
  { id: "brainstorm", dot: "wheat" },
  { id: "retro", dot: "berry" },
];

function templateName(id: WhiteboardMeetingTemplateId): string {
  switch (id) {
    case "architecture":
      return t("web.note.whiteboard.meeting.templates.architecture.name");
    case "kickoff":
      return t("web.note.whiteboard.meeting.templates.kickoff.name");
    case "brainstorm":
      return t("web.note.whiteboard.meeting.templates.brainstorm.name");
    case "retro":
      return t("web.note.whiteboard.meeting.templates.retro.name");
  }
}

export interface WhiteboardViewerProps {
  readonly note: Note;
  readonly version?: number | undefined;
  readonly presence?: NotePresenceHandle | undefined;
  readonly onOpenChat?: (() => void) | undefined;
  readonly onRefresh?: (() => void) | undefined;
  readonly frameClass?: string | undefined;
}

function peerCursorPosition(
  peer: NotePresence,
  elementsById: ReadonlyMap<string, NativeBoardElementBounds>,
  cam: { readonly panX: number; readonly panY: number; readonly zoom: number },
  stage: { readonly w: number; readonly h: number },
): { readonly left?: number; readonly right?: number; readonly top: number; readonly flipLeft: boolean } {
  const targetId = peer.selector ?? peer.nodeId;
  const el = targetId !== undefined ? elementsById.get(targetId) : undefined;
  const x = el?.x ?? peer.x ?? 120;
  const y = el?.y ?? peer.y ?? 120;
  const w = el?.w ?? peer.w ?? 200;
  const h = el?.h ?? peer.h ?? 100;
  const isContainer = el?.container === true;
  const wx = isContainer ? x + Math.min(w - 24, Math.max(120, w * 0.72)) : x + w * 0.58;
  const wy = isContainer ? y + 20 : y + h - 10;
  const sx = wx * cam.zoom + cam.panX;
  const sy = wy * cam.zoom + cam.panY;
  const top = Math.round(Math.max(52, Math.min(stage.h - 76, sy)));
  const flipLeft = sx > stage.w - 280;
  if (flipLeft) {
    const right = Math.round(Math.max(16, Math.min(stage.w - 280, stage.w - sx)));
    return { right, top, flipLeft: true };
  }
  return {
    left: Math.round(Math.max(16, sx)),
    top,
    flipLeft: false,
  };
}

export function WhiteboardView(props: WhiteboardViewerProps) {
  if (readHostParams().globalShell) {
    return <DesktopNativeWhiteboard {...props} />;
  }
  return <WhiteboardHeadlessFallback {...props} />;
}

/**
 * Primary desktop Metal whiteboard surface: `structure/board.json` is fetched and decoded
 * strictly once in Rust (`vv.whiteboard-viewport`), which pushes compact layout bounds and
 * camera updates back for overlays and VDP anchors.
 */
function DesktopNativeWhiteboard(props: WhiteboardViewerProps) {
  const reloadKey = signal(0);
  const starterDismissed = signal(false);
  const stageSize = signal({ w: 1180, h: 740 });
  const liveCamera = signal<{ readonly panX: number; readonly panY: number; readonly zoom: number }>({ panX: 36, panY: 64, zoom: 1 });
  const boardMeta = signal<NativeBoardMetaEvent>({ ready: false, isBlank: false, elements: [] });
  const pageActive = useDesignHost().useActive();
  const act = createAct();
  const sessionsSlice = useSessionsSlice();
  const presence =
    props.presence ??
    useNotePresence(() => props.note.id, {
      enabled: () => props.version === undefined,
    });
  const liveVoice = useLiveVoice({
    id: () => `wb-meeting-${props.note.id}`,
    onError: (why) => toast(why, "bad"),
  });

  effect(() => {
    void props.note.id;
    void props.version;
    starterDismissed.set(false);
    boardMeta.set({ ready: false, isBlank: false, elements: [] });
  });

  const liveHudLabel = () => {
    const s = liveVoice.state();
    if (s.phase === "live" && s.muted) return t("web.note.whiteboard.meeting.statusMuted");
    if (s.phase === "connecting") return t("web.voice.moss.connecting");
    if (s.phase === "reconnecting") return t("web.voice.moss.reconnecting");
    return t("web.note.whiteboard.meeting.liveVoice");
  };

  const elementsById = computed(() => {
    const map = new Map<string, NativeBoardElementBounds>();
    for (const el of boardMeta().elements) {
      map.set(el.id, el);
    }
    return map;
  });

  const badgePeers = computed(() => {
    const out: (NotePresence & { readonly hideLabel?: boolean })[] = [];
    const seen = new Set<string>();
    for (const peer of filterRemotePresences(presence.peers(), LOCAL_USER_PARTICIPANT)) {
      out.push({ ...peer, hideLabel: true });
      seen.add(peer.id);
    }
    for (const sess of sessionsSlice()?.sessions ?? []) {
      if (sess.freeUser === true || sess.phase._tag !== "working") continue;
      const id = sess.profile ?? sess.id;
      if (seen.has(id)) continue;
      out.push({
        id,
        name: sess.name,
        color: "coral",
        kind: "cursor",
        x: 120,
        y: 120,
        updatedAt: 0,
        hideLabel: true,
      });
      seen.add(id);
    }
    return out;
  });

  let emptyStarterRef: ViewRef | undefined;
  useVdpNode({
    testId: "wb-empty-starter",
    role: "region",
    getRef: () => emptyStarterRef,
  });

  const runQuickStarter = (template: WhiteboardMeetingTemplateId) => {
    if (props.version !== undefined || act.busy()) return;
    void act.run(async () => {
      const res = await api.note.canvas.applyTemplate({ id: props.note.id, template, mode: "apply" });
      toast(t("web.note.whiteboard.meeting.templates.appliedToast", { name: templateName(template), n: res.frameIds.length }), "info");
    });
  };

  return (
    <View testID="whiteboard-view" class="relative min-h-0 min-w-0 flex-1 overflow-hidden bg-transparent">
      <View
        onLayout={(e) => {
          const { width, height } = e.bounds.size;
          if (width > 120 && height > 120) {
            stageSize.set({ w: width, h: height });
          }
        }}
        class="relative min-h-0 min-w-0 flex-1 overflow-hidden"
      >
        <NativeWhiteboardViewport
          testID="wb-metal-slot"
          class="min-h-0 min-w-0 flex-1"
          active={pageActive()}
          noteId={props.note.id}
          title={props.note.title}
          seq={props.note.seq}
          reloadKey={reloadKey()}
          version={props.version}
          readOnly={props.version !== undefined}
          livePhase={liveVoice.state().phase}
          liveMuted={liveVoice.state().muted}
          liveLabel={liveHudLabel()}
          askLabel={t("web.note.whiteboard.chatWithOrchestrator")}
          onOpenChat={() => {
            props.onOpenChat?.();
          }}
          onStartLiveVoice={() => {
            if (liveVoice.active()) {
              if (!voiceHudOpen()) {
                openVoiceHud();
              } else if (liveVoice.state().phase === "live") {
                void liveVoice.toggleMute();
              }
              return;
            }
            if (voiceHudState().phase !== "idle") {
              openVoiceHud();
              return;
            }
            void liveVoice.start();
          }}
          onViewportChange={(cam) => {
            liveCamera.set(cam);
          }}
          onBoardMeta={(meta) => {
            boardMeta.set(meta);
          }}
        />
        <If when={boardMeta().error !== undefined}>
          <View testID="wb-load-error" class="absolute inset-0 z-10 items-center justify-center gap-3 bg-side p-6">
            <Text class="max-w-md text-center text-xs text-berry">{boardMeta().error}</Text>
            <Button size="compact" icon="retry" testID="wb-retry" onPress={() => reloadKey.set(untracked(reloadKey) + 1)}>
              {t("web.base.dashboard.retro.retry")}
            </Button>
          </View>
        </If>
      </View>
      <If when={badgePeers().length > 0}>
        <Each of={badgePeers()} key={(peer) => peer.id}>
          {(peer) => {
            const pos = () => peerCursorPosition(peer(), elementsById(), liveCamera(), stageSize());
            return (
              <CollaboratorCursor
                peer={peer()}
                testIdPrefix="whiteboard-presence-badge"
                flipLeft={pos().flipLeft}
                class="pointer-events-none absolute z-30"
                style={pos().flipLeft ? { right: pos().right, top: pos().top } : { left: pos().left, top: pos().top }}
              />
            );
          }}
        </Each>
      </If>
      <If when={boardMeta().ready && boardMeta().error === undefined && props.version === undefined && boardMeta().isBlank && !starterDismissed()}>
        <View class="pointer-events-none absolute right-4 bottom-18 left-4 z-20 items-center">
          <View
            ref={(el) => {
              emptyStarterRef = el;
            }}
            testID="wb-empty-starter"
            class="pointer-events-auto max-w-2xl gap-2 rounded-xl border border-line bg-elevated px-3.5 py-2.5 shadow-float"
          >
            <View class="flex-row items-center justify-between gap-3">
              <Text class="text-xs font-semibold text-ink">{t("web.note.whiteboard.meeting.templates.emptyStarterTitle")}</Text>
              <View class="flex-row items-center gap-2">
                <Text class="text-2xs text-muted">{t("web.note.whiteboard.meeting.templates.emptyStarterHint")}</Text>
                <IconButton
                  icon="close"
                  size={12}
                  label={t("web.note.canvas.close")}
                  testid="wb-empty-starter-dismiss"
                  onClick={() => starterDismissed.set(true)}
                />
              </View>
            </View>
            <View class="flex-row flex-wrap items-center gap-1.5">
              <Each of={STARTER_TEMPLATES} key={(item) => item.id}>
                {(item) => (
                  <Button size="compact" tone="plain" testID={`wb-empty-tpl-${item().id}`} disabled={act.busy()} onPress={() => runQuickStarter(item().id)}>
                    <View class="flex-row items-center gap-1.5">
                      <Dot tone={item().dot} size={6} ring={false} />
                      <Text class="text-xs text-ink">{templateName(item().id)}</Text>
                    </View>
                  </Button>
                )}
              </Each>
            </View>
          </View>
        </View>
      </If>
      <If when={isVdpEnabled()}>
        <Each of={boardMeta().elements} key={(el) => el.id}>
          {(el) => <VdpAnchor testId={`wb-el-${el().id}`} role="graphics-object" />}
        </Each>
      </If>
    </View>
  );
}

interface HeadlessElement {
  readonly id: string;
  readonly type: string;
  readonly shape?: string | undefined;
  readonly title?: string | undefined;
  readonly label?: string | undefined;
  readonly text?: string | undefined;
}

interface HeadlessBoardDoc {
  readonly version: number;
  readonly grid: string | boolean;
  readonly viewport: { readonly x: number; readonly y: number; readonly zoom: number };
  readonly elements: Record<string, JsonObject>;
}

const whiteboardLog = createLogger("note.whiteboard");

function parseHeadlessElement(elKey: string, rawEl: JsonObject[string]): HeadlessElement | undefined {
  const obj = asJsonObject(rawEl);
  const id = obj ? jsonStr(obj, "id") : undefined;
  const type = obj ? jsonStr(obj, "type") : undefined;
  if (!obj || !id || !type) {
    whiteboardLog.warn("ignored malformed headless board element", { elKey });
    return undefined;
  }
  return {
    id,
    type,
    shape: jsonStr(obj, "shape"),
    title: jsonStr(obj, "title"),
    label: jsonStr(obj, "label"),
    text: jsonStr(obj, "text"),
  };
}

function parseHeadlessDoc(raw: string | undefined): HeadlessBoardDoc {
  const empty: HeadlessBoardDoc = { version: 1, grid: "architectural", viewport: { x: 0, y: 0, zoom: 1 }, elements: {} };
  const data = raw ? parseJsonObject(raw) : undefined;
  if (!data) return empty;
  const elements: Record<string, JsonObject> = {};
  const rawElements = asJsonObject(data.elements);
  if (rawElements) {
    for (const [k, v] of Object.entries(rawElements)) {
      const el = asJsonObject(v);
      if (el) elements[k] = el;
    }
  }
  const vp = asJsonObject(data.viewport);
  return {
    version: jsonNum(data, "version") ?? 1,
    grid: typeof data.grid === "string" || typeof data.grid === "boolean" ? data.grid : "architectural",
    viewport: {
      x: (vp ? jsonNum(vp, "x") : undefined) ?? 0,
      y: (vp ? jsonNum(vp, "y") : undefined) ?? 0,
      zoom: (vp ? jsonNum(vp, "zoom") : undefined) ?? 1,
    },
    elements,
  };
}

function labelOfElement(el: HeadlessElement): string {
  return el.title ?? el.label ?? el.text ?? "";
}

function escapeXml(value: string): string {
  return value.replace(/&/gu, "&amp;").replace(/</gu, "&lt;").replace(/>/gu, "&gt;").replace(/"/gu, "&quot;");
}

function buildHeadlessSvg(title: string, items: readonly HeadlessElement[]): string {
  const ink = escapeXml(tone("ink"));
  const page = escapeXml(tone("page"));
  const texts = items.map((el, i) => `<text x="32" y="${64 + i * 28}" font-size="14" fill="${ink}">${escapeXml(labelOfElement(el) || el.id)}</text>`).join("");
  const height = Math.max(240, 96 + items.length * 28);
  return `<svg xmlns="http://www.w3.org/2000/svg" width="800" height="${height}" viewBox="0 0 800 ${height}"><title>${escapeXml(title)}</title><rect width="100%" height="100%" fill="${page}"/>${texts}</svg>`;
}

/** Lightweight fallback rendered only in headless non-GPUI JS unit tests (`globalShell === false`). */
function WhiteboardHeadlessFallback(props: WhiteboardViewerProps) {
  const reloadKey = signal(0);
  const { client, snapshot } = useNoteDirectory(
    () => props.note.id,
    () => props.version,
    () => reloadKey(),
  );
  const presence =
    props.presence ??
    useNotePresence(() => props.note.id, {
      enabled: () => props.version === undefined,
    });
  const act = createAct();
  const selectedIds = signal<readonly string[]>([]);
  const inspectorOpen = signal(false);
  const labelDraft = signal("");
  const lastKey = signal<string | undefined>(undefined);
  const undoStack = signal<readonly HeadlessBoardDoc[]>([]);
  const readOnly = () => props.version !== undefined;
  const seq = () => (snapshot().seq > 0 ? snapshot().seq : props.note.seq);
  const boardDoc: Accessor<HeadlessBoardDoc> = computed(() => parseHeadlessDoc(snapshot().contents.get(BOARD_FILE_PATH)?.content));
  const peers = computed(() => filterRemotePresences(presence.peers(), LOCAL_USER_PARTICIPANT));

  const elements = computed((): HeadlessElement[] => {
    const out: HeadlessElement[] = [];
    for (const [elKey, rawEl] of Object.entries(boardDoc().elements)) {
      const el = parseHeadlessElement(elKey, rawEl);
      if (el) out.push(el);
    }
    return out;
  });

  const selectedElement = computed(() => {
    const first = selectedIds()[0];
    return first ? elements().find((e) => e.id === first) : undefined;
  });

  effect(() => {
    const el = selectedElement();
    const key = el ? `${el.id}:${seq()}` : undefined;
    if (key !== untracked(() => lastKey())) {
      lastKey.set(key);
      labelDraft.set(el ? labelOfElement(el) : "");
    }
  });

  const selectIds = (ids: readonly string[]) => {
    selectedIds.set(ids);
    const firstId = ids[0];
    if (!firstId) {
      presence.clear(LOCAL_USER_PARTICIPANT);
      return;
    }
    presence.publish({
      id: LOCAL_USER_PARTICIPANT,
      name: t("web.note.blocks.user"),
      color: "blue",
      kind: "selection",
      path: BOARD_FILE_PATH,
      nodeId: firstId,
      selector: firstId,
      selectedIds: [...ids],
    });
  };

  const writeDoc = (nextDoc: HeadlessBoardDoc, summary: string) =>
    act.run(() => client().writeFiles([{ path: BOARD_FILE_PATH, content: encodeJsonFile(nextDoc), mime: "application/json" }], { summary }));

  const addNode = () => {
    if (readOnly()) return;
    const cur = untracked(boardDoc);
    const id: NoteId | string = `n-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
    const payload = {
      id,
      type: "shape",
      shape: "card",
      x: 120,
      y: 120,
      w: 196,
      h: 120,
      title: t("web.note.whiteboard.card"),
      fill: "sun",
    };
    const nextDoc: HeadlessBoardDoc = { ...cur, elements: { ...cur.elements, [id]: payload } };
    undoStack.set([...untracked(undoStack), cur]);
    selectedIds.set([id]);
    void writeDoc(nextDoc, `Add node ${id}`);
  };

  const runUndo = () => {
    if (readOnly()) return;
    const stack = untracked(undoStack);
    const prevDoc = stack[stack.length - 1];
    if (prevDoc === undefined) return;
    undoStack.set(stack.slice(0, -1));
    void writeDoc(prevDoc, "Undo whiteboard edit");
  };

  const fitView = () => {
    if (readOnly()) return;
    const cur = untracked(boardDoc);
    void writeDoc({ ...cur, viewport: { x: 0, y: 0, zoom: 1 } }, "Fit view");
  };

  const saveLabel = () => {
    if (readOnly()) return;
    const el = selectedElement();
    if (!el) return;
    const cur = untracked(boardDoc);
    const textVal = labelDraft().trim();
    const existing = cur.elements[el.id] ?? { id: el.id };
    const updatedEl =
      el.type === "container" || (el.type === "shape" && (el.title !== undefined || el.shape === "card"))
        ? { ...existing, title: textVal }
        : { ...existing, label: textVal };
    undoStack.set([...untracked(undoStack), cur]);
    void writeDoc({ ...cur, elements: { ...cur.elements, [el.id]: updatedEl } }, `Update ${el.id}`);
  };

  const exportSvg = () => {
    const safeBase = (props.note.title.trim() || "whiteboard").replace(/[\\/:*?"<>|]/gu, "-");
    const svg = buildHeadlessSvg(props.note.title, elements());
    void act.run(async () => {
      if (await saveTextFile(`${safeBase}.svg`, "image/svg+xml", svg)) toast(t("web.note.whiteboard.exportedSvg"));
    });
  };

  return (
    <View testID="whiteboard-view" class="relative min-h-0 min-w-0 flex-1 overflow-hidden bg-side">
      <View class="absolute top-3 right-3 left-3 z-10 min-h-10 flex-row items-center gap-1.5 rounded-lg border border-line bg-elevated px-2.5 py-1 shadow-float">
        <If when={!readOnly()}>
          <Button icon="add" testID="wb-add-node" disabled={act.busy()} onPress={addNode}>
            {t("web.note.whiteboard.sticky")}
          </Button>
          <IconButton icon="undo" label={t("web.note.whiteboard.undo")} testid="wb-undo" disabled={undoStack().length === 0 || act.busy()} onClick={runUndo} />
        </If>
        <IconButton icon="enlarge" label={t("web.note.whiteboard.fitView")} testid="wb-fit-view" disabled={act.busy()} onClick={fitView} />
        <If when={props.onRefresh}>
          <IconButton
            icon="refresh"
            label={t("web.issue.page.refresh")}
            testid="wb-refresh"
            disabled={act.busy()}
            onClick={() => {
              reloadKey.set(untracked(reloadKey) + 1);
              props.onRefresh?.();
            }}
          />
        </If>
        <View class="ml-auto flex-row items-center gap-1.5">
          <If when={peers().length > 0}>
            <View testID="wb-presence-peers" class="flex-row items-center gap-1">
              <Each of={peers()} key={(p) => p.id}>
                {(peer) => (
                  <View testID="wb-presence-peer" class="h-5 flex-row items-center gap-1 rounded-sm border border-line bg-side px-1.5">
                    <View class="size-1.5 shrink-0 rounded-full bg-accent" />
                    <Text class="max-w-28 truncate text-2xs font-medium text-ink">{peer().status ? `${peer().name} · ${peer().status}` : peer().name}</Text>
                  </View>
                )}
              </Each>
            </View>
          </If>
          <Text testID="wb-count" class="text-xs text-muted tabular-nums">
            {t("web.note.whiteboard.elements", { n: elements().length })}
          </Text>
          <View class="h-4 w-px bg-line" />
          <IconButton icon="download" label={`${t("web.base.form.save")} SVG`} testid="wb-export-svg" disabled={act.busy()} onClick={exportSvg} />
          <IconButton
            icon="edit"
            label={t("web.note.whiteboard.inspector")}
            testid="wb-inspector-toggle"
            pressed={inspectorOpen()}
            onClick={() => inspectorOpen.set(!inspectorOpen())}
          />
          <If when={props.onOpenChat}>
            <Button tone="primary" icon="idea" testID="wb-chat" onPress={() => props.onOpenChat?.()}>
              {t("web.note.whiteboard.chatWithOrchestrator")}
            </Button>
          </If>
        </View>
      </View>

      <View class="min-h-0 min-w-0 flex-1 flex-row">
        <View testID="wb-canvas" accessibilityLabel={props.note.title} class="min-h-0 min-w-0 flex-1 bg-side px-4 pt-16 pb-4">
          <If
            when={elements().length > 0}
            else={
              <View class="flex-1 items-center justify-center">
                <Text class="max-w-md text-center text-xs leading-relaxed text-muted">{t("web.note.whiteboard.emptyHint")}</Text>
              </View>
            }
          >
            <View class="flex-row flex-wrap gap-3">
              <Each of={elements()} key={(el) => el.id}>
                {(el) => {
                  const selected = () => selectedIds().includes(el().id);
                  return (
                    <View
                      role="button"
                      testID={`wb-node-${el().id}`}
                      onPress={() => selectIds([el().id])}
                      class={`min-w-40 max-w-64 gap-1 rounded-lg border p-3 ${selected() ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
                    >
                      <Text class="text-sm font-medium text-ink">{labelOfElement(el()) || el().id}</Text>
                      <Text class="font-mono text-2xs text-faint">{el().shape ?? el().type}</Text>
                    </View>
                  );
                }}
              </Each>
            </View>
          </If>
        </View>
        <If when={inspectorOpen()}>
          <View testID="wb-inspector" class="w-76 shrink-0 border-l border-line bg-page">
            <Scroll class="min-h-0 flex-1" contentClass="p-3 gap-3">
              <If
                when={selectedElement()}
                else={
                  <View class="gap-1.5">
                    <Each of={elements()} key={(el) => el.id}>
                      {(el) => (
                        <View
                          role="button"
                          testID={`wb-inspector-item-${el().id}`}
                          onPress={() => selectIds([el().id])}
                          class="h-8 flex-row items-center justify-between gap-2 rounded-md border border-line bg-side px-2.5"
                        >
                          <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{labelOfElement(el()) || el().id}</Text>
                        </View>
                      )}
                    </Each>
                  </View>
                }
              >
                {() => (
                  <View class="flex-row items-center gap-1.5">
                    <TextInput
                      testID="wb-inspector-label"
                      value={labelDraft()}
                      disabled={readOnly()}
                      onInput={(v) => labelDraft.set(v)}
                      class="min-w-0 flex-1"
                    />
                    <Button tone="primary" testID="wb-inspector-save" disabled={readOnly() || act.busy()} onPress={saveLabel}>
                      {t("web.note.whiteboard.save")}
                    </Button>
                  </View>
                )}
              </If>
            </Scroll>
          </View>
        </If>
      </View>
    </View>
  );
}
