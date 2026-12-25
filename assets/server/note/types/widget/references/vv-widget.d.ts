/** Type declarations for VibeValley Unified Intelligent UI SDK (`"vv:ui"`). */

declare module "vv:ui" {
  export type Align = "start" | "center" | "end" | "stretch";
  export type Justify = "start" | "center" | "end" | "between";
  export type Tone = "default" | "muted" | "accent" | "positive" | "warning" | "danger";
  export type TextSize = "xs" | "sm" | "md" | "lg" | "xl";
  export type TextAlign = "left" | "center" | "right";

  export interface UINode {
    readonly kind: string;
  }

  export interface ChartHitEvent {
    readonly index: number;
    readonly label: string;
    readonly seriesIndex: number;
    readonly seriesName: string;
    readonly value: number;
    readonly formattedValue: string;
  }

  export type CanvasCmd =
    | { op: "rect"; x: number; y: number; w: number; h: number; rx?: number; fill?: string; stroke?: string }
    | { op: "circle"; cx: number; cy: number; r: number; fill?: string; stroke?: string }
    | { op: "line"; x1: number; y1: number; x2: number; y2: number; stroke?: string; strokeWidth?: number }
    | { op: "text"; x: number; y: number; text: string; fill?: string; size?: number }
    | { op: "path"; d: string; fill?: string; stroke?: string; strokeWidth?: number };

  export function useState<T>(initial: T | (() => T)): [T, (next: T | ((prev: T) => T)) => T];
  export function useMemo<T>(factory: () => T, deps?: unknown[]): T;
  export function useTheme(): { readonly dark: boolean; readonly reduceMotion: boolean; readonly locale?: string };
  export function useProps<T = Record<string, unknown>>(): Readonly<T>;
  export function useContext(): {
    readonly dark: boolean;
    readonly reduceMotion: boolean;
    readonly locale?: string;
    readonly props: Readonly<Record<string, unknown>>;
    readonly note?: Readonly<Record<string, unknown>>;
    readonly base?: Readonly<Record<string, unknown>>;
    readonly issue?: Readonly<Record<string, unknown>>;
  };

  export const actions: {
    copy(text: string): void;
    navigate(path: string): void;
    suggest(payload: Record<string, unknown>): void;
    askAgentFix(reason: string): void;
    resetState(): void;
    emit(name: string, payload?: Record<string, unknown>): void;
  };

  export function Card(props: { key?: string; title?: string; subtitle?: string; children?: unknown }): UINode;
  export function Row(props: { key?: string; gap?: number; align?: Align; justify?: Justify; wrap?: boolean; children?: unknown }): UINode;
  export function Col(props: { key?: string; gap?: number; align?: Align; children?: unknown }): UINode;
  export function Grid(props: { key?: string; columns?: number; gap?: number; children?: unknown }): UINode;
  export function Tabs(props: { key?: string; active?: string; onChange?: (id: string) => void; children?: unknown }): UINode;
  export function Tab(props: { id: string; label?: string; onSelect?: (id: string) => void; children?: unknown }): UINode;
  export function Button(props: { key?: string; label?: string; tone?: Tone; selected?: boolean; disabled?: boolean; onPress?: () => void; children?: unknown }): UINode;
  export function Slider(props: { key?: string; label: string; value: number; min?: number; max?: number; step?: number; unit?: string; onChange?: (value: number) => void }): UINode;
  export function Switch(props: { key?: string; label: string; checked: boolean; onChange?: (checked: boolean) => void }): UINode;
  export function Diff(props: { key?: string; label: string; before: string; after: string; checked?: boolean; onChange?: (checked: boolean) => void }): UINode;
  export function Select(props: { key?: string; label?: string; value: string; options: Array<string | { value: string; label?: string }>; onChange?: (value: string) => void }): UINode;
  export function Segmented(props: { key?: string; label?: string; value: string; options: Array<string | { value: string; label?: string }>; onChange?: (value: string) => void }): UINode;
  export function Input(props: { key?: string; label?: string; value?: string; placeholder?: string; onChange?: (value: string) => void; onSubmit?: (value: string) => void }): UINode;
  export function Table(props: { key?: string; columns: Array<string | { label: string; align?: TextAlign }>; rows: string[][]; selectedRow?: number; onSelect?: (rowIndex: number) => void }): UINode;
  export function Chart(props: {
    key?: string;
    label?: string;
    selectedValue?: string;
    title?: string;
    subtitle?: string;
    value?: string;
    delta?: string;
    deltaTone?: Tone;
    height?: number;
    selectedIndex?: number;
    onSelect?: (hit: ChartHitEvent) => void;
    spec?: Record<string, unknown>;
    type?: string;
    categories?: string[];
    series?: Array<{ name: string; data: Array<number | null>; color?: string }>;
    smooth?: boolean;
    yAxis?: Record<string, unknown>;
    annotations?: Array<Record<string, unknown>>;
  }): UINode;
  export function Metric(props: { key?: string; label: string; value: string | number; delta?: string; tone?: Tone }): UINode;
  export function Badge(props: { key?: string; label?: string; tone?: Tone; children?: unknown }): UINode;
  export function Text(props: { key?: string; text?: string; size?: TextSize; tone?: Tone; mono?: boolean; bold?: boolean; children?: unknown }): UINode;
  export function Divider(props?: { label?: string }): UINode;
  export function Progress(props: { key?: string; label?: string; value: number; max?: number }): UINode;
  export function Callout(props: { title?: string; text?: string; tone?: Tone; children?: unknown }): UINode;
  export function Code(props: { language?: string; code?: string; children?: unknown }): UINode;
  export function Diagram(props: { source?: string; maxWidth?: number; children?: unknown }): UINode;
  export function Markdown(props: { text?: string; children?: unknown }): UINode;
  export function Canvas2D(props: { width?: number; height?: number; commands?: CanvasCmd[]; markup?: string }): UINode;
  export function Svg(props: { markup: string; width?: number; height?: number }): UINode;
}
