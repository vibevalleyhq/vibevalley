import { cleanup, computed, effect, Scroll, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type IssueId,
  type MediaAnnotation,
  type MediaAnnotationSeverity,
  MediaAnnotationSeverityValues,
  type MediaAnnotationStatus,
  MediaAnnotationStatusValues,
  type Note,
  type NoteFileMeta,
} from "@vibevalley/protocol";
import { issueId as toIssueId } from "@vibevalley/protocol/schema";

import { Button } from "../../../design/Button";
import { useDesignHost } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Empty, Toggle } from "../../../design/layout";
import { Lightbox, type Picture } from "../../../design/Lightbox";
import { Segmented } from "../../../design/Segmented";
import { CountPill } from "../../../design/Tag";
import { toast } from "../../../design/toasts";
import { mix, tone } from "../../../design/tone";
import { api, background, reasonOf } from "../../../infra/api";
import { playAudio } from "../../../infra/attachmentFile";
import { durationText } from "../../../infra/base/format";
import { asJsonObject, encodeJsonFile, jsonArr, jsonNum, jsonStr, parseJsonObject, type JsonObject } from "../../../infra/base/json";
import { isOneOf } from "../../../infra/base/oneOf";
import { useInterval } from "../../../infra/base/timer";
import { reportIgnored } from "../../../infra/uiLogger";
import { useVdpNode } from "../../../infra/vdpProbe";
import { storedAnnotationRect } from "../doc/mediaAnnotationModel";
import { MediaAnnotationOverlay, MediaAnnotationStage } from "../doc/MediaAnnotationOverlay";
import { saveBase64File, saveTextFile, useNoteDirectory } from "./noteFiles";

interface MediaViewProps {
  readonly note: Note;
  readonly version?: number | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
}

type MediaTabMode = "media" | "storyboard" | "motion" | "assets";

interface TranscriptCue {
  readonly id: string;
  readonly startSec: number;
  readonly endSec: number;
  readonly speaker: string;
  readonly text: string;
}

interface MediaItemModel {
  readonly id: string;
  readonly kind: string;
  readonly src: string;
  readonly title: string;
  readonly caption: string;
  readonly durationSec: number | undefined;
  readonly issueId: IssueId | undefined;
  readonly jobId: string | undefined;
  readonly transcript: readonly TranscriptCue[];
  readonly transcriptExcerpt: string;
  readonly annotations: readonly MediaAnnotation[];
}

interface StoryboardShotModel {
  readonly id: string;
  readonly scene: string;
  readonly durationSec: number;
  readonly framing: string;
  readonly camera: string;
  readonly visual: string;
  readonly dialogue: string;
  readonly sfx: string;
  readonly transitionOut: string;
  readonly status: string;
}

type JsonList = readonly JsonObject[string][];

interface MotionLayer {
  readonly id?: string | undefined;
  readonly text?: string | undefined;
  readonly label?: string | undefined;
  readonly opacity?: number | undefined;
}

interface MediaAnnotationRaw {
  readonly id: string;
  readonly rect: { readonly x: number; readonly y: number; readonly w: number; readonly h: number };
  readonly number: number;
  readonly severity: MediaAnnotationSeverity;
  readonly title: string;
  readonly body?: string | undefined;
  readonly status: MediaAnnotationStatus;
  readonly issueId?: string | undefined;
  readonly baseRowId?: string | undefined;
  readonly author?: string | undefined;
}

interface MediaItemRaw {
  readonly id?: string | undefined;
  readonly kind?: string | undefined;
  readonly src?: string | undefined;
  readonly title?: string | undefined;
  readonly caption?: string | undefined;
  readonly durationSec?: number | undefined;
  readonly issueId?: string | undefined;
  readonly jobId?: string | undefined;
  readonly transcript?: string | JsonList | undefined;
  readonly transcriptExcerpt?: string | undefined;
  readonly annotations?: JsonList | undefined;
}

interface StoryboardShotRaw {
  readonly id?: string | undefined;
  readonly scene?: string | undefined;
  readonly durationSec?: number | undefined;
  readonly framing?: string | undefined;
  readonly camera?: string | undefined;
  readonly visual?: string | undefined;
  readonly dialogue?: string | undefined;
  readonly sfx?: string | undefined;
  readonly transitionOut?: string | undefined;
  readonly status?: string | undefined;
}

interface MotionSceneRaw {
  readonly id?: string | undefined;
  readonly file?: string | undefined;
  readonly start?: number | undefined;
  readonly end?: number | undefined;
  readonly title?: string | undefined;
  readonly layers?: JsonList | undefined;
}

interface MediaDocPayload {
  readonly title?: string | undefined;
  readonly mediaKind?: string | undefined;
  readonly caption?: string | undefined;
  readonly durationSec?: number | undefined;
  readonly posterAsset?: string | undefined;
  readonly issueId?: string | undefined;
  readonly items?: JsonList | undefined;
  readonly transcript?: string | JsonList | undefined;
  readonly transcriptExcerpt?: string | undefined;
  readonly aspectRatio?: string | undefined;
  readonly fps?: number | undefined;
  readonly styleGuide?: { readonly visualTone?: string | undefined; readonly palette?: JsonList | undefined } | undefined;
  readonly shots?: JsonList | undefined;
  readonly width?: number | undefined;
  readonly height?: number | undefined;
  readonly duration?: number | undefined;
  readonly background?: string | undefined;
  readonly chapters?: readonly JsonObject[] | undefined;
  readonly scenes?: JsonList | undefined;
}

function parseMediaAnnotationRaw(raw: JsonObject[string]): MediaAnnotationRaw | undefined {
  const obj = asJsonObject(raw);
  if (!obj) return undefined;
  const id = jsonStr(obj, "id");
  const title = jsonStr(obj, "title");
  const number = jsonNum(obj, "number");
  const rectObj = asJsonObject(obj.rect);
  const x = rectObj ? jsonNum(rectObj, "x") : undefined;
  const y = rectObj ? jsonNum(rectObj, "y") : undefined;
  const w = rectObj ? jsonNum(rectObj, "w") : undefined;
  const h = rectObj ? jsonNum(rectObj, "h") : undefined;
  if (
    !id ||
    title === undefined ||
    number === undefined ||
    !Number.isInteger(number) ||
    number <= 0 ||
    x === undefined ||
    y === undefined ||
    w === undefined ||
    h === undefined
  ) {
    return undefined;
  }
  const sevRaw = jsonStr(obj, "severity");
  const statusRaw = jsonStr(obj, "status");
  return {
    id,
    rect: { x, y, w, h },
    number,
    severity: sevRaw !== undefined && isOneOf(MediaAnnotationSeverityValues, sevRaw) ? sevRaw : "p1",
    title,
    body: jsonStr(obj, "body"),
    status: statusRaw !== undefined && isOneOf(MediaAnnotationStatusValues, statusRaw) ? statusRaw : "open",
    issueId: jsonStr(obj, "issueId"),
    baseRowId: jsonStr(obj, "baseRowId"),
    author: jsonStr(obj, "author"),
  };
}

function parseTranscriptVal(v: JsonObject[string]): string | JsonList | undefined {
  return typeof v === "string" || Array.isArray(v) ? v : undefined;
}

function parseMediaItemRaw(raw: JsonObject[string]): MediaItemRaw | undefined {
  const obj = asJsonObject(raw);
  if (!obj) return undefined;
  return {
    id: jsonStr(obj, "id"),
    kind: jsonStr(obj, "kind"),
    src: jsonStr(obj, "src"),
    title: jsonStr(obj, "title"),
    caption: jsonStr(obj, "caption"),
    durationSec: jsonNum(obj, "durationSec"),
    issueId: jsonStr(obj, "issueId"),
    jobId: jsonStr(obj, "jobId"),
    transcript: parseTranscriptVal(obj.transcript),
    transcriptExcerpt: jsonStr(obj, "transcriptExcerpt"),
    annotations: jsonArr(obj, "annotations"),
  };
}

function parseStoryboardShotRaw(raw: JsonObject[string]): StoryboardShotRaw | undefined {
  const obj = asJsonObject(raw);
  if (!obj) return undefined;
  return {
    id: jsonStr(obj, "id"),
    scene: jsonStr(obj, "scene"),
    durationSec: jsonNum(obj, "durationSec"),
    framing: jsonStr(obj, "framing"),
    camera: jsonStr(obj, "camera"),
    visual: jsonStr(obj, "visual"),
    dialogue: jsonStr(obj, "dialogue"),
    sfx: jsonStr(obj, "sfx"),
    transitionOut: jsonStr(obj, "transitionOut"),
    status: jsonStr(obj, "status"),
  };
}

function parseMotionLayerRaw(raw: JsonObject[string]): MotionLayer | undefined {
  const obj = asJsonObject(raw);
  if (!obj) return undefined;
  return {
    id: jsonStr(obj, "id"),
    text: jsonStr(obj, "text"),
    label: jsonStr(obj, "label"),
    opacity: jsonNum(obj, "opacity"),
  };
}

function parseMotionSceneRaw(raw: JsonObject[string]): MotionSceneRaw | undefined {
  const obj = asJsonObject(raw);
  if (!obj) return undefined;
  return {
    id: jsonStr(obj, "id"),
    file: jsonStr(obj, "file"),
    start: jsonNum(obj, "start"),
    end: jsonNum(obj, "end"),
    title: jsonStr(obj, "title"),
    layers: jsonArr(obj, "layers"),
  };
}

function parseMotionSceneDetail(raw: string | undefined): { readonly title?: string | undefined; readonly layers?: JsonList | undefined } | undefined {
  const obj = parseJsonObject(raw);
  if (!obj) return undefined;
  return { title: jsonStr(obj, "title"), layers: jsonArr(obj, "layers") };
}

function parseMediaDocPayload(raw: string | undefined): MediaDocPayload | undefined {
  const obj = parseJsonObject(raw);
  if (!obj) return undefined;
  const sg = asJsonObject(obj.styleGuide);
  const rawChapters = jsonArr(obj, "chapters");
  const chapters = rawChapters
    ? rawChapters.flatMap((c) => {
        const r = asJsonObject(c);
        return r ? [r] : [];
      })
    : undefined;
  return {
    title: jsonStr(obj, "title"),
    mediaKind: jsonStr(obj, "mediaKind"),
    caption: jsonStr(obj, "caption"),
    durationSec: jsonNum(obj, "durationSec"),
    posterAsset: jsonStr(obj, "posterAsset"),
    issueId: jsonStr(obj, "issueId"),
    items: jsonArr(obj, "items"),
    transcript: parseTranscriptVal(obj.transcript),
    transcriptExcerpt: jsonStr(obj, "transcriptExcerpt"),
    aspectRatio: jsonStr(obj, "aspectRatio"),
    fps: jsonNum(obj, "fps"),
    styleGuide: sg ? { visualTone: jsonStr(sg, "visualTone"), palette: jsonArr(sg, "palette") } : undefined,
    shots: jsonArr(obj, "shots"),
    width: jsonNum(obj, "width"),
    height: jsonNum(obj, "height"),
    duration: jsonNum(obj, "duration"),
    background: jsonStr(obj, "background"),
    chapters,
    scenes: jsonArr(obj, "scenes"),
  };
}

interface MotionSceneModel {
  readonly id: string;
  readonly file: string;
  readonly start: number;
  readonly end: number;
  readonly title: string;
  readonly layers: readonly MotionLayer[];
}

function parseArrayItems<T>(raw: JsonList | undefined, parse: (item: JsonObject[string]) => T | undefined): T[] {
  if (!raw) return [];
  const out: T[] = [];
  for (const item of raw) {
    const parsed = parse(item);
    if (parsed !== undefined) out.push(parsed);
  }
  return out;
}

function parseTranscriptCues(raw: string | JsonList | undefined, prefix: string): TranscriptCue[] {
  if (!Array.isArray(raw)) return [];
  return parseArrayItems(raw, asJsonObject).map((c, idx) => ({
    id: jsonStr(c, "id") ?? `${prefix}-${idx}`,
    startSec: jsonNum(c, "startSec") ?? jsonNum(c, "start") ?? 0,
    endSec: jsonNum(c, "endSec") ?? jsonNum(c, "end") ?? 0,
    speaker: jsonStr(c, "speaker") ?? "",
    text: jsonStr(c, "text") ?? "",
  }));
}

function evaluateMotionLayer(layer: MotionLayer, localProgress: number): { readonly opacity: number; readonly offsetY: number; readonly scale: number } {
  const clamped = Math.max(0, Math.min(1, localProgress));
  const baseOpacity = layer.opacity ?? 1;
  const enterEnd = 0.22;
  const enterT = Math.min(1, clamped / enterEnd);
  const eased = 1 - Math.pow(1 - enterT, 3);
  return {
    opacity: Number((baseOpacity * eased).toFixed(3)),
    offsetY: Number(((1 - eased) * 14).toFixed(2)),
    scale: Number((0.95 + eased * 0.05).toFixed(3)),
  };
}

function mediaKindIcon(kind: string) {
  switch (kind.toLowerCase()) {
    case "audio":
      return "audio" as const;
    case "video":
      return "video" as const;
    case "image":
      return "image" as const;
    default:
      return "media" as const;
  }
}

function isDataUri(value: string): boolean {
  return /^\s*data:/iu.test(value);
}

function localizedMediaKind(kind: string): string {
  switch (kind.toLowerCase()) {
    case "audio":
      return t("web.library.kind.audio");
    case "video":
      return t("web.library.kind.video");
    case "image":
      return t("web.library.kind.image");
    default:
      return t("web.library.kind.other");
  }
}

function displayMediaSubtitle(item: Pick<MediaItemModel, "kind" | "src">): string {
  const kindLabel = localizedMediaKind(item.kind);
  const src = item.src.trim();
  if (!src || isDataUri(src)) return kindLabel;
  const tail = src.split("/").pop()?.trim();
  return tail ? `${kindLabel} · ${tail}` : kindLabel;
}

function formatIssueBadge(id: IssueId): string {
  const m = /^i(\d+)$/iu.exec(id);
  return m?.[1] !== undefined ? `#${m[1]}` : t("web.note.annotation.openIssue");
}

function FramingGuide(props: { readonly framing: string; readonly color?: string | undefined }) {
  return (
    <View class="h-full w-full items-center justify-center p-3">
      <If when={props.framing === "extreme-wide" || props.framing === "wide"}>
        <View class="h-full w-full justify-between rounded-sm border px-3 py-2" style={{ borderColor: mix("ink", 0.18) }}>
          <View class="h-1.5 w-10 rounded-full opacity-45" style={{ backgroundColor: props.color ?? mix("ink", 0.35) }} />
          <View class="h-px w-full" style={{ backgroundColor: mix("ink", 0.2) }} />
          <View class="flex-row items-end justify-between">
            <View class="h-5 w-10 rounded-xs opacity-60" style={{ backgroundColor: props.color ?? mix("accent", 0.4) }} />
            <View class="h-3 w-14 rounded-xs opacity-35" style={{ backgroundColor: mix("ink", 0.25) }} />
          </View>
        </View>
      </If>
      <If when={props.framing === "close-up" || props.framing === "extreme-close-up"}>
        <View
          class="size-14 items-center justify-center rounded-full border-2"
          style={{ borderColor: props.color ?? mix("accent", 0.65), backgroundColor: mix("accent", 0.16) }}
        >
          <View class="size-5 rounded-full" style={{ backgroundColor: props.color ?? mix("accent", 0.7) }} />
        </View>
      </If>
      <If when={props.framing !== "extreme-wide" && props.framing !== "wide" && props.framing !== "close-up" && props.framing !== "extreme-close-up"}>
        <View class="h-12 w-24 items-center justify-center rounded-md border" style={{ borderColor: mix("ink", 0.24), backgroundColor: mix("water", 0.14) }}>
          <View class="h-2 w-12 rounded-xs bg-ink opacity-40" />
        </View>
      </If>
    </View>
  );
}

/** Unified Media view supporting audio/transcripts, video/images, storyboard scenes, motion clips, and `asset/*` files. */
export function MediaView(props: MediaViewProps) {
  const host = useDesignHost();
  const { snapshot } = useNoteDirectory(
    () => props.note.id,
    () => props.version,
  );

  const tabMode = signal<MediaTabMode>("media");
  const userPickedTab = signal(false);
  const storyboardAnimatic = signal(false);
  const activeShotIdx = signal(0);
  const shotPlaying = signal(false);
  const motionHead = signal(0);
  const motionPlaying = signal(false);
  const motionLoop = signal(true);
  const activeAudioId = signal<string | undefined>(undefined);
  const previewVideoId = signal<string | undefined>(undefined);
  const lightboxItemId = signal<string | undefined>(undefined);
  const selectedAnnotationByItem = signal<Readonly<Record<string, string | undefined>>>({});
  const localAnnotationsByItem = signal<Readonly<Record<string, readonly MediaAnnotation[]>>>({});

  const mediaJson = computed((): MediaDocPayload | undefined => parseMediaDocPayload(snapshot().contents.get("structure/media.json")?.content));
  const shotsJson = computed((): MediaDocPayload | undefined => parseMediaDocPayload(snapshot().contents.get("structure/shots.json")?.content));
  const assetFiles = computed((): readonly NoteFileMeta[] =>
    [...snapshot().files.values()].filter((f) => f.path.startsWith("asset/")).toSorted((a, b) => a.path.localeCompare(b.path)),
  );

  const mediaDoc = computed(() => {
    const obj = mediaJson();
    const defaultKind = obj?.mediaKind ?? "audio";
    const items: MediaItemModel[] = parseArrayItems(obj?.items, parseMediaItemRaw).map((item, idx) => {
      const cues = parseTranscriptCues(item.transcript, `cue-${idx}`);
      const src = item.src ?? "";
      const kind = item.kind ?? defaultKind;
      const fallbackTitle = !isDataUri(src) && src.trim() !== "" ? src.split("/").pop()?.trim() || src : `${localizedMediaKind(kind)} ${idx + 1}`;
      return {
        id: item.id ?? `m-${idx + 1}`,
        kind,
        src,
        title: item.title && !isDataUri(item.title) ? item.title : fallbackTitle,
        caption: item.caption ?? "",
        durationSec: item.durationSec,
        issueId: item.issueId ? toIssueId(item.issueId) : undefined,
        jobId: item.jobId ? item.jobId : undefined,
        transcript: cues,
        transcriptExcerpt:
          (item.transcriptExcerpt ?? "") ||
          (typeof item.transcript === "string" ? item.transcript : "") ||
          cues
            .map((c) => c.text)
            .filter(Boolean)
            .join(" "),
        annotations: parseArrayItems(item.annotations, parseMediaAnnotationRaw).map((a) => ({
          id: a.id,
          rect: storedAnnotationRect(a.rect),
          number: a.number,
          severity: a.severity,
          title: a.title,
          ...(a.body !== undefined ? { body: a.body } : {}),
          status: a.status,
          ...(a.issueId !== undefined ? { issueId: toIssueId(a.issueId) } : {}),
          ...(a.baseRowId !== undefined ? { baseRowId: a.baseRowId } : {}),
          ...(a.author !== undefined ? { author: a.author } : {}),
        })),
      };
    });

    const topTranscript = parseTranscriptCues(obj?.transcript, "top-cue");

    return {
      title: obj?.title ?? props.note.title,
      mediaKind: defaultKind,
      caption: obj?.caption ?? "",
      durationSec: obj?.durationSec,
      posterAsset: obj?.posterAsset,
      issueId: obj?.issueId ? toIssueId(obj.issueId) : undefined,
      items,
      topTranscript,
      topTranscriptExcerpt: (obj?.transcriptExcerpt ?? "") || (typeof obj?.transcript === "string" ? obj.transcript : ""),
    };
  });

  const storyboardModel = computed(() => {
    const src = shotsJson() ?? mediaJson();
    const styleGuide = src?.styleGuide;
    const palette = (styleGuide?.palette ?? []).filter((x): x is string => typeof x === "string");
    const shots: StoryboardShotModel[] = parseArrayItems(src?.shots, parseStoryboardShotRaw).map((s, idx) => ({
      id: s.id ?? `sh${String(idx + 1).padStart(2, "0")}`,
      scene: s.scene ?? "",
      durationSec: s.durationSec ?? 3,
      framing: s.framing ?? "wide",
      camera: s.camera ?? "static",
      visual: s.visual ?? "",
      dialogue: s.dialogue ?? "",
      sfx: s.sfx ?? "",
      transitionOut: s.transitionOut ?? "cut",
      status: s.status ?? "draft",
    }));
    return {
      aspectRatio: src?.aspectRatio ?? "16:9",
      fps: src?.fps ?? 30,
      visualTone: styleGuide?.visualTone ?? "",
      palette,
      shots,
    };
  });

  const motionModel = computed(() => {
    const obj = mediaJson();
    const contents = snapshot().contents;
    const scenes: MotionSceneModel[] = parseArrayItems(obj?.scenes, parseMotionSceneRaw).map((sc, idx) => {
      const file = sc.file ?? "";
      const detail = parseMotionSceneDetail(file ? contents.get(file)?.content : undefined);
      const directLayers = parseArrayItems(sc.layers, parseMotionLayerRaw);
      const detailLayers = parseArrayItems(detail?.layers, parseMotionLayerRaw);
      return {
        id: sc.id ?? `sc-${idx + 1}`,
        file,
        start: sc.start ?? 0,
        end: sc.end ?? 2,
        title: detail?.title ?? sc.title ?? sc.id ?? `Scene ${idx + 1}`,
        layers: detailLayers.length > 0 ? detailLayers : directLayers,
      };
    });
    return {
      width: obj?.width ?? 1920,
      height: obj?.height ?? 1080,
      fps: obj?.fps ?? 30,
      duration: Math.max(0.1, obj?.duration ?? 6),
      background: obj?.background || tone("side"),
      chapters: obj?.chapters ?? [],
      scenes,
    };
  });

  const safeShotIdx = computed(() => {
    const total = storyboardModel().shots.length;
    if (total === 0) return 0;
    return Math.max(0, Math.min(activeShotIdx(), total - 1));
  });
  const currentShot = computed(() => storyboardModel().shots[safeShotIdx()]);

  effect(() => {
    if (!shotPlaying() || !storyboardAnimatic() || storyboardModel().shots.length === 0) return;
    const shot = currentShot();
    const waitMs = Math.max(900, Math.round((shot?.durationSec ?? 3) * 1000));
    const timer = setTimeout(() => {
      const next = untracked(safeShotIdx) + 1;
      if (next >= storyboardModel().shots.length) {
        shotPlaying.set(false);
        activeShotIdx.set(0);
      } else {
        activeShotIdx.set(next);
      }
    }, waitMs);
    return () => clearTimeout(timer);
  });

  const clampedMotionHead = computed(() => Math.max(0, Math.min(motionModel().duration, motionHead())));
  const activeMotionScene = computed(() => {
    const tSec = clampedMotionHead();
    const scenes = motionModel().scenes;
    return scenes.find((sc) => tSec >= sc.start && tSec < sc.end) ?? scenes.at(-1) ?? scenes.at(0);
  });
  const motionProgress = computed(() => {
    const sc = activeMotionScene();
    if (!sc) return 1;
    const len = Math.max(0.1, sc.end - sc.start);
    return Math.max(0, Math.min(1, (clampedMotionHead() - sc.start) / len));
  });

  effect(() => {
    if (userPickedTab()) return;
    const kind = mediaJson()?.mediaKind?.toLowerCase();
    if (kind === "storyboard" && storyboardModel().shots.length > 0) {
      tabMode.set("storyboard");
    } else if (kind === "motion" && motionModel().scenes.length > 0) {
      tabMode.set("motion");
    }
  });

  useInterval(() => {
    if (!untracked(motionPlaying)) return;
    const next = untracked(motionHead) + 0.05;
    const max = motionModel().duration;
    if (next >= max) {
      if (untracked(motionLoop)) motionHead.set(0);
      else {
        motionHead.set(max);
        motionPlaying.set(false);
      }
    } else {
      motionHead.set(Number(next.toFixed(2)));
    }
  }, 50);

  cleanup(() => {
    if (untracked(activeAudioId) !== undefined) {
      background(api.host.stopAudio());
    }
  });

  const togglePlayItem = (item: MediaItemModel) => {
    if (activeAudioId() === item.id) {
      activeAudioId.set(undefined);
      background(api.host.stopAudio());
      return;
    }
    if (!item.src) return;
    activeAudioId.set(item.id);
    void playAudio(item.src, 0).catch((e) => {
      toast(reasonOf(e), "bad");
      if (untracked(activeAudioId) === item.id) activeAudioId.set(undefined);
    });
  };

  const annotationsForItem = (item: MediaItemModel): readonly MediaAnnotation[] => localAnnotationsByItem()[item.id] ?? item.annotations;

  const saveItemAnnotations = (itemId: string, nextAnnotations: readonly MediaAnnotation[]) => {
    const prevMap = untracked(localAnnotationsByItem);
    const hadPrev = Object.prototype.hasOwnProperty.call(prevMap, itemId);
    const prevValue = prevMap[itemId];
    localAnnotationsByItem.set({ ...prevMap, [itemId]: nextAnnotations });
    const raw = untracked(snapshot).contents.get("structure/media.json")?.content;
    if (!raw) return;
    const parsedDoc = parseJsonObject(raw);
    const itemsArr = parsedDoc ? jsonArr(parsedDoc, "items") : undefined;
    if (!parsedDoc || !itemsArr) return;
    const updatedItems = itemsArr.map((entry, idx) => {
      const obj = asJsonObject(entry);
      if (!obj) return entry;
      const recId = jsonStr(obj, "id") ?? `m-${idx + 1}`;
      return recId === itemId ? { ...obj, annotations: nextAnnotations } : entry;
    });
    const content = encodeJsonFile({ ...parsedDoc, items: updatedItems });
    void api.note.file
      .write({
        id: props.note.id,
        files: [{ path: "structure/media.json", content, mime: "application/json" }],
        summary: "Update media annotations",
      })
      .catch((e) => {
        const cur = untracked(localAnnotationsByItem);
        if (cur[itemId] === nextAnnotations) {
          if (hadPrev && prevValue !== undefined) {
            localAnnotationsByItem.set({ ...cur, [itemId]: prevValue });
          } else {
            const { [itemId]: _removed, ...rest } = cur;
            localAnnotationsByItem.set(rest);
          }
        }
        toast(reasonOf(e), "bad");
      });
  };

  const lightboxPictures = computed((): readonly Picture[] => {
    const id = lightboxItemId();
    if (!id) return [];
    const item = mediaDoc().items.find((it) => it.id === id);
    if (!item || !item.src) return [];
    return [
      {
        src: item.src,
        name: item.title || item.caption || localizedMediaKind(item.kind),
        renderOverlay: (frame) => (
          <MediaAnnotationOverlay
            scopeId={`lb-${item.id}`}
            annotations={annotationsForItem(item)}
            containerWidth={frame().width}
            containerHeight={frame().height}
            naturalWidth={frame().naturalWidth}
            naturalHeight={frame().naturalHeight}
            showOverlay
            unresolvedOnly={false}
            editable={props.version === undefined}
            selectedId={selectedAnnotationByItem()[item.id]}
            onSelect={(annId) => selectedAnnotationByItem.set({ ...untracked(selectedAnnotationByItem), [item.id]: annId })}
            onChange={(next) => saveItemAnnotations(item.id, next)}
            onOpenIssue={props.onOpenIssue}
          />
        ),
      },
    ];
  });

  const exportAssetFile = (meta: NoteFileMeta) => {
    void api.note.file
      .get({ id: props.note.id, path: meta.path, ...(props.version !== undefined ? { version: props.version } : {}) })
      .then((file) => {
        const name = meta.path.split("/").pop() || "asset";
        if (file.encoding === "base64") return saveBase64File(name, file.mime, file.content);
        return saveTextFile(name, file.mime, file.content);
      })
      .then((saved) => {
        if (saved) toast(t("web.base.form.save"));
      })
      .catch((e) => toast(reasonOf(e), "bad"));
  };

  const tabOptions = computed(() => {
    const opts: { value: MediaTabMode; label: string; count?: number }[] = [
      { value: "media", label: t("web.note.types.media"), count: mediaDoc().items.length },
    ];
    if (storyboardModel().shots.length > 0) {
      opts.push({ value: "storyboard", label: t("web.note.media.storyboard"), count: storyboardModel().shots.length });
    }
    if (motionModel().scenes.length > 0) {
      opts.push({ value: "motion", label: t("web.note.media.motion"), count: motionModel().scenes.length });
    }
    opts.push({ value: "assets", label: t("web.note.page.filesTab"), count: assetFiles().length });
    return opts;
  });

  useVdpNode({ testId: "note-media-view", role: "region" });

  return (
    <View testID="note-media-view" class="min-h-0 min-w-0 flex-1 bg-page">
      <View class="shrink-0 flex-row items-center justify-between gap-2 bg-page px-4 py-2">
        <Segmented
          testid="media-mode-tabs"
          label={t("web.note.page.viewMode")}
          value={tabMode()}
          onChange={(m) => {
            userPickedTab.set(true);
            tabMode.set(m);
          }}
          options={tabOptions()}
        />
        <View class="shrink-0 flex-row items-center gap-2">
          <If when={mediaDoc().durationSec !== undefined && (mediaDoc().durationSec ?? 0) > 0}>
            <Text class="text-2xs text-faint tabular-nums">{durationText(mediaDoc().durationSec ?? 0)}</Text>
          </If>
        </View>
      </View>

      <If when={tabMode() === "media"}>
        <Scroll testID="media-items-panel" class="min-h-0 flex-1" contentClass="gap-4 px-4 pt-2 pb-6">
          <If when={mediaDoc().caption}>{(cap) => <Text class="text-xs leading-relaxed text-muted">{cap()}</Text>}</If>

          <If when={mediaDoc().items.length > 0 || assetFiles().length > 0} else={<Empty icon="media">{t("web.library.empty")}</Empty>}>
            <View class="gap-3">
              <Each of={mediaDoc().items} key={(item) => item.id}>
                {(item) => {
                  const playing = () => activeAudioId() === item().id;
                  return (
                    <View testID={`media-item-${item().id}`} class="gap-2.5 rounded-xl border border-line bg-side p-3.5">
                      <View class="flex-row items-center justify-between gap-2">
                        <View class="min-w-0 flex-1 flex-row items-center gap-2">
                          <View class="size-7 shrink-0 items-center justify-center rounded-md border border-line bg-page">
                            <Icon name={mediaKindIcon(item().kind)} size={14} tone="accent" />
                          </View>
                          <View class="min-w-0 flex-1">
                            <Text class="truncate text-sm font-semibold text-ink">{item().title}</Text>
                            <Text class="truncate text-2xs text-faint">{displayMediaSubtitle(item())}</Text>
                          </View>
                        </View>
                        <View class="shrink-0 flex-row items-center gap-1.5">
                          <If when={item().durationSec !== undefined}>
                            <Text class="text-2xs text-muted tabular-nums">{durationText(item().durationSec ?? 0)}</Text>
                          </If>
                          <If when={item().issueId && props.onOpenIssue !== undefined ? item().issueId : undefined}>
                            {(issId) => (
                              <Button size="compact" tone="quiet" icon="issues" onPress={() => props.onOpenIssue?.(issId())}>
                                {formatIssueBadge(issId())}
                              </Button>
                            )}
                          </If>
                          <If when={item().kind === "audio" && item().src !== ""}>
                            <Button
                              size="compact"
                              tone={playing() ? "danger" : "plain"}
                              icon={playing() ? "stop" : "play"}
                              testID={`media-play-${item().id}`}
                              onPress={() => togglePlayItem(item())}
                            >
                              {playing() ? t("web.base.stop") : t("web.base.play")}
                            </Button>
                          </If>
                          <If when={item().kind === "video" && item().src !== ""}>
                            <Button
                              size="compact"
                              tone="plain"
                              icon="play"
                              testID={`media-preview-${item().id}`}
                              onPress={() => {
                                previewVideoId.set(previewVideoId() === item().id ? undefined : item().id);
                                void Promise.resolve(host.openExternal(item().src)).catch((err) => reportIgnored("mediaView.openExternal", err));
                              }}
                            >
                              {t("web.note.media.videoPreview")}
                            </Button>
                          </If>
                        </View>
                      </View>

                      <If when={item().caption}>
                        <Text class="text-xs leading-relaxed text-muted">{item().caption}</Text>
                      </If>

                      <If when={item().kind === "image" && item().src !== ""}>
                        <MediaAnnotationStage
                          scopeId={`media-view-${item().id}`}
                          src={item().src}
                          caption={item().caption || item().title}
                          annotations={annotationsForItem(item())}
                          editable={props.version === undefined}
                          stageClass="h-72"
                          selectedAnnotationId={selectedAnnotationByItem()[item().id]}
                          onSelectAnnotation={(annId) => selectedAnnotationByItem.set({ ...untracked(selectedAnnotationByItem), [item().id]: annId })}
                          onChangeAnnotations={(next) => saveItemAnnotations(item().id, next)}
                          onOpenLightbox={() => lightboxItemId.set(item().id)}
                          onOpenIssue={props.onOpenIssue}
                        />
                      </If>

                      <If when={previewVideoId() === item().id}>
                        <View
                          testID={`media-video-stage-${item().id}`}
                          class="flex-row items-center justify-between gap-2 rounded-lg border border-line bg-page px-3 py-2"
                        >
                          <View class="min-w-0 flex-1 flex-row items-center gap-2">
                            <Icon name="video" size={14} tone="accent" />
                            <Text class="truncate text-xs text-ink">{displayMediaSubtitle(item())}</Text>
                          </View>
                          <Button size="compact" tone="quiet" icon="open" onPress={() => void host.openExternal(item().src)}>
                            {t("web.library.content.inspector.openExternal")}
                          </Button>
                        </View>
                      </If>

                      <If
                        when={item().transcript.length > 0}
                        else={
                          <If when={item().transcriptExcerpt}>
                            {(excerpt) => (
                              <View testID={`media-transcript-excerpt-${item().id}`} class="mt-2.5 gap-1 border-t border-line pt-2.5">
                                <Text class="text-2xs font-semibold text-muted">{t("web.note.media.transcriptPreview")}</Text>
                                <Text class="line-clamp-3 text-xs leading-relaxed text-ink">{excerpt()}</Text>
                              </View>
                            )}
                          </If>
                        }
                      >
                        <View testID={`media-transcript-${item().id}`} class="mt-2.5 gap-1.5 border-t border-line pt-2.5">
                          <Each of={item().transcript} key={(cue) => cue.id}>
                            {(cue) => (
                              <View class="flex-row items-start gap-2.5">
                                <Text class="w-12 shrink-0 text-2xs leading-5 text-faint tabular-nums">{durationText(cue().startSec)}</Text>
                                <If when={cue().speaker}>
                                  <Text class="shrink-0 text-2xs leading-5 font-semibold text-accent">{cue().speaker}</Text>
                                </If>
                                <Text class="min-w-0 flex-1 text-xs leading-5 text-ink">{cue().text}</Text>
                              </View>
                            )}
                          </Each>
                        </View>
                      </If>
                    </View>
                  );
                }}
              </Each>
            </View>
          </If>

          <If when={mediaDoc().topTranscript.length > 0}>
            <View testID="media-top-transcript" class="gap-1.5 border-t border-line pt-3">
              <Each of={mediaDoc().topTranscript} key={(cue) => cue.id}>
                {(cue) => (
                  <View class="flex-row items-start gap-2.5">
                    <Text class="w-12 shrink-0 text-2xs leading-5 text-faint tabular-nums">{durationText(cue().startSec)}</Text>
                    <If when={cue().speaker}>
                      <Text class="shrink-0 text-2xs leading-5 font-semibold text-accent">{cue().speaker}</Text>
                    </If>
                    <Text class="min-w-0 flex-1 text-xs leading-5 text-ink">{cue().text}</Text>
                  </View>
                )}
              </Each>
            </View>
          </If>
          <If when={mediaDoc().topTranscript.length === 0 && mediaDoc().topTranscriptExcerpt !== ""}>
            <View testID="media-top-transcript-excerpt" class="gap-1 border-t border-line pt-3">
              <Text class="text-2xs font-semibold text-muted">{t("web.note.media.transcriptPreview")}</Text>
              <Text class="text-xs leading-relaxed text-ink">{mediaDoc().topTranscriptExcerpt}</Text>
            </View>
          </If>
        </Scroll>
      </If>

      <If when={tabMode() === "storyboard"}>
        <Scroll testID="media-storyboard-panel" class="min-h-0 flex-1" contentClass="gap-4 p-4">
          <View class="flex-row flex-wrap items-center justify-between gap-2">
            <View class="flex-row items-center gap-2">
              <Text class="tabular-nums text-xs text-muted">{`${storyboardModel().aspectRatio} · ${storyboardModel().fps} fps`}</Text>
              <If when={storyboardModel().visualTone}>
                <Text class="text-xs text-ink">{storyboardModel().visualTone}</Text>
              </If>
            </View>
            <Button
              size="compact"
              tone={storyboardAnimatic() ? "primary" : "plain"}
              icon={storyboardAnimatic() ? "play" : "catalog"}
              testID="media-storyboard-toggle"
              onPress={() => {
                shotPlaying.set(false);
                storyboardAnimatic.set(!storyboardAnimatic());
              }}
            >
              {storyboardAnimatic() ? t("web.note.media.grid") : t("web.note.media.animatic")}
            </Button>
          </View>

          <If when={storyboardAnimatic() && currentShot() !== undefined}>
            <If when={currentShot()}>
              {(sh) => (
                <View testID="media-storyboard-animatic" class="mx-auto w-full max-w-3xl overflow-hidden rounded-xl border border-line bg-side shadow-raise">
                  <View class="relative h-60 w-full bg-page">
                    <FramingGuide framing={sh().framing} color={tone("accent")} />
                    <View class="absolute top-3 left-3 rounded-sm border border-line bg-side px-2 py-0.5">
                      <Text class="text-2xs font-semibold text-ink">{`${sh().id.toUpperCase()} · ${sh().scene}`}</Text>
                    </View>
                    <View class="absolute top-3 right-3 rounded-sm border border-line bg-side px-2 py-0.5">
                      <Text class="text-2xs text-muted">{`${sh().framing} · ${sh().camera} · ${sh().durationSec}s`}</Text>
                    </View>
                  </View>
                  <View class="flex-row items-center justify-between gap-2 border-t border-line p-3">
                    <View class="flex-row items-center gap-1.5">
                      <IconButton
                        icon="previous"
                        size={14}
                        label={t("web.base.lightbox.prev")}
                        disabled={safeShotIdx() <= 0}
                        onClick={() => {
                          shotPlaying.set(false);
                          activeShotIdx.set(Math.max(0, safeShotIdx() - 1));
                        }}
                      />
                      <Button
                        size="compact"
                        tone={shotPlaying() ? "danger" : "primary"}
                        icon={shotPlaying() ? "stop" : "play"}
                        onPress={() => shotPlaying.set(!shotPlaying())}
                      >
                        {shotPlaying() ? t("web.base.stop") : t("web.base.play")}
                      </Button>
                      <IconButton
                        icon="next"
                        size={14}
                        label={t("web.base.lightbox.next")}
                        disabled={safeShotIdx() >= storyboardModel().shots.length - 1}
                        onClick={() => {
                          shotPlaying.set(false);
                          activeShotIdx.set(Math.min(storyboardModel().shots.length - 1, safeShotIdx() + 1));
                        }}
                      />
                    </View>
                    <Text class="text-2xs text-muted tabular-nums">{`${safeShotIdx() + 1} / ${storyboardModel().shots.length}`}</Text>
                  </View>
                </View>
              )}
            </If>
          </If>

          <If when={!storyboardAnimatic()}>
            <View class="flex-row flex-wrap gap-3">
              <Each of={storyboardModel().shots} key={(sh) => sh.id}>
                {(sh) => (
                  <View testID={`media-shot-${sh().id}`} class="min-w-68 flex-1 gap-2 rounded-xl border border-line bg-side p-3">
                    <View class="relative h-24 w-full overflow-hidden rounded-md border border-line bg-page">
                      <FramingGuide framing={sh().framing} color={tone("accent")} />
                      <View class="absolute top-1.5 left-1.5 rounded-xs border border-line bg-side px-1.5 py-0.5">
                        <Text class="font-mono text-2xs font-semibold text-ink">{sh().id.toUpperCase()}</Text>
                      </View>
                    </View>
                    <View class="flex-row items-center justify-between gap-2">
                      <Text class="truncate text-sm font-semibold text-ink">{sh().scene || t("web.note.media.shot")}</Text>
                      <Text class="text-2xs text-muted tabular-nums">{`${sh().durationSec}s`}</Text>
                    </View>
                    <If when={sh().visual}>
                      <Text class="text-xs leading-relaxed text-ink">{sh().visual}</Text>
                    </If>
                    <If when={sh().dialogue}>
                      <Text class="text-xs text-muted">{sh().dialogue}</Text>
                    </If>
                  </View>
                )}
              </Each>
            </View>
          </If>
        </Scroll>
      </If>

      <If when={tabMode() === "motion"}>
        <Scroll testID="media-motion-panel" class="min-h-0 flex-1" contentClass="gap-4 p-4">
          <View
            testID="media-motion-stage"
            class="mx-auto h-64 w-full max-w-3xl items-center justify-center overflow-hidden rounded-xl border border-line p-6 shadow-raise"
            style={{ backgroundColor: motionModel().background }}
          >
            <If when={activeMotionScene()}>
              {(sc) => (
                <View class="w-full max-w-xl items-center gap-3">
                  <Each of={sc().layers} key={(l, idx) => l.id ?? String(idx)}>
                    {(layer, idx) => {
                      const staggered = () => Math.max(0, Math.min(1, motionProgress() - idx() * 0.08));
                      const anim = () => evaluateMotionLayer(layer(), staggered());
                      const text = () => layer().text ?? layer().label ?? sc().title;
                      return (
                        <View
                          class="rounded-lg border border-line bg-page px-4 py-2"
                          style={{
                            opacity: anim().opacity,
                            transform: [{ translateY: anim().offsetY }, { scale: anim().scale }],
                          }}
                        >
                          <Text class="text-base font-semibold text-ink">{text()}</Text>
                        </View>
                      );
                    }}
                  </Each>
                </View>
              )}
            </If>
          </View>

          <View class="mx-auto w-full max-w-3xl gap-2 rounded-xl border border-line bg-side p-3">
            <View class="h-1.5 w-full overflow-hidden rounded-full bg-page">
              <View class="h-full rounded-full bg-accent" style={{ width: `${Math.round((clampedMotionHead() / motionModel().duration) * 100)}%` }} />
            </View>
            <View class="flex-row flex-wrap items-center justify-between gap-2">
              <View class="flex-row items-center gap-1.5">
                <Button
                  size="compact"
                  tone={motionPlaying() ? "danger" : "primary"}
                  icon={motionPlaying() ? "stop" : "play"}
                  testID="media-motion-play"
                  onPress={() => {
                    if (!motionPlaying() && clampedMotionHead() >= motionModel().duration) motionHead.set(0);
                    motionPlaying.set(!motionPlaying());
                  }}
                >
                  {motionPlaying() ? t("web.base.stop") : t("web.base.play")}
                </Button>
                <IconButton
                  icon="refresh"
                  size={14}
                  label={t("web.base.form.reset")}
                  onClick={() => {
                    motionPlaying.set(false);
                    motionHead.set(0);
                  }}
                />
              </View>
              <View class="flex-row items-center gap-3">
                <Toggle label={t("web.note.media.loop")} checked={motionLoop()} onChange={(v) => motionLoop.set(v)} />
                <Text class="text-xs text-muted tabular-nums">
                  {`${clampedMotionHead().toFixed(1)}s / ${motionModel().duration.toFixed(1)}s · ${motionModel().width}×${motionModel().height}`}
                </Text>
              </View>
            </View>
          </View>
        </Scroll>
      </If>

      <If when={tabMode() === "assets"}>
        <Scroll testID="media-assets-panel" class="min-h-0 flex-1" contentClass="gap-2 p-4">
          <If when={assetFiles().length > 0} else={<Empty icon="folder">{t("web.library.empty")}</Empty>}>
            <Each of={assetFiles()} key={(f) => f.path}>
              {(file) => (
                <View
                  testID={`media-asset-${file().path}`}
                  class="flex-row items-center justify-between gap-3 rounded-lg border border-line bg-side px-3 py-2.5"
                >
                  <View class="min-w-0 flex-1 flex-row items-center gap-2">
                    <Icon name="file" size={14} tone="muted" />
                    <View class="min-w-0 flex-1">
                      <Text class="truncate font-mono text-xs font-medium text-ink">{file().path}</Text>
                      <Text class="text-2xs text-faint tabular-nums">{`${file().mime} · ${file().size} B`}</Text>
                    </View>
                  </View>
                  <View class="shrink-0 flex-row items-center gap-1">
                    <CountPill count={file().hash.slice(0, 7)} />
                    <IconButton icon="download" size={14} label={t("web.base.form.save")} onClick={() => exportAssetFile(file())} />
                  </View>
                </View>
              )}
            </Each>
          </If>
        </Scroll>
      </If>

      <Lightbox
        pictures={lightboxPictures()}
        at={lightboxPictures().length > 0 ? 0 : undefined}
        onAt={(at) => {
          if (at === undefined) lightboxItemId.set(undefined);
        }}
      />
    </View>
  );
}
