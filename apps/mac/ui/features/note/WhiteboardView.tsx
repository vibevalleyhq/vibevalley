import { cleanup, colorScheme, computed, effect, Scroll, signal, Text, untracked, View, windowSize, type Accessor, type ViewRef } from "nsh";

import { currentLocale, t } from "@vibevalley/i18n";
import {
  LOCAL_USER_PARTICIPANT,
  type Note,
  type NoteId,
  type NotePresenceKind,
  type ViewportRect,
  type WhiteboardMeetingTemplateId,
} from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { TextInput } from "../../design/Field";
import { useDesignHost } from "../../design/host";
import { IconButton } from "../../design/IconButton";
import { Dot } from "../../design/Tag";
import { toast } from "../../design/toasts";
import { tone } from "../../design/tone";
import { createAct } from "../../infra/act";
import { api } from "../../infra/api";
import { Keyed } from "../../infra/base/dom";
import { asJsonObject, jsonNum, jsonStr, parseJsonObject, type JsonObject } from "../../infra/base/json";
import { act as hostAct } from "../../infra/bridge";
import { useSessionsSlice } from "../../infra/frame";
import { readHostParams } from "../../infra/hostParams";
import { setNativeCanvasLease } from "../../infra/state/voiceHud";
import { isVdpEnabled, useVdpNode, VdpAnchor } from "../../infra/vdpProbe";
import {
  whiteboardNative,
  type VvWhiteboardBatchEvent,
  type VvWhiteboardCursorEvent,
  type VvWhiteboardExportEvent,
  type VvWhiteboardSelectionEvent,
  type VvWhiteboardViewportEvent,
} from "../../infra/whiteboard";
import { CollaboratorCursor, filterRemotePresences } from "./PresenceBadges";
import { useNotePresence } from "./store";
import { type NoteDirectoryClient, saveBase64File, saveTextFile, useNoteDirectory } from "./views/noteFiles";
import { MEETING_TEMPLATES, templateCopy, WhiteboardMeetingBar } from "./WhiteboardMeetingBar";
import { startWhiteboardMeetingDemo, type MeetingDemoController, type MeetingDemoProgress } from "./whiteboardMeetingDemo";

const BOARD_FILE_PATH = "structure/board.json";

interface WhiteboardViewerProps {
  readonly note: Note;
  readonly version?: number | undefined;
  readonly onOpenChat?: (() => void) | undefined;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onRefresh?: (() => void) | undefined;
  readonly hideMeetingBar?: boolean | undefined;
  readonly onCanvasMeta?:
    | ((meta: { readonly elementCount: number; readonly selectedIds: readonly string[]; readonly selectedLabels: readonly string[] }) => void)
    | undefined;
  readonly frameClass?: string | undefined;
}

interface BoardElement {
  readonly id: string;
  readonly type: string;
  readonly shape?: string | undefined;
  readonly title?: string | undefined;
  readonly label?: string | undefined;
  readonly text?: string | undefined;
  readonly body?: string | undefined;
  readonly x?: number | undefined;
  readonly y?: number | undefined;
  readonly w?: number | undefined;
  readonly h?: number | undefined;
}

function parseBoardElement(elKey: string, rawEl: JsonObject[string], context: string): BoardElement | undefined {
  const obj = asJsonObject(rawEl);
  const id = obj ? jsonStr(obj, "id") : undefined;
  const type = obj ? jsonStr(obj, "type") : undefined;
  if (!obj || !id || !type) {
    console.warn(`[WhiteboardView] ignored malformed board element (${context})`, { elKey });
    return undefined;
  }
  return {
    id,
    type,
    shape: jsonStr(obj, "shape"),
    title: jsonStr(obj, "title"),
    label: jsonStr(obj, "label"),
    text: jsonStr(obj, "text"),
    body: jsonStr(obj, "body"),
    x: jsonNum(obj, "x"),
    y: jsonNum(obj, "y"),
    w: jsonNum(obj, "w"),
    h: jsonNum(obj, "h"),
  };
}

interface BoardDocument {
  readonly version: number;
  readonly grid: string | boolean;
  readonly viewport: { readonly x: number; readonly y: number; readonly zoom: number };
  readonly elements: Record<string, JsonObject>;
}

interface PresenceWire {
  readonly id: string;
  readonly name: string;
  readonly avatar?: string | undefined;
  readonly color?: string | undefined;
  readonly kind?: NotePresenceKind | undefined;
  readonly x?: number | undefined;
  readonly y?: number | undefined;
  readonly w?: number | undefined;
  readonly h?: number | undefined;
  readonly status?: string | undefined;
  readonly selector?: string | undefined;
  readonly selectedIds?: string[] | undefined;
  readonly viewport?: ViewportRect | undefined;
  readonly updatedAt?: number | undefined;
  readonly hideLabel?: boolean | undefined;
}

function parseBoardViewport(
  raw: JsonObject[string],
): { readonly x?: number | undefined; readonly y?: number | undefined; readonly zoom?: number | undefined } | undefined {
  const obj = asJsonObject(raw);
  if (!obj) return undefined;
  return { x: jsonNum(obj, "x"), y: jsonNum(obj, "y"), zoom: jsonNum(obj, "zoom") };
}

function parseGrid(raw: JsonObject[string]): string | boolean | undefined {
  return typeof raw === "string" || typeof raw === "boolean" ? raw : undefined;
}

function computeFittedCamera(doc: BoardDocument, vw: number, vh: number): { readonly panX: number; readonly panY: number; readonly zoom: number } {
  let minX = Number.POSITIVE_INFINITY;
  let minY = Number.POSITIVE_INFINITY;
  let maxX = Number.NEGATIVE_INFINITY;
  let maxY = Number.NEGATIVE_INFINITY;
  for (const [elId, raw] of Object.entries(doc.elements)) {
    const el = parseBoardElement(elId, raw, "camera");
    if (el?.x === undefined || el.y === undefined) continue;
    const w = Math.max(12, el.w ?? 188);
    const h = Math.max(12, el.h ?? 92);
    minX = Math.min(minX, el.x);
    minY = Math.min(minY, el.y);
    maxX = Math.max(maxX, el.x + w);
    maxY = Math.max(maxY, el.y + h);
  }
  if (!Number.isFinite(minX)) {
    return { panX: 36, panY: 64, zoom: 1 };
  }
  const pad = 68;
  const bw = Math.max(40, maxX - minX);
  const bh = Math.max(40, maxY - minY);
  const zoom = Math.max(0.1, Math.min(1, Math.max(40, vw - pad * 2) / bw, Math.max(40, vh - pad * 2) / bh));
  const cx = (minX + maxX) * 0.5;
  const cy = (minY + maxY) * 0.5;
  return { panX: vw * 0.5 - cx * zoom, panY: vh * 0.5 - cy * zoom, zoom };
}

export function boardPeerCursorPosition(
  peer: PresenceWire,
  doc: BoardDocument,
  cam: { readonly panX: number; readonly panY: number; readonly zoom: number },
  stage: { readonly w: number; readonly h: number },
): { readonly left?: number; readonly right?: number; readonly top: number; readonly flipLeft: boolean } {
  const rawEl = peer.selector !== undefined ? doc.elements[peer.selector] : undefined;
  const el = rawEl !== undefined && peer.selector !== undefined ? parseBoardElement(peer.selector, rawEl, "cursor") : undefined;
  const x = el?.x ?? peer.x ?? 120;
  const y = el?.y ?? peer.y ?? 120;
  const w = el?.w ?? peer.w ?? 200;
  const h = el?.h ?? peer.h ?? 100;
  const isContainer = el?.type === "container" || el?.type === "frame";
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

export function parseBoardDocument(raw: string | undefined): BoardDocument {
  const empty: BoardDocument = { version: 1, grid: "architectural", viewport: { x: 0, y: 0, zoom: 1 }, elements: {} };
  if (!raw) return empty;
  const data = parseJsonObject(raw);
  if (!data) return empty;
  const elements: Record<string, JsonObject> = {};
  const rawElements = asJsonObject(data.elements);
  if (rawElements) {
    for (const [k, v] of Object.entries(rawElements)) {
      const el = asJsonObject(v);
      if (el) elements[k] = el;
    }
  }
  const vp = parseBoardViewport(data.viewport);
  return {
    version: jsonNum(data, "version") ?? 1,
    grid: parseGrid(data.grid) ?? "architectural",
    viewport: {
      x: vp?.x ?? 0,
      y: vp?.y ?? 0,
      zoom: vp?.zoom ?? 1,
    },
    elements,
  };
}

function labelOfElement(el: { readonly title?: string | undefined; readonly label?: string | undefined; readonly text?: string | undefined }): string {
  return el.title ?? el.label ?? el.text ?? "";
}

function escapeXml(value: string): string {
  return value.replace(/&/gu, "&amp;").replace(/</gu, "&lt;").replace(/>/gu, "&gt;").replace(/"/gu, "&quot;");
}

function buildHeadlessSvg(title: string, items: readonly BoardElement[]): string {
  const ink = escapeXml(tone("ink"));
  const page = escapeXml(tone("page"));
  const texts = items
    .map((el, i) => {
      const label = labelOfElement(el) || el.id;
      const y = 64 + i * 28;
      return `<text x="32" y="${y}" font-size="14" fill="${ink}">${escapeXml(label)}</text>`;
    })
    .join("");
  const height = Math.max(240, 96 + items.length * 28);
  return `<svg xmlns="http://www.w3.org/2000/svg" width="800" height="${height}" viewBox="0 0 800 ${height}"><title>${escapeXml(title)}</title><rect width="100%" height="100%" fill="${page}"/>${texts}</svg>`;
}

export function WhiteboardView(props: WhiteboardViewerProps) {
  const reloadKey = signal(0);
  const { client, snapshot } = useNoteDirectory(
    () => props.note.id,
    () => props.version,
    () => reloadKey(),
  );
  const presence = useNotePresence(() => props.note.id, {
    enabled: () => props.version === undefined,
  });
  const sessionsSlice = useSessionsSlice();
  const act = createAct();
  const selectedIds = signal<readonly string[]>([]);
  const meetingActive = signal(false);
  const demoProgress = signal<MeetingDemoProgress | undefined>(undefined);
  let demoController: MeetingDemoController | undefined;

  const stopMeetingDemo = () => {
    demoController?.stop();
    demoController = undefined;
  };
  const playMeetingDemo = () => {
    if (props.version !== undefined) return;
    stopMeetingDemo();
    meetingActive.set(true);
    demoController = startWhiteboardMeetingDemo(
      props.note.id,
      (progress) => {
        demoProgress.set(progress);
      },
      () => {
        demoController = undefined;
      },
    );
  };
  const togglePauseMeetingDemo = () => {
    demoController?.togglePause();
  };
  cleanup(() => {
    stopMeetingDemo();
  });
  const liveViewport = signal<ViewportRect | undefined>(undefined);

  const seq = () => (snapshot().seq > 0 ? snapshot().seq : props.note.seq);
  const boardRaw = () => snapshot().contents.get(BOARD_FILE_PATH)?.content;
  const boardDoc = computed(() => parseBoardDocument(boardRaw()));
  const selectedLabels = computed(() =>
    selectedIds().map((id) => {
      const raw = boardDoc().elements[id];
      const el = raw !== undefined ? parseBoardElement(id, raw, "selection") : undefined;
      return (el ? labelOfElement(el) : "") || id;
    }),
  );

  effect(() => {
    props.onCanvasMeta?.({
      elementCount: Object.keys(boardDoc().elements).length,
      selectedIds: selectedIds(),
      selectedLabels: selectedLabels(),
    });
  });

  const presences = computed((): PresenceWire[] => {
    const out: PresenceWire[] = [];
    const seen = new Set<string>();
    const claims: BoardElement[] = [];

    for (const peer of presence.peers()) {
      if (peer.id === LOCAL_USER_PARTICIPANT) continue;
      const targetId = peer.selector ?? peer.nodeId;
      const hasRegionBox = peer.w !== undefined && peer.h !== undefined && peer.w > 1 && peer.h > 1;
      out.push({
        id: peer.id,
        name: peer.name,
        avatar: peer.avatar,
        color: peer.color,
        kind: peer.kind,
        x: peer.x,
        y: peer.y,
        w: peer.w,
        h: peer.h,
        status: peer.status,
        selector: targetId,
        ...(!hasRegionBox && targetId !== undefined ? { selectedIds: [targetId] } : {}),
        viewport: peer.viewport,
        updatedAt: peer.updatedAt,
        hideLabel: true,
      });
      seen.add(peer.id);
    }

    for (const [elKey, rawEl] of Object.entries(boardDoc().elements)) {
      const el = parseBoardElement(elKey, rawEl, "presences");
      if (el && el.type === "claim") {
        claims.push(el);
      }
    }

    const sessions = sessionsSlice()?.sessions ?? [];
    for (const sess of sessions) {
      if (sess.freeUser === true || sess.phase._tag !== "working") continue;
      const id = sess.profile ?? sess.id;
      if (seen.has(id)) continue;
      const ownClaim = claims.find((c) => c.id.includes(id) || labelOfElement(c).includes(sess.name));
      out.push({
        id,
        name: sess.name,
        color: "coral",
        kind: "cursor",
        x: ownClaim ? (ownClaim.x ?? 80) + (ownClaim.w ?? 200) - 18 : 120,
        y: ownClaim ? (ownClaim.y ?? 80) + (ownClaim.h ?? 100) - 12 : 120,
        hideLabel: true,
      });
      seen.add(id);
    }
    return out;
  });

  const publishSelectionPresence = (ids: readonly string[]) => {
    const firstId = ids[0];
    if (!firstId) {
      presence.clear(LOCAL_USER_PARTICIPANT);
      return;
    }
    const raw: unknown = boardDoc().elements[firstId];
    const el = raw !== undefined ? parseBoardElement(firstId, raw, "selection") : undefined;
    presence.publish({
      id: LOCAL_USER_PARTICIPANT,
      name: t("web.note.blocks.user"),
      color: "blue",
      kind: "selection",
      path: BOARD_FILE_PATH,
      nodeId: firstId,
      selector: firstId,
      ...(el?.x !== undefined ? { x: el.x } : {}),
      ...(el?.y !== undefined ? { y: el.y } : {}),
      ...(el?.w !== undefined ? { w: el.w } : {}),
      ...(el?.h !== undefined ? { h: el.h } : {}),
    });
  };

  const saveBoard = async (nextDoc: BoardDocument, summary?: string) => {
    await client().writeFiles(
      [{ path: BOARD_FILE_PATH, content: `${JSON.stringify(nextDoc, null, 2)}\n`, mime: "application/json" }],
      ...(summary ? [{ summary }] : []),
    );
  };

  const native = whiteboardNative();
  if (native) {
    const VvWhiteboard = native.VvWhiteboard;

    // Presence is strictly ephemeral via `note.presence.update`; never persist `presence/*`.
    const handleNativeBatch = (ev: VvWhiteboardBatchEvent) => {
      if (props.version !== undefined) return;
      const writes = ev.writes.filter((w) => !w.path.startsWith("presence/"));
      if (writes.length === 0) return;

      const cur = untracked(boardDoc);
      const nextElements: Record<string, JsonObject> = { ...cur.elements };
      let nextGrid = cur.grid;
      let nextViewport = cur.viewport;

      for (const w of writes) {
        if (w.path === "board/meta" && w.value) {
          const meta = parseJsonObject(w.value);
          if (meta) {
            const g = parseGrid(meta.grid);
            if (g !== undefined) nextGrid = g;
            const vp = parseBoardViewport(meta.viewport);
            if (vp) {
              nextViewport = {
                x: vp.x ?? nextViewport.x,
                y: vp.y ?? nextViewport.y,
                zoom: vp.zoom ?? nextViewport.zoom,
              };
            }
          }
          continue;
        }
        if (!w.path.startsWith("elements/")) continue;
        const elId = w.path.slice("elements/".length);
        if (w.op === "delete") {
          delete nextElements[elId];
        } else if (w.op === "set" && w.value) {
          const val = parseJsonObject(w.value);
          if (val) nextElements[elId] = val;
        } else if (w.op === "patch" && w.value) {
          const patch = parseJsonObject(w.value);
          if (patch) {
            const prev = { ...(nextElements[elId] ?? { id: elId }) };
            for (const [k, v] of Object.entries(patch)) {
              if (v === null) delete prev[k];
              else prev[k] = v;
            }
            nextElements[elId] = prev;
          }
        }
      }

      void act.run(() => saveBoard({ ...cur, grid: nextGrid, viewport: nextViewport, elements: nextElements }));
    };

    const handleNativeSelection = (ev: VvWhiteboardSelectionEvent) => {
      selectedIds.set(ev.ids);
      publishSelectionPresence(ev.ids);
    };

    const handleNativeCursorMove = (ev: VvWhiteboardCursorEvent) => {
      presence.publish({
        id: LOCAL_USER_PARTICIPANT,
        name: t("web.note.blocks.user"),
        color: "blue",
        kind: "cursor",
        path: BOARD_FILE_PATH,
        x: ev.x,
        y: ev.y,
        viewport: { x: ev.viewportX, y: ev.viewportY, w: ev.viewportW, h: ev.viewportH, zoom: ev.zoom },
      });
    };

    const boardReady = computed(() => !snapshot().loading || boardRaw() !== undefined);
    const stageSize = signal({ w: 1180, h: 740 });
    const stageBounds = signal({ left: 0, top: 0, width: 0, height: 0 });
    let stageRef: ViewRef | undefined;
    let disposed = false;
    let measureSeq = 0;
    const useNativeMetalSlot = readHostParams().globalShell;

    const refreshStageBounds = () => {
      if (disposed || !useNativeMetalSlot || !stageRef || typeof stageRef.measure !== "function") return;
      const seqNow = ++measureSeq;
      void stageRef.measure().then((measured) => {
        if (disposed || seqNow !== measureSeq || !measured) return;
        const { x, y } = measured.pagePosition;
        const { width, height } = measured.bounds.size;
        if (width > 120 && height > 120) {
          stageSize.set({ w: width, h: height });
          stageBounds.set({ left: x, top: y, width, height });
        }
      });
    };

    if (useNativeMetalSlot) {
      const pageActive = useDesignHost().useActive();

      effect(() => {
        void windowSize();
        void props.note.id;
        if (pageActive()) refreshStageBounds();
      });

      const canvasLeaseToken = `wb-${Math.random().toString(36).slice(2, 10)}`;
      effect(() => {
        const active = pageActive();
        const box = stageBounds();
        const ready = active && boardReady() && box.width > 120 && box.height > 120;
        setNativeCanvasLease(canvasLeaseToken, ready);
        hostAct({
          type: "whiteboard_viewport",
          active: ready,
          left: box.left,
          top: box.top,
          width: box.width,
          height: box.height,
          note_id: props.note.id,
          title: props.note.title,
          seq: seq(),
          read_only: props.version !== undefined,
        });
      });

      cleanup(() => {
        disposed = true;
        setNativeCanvasLease(canvasLeaseToken, false);
        hostAct({
          type: "whiteboard_viewport",
          active: false,
          left: 0,
          top: 0,
          width: 0,
          height: 0,
          seq: 0,
        });
      });
    }
    const liveCam = signal<{ readonly panX: number; readonly panY: number; readonly zoom: number } | undefined>(undefined);
    effect(() => {
      void props.note.id;
      liveCam.set(undefined);
    });

    const handleNativeViewportChange = (ev: VvWhiteboardViewportEvent) => {
      liveCam.set({ panX: -ev.x * ev.zoom, panY: -ev.y * ev.zoom, zoom: ev.zoom });
      const vp: ViewportRect = { x: ev.x, y: ev.y, w: ev.w, h: ev.h, zoom: ev.zoom };
      liveViewport.set(vp);
      presence.publish({
        id: LOCAL_USER_PARTICIPANT,
        name: t("web.note.blocks.user"),
        color: "blue",
        kind: "viewport",
        path: BOARD_FILE_PATH,
        viewport: vp,
      });
    };

    const handleNativeExport = (ev: VvWhiteboardExportEvent) => {
      void act.run(async () => {
        switch (ev.format) {
          case "png":
            if (await saveBase64File(ev.filename, ev.mime, ev.content)) toast(t("web.note.whiteboard.exportedPng"));
            break;
          case "json-canvas":
            if (await saveTextFile(ev.filename, ev.mime, ev.content)) toast(t("web.note.whiteboard.exportedJsonCanvas"));
            break;
          case "json":
            if (await saveTextFile(ev.filename, ev.mime, ev.content)) toast(t("web.note.whiteboard.exportedJson"));
            break;
          default:
            if (await saveTextFile(ev.filename, ev.mime, ev.content)) toast(t("web.note.whiteboard.exportedSvg"));
            break;
        }
      });
    };

    const nativeMountKey = computed(() => `${props.note.id}:${colorScheme()}`);
    const badgePeers = computed(() => filterRemotePresences(presences(), LOCAL_USER_PARTICIPANT));
    const elementIds = computed(() => Object.keys(boardDoc().elements));
    const isBlankBoard = computed(() => {
      const ids = elementIds();
      if (ids.length === 0) return true;
      if (ids.length === 1) {
        const firstId = ids[0];
        const only = firstId !== undefined ? boardDoc().elements[firstId] : undefined;
        return only !== undefined && jsonStr(only, "type") === "text" && jsonStr(only, "variant") === "title";
      }
      return false;
    });
    const activeCamera = computed(() => liveCam() ?? computeFittedCamera(boardDoc(), stageSize().w, stageSize().h));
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
        const copy = templateCopy(template);
        toast(t("web.note.whiteboard.meeting.templates.appliedToast", { name: copy.name, n: res.frameIds.length }), "info");
      });
    };

    return (
      <View
        testID="whiteboard-view"
        class={
          useNativeMetalSlot
            ? "relative min-h-0 min-w-0 flex-1 overflow-hidden bg-transparent"
            : "relative min-h-0 min-w-0 flex-1 overflow-hidden rounded-lg border border-line bg-page"
        }
      >
        <View
          ref={(el) => {
            stageRef = el;
            refreshStageBounds();
          }}
          onLayout={(e) => {
            const { width, height } = e.bounds.size;
            if (width > 120 && height > 120) {
              stageSize.set({ w: width, h: height });
            }
            refreshStageBounds();
          }}
          class="relative min-h-0 min-w-0 flex-1 overflow-hidden"
        >
          <If when={boardReady()} else={<View testID="wb-loading" class="min-h-0 min-w-0 flex-1 bg-side" />}>
            <If when={!useNativeMetalSlot} else={<View testID="wb-metal-slot" class="min-h-0 min-w-0 flex-1" />}>
              <Keyed key={nativeMountKey()}>
                {() => (
                  <VvWhiteboard
                    boardJson={boardRaw() ?? ""}
                    presences={presences()}
                    seq={seq()}
                    readOnly={props.version !== undefined}
                    title={props.note.title}
                    locale={currentLocale()}
                    onBatch={handleNativeBatch}
                    onSelectionChange={handleNativeSelection}
                    onCursorMove={handleNativeCursorMove}
                    onViewportChange={handleNativeViewportChange}
                    onOpenChat={() => props.onOpenChat?.()}
                    onExport={handleNativeExport}
                    class={`min-h-0 min-w-0 flex-1 ${props.frameClass ?? ""}`}
                  />
                )}
              </Keyed>
            </If>
          </If>
        </View>
        <If when={badgePeers().length > 0}>
          <Each of={badgePeers()} key={(peer) => peer.id}>
            {(peer) => {
              const pos = () => boardPeerCursorPosition(peer(), boardDoc(), activeCamera(), stageSize());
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
        <If when={!useNativeMetalSlot && props.hideMeetingBar !== true}>
          <View class="pointer-events-none absolute top-3 right-3 left-3 z-20 items-start">
            <WhiteboardMeetingBar
              noteId={props.note.id}
              title={props.note.title}
              active={meetingActive()}
              readOnly={props.version !== undefined}
              elementCount={elementIds().length}
              peers={badgePeers()}
              selectedIds={selectedIds()}
              selectedLabels={selectedLabels()}
              viewport={liveViewport()}
              demoProgress={demoProgress()}
              onToggle={() => meetingActive.set(!untracked(meetingActive))}
              onPlayDemo={playMeetingDemo}
              onPauseDemo={togglePauseMeetingDemo}
              onStopDemo={() => {
                stopMeetingDemo();
                demoProgress.set(undefined);
              }}
              onOpenNote={props.onOpenNote}
            />
          </View>
        </If>
        <If when={demoProgress() && (demoProgress()?.transcript.length ?? 0) > 0}>
          {() => {
            const prog = () => demoProgress()!;
            const recentLines = () => prog().transcript.slice(-4);
            return (
              <View
                testID="wb-meeting-transcript"
                class="pointer-events-auto absolute bottom-18 left-3 z-20 w-96 gap-2 rounded-xl border border-line bg-elevated p-3 shadow-float"
              >
                <View class="flex-row items-center justify-between gap-2">
                  <View class="min-w-0 flex-row items-center gap-1.5">
                    <Dot tone={prog().running ? (prog().paused ? "wheat" : "leaf") : "idle"} size={6} ring={false} />
                    <Text class="text-2xs font-semibold text-ink">{t("web.note.whiteboard.meeting.transcriptTitle")}</Text>
                    <Text class="truncate text-2xs text-muted">
                      {t("web.note.whiteboard.meeting.transcriptAct", { act: prog().act, title: prog().actTitle })}
                    </Text>
                  </View>
                  <View class="flex-row items-center gap-1.5">
                    <Text class="text-2xs text-faint tabular-nums">
                      {prog().stepIndex}/{prog().totalSteps}
                    </Text>
                    <IconButton
                      icon="close"
                      size={12}
                      label={t("web.note.whiteboard.meeting.demoStop")}
                      testid="wb-transcript-close"
                      onClick={() => {
                        stopMeetingDemo();
                        demoProgress.set(undefined);
                      }}
                    />
                  </View>
                </View>
                <View class="gap-1.5">
                  <Each of={recentLines()} key={(entry) => entry.id}>
                    {(entry) => {
                      const isLatest = () => entry().id === prog().transcript[prog().transcript.length - 1]?.id;
                      return (
                        <View class={`gap-0.5 rounded-lg px-2 py-1.5 ${isLatest() ? "bg-selected" : "bg-side"}`}>
                          <View class="flex-row items-center justify-between gap-2">
                            <View class="flex-row items-center gap-1.5">
                              <Dot tone={entry().tone} size={5} ring={false} />
                              <Text class="text-2xs font-semibold text-ink">{entry().speakerName}</Text>
                            </View>
                            <Text class="font-mono text-2xs text-faint tabular-nums">{entry().timestampLabel}</Text>
                          </View>
                          <Text class={`text-xs leading-snug ${isLatest() ? "text-ink" : "text-muted"}`}>{entry().text}</Text>
                        </View>
                      );
                    }}
                  </Each>
                </View>
              </View>
            );
          }}
        </If>
        <If when={boardReady() && props.version === undefined && isBlankBoard()}>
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
                <Text class="text-2xs text-muted">{t("web.note.whiteboard.meeting.templates.emptyStarterHint")}</Text>
              </View>
              <View class="flex-row flex-wrap items-center gap-1.5">
                <Each of={MEETING_TEMPLATES} key={(item) => item.id}>
                  {(item) => (
                    <Button size="compact" tone="plain" testID={`wb-empty-tpl-${item().id}`} disabled={act.busy()} onPress={() => runQuickStarter(item().id)}>
                      <View class="flex-row items-center gap-1.5">
                        <Dot tone={item().dot} size={6} ring={false} />
                        <Text class="text-xs text-ink">{templateCopy(item().id).name}</Text>
                      </View>
                    </Button>
                  )}
                </Each>
              </View>
            </View>
          </View>
        </If>
        <If when={isVdpEnabled()}>
          <Each of={elementIds()} key={(id) => id}>
            {(id) => <VdpAnchor testId={`wb-el-${id()}`} role="graphics-object" />}
          </Each>
        </If>
      </View>
    );
  }

  return (
    <WhiteboardHeadlessFallback
      noteId={props.note.id}
      title={props.note.title}
      boardDoc={boardDoc}
      seq={seq}
      presences={presences}
      client={client}
      selectedIds={selectedIds}
      selectedLabels={selectedLabels}
      meetingActive={meetingActive}
      viewport={liveViewport}
      readOnly={props.version !== undefined}
      onSelectIds={(ids) => {
        selectedIds.set(ids);
        publishSelectionPresence(ids);
      }}
      onRefresh={() => {
        reloadKey.set(untracked(reloadKey) + 1);
        props.onRefresh?.();
      }}
      onOpenChat={props.onOpenChat}
      onOpenNote={props.onOpenNote}
      hideMeetingBar={props.hideMeetingBar}
    />
  );
}

interface HeadlessProps {
  readonly noteId: NoteId;
  readonly title: string;
  readonly boardDoc: Accessor<BoardDocument>;
  readonly seq: Accessor<number>;
  readonly presences: Accessor<readonly PresenceWire[]>;
  readonly client: Accessor<NoteDirectoryClient>;
  readonly selectedIds: {
    (): readonly string[];
    set: (next: readonly string[]) => void;
  };
  readonly selectedLabels: Accessor<readonly string[]>;
  readonly meetingActive: {
    (): boolean;
    set: (next: boolean) => void;
  };
  readonly viewport: Accessor<ViewportRect | undefined>;
  readonly readOnly: boolean;
  readonly onSelectIds: (ids: readonly string[]) => void;
  readonly onRefresh?: (() => void) | undefined;
  readonly onOpenChat?: (() => void) | undefined;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly hideMeetingBar?: boolean | undefined;
}

function WhiteboardHeadlessFallback(props: HeadlessProps) {
  const act = createAct();
  const inspectorOpen = signal(false);
  const labelDraft = signal("");
  const lastKey = signal<string | undefined>(undefined);
  const undoStack = signal<readonly BoardDocument[]>([]);

  const elements = computed((): BoardElement[] => {
    const out: BoardElement[] = [];
    for (const [elKey, rawEl] of Object.entries(props.boardDoc().elements)) {
      const el = parseBoardElement(elKey, rawEl, "elements");
      if (el) out.push(el);
    }
    return out;
  });

  const selectedElement = computed(() => {
    const first = props.selectedIds()[0];
    return first ? elements().find((e) => e.id === first) : undefined;
  });

  effect(() => {
    const el = selectedElement();
    const key = el ? `${el.id}:${props.seq()}` : undefined;
    if (key !== untracked(() => lastKey())) {
      lastKey.set(key);
      labelDraft.set(el ? labelOfElement(el) : "");
    }
  });

  const writeDoc = (nextDoc: BoardDocument, summary: string) =>
    act.run(() =>
      props.client().writeFiles([{ path: BOARD_FILE_PATH, content: `${JSON.stringify(nextDoc, null, 2)}\n`, mime: "application/json" }], { summary }),
    );

  const addNode = () => {
    if (props.readOnly) return;
    const cur = untracked(props.boardDoc);
    const id = `n-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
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
    const nextDoc: BoardDocument = { ...cur, elements: { ...cur.elements, [id]: payload } };
    undoStack.set([...untracked(undoStack), cur]);
    props.selectedIds.set([id]);
    void writeDoc(nextDoc, `Add node ${id}`);
  };

  const runUndo = () => {
    if (props.readOnly) return;
    const stack = untracked(undoStack);
    const prevDoc = stack[stack.length - 1];
    if (prevDoc === undefined) return;
    undoStack.set(stack.slice(0, -1));
    void writeDoc(prevDoc, "Undo whiteboard edit");
  };

  const fitView = () => {
    if (props.readOnly) return;
    const cur = untracked(props.boardDoc);
    const nextDoc: BoardDocument = { ...cur, viewport: { x: 0, y: 0, zoom: 1 } };
    void writeDoc(nextDoc, "Fit view");
  };

  const saveLabel = () => {
    if (props.readOnly) return;
    const el = selectedElement();
    if (!el) return;
    const cur = untracked(props.boardDoc);
    const textVal = labelDraft().trim();
    const existing = cur.elements[el.id] ?? { id: el.id };
    const updatedEl =
      el.type === "container" || (el.type === "shape" && (el.title !== undefined || el.shape === "card"))
        ? { ...existing, title: textVal }
        : { ...existing, label: textVal };
    const nextDoc: BoardDocument = { ...cur, elements: { ...cur.elements, [el.id]: updatedEl } };
    undoStack.set([...untracked(undoStack), cur]);
    void writeDoc(nextDoc, `Update ${el.id}`);
  };

  const exportSvg = () => {
    const safeBase = (props.title.trim() || "whiteboard").replace(/[\\/:*?"<>|]/gu, "-");
    const svg = buildHeadlessSvg(props.title, elements());
    void act.run(async () => {
      if (await saveTextFile(`${safeBase}.svg`, "image/svg+xml", svg)) toast(t("web.note.whiteboard.exportedSvg"));
    });
  };

  return (
    <View testID="whiteboard-view" class="relative min-h-0 min-w-0 flex-1 overflow-hidden bg-side">
      <View class="absolute top-3 right-3 left-3 z-10 min-h-10 flex-row items-center gap-1.5 rounded-lg border border-line bg-elevated px-2.5 py-1 shadow-float">
        <If when={!props.readOnly}>
          <Button icon="add" testID="wb-add-node" disabled={act.busy()} onPress={addNode}>
            {t("web.note.whiteboard.sticky")}
          </Button>
          <IconButton icon="undo" label={t("web.note.whiteboard.undo")} testid="wb-undo" disabled={undoStack().length === 0 || act.busy()} onClick={runUndo} />
        </If>
        <IconButton icon="enlarge" label={t("web.note.whiteboard.fitView")} testid="wb-fit-view" disabled={act.busy()} onClick={fitView} />
        <If when={props.onRefresh}>
          <IconButton icon="refresh" label={t("web.issue.page.refresh")} testid="wb-refresh" disabled={act.busy()} onClick={() => props.onRefresh?.()} />
        </If>
        <View class="ml-auto flex-row items-center gap-1.5">
          <If when={props.presences().length > 0}>
            <View testID="wb-presence-peers" class="flex-row items-center gap-1">
              <Each of={props.presences()} key={(p) => p.id}>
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

      <If when={props.hideMeetingBar !== true}>
        <View class="pointer-events-none absolute top-15 right-3 left-3 z-20 items-center">
          <WhiteboardMeetingBar
            noteId={props.noteId}
            title={props.title}
            active={props.meetingActive()}
            readOnly={props.readOnly}
            elementCount={elements().length}
            peers={filterRemotePresences(props.presences(), LOCAL_USER_PARTICIPANT)}
            selectedIds={props.selectedIds()}
            selectedLabels={props.selectedLabels()}
            viewport={props.viewport()}
            onToggle={() => props.meetingActive.set(!untracked(props.meetingActive))}
            onOpenNote={props.onOpenNote}
            onTemplateApplied={() => props.onRefresh?.()}
          />
        </View>
      </If>

      <View class="min-h-0 min-w-0 flex-1 flex-row">
        <View
          testID="wb-canvas"
          accessibilityLabel={props.title}
          class={`min-h-0 min-w-0 flex-1 bg-side px-4 pb-4 ${props.meetingActive() ? "pt-28" : "pt-24"}`}
        >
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
                  const selected = () => props.selectedIds().includes(el().id);
                  return (
                    <View
                      role="button"
                      testID={`wb-node-${el().id}`}
                      onPress={() => props.onSelectIds([el().id])}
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
                          onPress={() => props.onSelectIds([el().id])}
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
                      disabled={props.readOnly}
                      onInput={(v) => labelDraft.set(v)}
                      class="min-w-0 flex-1"
                    />
                    <Button tone="primary" testID="wb-inspector-save" disabled={props.readOnly || act.busy()} onPress={saveLabel}>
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
