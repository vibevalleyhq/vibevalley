import { Canvas, colorScheme, computed, effect, Scroll, signal, Text, untracked, View } from "nsh";
import { TextView } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { CodeBlock } from "../../design/code/CodeBlock";
import { Diagram } from "../../design/code/Diagram";
import { Icon } from "../../design/Icon";
import { motionClass, motionOff } from "../../design/motion";
import { mix, tone } from "../../design/tone";
import { api, background } from "../../infra/api";
import { useNow } from "../../infra/base/dom";
import { act } from "../../infra/bridge";
import { richNative, type VvDiagramPressEvent, type VvGenUiActionEvent } from "../../infra/rich";
import { formatHumanDuration, type ThoughtLevel, type TodoChecklist, type TodoStep } from "../chatSession";

export function thoughtLabel(level: ThoughtLevel): string {
  switch (level) {
    case "minimal":
      return t("web.shell.chat.thoughtMinimal");
    case "low":
      return t("web.shell.chat.thoughtLow");
    case "medium":
      return t("web.shell.chat.thoughtMedium");
    case "high":
      return t("web.shell.chat.thoughtHigh");
    case "xhigh":
      return t("web.shell.chat.thoughtXhigh");
    case "max":
      return t("web.shell.chat.thoughtMax");
  }
}

export function ChatMarkdown(props: {
  text: string;
  streaming?: boolean;
  onGenUiAction?: (event: VvGenUiActionEvent) => void;
  onDiagramPress?: (event: VvDiagramPressEvent) => void;
}) {
  const native = richNative();
  const openLink = (url: string) => {
    if (url.startsWith("/")) {
      act({ type: "open_route", path: url });
    } else if (url.startsWith("file://")) {
      const raw = url.slice("file://".length);
      let decoded = raw;
      try {
        decoded = decodeURI(raw);
      } catch {
        // Keep raw path when percent-encoding is malformed.
      }
      act({ type: "open_file_adjacent", path: decoded });
    } else {
      background(api.host.openUrl({ url }));
    }
  };
  const handleGenUiAction = (event: VvGenUiActionEvent) => {
    if (props.onGenUiAction) {
      props.onGenUiAction(event);
      return;
    }
    if (event.action.trim() === "navigate" && event.payload.trim().startsWith("/")) {
      act({ type: "open_route", path: event.payload.trim() });
    }
  };
  if (native) {
    const VvMarkdown = native.VvMarkdown;
    return (
      <VvMarkdown
        text={props.text}
        size="sm"
        streaming={props.streaming === true}
        selectable
        onLinkPress={(e) => openLink(e.url)}
        onGenUiAction={handleGenUiAction}
        onDiagramPress={props.onDiagramPress}
      />
    );
  }
  return (
    <TextView
      markdown={props.text}
      selectable
      onLinkPress={(e) => openLink(e.url)}
      renderCodeBlock={(block) => {
        switch (block.language) {
          case "mermaid":
            return <Diagram source={block.code} interactive onPress={props.onDiagramPress} />;
          default:
            return <CodeBlock code={block.code} language={block.language} />;
        }
      }}
    />
  );
}

/** Resets cell-local UI state when a recycled `<List>` row binds to another item. */
export function onKeyChange(key: () => string | number, reset: () => void) {
  let prev = untracked(key);
  effect(() => {
    const next = key();
    if (!Object.is(next, prev)) {
      prev = next;
      untracked(reset);
    }
  });
}

/** Uses panel-level expand state when provided so recycled `<List>` cells keep user toggles. */
export function useExpandState(
  key: () => string,
  expandedKeys: () => ReadonlyMap<string, boolean> | undefined,
  onToggleExpand: () => ((key: string, next: boolean) => void) | undefined,
): [() => boolean | undefined, (next: boolean) => void] {
  const local = signal<boolean | undefined>(undefined);
  onKeyChange(key, () => local.set(undefined));
  const read = () => {
    const map = expandedKeys();
    return map !== undefined ? map.get(key()) : local();
  };
  const write = (next: boolean) => {
    const cb = onToggleExpand();
    if (cb !== undefined) cb(key(), next);
    else local.set(next);
  };
  return [read, write];
}

export function DisclosureChevron(props: { open: boolean }) {
  return (
    <View class="size-3 shrink-0 items-center justify-center">
      <Icon name={props.open ? "choose" : "expand"} size={10} tone="muted" />
    </View>
  );
}

/** Crisp spinning arc ring for active agent/tool work (replaces static dots). */
export function WorkingSpinner(props: { size?: number | undefined }) {
  const s = () => props.size ?? 12;
  return (
    <View class={`shrink-0 items-center justify-center ${motionClass("animate-spin")}`} style={{ width: s(), height: s() }}>
      <Canvas
        class="shrink-0"
        style={{ width: s(), height: s() }}
        draw={(cx) => {
          colorScheme();
          const sz = s();
          const c = sz / 2;
          const r = c - 1.5;
          cx.lineWidth = 1.6;
          cx.lineCap = "round";
          cx.strokeStyle = mix("water", 0.22);
          cx.beginPath();
          cx.arc(c, c, r, 0, Math.PI * 2);
          cx.stroke();
          cx.strokeStyle = tone("water");
          cx.beginPath();
          cx.arc(c, c, r, -Math.PI / 2, Math.PI * 0.75);
          cx.stroke();
        }}
      />
    </View>
  );
}

const isRealDesktopRuntime = (): boolean => typeof process === "undefined";

/**
 * DeepSeek Harness–style sweeping metallic glint over a single intact `<Text>` node.
 * Drives a 30fps `requestAnimationFrame` light-band sweep on the native GPUI runtime while
 * staying zero-timer/deterministic under reduced motion and headless tests.
 */
export function ShimmerText(props: { text: string; active: boolean; class: string }) {
  const phase = signal(0);
  const canSweep = () => props.active && !motionOff() && isRealDesktopRuntime();
  effect(() => {
    if (!canSweep()) {
      phase.set(0);
      return;
    }
    let alive = true;
    let rafId = 0;
    let last = 0;
    const periodMs = 1_650;
    const tick = (now: number) => {
      if (!alive) return;
      if (last === 0 || now - last >= 33) {
        last = now;
        phase.set((now % periodMs) / periodMs);
      }
      rafId = requestAnimationFrame(tick);
    };
    rafId = requestAnimationFrame(tick);
    return () => {
      alive = false;
      cancelAnimationFrame(rafId);
    };
  });
  return (
    <View class={`relative min-w-0 flex-1 overflow-hidden ${props.active && !canSweep() ? motionClass("animate-pulse") : ""}`}>
      <Text class={props.class}>{props.text}</Text>
      <If when={canSweep()}>
        <View class="pointer-events-none absolute inset-0">
          <Canvas
            class="h-full w-full"
            draw={(cx) => {
              colorScheme();
              const w = cx.canvas.width;
              const h = cx.canvas.height;
              if (w <= 0 || h <= 0) return;
              const band = Math.max(40, Math.min(84, w * 0.3));
              const center = -band + phase() * (w + band * 2);
              const steps = 11;
              const stepW = (band * 2) / steps;
              for (let i = 0; i < steps; i++) {
                const norm = (i + 0.5) / steps - 0.5;
                const alpha = Math.exp(-(norm * norm) * 14) * 0.62;
                if (alpha < 0.03) continue;
                cx.fillStyle = mix("page", alpha);
                cx.fillRect(center - band + i * stepW, 0, stepW + 0.5, h);
              }
            }}
          />
        </View>
      </If>
    </View>
  );
}

export function DurationPill(props: { durationMs?: number | undefined }) {
  const duration = computed(() => formatHumanDuration(props.durationMs));
  return <If when={duration()}>{(dur) => <Text class="shrink-0 text-2xs text-faint tabular-nums">{dur()}</Text>}</If>;
}

export function LiveDurationPill(props: { startedAt: number }) {
  const now = useNow(1_000);
  const elapsed = computed(() => Math.max(0, now() - props.startedAt));
  return <DurationPill durationMs={elapsed()} />;
}

type TodoStepGlyph = "done" | "active" | "pending" | "failed" | "skipped";

interface TodoStepVisual {
  readonly glyph: TodoStepGlyph;
  readonly activeBg: boolean;
  readonly textClass: string;
}

const TODO_STEP_VISUAL: Readonly<Record<TodoStep["status"], TodoStepVisual>> = {
  done: { glyph: "done", activeBg: false, textClass: "min-w-0 flex-1 text-xs text-muted" },
  in_progress: { glyph: "active", activeBg: true, textClass: "min-w-0 flex-1 text-xs font-medium text-ink" },
  pending: { glyph: "pending", activeBg: false, textClass: "min-w-0 flex-1 text-xs text-muted" },
  failed: { glyph: "failed", activeBg: false, textClass: "min-w-0 flex-1 text-xs text-berry" },
  skipped: { glyph: "skipped", activeBg: false, textClass: "min-w-0 flex-1 text-xs text-faint line-through" },
};

export function TodoChecklistRows(props: { readonly steps: readonly TodoStep[] }) {
  return (
    <Each of={props.steps} key={(_, idx) => String(idx)}>
      {(entry) => {
        const visual = () => TODO_STEP_VISUAL[entry().status];
        return (
          <View
            class="min-h-6 flex-row items-center gap-2 rounded-sm px-2 py-0.5"
            style={visual().activeBg ? { backgroundColor: mix("water", 0.08) } : undefined}
          >
            <If when={visual().glyph === "done"}>
              <View class="size-3 shrink-0 items-center justify-center">
                <Icon name="ticked" size={12} tone="ok-ink" />
              </View>
            </If>
            <If when={visual().glyph === "active"}>
              <View class="size-3 shrink-0 items-center justify-center">
                <WorkingSpinner size={10} />
              </View>
            </If>
            <If when={visual().glyph === "pending"}>
              <View class="size-3 shrink-0 items-center justify-center">
                <View class="size-2 rounded-full border border-faint" />
              </View>
            </If>
            <If when={visual().glyph === "failed"}>
              <Icon name="cross" size={12} tone="berry" />
            </If>
            <If when={visual().glyph === "skipped"}>
              <Icon name="minus" size={12} tone="faint" />
            </If>
            <Text class={visual().textClass}>{entry().title}</Text>
          </View>
        );
      }}
    </Each>
  );
}

export function TodoProgressPanel(props: { readonly checklist: TodoChecklist; readonly working: boolean }) {
  const toggled = signal<boolean>();
  const active = computed(() => props.checklist.inProgressCount > 0 || (props.working && props.checklist.doneCount < props.checklist.totalCount));
  const open = computed(() => toggled() ?? active());
  const pct = computed(() => (props.checklist.totalCount > 0 ? Math.min(100, Math.round((props.checklist.doneCount / props.checklist.totalCount) * 100)) : 0));

  return (
    <View testID="chat-todo-panel" class="overflow-hidden rounded-xl border border-line bg-elevated shadow-float">
      <View
        role="button"
        testID="chat-todo-toggle"
        accessibilityState={{ expanded: open() }}
        onPress={() => toggled.set(!open())}
        class="min-h-7.5 flex-row items-center gap-1.5 px-2.5 py-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
      >
        <DisclosureChevron open={open()} />
        <If
          when={active()}
          else={
            <If
              when={props.checklist.failedCount > 0}
              else={
                <If when={props.checklist.doneCount === props.checklist.totalCount} else={<Icon name="partly" size={12} tone="muted" />}>
                  <Icon name="ticked" size={12} tone="ok-ink" />
                </If>
              }
            >
              <Icon name="cross" size={12} tone="berry" />
            </If>
          }
        >
          <WorkingSpinner size={11} />
        </If>
        <Text class="shrink-0 text-xs font-medium text-ink">{t("web.shell.chat.todoTitle")}</Text>
        <If when={!open() && props.checklist.activeStep !== undefined}>
          <Text class="min-w-0 flex-1 truncate text-xs text-muted">{props.checklist.activeStep?.title ?? ""}</Text>
        </If>
        <If when={open() || props.checklist.activeStep === undefined}>
          <View class="flex-1" />
        </If>
        <View class="h-1.5 w-14 shrink-0 overflow-hidden rounded-full bg-selected">
          <View class="h-full bg-accent" style={{ width: `${pct()}%` }} />
        </View>
        <Text testID="chat-todo-fraction" class="shrink-0 text-2xs font-medium text-muted tabular-nums">
          {`${props.checklist.doneCount}/${props.checklist.totalCount}`}
        </Text>
      </View>
      <If when={open()}>
        <Scroll testID="chat-todo-list" class="max-h-40 border-t border-line bg-page" contentClass="gap-0.5 px-1.5 py-1">
          <TodoChecklistRows steps={props.checklist.steps} />
        </Scroll>
      </If>
    </View>
  );
}
