// Narrow host boundary for core `design/` primitives so design components stay completely decoupled from `infra/`.
import { context, nativeModule, untracked, type ComponentHostProps, type JSX, type Modifiers, type ViewRef } from "nsh";
import type { TextViewClasses, TextViewLinks, TextViewStyles } from "nsh/base";

import type {
  Agent,
  Attachment,
  AttachmentFile,
  CompareMarkdownSegment,
  CompareSpec,
  DocBlock,
  HostMotionChoice,
  Missing,
  QrMatrix,
  RuntimeInfo,
  SettingsStatus,
  WikiSegment,
} from "@vibevalley/protocol";

import { installScrollbarTheme } from "./scrollbar";
import { toast as pushToast, type Tone as ToastTone } from "./toasts";

export type { QrMatrix };

export type DesignJsonValue = string | number | boolean | null | readonly DesignJsonValue[] | { readonly [key: string]: DesignJsonValue };
export type DesignJsonObject = Readonly<Record<string, DesignJsonValue>>;

export interface DesignProbeNode {
  readonly testId: string;
  readonly role?: string;
  readonly parentId?: string | undefined;
  readonly clipsChildren?: boolean | undefined;
  readonly text?: () => string | undefined;
  readonly getRef?: () => ViewRef | undefined;
  readonly getLineCount?:
    | ((bounds: { readonly x: number; readonly y: number; readonly width: number; readonly height: number } | undefined) => number | undefined)
    | undefined;
  readonly getFocused?: (() => boolean | undefined) | undefined;
  readonly getNaturalWidth?: (() => number | undefined) | undefined;
  readonly getNaturalHeight?: (() => number | undefined) | undefined;
  readonly getImageError?: (() => boolean | undefined) | undefined;
  readonly onPress?: () => void;
}

export interface DesignCodeCopyEvent {
  code: string;
  language?: string | null;
}

export interface DesignDiagramPressEvent {
  source: string;
}

export interface DesignGenUiActionEvent {
  action: string;
  payload: string;
  stateJson?: string;
}

export interface DesignSvgNodeSelectEvent {
  nodeId: string;
  group: string;
  step: number;
}

export interface DesignWidgetStateEvent {
  widgetId: string;
  stateJson: string;
  patchJson: string;
}

export interface DesignWidgetActionPayload {
  text?: string | null;
  path?: string | null;
  href?: string | null;
  content?: string | null;
  patch?: string | null;
  summary?: string | null;
  kind?: string | null;
  message?: string | null;
  line?: number | null;
  column?: number | null;
  source?: string | null;
}

export interface DesignWidgetActionEvent {
  action: string;
  payload: DesignWidgetActionPayload;
  stateJson: string;
}

export interface DesignIssuePressEvent {
  number: number;
}

export interface DesignLinkPressEvent {
  url: string;
  modifiers: Modifiers;
}

export interface DesignMentionPressEvent {
  name: string;
}

export interface DesignTaskPressEvent {
  index: number;
  checked: boolean;
}

export interface DesignRichExportResult {
  ok: boolean;
  svg?: string | null;
  pngDataUrl?: string | null;
  width?: number | null;
  height?: number | null;
  error?: string | null;
}

export interface DesignChartTableSeries {
  name: string;
  data: number[];
}

export interface DesignChartTableData {
  labels: string[];
  series: DesignChartTableSeries[];
}

export interface DesignRichNative {
  readonly exportChart?: (spec: string, dark: boolean, includePng: boolean) => DesignRichExportResult;
  readonly exportDiagram?: (source: string, dark: boolean, includePng: boolean) => DesignRichExportResult;
  readonly chartTableData?: (spec: string) => DesignChartTableData | null;
  readonly VvCanvas: (props: ComponentHostProps & { data: string; showGrid?: boolean; padding?: number }) => JSX.Element;
  readonly VvChart: (props: ComponentHostProps & { spec: string; title?: string | null }) => JSX.Element;
  readonly VvCodeBlock: (
    props: ComponentHostProps & {
      code: string;
      language?: string | null;
      foldLines?: number;
      selectable?: boolean;
      wrap?: boolean;
      onCopy?: (event: DesignCodeCopyEvent) => void;
    },
  ) => JSX.Element;
  readonly VvDiagram: (
    props: ComponentHostProps & {
      source: string;
      maxWidth?: number | null;
      interactive?: boolean;
      onPress?: (event: DesignDiagramPressEvent) => void;
    },
  ) => JSX.Element;
  readonly VvGenUi: (
    props: ComponentHostProps & {
      spec: string;
      streaming?: boolean;
      state?: DesignJsonObject | null;
      onAction?: (event: DesignGenUiActionEvent) => void;
    },
  ) => JSX.Element;
  readonly VvSvgStage?: (
    props: ComponentHostProps & {
      svgMarkup: string;
      state?: DesignJsonObject | null;
      activeStep?: number;
      maxWidth?: number;
      onNodeSelect?: (event: DesignSvgNodeSelectEvent) => void;
    },
  ) => JSX.Element;
  readonly inspectSvgStage?: (svgMarkup: string, stateJson: string | null, activeStep: number | null, dark: boolean) => string;
  readonly VvIcon: (
    props: ComponentHostProps & { name: string; size?: number; color?: string; tone?: string; alpha?: number; label?: string | null },
  ) => JSX.Element;
  readonly VvMarkdown: (
    props: ComponentHostProps & {
      text: string;
      size?: "base" | "sm" | "doc";
      baseDir?: string | null;
      mentions?: boolean;
      issueRevision?: number;
      streaming?: boolean;
      selectable?: boolean;
      links?: TextViewLinks;
      classes?: TextViewClasses;
      styles?: TextViewStyles;
      onLinkPress?: (event: DesignLinkPressEvent) => void;
      onIssuePress?: (event: DesignIssuePressEvent) => void;
      onMentionPress?: (event: DesignMentionPressEvent) => void;
      onTaskPress?: (event: DesignTaskPressEvent) => void;
      onCodeCopy?: (event: DesignCodeCopyEvent) => void;
      onGenUiAction?: (event: DesignGenUiActionEvent) => void;
      onDiagramPress?: (event: DesignDiagramPressEvent) => void;
      onWidgetStateChange?: (event: DesignWidgetStateEvent) => void;
      onWidgetAction?: (event: DesignWidgetActionEvent) => void;
    },
  ) => JSX.Element;
  readonly VvWidget?: (
    props: ComponentHostProps & {
      widgetId?: string;
      title?: string | null;
      source: string;
      /** The widget block's props object, as the contract types it. */
      props?: Extract<DocBlock, { type: "widget" }>["props"] | null;
      state?: DesignJsonObject | null;
      contextJson?: string | null;
      stateKey?: string | null;
      height?: number | null;
      taskMode?: boolean;
      onStateChange?: (event: DesignWidgetStateEvent) => void;
      onAction?: (event: DesignWidgetActionEvent) => void;
    },
  ) => JSX.Element;
}

export interface DesignMarkdownAttachmentImage {
  readonly id: string;
  readonly alt: string;
  readonly rawUrl: string;
}

export interface DesignMarkdownSegment {
  readonly kind: string;
  readonly text?: string | null;
  readonly items: readonly DesignMarkdownAttachmentImage[];
}

/** The part of the native `VvCore` module design components use (`infra/rich.gen.ts`, generated from crates/rich). */
export interface DesignCoreBridge {
  readonly parseCompareSpec?: (raw: string) => CompareSpec | null;
  readonly splitCompareBlocks?: (text: string) => CompareMarkdownSegment[];
  readonly formatCompareBlock?: (spec: CompareSpec) => string;
  readonly isDualCompare?: (spec: CompareSpec) => boolean;
  readonly wikilinkSegments?: (text: string) => WikiSegment[];
  readonly extractAttachmentId?: (rawUrl: string) => string | null;
  readonly splitAttachmentImages?: (text: string) => DesignMarkdownSegment[];
}

type DesignRichModule = DesignRichNative & DesignCoreBridge;

let richResolved = false;
let cachedRich: DesignRichModule | undefined;
let coreBridgeGetter: (() => DesignCoreBridge | undefined) | undefined;

function defaultRichModule(): DesignRichModule | undefined {
  if (richResolved) return cachedRich;
  richResolved = true;
  try {
    cachedRich = nativeModule<DesignRichModule>("vibevalley/rich");
  } catch {
    cachedRich = undefined;
  }
  return cachedRich;
}

/** Registers the host-provided synchronous core bridge getter (`app/DesignHost` wires `infra/rich::coreBridge`). */
export function registerDesignCoreBridge(getter: (() => DesignCoreBridge | undefined) | undefined): void {
  coreBridgeGetter = getter;
}

/** Returns the active synchronous `Compare` core bridge (host-registered bridge or direct `"vibevalley/rich"` native module). */
export function getDesignCoreBridge(): DesignCoreBridge | undefined {
  return coreBridgeGetter ? coreBridgeGetter() : defaultRichModule();
}

export const fileUrl = (path: string) => `file://${encodeURI(path)}`;

export interface DesignHost {
  readonly openExternal: (url: string) => void | Promise<unknown>;
  readonly openFile: (path: string) => void | Promise<unknown>;
  readonly navigate: (path: string, options?: { replace?: boolean }) => void;
  readonly saveFile: (path: string, name?: string) => Promise<{ saved: boolean }>;
  readonly renderQr: (text: string, border: number) => Promise<QrMatrix | undefined>;
  readonly toast: (text: string, tone?: ToastTone) => void;
  readonly motion?: (choice: HostMotionChoice) => void;
  readonly getPrefWidth: (pane: string) => number | undefined;
  readonly setPrefWidth: (pane: string, width: number | undefined) => void;
  readonly formatError: (error: unknown) => string;
  readonly rich?: () => DesignRichNative | undefined;
  readonly useAttachmentFile?: (id: () => string) => () => AttachmentFile | undefined;
  readonly openAttachment?: (id: string) => Promise<void>;
  readonly uploadAttachmentBlob?: (file: File | Blob, fallbackName: string) => Promise<Attachment>;
  readonly importLocalAttachment?: (uri: string) => Promise<Attachment>;
  readonly useAssetsDir?: () => () => string | undefined;
  readonly openTerminal?: (req: { readonly cwd: string; readonly title?: string }) => Promise<unknown>;
  readonly isProbeEnabled?: () => boolean;
  readonly useProbe?: (node: DesignProbeNode) => void;
  readonly useAgents?: () => () => readonly Agent[];
  readonly useRuntimes?: () => () => readonly RuntimeInfo[];
  readonly useSettings?: () => () => SettingsStatus | undefined;
  readonly readinessFix?: (missing: Missing) => { readonly words: string; readonly href: string };
  readonly matchesSearch?: (query: string, fields: readonly (string | undefined)[]) => boolean;
  readonly useActive?: () => () => boolean;
}

export interface ResolvedDesignHost extends DesignHost {
  readonly rich: () => DesignRichNative | undefined;
  readonly useAttachmentFile: (id: () => string) => () => AttachmentFile | undefined;
  readonly openAttachment: (id: string) => Promise<void>;
  readonly uploadAttachmentBlob: (file: File | Blob, fallbackName: string) => Promise<Attachment>;
  readonly importLocalAttachment: (uri: string) => Promise<Attachment>;
  readonly useAssetsDir: () => () => string | undefined;
  readonly openTerminal: (req: { readonly cwd: string; readonly title?: string }) => Promise<unknown>;
  readonly isProbeEnabled: () => boolean;
  readonly useProbe: (node: DesignProbeNode) => void;
  readonly useAgents: () => () => readonly Agent[];
  readonly useRuntimes: () => () => readonly RuntimeInfo[];
  readonly useSettings: () => () => SettingsStatus | undefined;
  readonly readinessFix: (missing: Missing) => { readonly words: string; readonly href: string };
  readonly matchesSearch: (query: string, fields: readonly (string | undefined)[]) => boolean;
  readonly useActive: () => () => boolean;
}

const emptyAgents: readonly Agent[] = [];
const emptyRuntimes: readonly RuntimeInfo[] = [];

const defaultDesignHost: ResolvedDesignHost = {
  openExternal: () => {},
  openFile: () => {},
  navigate: () => {},
  saveFile: () => Promise.resolve({ saved: false }),
  renderQr: () => Promise.resolve(undefined),
  toast: pushToast,
  getPrefWidth: () => undefined,
  setPrefWidth: () => {},
  formatError: (error) => (error instanceof Error ? error.message : String(error)),
  rich: defaultRichModule,
  useAttachmentFile: () => () => undefined,
  openAttachment: () => Promise.resolve(),
  uploadAttachmentBlob: () => Promise.reject(new Error("Attachment upload host is unavailable")),
  importLocalAttachment: () => Promise.reject(new Error("Attachment import host is unavailable")),
  useAssetsDir: () => () => undefined,
  openTerminal: () => Promise.resolve(),
  isProbeEnabled: () => false,
  useProbe: () => {},
  useAgents: () => () => emptyAgents,
  useRuntimes: () => () => emptyRuntimes,
  useSettings: () => () => undefined,
  readinessFix: () => ({ words: "", href: "/settings" }),
  matchesSearch: (query, fields) => {
    const q = query.trim().toLowerCase();
    if (!q) return true;
    return fields.some((f) => (f ?? "").toLowerCase().includes(q));
  },
  useActive: () => () => true,
};

const DesignHostContext = context<ResolvedDesignHost>(defaultDesignHost);

export function useDesignHost(): ResolvedDesignHost {
  return DesignHostContext();
}

/** Registers a design primitive with the VDP probe when enabled and `testId` is non-empty; zero-cost no-op when off. */
export function useDesignProbe(getTestId: () => string | undefined, build: () => Omit<DesignProbeNode, "testId">): boolean {
  const designHost = useDesignHost();
  if (!designHost.isProbeEnabled()) return false;
  const testId = untracked(getTestId);
  if (testId === undefined || testId === "") return false;
  designHost.useProbe({ testId, ...build() });
  return true;
}

export function useDesignAttachmentUrl(id: () => string): () => string | undefined {
  const file = useDesignHost().useAttachmentFile(id);
  return () => {
    const f = file();
    return f ? fileUrl(f.path) : undefined;
  };
}

export function DesignHostProvider(props: { host: DesignHost; children: JSX.Element }) {
  installScrollbarTheme();
  const resolved: ResolvedDesignHost = untracked(() => ({ ...defaultDesignHost, ...props.host }));
  return <DesignHostContext.Provider value={resolved}>{props.children}</DesignHostContext.Provider>;
}

/** Navigates to an internal path via `navigate`, or opens an external URL via `openExternal`. */
export function followDesignHref(host: DesignHost, href: string, options?: { replace?: boolean }): void {
  const trimmed = href.trim();
  if (!trimmed) return;
  if (trimmed.startsWith("/")) {
    host.navigate(trimmed, options);
  } else {
    void host.openExternal(trimmed);
  }
}
