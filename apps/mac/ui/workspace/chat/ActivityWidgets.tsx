import { Canvas, Clipboard, colorScheme, computed, effect, Scroll, signal, Text, untracked, View } from "nsh";
import { MenuItem, MenuSeparator, TextView } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { ChatToolStepProjection, ToolAction, ToolPreview } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { CodeBlock } from "../../design/code/CodeBlock";
import { Diagram } from "../../design/code/Diagram";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { actionIcon, type IconName } from "../../design/icons";
import { ContextMenu } from "../../design/Menu";
import { motionClass, motionOff } from "../../design/motion";
import { mix, tone } from "../../design/tone";
import { api, background } from "../../infra/api";
import { useNow, variant } from "../../infra/base/dom";
import { act } from "../../infra/bridge";
import { coreBridge, richNative, type VvDiagramPressEvent, type VvGenUiActionEvent } from "../../infra/rich";
import { useVdpNode } from "../../infra/vdpProbe";
import {
  formatHumanDuration,
  thinkingPreview,
  type ActivitySummary,
  type ChatFeedItem,
  type InteractionAnswer,
  type SessionEvent,
  type SessionInteractionRequest,
  type SessionPermissionDecision,
  type SessionPermissionRequest,
  type ThoughtLevel,
  type TodoChecklist,
  type TodoStep,
} from "../chatSession";
import { menuItemClass, menuPopupClass, menuSeparatorClass, ShellIconButton } from "../chrome";
import { AttachmentThumbs } from "./AttachmentThumbs";
import { CopyTextButton, EditPatch, ExitChip, FieldRows, LineCounts, PermissionPreview, TerminalBlock, WebBody } from "./ToolPreviews";

function compactInputFields(raw: string): readonly { readonly key: string; readonly value: string }[] | undefined {
  const native = coreBridge()?.parseCompactInputFields;
  if (native) return native(raw) ?? undefined;
  const trimmed = raw.trim();
  if (!trimmed.startsWith("{") || !trimmed.endsWith("}")) return undefined;
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) return undefined;
    const entries = Object.entries(parsed);
    if (entries.length === 0 || entries.length > 6) return undefined;
    const fields: { key: string; value: string }[] = [];
    for (const [key, val] of entries) {
      if (val === null) fields.push({ key, value: "null" });
      else if (typeof val === "string" && !val.includes("\n") && val.length <= 240) fields.push({ key, value: val });
      else if (typeof val === "number" || typeof val === "boolean") fields.push({ key, value: String(val) });
      else return undefined;
    }
    return fields;
  } catch {
    return undefined;
  }
}

function actionIconFor(action: ToolAction | undefined): IconName {
  if (action !== undefined && action in actionIcon) return actionIcon[action];
  return "bolt";
}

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

function activitySummaryLabel(summary: ActivitySummary): string {
  const parts: string[] = [];
  if (summary.thinkingCount > 0) parts.push(t("web.shell.chat.activityThinking", { n: summary.thinkingCount }));
  if (summary.readCount > 0) parts.push(t("web.shell.chat.activityRead", { n: summary.readCount }));
  if (summary.searchCount > 0) parts.push(t("web.shell.chat.activitySearch", { n: summary.searchCount }));
  if (summary.editCount > 0) parts.push(t("web.shell.chat.activityEdit", { n: summary.editCount }));
  if (summary.commandCount > 0) parts.push(t("web.shell.chat.activityCommand", { n: summary.commandCount }));
  if (summary.otherToolCount > 0) parts.push(t("web.shell.chat.activityOther", { n: summary.otherToolCount }));
  return parts.join(" · ") || t("web.shell.chat.activitySteps", { n: summary.totalSteps });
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
      background(api.host.openUrl({ url: url }));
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
function onKeyChange(key: () => string | number, reset: () => void) {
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
function useExpandState(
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

function DisclosureChevron(props: { open: boolean }) {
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

function normalizeThinkingText(raw: string): string {
  return raw
    .replace(/\r\n/gu, "\n")
    .replace(/[ \t]+\n/gu, "\n")
    .replace(/\n{3,}/gu, "\n\n")
    .trim();
}

function DurationPill(props: { durationMs?: number | undefined }) {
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

function TodoChecklistRows(props: { readonly steps: readonly TodoStep[] }) {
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

export function ThinkingBlock(props: {
  step: SessionEvent;
  durationMs?: number | undefined;
  running?: boolean | undefined;
  embedded?: boolean | undefined;
  expandedKeys?: ReadonlyMap<string, boolean> | undefined;
  onToggleExpand?: ((key: string, next: boolean) => void) | undefined;
}) {
  const [toggled, setToggled] = useExpandState(
    () => `thinking:${props.step.seq}`,
    () => props.expandedKeys,
    () => props.onToggleExpand,
  );
  // Auto-open while actively streaming thought text; auto-collapse to a 1-line preview once finished unless user toggled.
  const autoOpen = computed(() => props.running === true);
  const open = computed(() => toggled() ?? autoOpen());
  const preview = computed(() => thinkingPreview(props.step.text));
  const bodyText = computed(() => normalizeThinkingText(props.step.text));
  const embedded = () => props.embedded === true;
  return (
    <View testID="chat-thinking" class={embedded() ? "bg-transparent" : "overflow-hidden rounded-lg border border-line bg-side/40"}>
      <View
        role="button"
        testID={`chat-thinking-toggle-${props.step.seq}`}
        accessibilityState={{ expanded: open() }}
        onPress={() => setToggled(!open())}
        class={
          embedded()
            ? "min-h-6 flex-row items-center gap-1.5 rounded-sm py-0.5 pr-2 pl-2 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            : "min-h-7.5 flex-row items-center gap-1.5 px-2.5 py-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
        }
      >
        <If when={!embedded()}>
          <DisclosureChevron open={open()} />
        </If>
        <View class="size-3.5 shrink-0 items-center justify-center">
          <If when={props.running === true} else={<Icon name="idea" size={12} tone="muted" />}>
            <WorkingSpinner size={11} />
          </If>
        </View>
        <If when={props.running === true} else={<Text class="shrink-0 text-xs font-medium text-muted">{t("web.shell.chat.thinking")}</Text>}>
          <ShimmerText text={t("web.shell.chat.thinking")} active class="truncate text-xs font-medium text-water" />
        </If>
        <If when={!open() && preview().length > 0}>
          <Text class="min-w-0 flex-1 truncate pl-0.5 text-xs text-faint">{preview()}</Text>
        </If>
        <If when={props.running !== true && (open() || preview().length === 0)}>
          <View class="flex-1" />
        </If>
        <If when={props.running === true} else={<DurationPill durationMs={props.durationMs} />}>
          <LiveDurationPill startedAt={props.step.time} />
        </If>
      </View>
      <If when={open() && bodyText().length > 0}>
        <View class={embedded() ? "flex-row items-start gap-1 pr-1 pb-1 pl-7" : "flex-row items-start gap-1.5 border-t border-line bg-page px-3 py-2"}>
          <Text class="min-w-0 flex-1 text-xs leading-4 text-muted select-text">{bodyText()}</Text>
          <CopyTextButton text={bodyText()} />
        </View>
      </If>
    </View>
  );
}

/** A proposed plan as it reads in the history, with the words the user sent back when they kept planning. */
function PlanBody(props: { preview: Extract<ToolPreview, { kind: "plan" }> }) {
  return (
    <View testID="chat-tool-plan" class="gap-2">
      <If when={props.preview.feedback}>
        {(words) => <Text class="text-xs text-warn-ink select-text">{t("web.shell.chat.planFeedback", { words: words() })}</Text>}
      </If>
      <View class="px-1">
        <ChatMarkdown text={props.preview.plan} />
      </View>
    </View>
  );
}

export function ToolCallCard(props: {
  step: Extract<SessionEvent, { type: "tool/call" }>;
  durationMs?: number | undefined;
  embedded?: boolean | undefined;
  projected?: ChatToolStepProjection | undefined;
  denied?: boolean | undefined;
  expandedKeys?: ReadonlyMap<string, boolean> | undefined;
  onToggleExpand?: ((key: string, next: boolean) => void) | undefined;
}) {
  const [toggled, setToggled] = useExpandState(
    () => `tool:${props.step.seq}`,
    () => props.expandedKeys,
    () => props.onToggleExpand,
  );
  useVdpNode({
    testId: untracked(() => `chat-tool-toggle-${props.step.seq}`),
    role: "tool-step",
    onPress: () => setToggled(!(untracked(toggled) ?? false)),
  });
  // The server projects every tool call it sends (`ChatToolStepProjection`); until its entry lands the card shows the raw call.
  const target = computed(() => props.projected?.target);
  const details = computed(
    () => props.projected?.details ?? { headline: props.step.tool ?? props.step.text, formattedInput: props.step.input ?? "", outputLines: 0 },
  );
  const todo = computed(() => props.projected?.todo);
  const preview = computed(() => props.projected?.preview);
  const edit = computed(() => {
    const p = preview();
    return p?.kind === "edit" ? p : undefined;
  });
  const command = computed(() => {
    const p = preview();
    return p?.kind === "command" ? p : undefined;
  });
  const plan = computed(() => {
    const p = preview();
    return p?.kind === "plan" ? p : undefined;
  });
  const web = computed(() => {
    const p = preview();
    return p?.kind === "web" ? p : undefined;
  });
  const mcp = computed(() => {
    const p = preview();
    return p?.kind === "mcp" ? p : undefined;
  });
  /** What the row is called: a plan by what became of it, an MCP call by its server and tool, else the action. */
  const label = () => {
    const p = plan();
    if (p !== undefined) {
      switch (p.outcome) {
        case "approved":
          return t("web.shell.chat.planApproved");
        case "keptPlanning":
          return t("web.shell.chat.planKept");
        case "waiting":
          return t("web.shell.chat.planWaiting");
      }
    }
    const m = mcp();
    if (m !== undefined) return `${m.server} · ${m.tool}`;
    return todo() !== undefined ? t("web.shell.chat.todoToolLabel") : (props.step.actionText ?? props.step.tool ?? "");
  };
  // A plain action with something to show says what it is by its icon; plans, MCP calls and checklists keep their names.
  const iconSays = () => plan() === undefined && mcp() === undefined && todo() === undefined && details().headline !== "";
  const embedded = () => props.embedded === true;
  const running = () => props.step.ok === undefined;
  const denied = () => props.denied === true;
  // A plan the user kept planning ended its call as an error; that is a decision, not a failure.
  const failed = () => props.step.ok === false && plan() === undefined && !denied();
  // One line until asked; a failure opens, and a running command opens once it prints, so its output streams in view.
  const images = computed(() => props.step.attachments ?? []);
  const open = computed(() => toggled() ?? (failed() || images().length > 0 || (running() && (command()?.output.length ?? 0) > 0)));
  const statusText = () =>
    running()
      ? t("web.shell.chat.toolRunning")
      : denied()
        ? t("web.shell.chat.permissionDenied")
        : failed()
          ? t("web.shell.chat.toolFailed")
          : t("web.shell.chat.toolOk");
  // Inside an activity group the input is plain text and the output is the step's one code box, framed only when it failed.
  const inputBoxClass = () => (embedded() ? "max-h-24" : "max-h-36 rounded-md border border-line bg-code-bg px-2.5 py-2");
  const outputBoxClass = () => {
    if (embedded()) return `max-h-48 rounded-md px-2 py-1.5 ${failed() ? "border border-berry bg-bad-soft" : "bg-code-bg"}`;
    return `max-h-48 rounded-md border px-2.5 py-2 ${failed() ? "border-berry bg-bad-soft" : "border-line bg-side"}`;
  };
  const iconTone = () => {
    if (denied()) return "warn-ink";
    if (failed()) return "berry";
    if (running()) return "water";
    const checklist = todo();
    if (checklist !== undefined && checklist.doneCount === checklist.totalCount) return "ok-ink";
    return "faint";
  };

  return (
    <View testID={`chat-tool-${props.step.seq}`} class={embedded() ? "bg-transparent" : "rounded-lg border border-line bg-side"}>
      <View class={embedded() ? "min-h-6 flex-row items-center gap-1 py-0 pr-2 pl-0" : "min-h-8 flex-row items-center gap-1.5 px-2 py-1"}>
        <View
          role="button"
          testID={`chat-tool-toggle-${props.step.seq}`}
          accessibilityLabel={label()}
          accessibilityState={{ expanded: open() }}
          onPress={() => setToggled(!open())}
          class={
            embedded()
              ? "min-w-0 flex-1 flex-row items-center gap-1.5 rounded-sm py-0.5 pr-1 pl-2 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
              : "min-w-0 flex-1 flex-row items-center gap-1.5 rounded-sm px-1 py-0.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
          }
        >
          <If when={!embedded()}>
            <DisclosureChevron open={open()} />
          </If>
          <View class="size-3.5 shrink-0 items-center justify-center">
            <Icon
              name={todo() !== undefined ? "ticked" : plan() !== undefined ? "log" : actionIconFor(props.step.action)}
              size={embedded() ? 12 : 14}
              tone={iconTone()}
            />
          </View>
          <If when={!iconSays()}>
            <Text class={`shrink-0 text-xs font-medium ${failed() && plan() === undefined ? "text-berry" : "text-ink"}`}>{label()}</Text>
          </If>
          <Text class={`min-w-0 flex-1 truncate font-mono text-xs ${failed() ? "text-berry" : "text-muted"}`}>{details().headline}</Text>
          <View class="shrink-0 flex-row items-center gap-1.5">
            <If when={edit()}>{(e) => <LineCounts added={e().added} removed={e().removed} />}</If>
            <If when={command()?.shell}>
              {(id) => (
                <View class="shrink-0 rounded-sm bg-hover px-1.5 py-px">
                  <Text class="font-mono text-2xs text-muted">{t("web.shell.chat.toolShell", { id: id() })}</Text>
                </View>
              )}
            </If>
            <If when={!running() && (command()?.exitCode ?? 0) !== 0}>
              <ExitChip code={command()?.exitCode ?? 0} />
            </If>
            <If when={running()} else={<DurationPill durationMs={props.durationMs} />}>
              <LiveDurationPill startedAt={props.step.time} />
            </If>
            <If
              when={running()}
              else={<Icon name={denied() ? "lock" : failed() ? "cross" : "check"} size={12} tone={denied() ? "warn-ink" : failed() ? "berry" : "faint"} />}
            >
              <WorkingSpinner size={11} />
            </If>
            <If when={running() || denied() || failed()}>
              <Text class={`text-2xs ${denied() ? "text-warn-ink" : failed() ? "text-berry" : "text-water"}`}>{statusText()}</Text>
            </If>
          </View>
        </View>
        <If when={target()}>
          {(hit) => (
            <View class="shrink-0 flex-row items-center gap-0.5">
              <ShellIconButton
                compact
                icon="file"
                label={t("web.shell.chat.toolOpenFile")}
                onPress={() =>
                  act({
                    type: "open_file_adjacent",
                    path: hit().path,
                    ...(hit().line !== undefined ? { line: hit().line } : {}),
                  })
                }
              />
              <If when={hit().canDiff}>
                <ShellIconButton
                  compact
                  icon="diff"
                  label={t("web.shell.chat.toolDiffWorkingTree")}
                  onPress={() => act({ type: "open_diff_adjacent", path: hit().path, staged: false })}
                />
              </If>
            </View>
          )}
        </If>
      </View>
      <If when={open()}>
        <View class={embedded() ? "mr-2 mb-1 ml-7 gap-1" : "gap-1.5 border-t border-line bg-page p-2"}>
          <If
            when={todo()}
            else={
              <If
                when={edit()}
                else={
                  <If
                    when={command()}
                    else={
                      <If
                        when={plan()}
                        else={
                          <If
                            when={web()}
                            else={
                              <If
                                when={mcp()}
                                else={
                                  <>
                                    <If when={details().formattedInput.length > 0}>
                                      {() => {
                                        const compactFields = computed(() => compactInputFields(details().formattedInput));
                                        return (
                                          <If
                                            when={compactFields()}
                                            else={
                                              <View class="gap-0.5">
                                                <View class="flex-row items-center justify-between gap-2">
                                                  <Text class="text-2xs font-semibold text-muted">{t("web.shell.chat.toolInput")}</Text>
                                                  <CopyTextButton text={details().formattedInput} />
                                                </View>
                                                <Scroll class={inputBoxClass()}>
                                                  <Text class={`font-mono text-xs leading-4 select-text ${embedded() ? "text-muted" : "text-code-ink"}`}>
                                                    {details().formattedInput.trim()}
                                                  </Text>
                                                </Scroll>
                                              </View>
                                            }
                                          >
                                            {(fields) => (
                                              <View class="flex-row items-start gap-1.5 rounded-md bg-side px-2 py-1">
                                                <View class="min-w-0 flex-1 gap-0.5">
                                                  <Each of={fields()} key={(f) => f.key}>
                                                    {(f) => (
                                                      <View class="flex-row items-start gap-1.5">
                                                        <Text class="shrink-0 font-mono text-2xs leading-4 text-faint">{`${f().key}:`}</Text>
                                                        <Text class="min-w-0 flex-1 font-mono text-2xs leading-4 text-ink select-text">{f().value}</Text>
                                                      </View>
                                                    )}
                                                  </Each>
                                                </View>
                                                <CopyTextButton text={details().formattedInput} />
                                              </View>
                                            )}
                                          </If>
                                        );
                                      }}
                                    </If>
                                    <If
                                      when={props.step.output}
                                      else={
                                        <Text class="text-xs text-faint">{running() ? t("web.shell.chat.toolPending") : t("web.shell.chat.toolNoOutput")}</Text>
                                      }
                                    >
                                      {(out) => {
                                        const highlighted = computed(() =>
                                          failed()
                                            ? undefined
                                            : (coreBridge()?.prepareToolOutputCode?.(out(), details().headline, target()?.path ?? null) ?? undefined),
                                        );
                                        return (
                                          <View class="gap-1">
                                            <View class="flex-row items-center justify-between gap-2">
                                              <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
                                                <Text class={`shrink-0 text-2xs font-semibold ${failed() ? "text-berry" : "text-muted"}`}>
                                                  {t("web.shell.chat.toolOutput")}
                                                </Text>
                                                <If when={details().outputLines > 0}>
                                                  <Text class="shrink-0 text-2xs text-faint tabular-nums">
                                                    {t("web.shell.chat.toolLines", { n: details().outputLines })}
                                                  </Text>
                                                </If>
                                                <If when={highlighted()?.meta}>
                                                  {(m) => <Text class="min-w-0 truncate text-2xs text-faint tabular-nums">{m()}</Text>}
                                                </If>
                                              </View>
                                              <If when={highlighted() === undefined}>
                                                <CopyTextButton text={out()} />
                                              </If>
                                            </View>
                                            <If
                                              when={highlighted()}
                                              else={
                                                <Scroll class={outputBoxClass()}>
                                                  <Text class={`font-mono text-xs leading-4 select-text ${failed() ? "text-berry" : "text-ink"}`}>
                                                    {out().trimEnd()}
                                                  </Text>
                                                </Scroll>
                                              }
                                            >
                                              {(hi) => (
                                                <CodeBlock code={hi().code} language={hi().language ?? undefined} foldLines={14} selectable class="my-0" />
                                              )}
                                            </If>
                                          </View>
                                        );
                                      }}
                                    </If>
                                  </>
                                }
                              >
                                {(m) => (
                                  <>
                                    <FieldRows fields={m().fields} />
                                    <If when={props.step.output}>
                                      {(out) => (
                                        <Scroll class={outputBoxClass()}>
                                          <Text class={`font-mono text-xs select-text ${failed() ? "text-berry" : "text-ink"}`}>{out()}</Text>
                                        </Scroll>
                                      )}
                                    </If>
                                  </>
                                )}
                              </If>
                            }
                          >
                            {(w) => <WebBody preview={w()} />}
                          </If>
                        }
                      >
                        {(p) => <PlanBody preview={p()} />}
                      </If>
                    }
                  >
                    {(cmd) => <TerminalBlock preview={cmd()} failed={failed()} />}
                  </If>
                }
              >
                {(e) => <EditPatch preview={e()} />}
              </If>
            }
          >
            {(checklist) => (
              <View class="gap-0.5">
                <TodoChecklistRows steps={checklist().steps} />
              </View>
            )}
          </If>
          <If when={images().length > 0}>
            <AttachmentThumbs ids={images()} size={96} />
          </If>
        </View>
      </If>
    </View>
  );
}

export function MemoryRecalledRow(props: { step: SessionEvent; embedded?: boolean | undefined }) {
  const embedded = () => props.embedded === true;
  return (
    <View
      testID={`chat-memory-${props.step.seq}`}
      class={
        embedded()
          ? "min-h-6 flex-row items-center gap-1.5 bg-transparent py-0.5 pr-2 pl-2"
          : "flex-row items-center gap-1.5 rounded-lg border border-line bg-side px-2.5 py-1.5"
      }
    >
      <View class="size-3.5 shrink-0 items-center justify-center">
        <Icon name="log" size={12} tone="muted" />
      </View>
      <Text class="min-w-0 flex-1 truncate text-xs text-muted">{props.step.text || t("web.session.runs.span.recalled")}</Text>
    </View>
  );
}

export function ActivityGroup(props: {
  item: Extract<ChatFeedItem, { kind: "activity" }>;
  working: boolean;
  toolEntries?: ReadonlyMap<number, ChatToolStepProjection> | undefined;
  deniedToolSeqs?: ReadonlySet<number> | undefined;
  expandedKeys?: ReadonlyMap<string, boolean> | undefined;
  onToggleExpand?: ((key: string, next: boolean) => void) | undefined;
}) {
  const [toggled, setToggled] = useExpandState(
    () => `activity:${props.item.key}`,
    () => props.expandedKeys,
    () => props.onToggleExpand,
  );
  // Auto-open while running or when any step failed; auto-collapse cleanly on success unless user toggled.
  const autoOpen = computed(() => props.item.summary.runningCount > 0 || props.item.summary.failedCount > 0 || (props.item.trailing && props.working));
  const open = computed(() => toggled() ?? autoOpen());
  const running = () => props.item.summary.runningCount > 0 || (props.item.trailing && props.working);
  const failed = () => props.item.summary.failedCount > 0;
  const label = computed(() => activitySummaryLabel(props.item.summary));
  // VDP finds groups by this role (their keys come from Rust) and opens one by pressing it.
  useVdpNode({
    testId: untracked(() => `chat-activity-toggle-${props.item.key}`),
    role: "activity-group",
    onPress: () => setToggled(!untracked(open)),
  });

  return (
    <View
      testID={`chat-activity-${props.item.key}`}
      class={failed() && !open() ? "overflow-hidden rounded-lg border border-berry/30 bg-bad-soft/20" : "overflow-hidden rounded-lg bg-transparent"}
    >
      <View
        role="button"
        testID={`chat-activity-toggle-${props.item.key}`}
        accessibilityState={{ expanded: open() }}
        onPress={() => setToggled(!open())}
        class="min-h-7 flex-row items-center gap-1.5 rounded-md px-1.5 py-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
      >
        <DisclosureChevron open={open()} />
        <If
          when={running()}
          else={
            <If when={failed()} else={<Icon name="check" size={12} tone="ok-ink" />}>
              <Icon name="cross" size={12} tone="berry" />
            </If>
          }
        >
          <WorkingSpinner size={12} />
        </If>
        <ShimmerText
          text={label()}
          active={running()}
          class={`truncate text-xs font-medium ${failed() ? "text-berry" : running() ? "text-water" : "text-muted"}`}
        />
        <View class="shrink-0 flex-row items-center gap-1.5">
          <If when={failed()}>
            <View class="rounded-sm bg-bad-soft px-1.5 py-px">
              <Text class="text-2xs font-medium text-berry">{t("web.shell.chat.activityFailed", { n: props.item.summary.failedCount })}</Text>
            </View>
          </If>
          <If when={running()}>
            <Text class="text-2xs font-medium text-water">{t("web.shell.chat.activityRunning")}</Text>
          </If>
          <Text class="text-2xs text-faint tabular-nums">{t("web.shell.chat.activitySteps", { n: props.item.summary.totalSteps })}</Text>
          <If when={running()} else={<DurationPill durationMs={props.item.summary.durationMs} />}>
            <LiveDurationPill startedAt={props.item.summary.startedAt} />
          </If>
        </View>
      </View>

      <If when={!open() && props.item.summary.latestCommand !== undefined}>
        <View testID={`chat-activity-latest-cmd-${props.item.key}`} class="ml-2.5 flex-row items-center gap-1.5 border-l border-line py-0.5 pr-2 pl-2.5">
          <Icon
            name="terminal"
            size={11}
            tone={props.item.summary.latestCommand?.failed === true ? "berry" : props.item.summary.latestCommand?.running === true ? "water" : "muted"}
          />
          <Text class={`min-w-0 flex-1 truncate font-mono text-xs ${props.item.summary.latestCommand?.failed === true ? "text-berry" : "text-muted"}`}>
            {`$ ${props.item.summary.latestCommand?.command ?? ""}`}
          </Text>
          <If
            when={props.item.summary.latestCommand?.running === true}
            else={
              <Icon
                name={props.item.summary.latestCommand?.failed === true ? "cross" : "check"}
                size={11}
                tone={props.item.summary.latestCommand?.failed === true ? "berry" : "ok-ink"}
              />
            }
          >
            <WorkingSpinner size={10} />
          </If>
        </View>
      </If>

      <If when={!open() && props.item.summary.editedFiles.length > 0}>
        <View class="ml-2.5 border-l border-line py-0.5 pr-2 pl-2.5">
          <Each of={props.item.summary.editedFiles} key={(f) => f.path}>
            {(hit) => {
              const dirOf = (p: string) => {
                const i = p.lastIndexOf("/");
                return i > 0 ? p.slice(0, i) : p;
              };
              const row = (
                <View class="min-h-7 flex-row items-center gap-1.5 rounded-sm px-1 hover:bg-hover">
                  <Icon name="edit" size={12} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate font-mono text-xs text-muted">{hit().path}</Text>
                  <View class="shrink-0 flex-row items-center gap-0.5">
                    <ShellIconButton
                      compact
                      icon="file"
                      label={t("web.shell.chat.toolOpenFile")}
                      onPress={() =>
                        act({
                          type: "open_file_adjacent",
                          path: hit().path,
                          ...(hit().line !== undefined ? { line: hit().line } : {}),
                        })
                      }
                    />
                    <ShellIconButton
                      compact
                      icon="diff"
                      label={t("web.shell.chat.toolOpenDiff")}
                      onPress={() => act({ type: "open_diff_adjacent", path: hit().path, staged: false })}
                    />
                  </View>
                </View>
              );
              return (
                <ContextMenu trigger={row} popupClass={menuPopupClass}>
                  <MenuItem
                    onSelect={() =>
                      act({
                        type: "open_file_adjacent",
                        path: hit().path,
                        ...(hit().line !== undefined ? { line: hit().line } : {}),
                      })
                    }
                    class={menuItemClass}
                  >
                    <Text class="text-xs text-ink">{t("web.shell.chat.toolOpenFile")}</Text>
                  </MenuItem>
                  <MenuItem onSelect={() => act({ type: "open_diff_adjacent", path: hit().path, staged: false })} class={menuItemClass}>
                    <Text class="text-xs text-ink">{t("web.shell.chat.toolOpenDiff")}</Text>
                  </MenuItem>
                  <MenuSeparator class={menuSeparatorClass} />
                  <MenuItem onSelect={() => void Clipboard.writeText(hit().path)} class={menuItemClass}>
                    <Text class="text-xs text-ink">{t("web.shell.fileTree.copyRelPath")}</Text>
                  </MenuItem>
                  <MenuItem onSelect={() => background(api.host.reveal(hit().path))} class={menuItemClass}>
                    <Text class="text-xs text-ink">{t("web.shell.fileTree.revealInFinder")}</Text>
                  </MenuItem>
                  <MenuItem onSelect={() => act({ type: "new_terminal_at", path: dirOf(hit().path) })} class={menuItemClass}>
                    <Text class="text-xs text-ink">{t("web.shell.fileTree.newTerminalInDir")}</Text>
                  </MenuItem>
                </ContextMenu>
              );
            }}
          </Each>
        </View>
      </If>

      <If when={open()}>
        <View testID={`chat-activity-steps-${props.item.key}`} class="ml-2.5 border-l border-line py-0.5 pl-1">
          <Each of={props.item.steps} key={(entry) => entry.step.seq}>
            {(entry, index) => (
              <View testID={`chat-step-${entry().step.seq}`}>
                <If when={entry().step.type === "assistant/thinking"}>
                  <ThinkingBlock
                    step={entry().step}
                    durationMs={entry().durationMs}
                    running={running() && index() === props.item.steps.length - 1}
                    embedded
                    expandedKeys={props.expandedKeys}
                    onToggleExpand={props.onToggleExpand}
                  />
                </If>
                <If when={variant(entry().step, "type", "tool/call")}>
                  {(toolStep) => (
                    <ToolCallCard
                      step={toolStep()}
                      durationMs={entry().durationMs}
                      embedded
                      projected={props.toolEntries?.get(toolStep().seq)}
                      denied={props.deniedToolSeqs?.has(toolStep().seq)}
                      expandedKeys={props.expandedKeys}
                      onToggleExpand={props.onToggleExpand}
                    />
                  )}
                </If>
                <If when={entry().step.type === "memory/recalled"}>
                  <MemoryRecalledRow step={entry().step} embedded />
                </If>
              </View>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}

/** A subagent call folded with every step it ran: one line until opened, then its brief, its steps and its result. */
export function SubagentGroup(props: {
  item: Extract<ChatFeedItem, { kind: "subagent" }>;
  working: boolean;
  toolEntries?: ReadonlyMap<number, ChatToolStepProjection> | undefined;
  deniedToolSeqs?: ReadonlySet<number> | undefined;
  expandedKeys?: ReadonlyMap<string, boolean> | undefined;
  onToggleExpand?: ((key: string, next: boolean) => void) | undefined;
}) {
  const [toggled, setToggled] = useExpandState(
    () => `subagent:${props.item.task.seq}`,
    () => props.expandedKeys,
    () => props.onToggleExpand,
  );
  const taskCall = () => (props.item.task.type === "tool/call" ? props.item.task : undefined);
  const running = () => taskCall()?.ok === undefined && props.working;
  const failed = () => taskCall()?.ok === false;
  const open = computed(() => toggled() ?? (running() || failed()));
  const brief = computed(() => {
    const p = props.toolEntries?.get(props.item.task.seq)?.preview;
    return p?.kind === "subagent" ? p : undefined;
  });
  const title = computed(() => brief()?.description ?? taskCall()?.actionText ?? taskCall()?.tool ?? "");
  return (
    <View testID={`chat-subagent-${props.item.task.seq}`} class="overflow-hidden rounded-lg border border-line bg-side">
      <View
        role="button"
        testID={`chat-subagent-toggle-${props.item.task.seq}`}
        accessibilityState={{ expanded: open() }}
        onPress={() => setToggled(!open())}
        class="min-h-8 flex-row items-center gap-1.5 px-2.5 py-1.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
      >
        <DisclosureChevron open={open()} />
        <Icon name="agents" size={14} tone={failed() ? "berry" : running() ? "water" : "faint"} />
        <Text class={`min-w-0 flex-1 truncate text-xs font-medium ${failed() ? "text-berry" : running() ? "text-ink" : "text-muted"}`}>{title()}</Text>
        <View class="shrink-0 flex-row items-center gap-1.5">
          <If when={brief()?.agent}>
            {(agent) => (
              <View class="rounded-sm bg-hover px-1.5 py-px">
                <Text class="text-2xs text-muted">{agent()}</Text>
              </View>
            )}
          </If>
          <Text testID={`chat-subagent-count-${props.item.task.seq}`} class="text-2xs text-faint tabular-nums">
            {t("web.shell.chat.activitySteps", { n: props.item.steps.length })}
          </Text>
          <If when={running()} else={<DurationPill durationMs={props.item.durationMs} />}>
            <LiveDurationPill startedAt={props.item.task.time} />
          </If>
          <If when={running()} else={<Icon name={failed() ? "cross" : "check"} size={12} tone={failed() ? "berry" : "faint"} />}>
            <WorkingSpinner size={11} />
          </If>
        </View>
      </View>
      <If when={open()}>
        <View testID={`chat-subagent-body-${props.item.task.seq}`} class="gap-2 border-t border-line bg-page py-2">
          <If when={brief()?.prompt}>
            {(prompt) => (
              <View class="gap-1 px-3">
                <Text class="text-2xs font-semibold text-muted">{t("web.shell.chat.subagentPrompt")}</Text>
                <Scroll class="max-h-32">
                  <Text class="text-xs leading-5 text-muted select-text">{prompt()}</Text>
                </Scroll>
              </View>
            )}
          </If>
          <If when={props.item.steps.length > 0}>
            <View testID={`chat-subagent-steps-${props.item.task.seq}`}>
              <Each of={props.item.steps} key={(entry) => entry.step.seq}>
                {(entry) => (
                  <View testID={`chat-step-${entry().step.seq}`}>
                    <If when={entry().step.type === "assistant/thinking"}>
                      <ThinkingBlock
                        step={entry().step}
                        durationMs={entry().durationMs}
                        embedded
                        expandedKeys={props.expandedKeys}
                        onToggleExpand={props.onToggleExpand}
                      />
                    </If>
                    <If when={variant(entry().step, "type", "tool/call")}>
                      {(toolStep) => (
                        <ToolCallCard
                          step={toolStep()}
                          durationMs={entry().durationMs}
                          embedded
                          projected={props.toolEntries?.get(toolStep().seq)}
                          denied={props.deniedToolSeqs?.has(toolStep().seq)}
                          expandedKeys={props.expandedKeys}
                          onToggleExpand={props.onToggleExpand}
                        />
                      )}
                    </If>
                    <If when={entry().step.type === "memory/recalled"}>
                      <MemoryRecalledRow step={entry().step} embedded />
                    </If>
                    <If when={entry().step.type === "assistant/message"}>
                      <View class="py-0.5 pr-2.5 pl-4">
                        <Text class="text-xs text-muted select-text">{entry().step.text}</Text>
                      </View>
                    </If>
                  </View>
                )}
              </Each>
            </View>
          </If>
          <If when={taskCall()?.output}>
            {(result) => (
              <View testID={`chat-subagent-result-${props.item.task.seq}`} class="gap-1 px-3">
                <Text class="text-2xs font-semibold text-muted">{t("web.shell.chat.subagentResult")}</Text>
                <ChatMarkdown text={result()} />
              </View>
            )}
          </If>
        </View>
      </If>
    </View>
  );
}

export function InteractionCard(props: { interaction: SessionInteractionRequest; busy: boolean; onRespond: (decision: InteractionAnswer) => void }) {
  const multi = () => props.interaction.multiSelect === true;
  const picked = signal<ReadonlySet<string>>(
    untracked(() => (props.interaction.multiSelect === true ? new Set() : new Set(props.interaction.options.slice(0, 1).map((o) => o.id)))),
  );
  const custom = signal("");
  const canConfirm = () => custom().trim().length > 0 || picked().size > 0;
  const toggle = (id: string) => {
    custom.set("");
    if (!multi()) {
      picked.set(new Set([id]));
      return;
    }
    const next = new Set(picked());
    if (next.has(id)) next.delete(id);
    else next.add(id);
    picked.set(next);
  };
  const submit = () => {
    const trimmed = custom().trim();
    if (trimmed.length > 0) {
      props.onRespond({ kind: "custom", text: trimmed });
      return;
    }
    // In option order, as the question listed them.
    const ids = props.interaction.options.map((o) => o.id).filter((id) => picked().has(id));
    if (ids.length === 0) return;
    if (multi()) props.onRespond({ kind: "selectMany", optionIds: ids });
    else props.onRespond({ kind: "select", optionId: ids[0] ?? "" });
  };

  return (
    <View
      testID={`chat-interaction-${props.interaction.requestId}`}
      class="gap-2.5 rounded-lg border border-line bg-elevated p-3 shadow-raise"
      style={{ borderColor: mix("wheat", 0.55) }}
    >
      <View class="flex-row flex-wrap items-center gap-2">
        <View class="h-5 flex-row items-center gap-1 rounded-sm bg-warn-soft px-2">
          <Icon name="warn" size={12} tone="warn-ink" />
          <Text class="text-2xs font-semibold text-warn-ink">{props.interaction.header ?? t("web.shell.chat.interactionBadge")}</Text>
        </View>
        <If when={multi()}>
          <Text class="text-2xs text-faint">{t("web.shell.chat.interactionMulti")}</Text>
        </If>
      </View>
      <Text class="text-sm font-semibold text-ink">{props.interaction.question}</Text>
      <If when={props.interaction.options.length > 0}>
        <View class="gap-1.5">
          <Each of={props.interaction.options} key={(o) => o.id}>
            {(opt) => {
              const chosen = () => custom().trim().length === 0 && picked().has(opt().id);
              return (
                <View
                  role={multi() ? "checkbox" : "button"}
                  testID={`chat-interaction-option-${opt().id}`}
                  accessibilityState={multi() ? { checked: chosen() } : { selected: chosen() }}
                  onPress={() => toggle(opt().id)}
                  class={`gap-0.5 rounded-md border px-2.5 py-2 focus-visible:outline-2 focus-visible:outline-focus ${
                    chosen() ? "border-accent bg-ok-soft" : "border-line bg-page hover:bg-hover"
                  }`}
                >
                  <View class="flex-row items-center gap-2">
                    <Icon name={chosen() ? "ticked" : "choose"} size={12} tone={chosen() ? "accent" : "muted"} />
                    <Text class="min-w-0 flex-1 text-sm font-medium text-ink">{opt().label}</Text>
                  </View>
                  <If when={opt().description}>{(desc) => <Text class="pl-5 text-xs text-muted">{desc()}</Text>}</If>
                  <If when={opt().warning}>
                    {(warn) => (
                      <View class="mt-1 ml-5 flex-row items-center gap-1 rounded-sm bg-warn-soft px-1.5 py-0.5">
                        <Icon name="warn" size={12} tone="warn-ink" />
                        <Text class="min-w-0 flex-1 text-2xs text-warn-ink">{warn()}</Text>
                      </View>
                    )}
                  </If>
                </View>
              );
            }}
          </Each>
        </View>
      </If>
      <View class="flex-row items-center gap-2">
        <If when={props.interaction.allowCustom}>
          <TextInput
            testID={`chat-interaction-custom-${props.interaction.requestId}`}
            value={custom()}
            onInput={(v) => custom.set(v)}
            onSubmit={submit}
            placeholder={t("web.shell.chat.interactionCustomPlaceholder")}
            accessibilityLabel={t("web.shell.chat.interactionCustomPlaceholder")}
            class="min-w-0 flex-1"
            wide={false}
          />
        </If>
        <Button testID={`chat-interaction-decline-${props.interaction.requestId}`} disabled={props.busy} onPress={() => props.onRespond({ kind: "cancel" })}>
          {t("web.shell.chat.interactionDecline")}
        </Button>
        <Button tone="primary" testID={`chat-interaction-confirm-${props.interaction.requestId}`} disabled={props.busy || !canConfirm()} onPress={submit}>
          {t("web.shell.chat.interactionConfirm")}
        </Button>
      </View>
    </View>
  );
}

export function PermissionCard(props: {
  permission: SessionPermissionRequest;
  busy: boolean;
  onRespond: (decision: SessionPermissionDecision, message?: string) => void;
}) {
  const reason = signal("");
  onKeyChange(
    () => props.permission.requestId,
    () => reason.set(""),
  );
  // Rust reads the input (`permission_preview`); the card never shows the raw JSON.
  const preview = computed(() => coreBridge()?.permissionPreview?.(props.permission.tool, props.permission.input ?? null) ?? undefined);
  return (
    <View
      testID={`chat-permission-${props.permission.requestId}`}
      class="gap-2 rounded-lg border border-line bg-elevated p-3 shadow-raise"
      style={{ borderColor: mix("wheat", 0.55) }}
    >
      <View class="flex-row items-center gap-2">
        <View class="h-5 flex-row items-center gap-1 rounded-sm bg-warn-soft px-2">
          <Icon name="lock" size={12} tone="warn-ink" />
          <Text class="text-2xs font-semibold text-warn-ink">{t("web.shell.chat.permissionBadge")}</Text>
        </View>
        <Text class="font-mono text-xs font-semibold text-ink">{props.permission.tool}</Text>
      </View>
      <If when={props.permission.summary}>
        <Text class="text-sm text-ink">{props.permission.summary}</Text>
      </If>
      <If when={preview()}>{(p) => <PermissionPreview preview={p()} />}</If>
      <TextInput
        testID={`chat-permission-reason-${props.permission.requestId}`}
        value={reason()}
        onInput={(v) => reason.set(v)}
        placeholder={t("web.shell.chat.permissionDenyReasonPlaceholder")}
        accessibilityLabel={t("web.shell.chat.permissionDenyReasonPlaceholder")}
        wide={false}
      />
      <View class="flex-row items-center justify-end gap-1.5">
        <Button
          tone="danger"
          size="compact"
          testID={`chat-permission-deny-${props.permission.requestId}`}
          disabled={props.busy}
          onPress={() => props.onRespond("deny", reason().trim() || undefined)}
        >
          {t("web.shell.chat.permissionDeny")}
        </Button>
        <Button
          size="compact"
          testID={`chat-permission-session-${props.permission.requestId}`}
          disabled={props.busy}
          onPress={() => props.onRespond("allowAlways")}
        >
          {t("web.shell.chat.permissionAllowSession")}
        </Button>
        <Button
          tone="primary"
          size="compact"
          testID={`chat-permission-once-${props.permission.requestId}`}
          disabled={props.busy}
          onPress={() => props.onRespond("allowOnce")}
        >
          {t("web.shell.chat.permissionAllowOnce")}
        </Button>
      </View>
    </View>
  );
}
