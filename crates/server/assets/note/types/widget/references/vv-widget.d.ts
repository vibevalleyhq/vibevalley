/** Type declarations for VibeValley QuickJS Widget SDK (`skill://note/widget/references/vv-widget.d.ts`). */

export type VvWidgetAlign = "start" | "center" | "end" | "stretch";
export type VvWidgetTone = "default" | "muted" | "accent" | "positive" | "warning" | "danger";
export type VvWidgetTextSize = "xs" | "sm" | "md" | "lg" | "xl";
export type VvWidgetTextAlign = "left" | "center" | "right";

export interface VvWidgetNode {
  readonly kind: string;
}

export type VvWidgetCanvasCmd =
  | { op: "rect"; x: number; y: number; w: number; h: number; rx?: number; fill?: string; stroke?: string }
  | { op: "circle"; cx: number; cy: number; r: number; fill?: string; stroke?: string }
  | { op: "line"; x1: number; y1: number; x2: number; y2: number; stroke?: string; strokeWidth?: number }
  | { op: "text"; x: number; y: number; text: string; fill?: string; size?: number }
  | { op: "path"; d: string; fill?: string; stroke?: string; strokeWidth?: number };

export interface VvWidgetUiSdk {
  Row(props: { gap?: number; align?: VvWidgetAlign; wrap?: boolean; children?: VvWidgetNode[] }): VvWidgetNode;
  Col(props: { gap?: number; align?: VvWidgetAlign; children?: VvWidgetNode[] }): VvWidgetNode;
  Grid(props: { columns?: number; gap?: number; children?: VvWidgetNode[] }): VvWidgetNode;
  Card(props: { title?: string; subtitle?: string; children?: VvWidgetNode[] }): VvWidgetNode;
  Tabs(props: {
    active?: string;
    tabs: Array<{ id: string; label: string; onSelect?: (id: string) => void; children?: VvWidgetNode[] }>;
  }): VvWidgetNode;
  Button(props: { label: string; tone?: VvWidgetTone; disabled?: boolean; onPress?: () => void }): VvWidgetNode;
  Slider(props: {
    label: string;
    value: number;
    min?: number;
    max?: number;
    step?: number;
    unit?: string;
    onChange?: (value: number) => void;
  }): VvWidgetNode;
  Switch(props: { label: string; checked: boolean; onChange?: (checked: boolean) => void }): VvWidgetNode;
  Select(props: {
    label: string;
    selected: string;
    options: Array<{ value: string; label: string }>;
    onChange?: (value: string) => void;
  }): VvWidgetNode;
  Input(props: {
    label?: string;
    value?: string;
    placeholder?: string;
    onChange?: (value: string) => void;
    onSubmit?: (value: string) => void;
  }): VvWidgetNode;
  Table(props: {
    columns: Array<string | { label: string; align?: VvWidgetTextAlign }>;
    rows: string[][];
  }): VvWidgetNode;
  Canvas2D(props: { width?: number; height?: number; commands?: VvWidgetCanvasCmd[]; markup?: string }): VvWidgetNode;
  Svg(props: { markup: string; width?: number; height?: number }): VvWidgetNode;
  Markdown(props: { text: string }): VvWidgetNode;
  Chart(props: { spec: Record<string, unknown>; title?: string }): VvWidgetNode;
  Diagram(props: { source: string; maxWidth?: number }): VvWidgetNode;
  Code(props: { code: string; language?: string }): VvWidgetNode;
  Metric(props: { label: string; value: string; delta?: string; tone?: VvWidgetTone }): VvWidgetNode;
  Badge(props: { label: string; tone?: VvWidgetTone }): VvWidgetNode;
  Text(props: { value: string; tone?: VvWidgetTone; size?: VvWidgetTextSize; mono?: boolean }): VvWidgetNode;
  Divider(props?: { label?: string }): VvWidgetNode;
  Progress(props: { value: number; label?: string }): VvWidgetNode;
}

export interface VvWidgetStateSdk {
  get<T = unknown>(key: string, fallback: T): T;
  set<T = unknown>(key: string, value: T): T;
  update<T = unknown>(key: string, fn: (current: T | undefined) => T): T;
  delete(key: string): void;
  entries(): Record<string, unknown>;
}

export interface VvWidgetContextSdk {
  readonly theme: {
    readonly dark: boolean;
    readonly reduceMotion: boolean;
    readonly tokens: Readonly<Record<string, string>>;
  };
  readonly note?: Readonly<Record<string, unknown>>;
  readonly base?: Readonly<Record<string, unknown>>;
  readonly issue?: Readonly<Record<string, unknown>>;
  readonly props: Readonly<Record<string, unknown>>;
}

export interface VvWidgetActionSdk {
  copy(text: string): void;
  navigate(path: string): void;
  suggest(payload: Record<string, unknown>): void;
  askAgentFix(reason: string): void;
  resetState(): void;
  emit(name: string, payload?: unknown): void;
}

declare global {
  const vv: {
    readonly ui: Readonly<VvWidgetUiSdk>;
    readonly state: Readonly<VvWidgetStateSdk>;
    readonly context: Readonly<VvWidgetContextSdk>;
    readonly action: Readonly<VvWidgetActionSdk>;
  };
}

export type WidgetRenderFn = (state: VvWidgetStateSdk, ctx: VvWidgetContextSdk) => VvWidgetNode;
