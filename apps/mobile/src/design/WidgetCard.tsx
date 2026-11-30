import { Clipboard, computed, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Icon } from "./Icon";
import { MarkdownText, PillButton, StatusTag, useTimeout } from "./ui";

export type MarkdownWidgetSegment =
  | { readonly kind: "markdown"; readonly text: string }
  | {
      readonly kind: "widget";
      readonly raw: string;
      readonly title: string;
      readonly source: string;
      readonly unsafeReasons: readonly string[];
    };

const FENCE_OPEN_RE = /^[ \t]{0,3}(`{3,}|~{3,})([^\n]*)$/u;

function parseWidgetJson(raw: string): { readonly title?: string | undefined; readonly source: string } | undefined {
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return undefined;
    const source = "source" in parsed && typeof parsed.source === "string" ? parsed.source : undefined;
    if (source === undefined) return undefined;
    const title = "title" in parsed && typeof parsed.title === "string" ? parsed.title : undefined;
    return { title, source };
  } catch {
    return undefined;
  }
}

function isClosingFence(line: string, markerChar: string, minLen: number): boolean {
  const trimmed = line.replace(/^[ \t]{0,3}/u, "").replace(/[ \t]+$/u, "");
  if (trimmed.length < minLen) return false;
  for (let i = 0; i < trimmed.length; i += 1) {
    if (trimmed[i] !== markerChar) return false;
  }
  return true;
}

function detectUnsafeConstructs(source: string): string[] {
  const reasons: string[] = [];
  if (/\b(?:require|fetch|XMLHttpRequest|WebSocket|process\.env)\b/u.test(source)) {
    reasons.push("ambient-api");
  }
  if (/while\s*\(\s*true\s*\)/u.test(source)) {
    reasons.push("unbounded-loop");
  }
  return reasons;
}

function parseWidgetSegment(raw: string): Extract<MarkdownWidgetSegment, { readonly kind: "widget" }> {
  const trimmed = raw.trim();
  let title = t("web.note.doc.slash.widget.label");
  let source = raw;
  if (trimmed.startsWith("{")) {
    const parsed = parseWidgetJson(trimmed);
    if (parsed) {
      source = parsed.source;
      if (parsed.title?.trim()) {
        title = parsed.title.trim();
      }
    }
  } else {
    const titleMatch = /title\s*:\s*['"`]([^'"`\n]+)['"`]/u.exec(raw);
    if (titleMatch?.[1]?.trim()) {
      title = titleMatch[1].trim();
    }
  }
  return {
    kind: "widget",
    raw,
    title,
    source,
    unsafeReasons: detectUnsafeConstructs(source),
  };
}

/** Splits Markdown around fenced ` ```widget ` blocks so mobile renders native WidgetCards without WKWebView. */
export function splitMarkdownWidgetBlocks(text: string): readonly MarkdownWidgetSegment[] {
  const lines = text.split("\n");
  const out: MarkdownWidgetSegment[] = [];
  let mdBuf: string[] = [];
  let inFence: { readonly markerChar: string; readonly minLen: number; readonly isWidget: boolean; readonly buf: string[] } | undefined;

  const flushMarkdown = () => {
    const joined = mdBuf.join("\n").trim();
    mdBuf = [];
    if (joined !== "") out.push({ kind: "markdown", text: joined });
  };

  for (const line of lines) {
    if (!inFence) {
      const open = FENCE_OPEN_RE.exec(line);
      if (open) {
        const marker = open[1] ?? "```";
        const lang = (open[2] ?? "").trim().toLowerCase();
        const isWidget = lang === "widget";
        if (isWidget) {
          flushMarkdown();
        } else {
          mdBuf.push(line);
        }
        inFence = { markerChar: marker[0] ?? "`", minLen: marker.length, isWidget, buf: [] };
        continue;
      }
      mdBuf.push(line);
      continue;
    }

    if (isClosingFence(line, inFence.markerChar, inFence.minLen)) {
      if (inFence.isWidget) {
        out.push(parseWidgetSegment(inFence.buf.join("\n")));
      } else {
        mdBuf.push(line);
      }
      inFence = undefined;
      continue;
    }

    if (inFence.isWidget) {
      inFence.buf.push(line);
    } else {
      mdBuf.push(line);
    }
  }

  if (inFence) {
    if (inFence.isWidget) {
      out.push(parseWidgetSegment(inFence.buf.join("\n")));
    }
  }
  flushMarkdown();
  return out;
}

function summarizeWidgetSource(source: string): readonly string[] {
  const matches = [...source.matchAll(/vv\.ui\.([A-Za-z0-9_]+)/gu)].map((m) => m[1] ?? "").filter(Boolean);
  return [...new Set(matches)].slice(0, 6);
}

/** Native mobile card rendering a fenced ` ```widget ` block with isolated preview/source toggle and copy action. */
function WidgetCard(props: {
  readonly title: string;
  readonly source: string;
  readonly unsafeReasons?: readonly string[] | undefined;
  readonly testID?: string | undefined;
}) {
  const showSource = signal(false);
  const copied = signal(false);
  const resetCopied = useTimeout();
  const primitives = computed(() => summarizeWidgetSource(props.source));
  const hasFaultHint = computed(() => (props.unsafeReasons?.length ?? 0) > 0 || props.source.trim() === "");

  const copySource = () => {
    void Clipboard.writeText(props.source).then(
      () => {
        copied.set(true);
        resetCopied(() => copied.set(false), 1500);
      },
      () => undefined,
    );
  };

  return (
    <View testID={props.testID ?? "mobile-widget-card"} class="gap-2 rounded-xl border border-line bg-side p-3">
      <View class="flex-row items-center justify-between gap-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <Icon name="command" size={14} tone="accent" />
          <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{props.title}</Text>
        </View>
        <StatusTag label="QuickJS" tone={hasFaultHint() ? "bad" : "info"} />
      </View>

      <If
        when={hasFaultHint()}
        else={
          <If
            when={showSource()}
            else={
              <View class="gap-1.5 rounded-lg border border-line bg-page px-2.5 py-2">
                <If when={primitives().length > 0} else={<Text class="text-xs text-muted">{t("web.note.doc.slash.widget.desc")}</Text>}>
                  <View class="flex-row flex-wrap gap-1.5">
                    <Each of={primitives()} key={(name) => name}>
                      {(name) => <StatusTag label={`vv.ui.${name()}`} tone="neutral" />}
                    </Each>
                  </View>
                </If>
              </View>
            }
          >
            <View class="rounded-lg border border-line bg-page p-2.5">
              <Text class="font-mono text-2xs text-ink">{props.source}</Text>
            </View>
          </If>
        }
      >
        <View class="gap-1 rounded-lg border border-berry bg-bad-soft px-2.5 py-2">
          <Text class="text-xs font-medium text-berry">{t("web.note.widget.faultTitle")}</Text>
          <Text class="text-2xs text-muted">{props.source.trim() === "" ? t("web.note.widget.emptySource") : props.unsafeReasons?.join(", ")}</Text>
        </View>
      </If>

      <View class="flex-row items-center gap-2">
        <PillButton
          testID="mobile-widget-toggle-mode"
          size="sm"
          tone="plain"
          label={showSource() ? t("web.note.widget.modePreview") : t("web.note.widget.modeSource")}
          onPress={() => showSource.set(!showSource())}
        />
        <PillButton
          testID="mobile-widget-copy"
          size="sm"
          tone={copied() ? "ok" : "plain"}
          icon={copied() ? "check" : "copy"}
          label={copied() ? t("web.base.rich.copied") : t("web.note.doc.diagramCopySource")}
          onPress={copySource}
        />
      </View>
    </View>
  );
}

/** Renders Markdown on mobile, turning fenced ` ```widget ` blocks into native WidgetCards. */
export function WidgetMarkdownText(props: {
  readonly text: string;
  readonly size?: "sm" | "base" | undefined;
  readonly testID?: string | undefined;
  readonly class?: string | undefined;
}) {
  const segments = computed(() => splitMarkdownWidgetBlocks(props.text));
  const hasWidget = computed(() => segments().some((s) => s.kind === "widget"));

  return (
    <If when={hasWidget()} else={<MarkdownText testID={props.testID} text={props.text} size={props.size} class={props.class} />}>
      <View testID={props.testID} class={`gap-2 ${props.class ?? ""}`}>
        <Each of={segments()} key={(seg, idx) => `${seg.kind}-${String(idx)}`}>
          {(seg) => {
            const widgetSeg = () => {
              const s = seg();
              return s.kind === "widget" ? s : undefined;
            };
            const mdSeg = () => {
              const s = seg();
              return s.kind === "markdown" ? s : undefined;
            };
            return (
              <>
                <If when={widgetSeg()}>{(w) => <WidgetCard title={w().title} source={w().source} unsafeReasons={w().unsafeReasons} />}</If>
                <If when={mdSeg()}>{(m) => <MarkdownText text={m().text} size={props.size} />}</If>
              </>
            );
          }}
        </Each>
      </View>
    </If>
  );
}
