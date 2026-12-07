import { Clipboard, computed, Scroll, Text, untracked, View } from "nsh";
import { MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { ChatToolStepProjection, ToolAction, ToolPreview } from "@vibevalley/protocol";

import { CodeBlock } from "../../design/code/CodeBlock";
import { Icon } from "../../design/Icon";
import { actionIcon, type IconName } from "../../design/icons";
import { ContextMenu } from "../../design/Menu";
import { api, background } from "../../infra/api";
import { variant } from "../../infra/base/dom";
import { act } from "../../infra/bridge";
import { coreBridge } from "../../infra/rich";
import { useVdpNode } from "../../infra/vdpProbe";
import { thinkingPreview, type ActivitySummary, type ChatFeedItem, type SessionEvent } from "../chatSession";
import { menuItemClass, menuPopupClass, menuSeparatorClass, ShellIconButton } from "../chrome";
import { AttachmentThumbs } from "./AttachmentThumbs";
import { shouldRenderPreviewFailureOutput } from "./chatHelpers";
import {
  ChatMarkdown,
  DisclosureChevron,
  DurationPill,
  LiveDurationPill,
  ShimmerText,
  TodoChecklistRows,
  useExpandState,
  WorkingSpinner,
} from "./ChatPrimitives";
import { CopyTextButton, EditPatch, ExitChip, FieldRows, LineCounts, TerminalBlock, WebBody } from "./ToolPreviews";

function compactInputFields(raw: string): readonly { readonly key: string; readonly value: string }[] | undefined {
  return coreBridge()?.parseCompactInputFields?.(raw) ?? undefined;
}

/** Short localized verb for file/search/web tool rows (`读`, `改`, `写`, `搜`…). */
function toolOperationVerb(
  step: Extract<SessionEvent, { type: "tool/call" }>,
  editPreview: Extract<ToolPreview, { kind: "edit" }> | undefined,
): string | undefined {
  const toolLower = (step.tool ?? "").toLowerCase();
  const rawInput = step.input?.trim();
  let kind: string | undefined;
  if (rawInput && rawInput.startsWith("{")) {
    const m = /"kind"\s*:\s*"([a-zA-Z_-]+)"/u.exec(rawInput);
    if (m) kind = m[1].toLowerCase();
  }
  switch (step.action) {
    case "read_file":
      return t("web.shell.chat.toolVerbRead");
    case "edit_file":
      if (kind === "delete" || toolLower === "delete") return t("web.shell.chat.toolVerbDelete");
      if (kind === "move" || toolLower === "move") return t("web.shell.chat.toolVerbMove");
      if (kind === "append") return t("web.shell.chat.toolVerbAppend");
      if (
        editPreview?.created === true ||
        kind === "write" ||
        toolLower === "write" ||
        toolLower === "write_file" ||
        toolLower === "write_to_file" ||
        toolLower === "create_file"
      ) {
        return t("web.shell.chat.toolVerbWrite");
      }
      return t("web.shell.chat.toolVerbEdit");
    case "search":
      return t("web.shell.chat.toolVerbSearch");
    case "web":
      return t("web.shell.chat.toolVerbWeb");
    default:
      return undefined;
  }
}

function actionIconFor(action: ToolAction | undefined): IconName {
  if (action !== undefined && action in actionIcon) return actionIcon[action];
  return "bolt";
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

function normalizeThinkingText(raw: string): string {
  return raw
    .replace(/\r\n/gu, "\n")
    .replace(/[ \t]+\n/gu, "\n")
    .replace(/\n{3,}/gu, "\n\n")
    .trim();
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
    onPress: () => setToggled(!untracked(open)),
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
  /** What the row is called: a plan by what became of it, an MCP call by its server and tool, else a concise verb or tool name. */
  const verb = computed(() => toolOperationVerb(props.step, edit()));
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
    if (todo() !== undefined) return t("web.shell.chat.todoToolLabel");
    return verb() ?? props.step.actionText ?? props.step.tool ?? "";
  };
  // Shell commands already carry a `$` prompt in their headline; file/search/web rows show their concise verb (`读`/`改`/`写`/`搜`).
  const iconSays = () => plan() === undefined && mcp() === undefined && todo() === undefined && verb() === undefined && details().headline !== "";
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
            <If when={running()}>
              <WorkingSpinner size={11} />
            </If>
            <If when={!running() && (denied() || failed())}>
              <Icon name={denied() ? "lock" : "cross"} size={12} tone={denied() ? "warn-ink" : "berry"} />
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
                                              <View class="flex-row items-start gap-1.5 rounded-md bg-side/60 px-2 py-1.5">
                                                <Scroll class={`min-w-0 flex-1 ${inputBoxClass()}`}>
                                                  <Text class={`font-mono text-xs leading-4 select-text ${embedded() ? "text-muted" : "text-code-ink"}`}>
                                                    {details().formattedInput.trim()}
                                                  </Text>
                                                </Scroll>
                                                <CopyTextButton text={details().formattedInput} />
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
                                            <If when={highlighted()?.meta !== undefined || details().outputLines > 1}>
                                              <View class="flex-row items-center justify-between gap-2">
                                                <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
                                                  <If when={highlighted()?.meta}>
                                                    {(m) => <Text class="min-w-0 truncate text-2xs text-faint tabular-nums">{m()}</Text>}
                                                  </If>
                                                  <If when={highlighted()?.meta === undefined && details().outputLines > 1}>
                                                    <Text class="shrink-0 text-2xs text-faint tabular-nums">
                                                      {t("web.shell.chat.toolLines", { n: details().outputLines })}
                                                    </Text>
                                                  </If>
                                                </View>
                                                <If when={highlighted() === undefined}>
                                                  <CopyTextButton text={out()} />
                                                </If>
                                              </View>
                                            </If>
                                            <If
                                              when={highlighted()}
                                              else={
                                                <View class={`flex-row items-start gap-1.5 ${outputBoxClass()}`}>
                                                  <Scroll class="min-w-0 flex-1">
                                                    <Text class={`font-mono text-xs leading-4 select-text ${failed() ? "text-berry" : "text-ink"}`}>
                                                      {out().trimEnd()}
                                                    </Text>
                                                  </Scroll>
                                                  <If when={details().outputLines <= 1}>
                                                    <CopyTextButton text={out()} />
                                                  </If>
                                                </View>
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
                    {(cmd) => <TerminalBlock preview={cmd()} failed={failed()} running={running()} />}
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
          <If
            when={
              shouldRenderPreviewFailureOutput(failed(), edit() !== undefined || web() !== undefined || todo() !== undefined, props.step.output)
                ? props.step.output
                : undefined
            }
          >
            {(out) => (
              <View testID={`chat-tool-error-${props.step.seq}`} class={`flex-row items-start gap-1.5 ${outputBoxClass()}`}>
                <Scroll class="max-h-40 min-w-0 flex-1">
                  <Text class="font-mono text-xs text-berry select-text">{out()}</Text>
                </Scroll>
                <CopyTextButton text={out()} />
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
  const editLineCountsByPath = computed(() => {
    const map = new Map<string, { added: number; removed: number }>();
    const entries = props.toolEntries;
    if (entries === undefined) return map;
    for (const entry of props.item.steps) {
      const preview = entries.get(entry.step.seq)?.preview;
      if (preview?.kind !== "edit") continue;
      const cur = map.get(preview.path);
      if (cur !== undefined) {
        cur.added += preview.added;
        cur.removed += preview.removed;
      } else {
        map.set(preview.path, { added: preview.added, removed: preview.removed });
      }
    }
    return map;
  });
  const latestCommandExitCode = computed((): number | undefined => {
    const entries = props.toolEntries;
    if (entries === undefined) return undefined;
    for (let i = props.item.steps.length - 1; i >= 0; i -= 1) {
      const entry = props.item.steps[i];
      if (entry === undefined) continue;
      const preview = entries.get(entry.step.seq)?.preview;
      if (preview?.kind === "command") return preview.exitCode;
    }
    return undefined;
  });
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
        <View class="size-3.5 shrink-0 items-center justify-center">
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
        </View>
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
        <View
          testID={`chat-activity-latest-cmd-${props.item.key}`}
          class="ml-3 flex-row items-center gap-1.5 border-l border-line py-0.5 pr-2"
          style={{ paddingLeft: 11 }}
        >
          <View class="size-3.5 shrink-0 items-center justify-center">
            <Icon
              name="terminal"
              size={12}
              tone={props.item.summary.latestCommand?.failed === true ? "berry" : props.item.summary.latestCommand?.running === true ? "water" : "muted"}
            />
          </View>
          <Text class={`min-w-0 flex-1 truncate font-mono text-xs ${props.item.summary.latestCommand?.failed === true ? "text-berry" : "text-muted"}`}>
            {`$ ${props.item.summary.latestCommand?.command ?? ""}`}
          </Text>
          <If when={props.item.summary.latestCommand?.running !== true && (latestCommandExitCode() ?? 0) !== 0}>
            <ExitChip code={latestCommandExitCode() ?? 0} />
          </If>
          <If when={props.item.summary.latestCommand?.running === true}>
            <WorkingSpinner size={10} />
          </If>
          <If when={props.item.summary.latestCommand?.running !== true && props.item.summary.latestCommand?.failed === true}>
            <Icon name="cross" size={11} tone="berry" />
          </If>
        </View>
      </If>

      <If when={!open() && props.item.summary.editedFiles.length > 0}>
        <View class="ml-3 border-l border-line py-0.5 pr-2" style={{ paddingLeft: 7 }}>
          <Each of={props.item.summary.editedFiles} key={(f) => f.path}>
            {(hit) => {
              const dirOf = (p: string) => {
                const i = p.lastIndexOf("/");
                return i > 0 ? p.slice(0, i) : p;
              };
              const row = (
                <View class="min-h-7 flex-row items-center gap-1.5 rounded-sm px-1 hover:bg-hover">
                  <View class="size-3.5 shrink-0 items-center justify-center">
                    <Icon name="edit" size={12} tone="muted" />
                  </View>
                  <Text class="min-w-0 flex-1 truncate font-mono text-xs text-muted">{hit().path}</Text>
                  <If when={editLineCountsByPath().get(hit().path)}>
                    {(counts) => (
                      <If when={counts().added + counts().removed > 0}>
                        <LineCounts added={counts().added} removed={counts().removed} />
                      </If>
                    )}
                  </If>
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
        <View testID={`chat-activity-steps-${props.item.key}`} class="ml-3 border-l border-line py-0.5" style={{ paddingLeft: 3 }}>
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
          <If when={running()}>
            <WorkingSpinner size={11} />
          </If>
          <If when={!running() && failed()}>
            <Icon name="cross" size={12} tone="berry" />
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
