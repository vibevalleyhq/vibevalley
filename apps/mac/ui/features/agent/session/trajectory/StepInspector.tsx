import { host, Scroll, signal, Text, View, type ScrollRef } from "nsh";

import { t } from "@vibevalley/i18n";

import { useCopySlot } from "../../../../design/copy";
import { IconButton } from "../../../../design/IconButton";
import { act } from "../../../../infra/bridge";
import { createEffect, createMemo } from "../../../../infra/solid";
import { secondsText } from "../runs";
import { compactTokenBadge, isErrorStep, type RowSpec, stepKindBadge, stepKindOf, stepTextOf } from "./model";
import { copyTextOfStep } from "./trajectoryAdapter";

export type InspectorTab = "summary" | "payload" | "result";

const TABS: readonly InspectorTab[] = ["summary", "payload", "result"];
const SUMMARY_PREVIEW_MAX_LINES = 14;
const FULL_TAB_MAX_CHARS = 32_000;

function stripAnsi(raw: string): string {
  // oxlint-disable-next-line no-control-regex -- strip ANSI SGR escape sequences from tool output
  return raw.replace(/\u001b\[[0-9;?]*[ -/]*[@-~]/gu, "");
}

function clampPreview(raw: string, maxLines: number): { readonly text: string; readonly truncated: boolean } {
  const clean = stripAnsi(raw);
  const lines = clean.split(/\r?\n/u);
  if (lines.length <= maxLines && clean.length <= 2_400) {
    return { text: clean, truncated: false };
  }
  const sliced = lines.slice(0, maxLines).join("\n");
  if (lines.length > maxLines) {
    const capped = sliced.length > 2_400 ? `${sliced.slice(0, 2_400)}…` : sliced;
    return { text: `${capped}\n… (+${lines.length - maxLines} lines)`, truncated: true };
  }
  return { text: `${clean.slice(0, 2_400)}… (+${clean.length - 2_400} chars)`, truncated: true };
}

function resolveTargetPath(path: string, sessionCwd?: string): string {
  if (!sessionCwd || path.startsWith("/") || /^[A-Za-z]:[/\\]/u.test(path)) return path;
  const base = sessionCwd.replace(/\/+$/u, "");
  const rel = path.replace(/^\.\//u, "");
  return base ? `${base}/${rel}` : path;
}

function clampFullText(raw: string): string {
  const clean = stripAnsi(raw);
  if (clean.length <= FULL_TAB_MAX_CHARS) return clean;
  return `${clean.slice(0, FULL_TAB_MAX_CHARS)}\n… (+${clean.length - FULL_TAB_MAX_CHARS} chars)`;
}

function tabLabel(tab: InspectorTab): string {
  switch (tab) {
    case "summary":
      return t("web.session.trajectory.inspector.summary");
    case "payload":
      return t("web.session.trajectory.inspector.payload");
    case "result":
      return t("web.session.trajectory.inspector.result");
  }
}

function pillClasses(row: RowSpec): { readonly bg: string; readonly fg: string } {
  if (isErrorStep(row.step)) return { bg: "bg-bad-soft", fg: "text-berry" };
  const kind = stepKindOf(row.step);
  switch (kind) {
    case "tool":
      return { bg: "bg-warn-soft", fg: "text-warn-ink" };
    case "thought":
      return { bg: "bg-hover", fg: "text-muted" };
    case "status":
      return { bg: "bg-ok-soft", fg: "text-ok-ink" };
    case "message":
      return row.step.type === "user/message" ? { bg: "bg-water/12", fg: "text-water" } : { bg: "bg-side", fg: "text-ink" };
    default:
      return { bg: "bg-side", fg: "text-muted" };
  }
}

function statusInfo(row: RowSpec, live: boolean): { readonly label: string; readonly color: string } {
  if (isErrorStep(row.step)) return { label: t("web.session.log.failed"), color: "text-berry" };
  if (row.step.type === "tool/call") {
    if (row.step.ok === undefined) {
      return live ? { label: t("web.session.log.running"), color: "text-water" } : { label: t("web.session.hub.status.interrupted"), color: "text-muted" };
    }
    return row.step.ok ? { label: t("web.session.log.ok"), color: "text-ok-ink" } : { label: t("web.session.log.failed"), color: "text-berry" };
  }
  return { label: t("web.session.log.ok"), color: "text-ok-ink" };
}

function resultColorClass(row: RowSpec, summary: string): string {
  if (isErrorStep(row.step)) return "text-berry";
  if (summary.startsWith("+0 ")) return "text-warn-ink";
  if (summary === "0 matches" || summary === "0 files" || summary === "empty") return "text-faint";
  if (summary.startsWith("+") || summary.startsWith("created") || summary.startsWith("test result: ok") || summary.startsWith("PASS ")) return "text-ok-ink";
  return "text-ink";
}

function CodeBlockSection(props: {
  readonly title: string;
  readonly text: string;
  readonly mono: boolean;
  readonly copied: boolean;
  readonly copyTestId: string;
  readonly onCopy: () => void;
}) {
  return (
    <View class="gap-1.5">
      <View class="flex-row items-center justify-between gap-2">
        <Text class="text-2xs font-semibold text-muted">{props.title}</Text>
        <IconButton
          testid={props.copyTestId}
          icon={props.copied ? "check" : "copy"}
          size={12}
          label={props.copied ? t("web.devtools.actions.copied") : t("web.session.trajectory.copy")}
          onClick={props.onCopy}
        />
      </View>
      <View class="rounded-md border border-line bg-code-bg px-2.5 py-2">
        <Text class={props.mono ? "select-text font-mono text-2xs leading-relaxed text-ink" : "select-text text-xs leading-relaxed text-ink"}>
          {props.text}
        </Text>
      </View>
    </View>
  );
}

/**
 * Light-mode persistent right-hand Inspector drawer (`Summary | Payload | Result`)
 * for scanning trajectory steps without inline vertical layout jumps.
 */
export function StepInspector(props: {
  readonly row: RowSpec;
  readonly groupLabel?: string | undefined;
  readonly live?: boolean | undefined;
  readonly sessionCwd?: string | undefined;
  readonly hasPrev: boolean;
  readonly hasNext: boolean;
  readonly onPrev: () => void;
  readonly onNext: () => void;
  readonly onClose: () => void;
  readonly onMarkWrong?: ((seq: number) => void) | undefined;
}) {
  const tab = signal<InspectorTab>("summary");
  const { copied, copy } = useCopySlot<"all" | "body" | "payload" | "result">({ toast: true });
  let scrollRef: ScrollRef | undefined;

  const badge = createMemo(() => stepKindBadge(props.row.step));
  const pill = createMemo(() => pillClasses(props.row));
  const status = createMemo(() => statusInfo(props.row, props.live === true));
  const primaryText = createMemo(() => stepTextOf(props.row.step).trim());
  const payloadText = createMemo(() => {
    const r = props.row;
    return r.readableInput?.trim() || ("input" in r.step && typeof r.step.input === "string" ? r.step.input.trim() : "");
  });
  const resultText = createMemo(() => {
    const step = props.row.step;
    return "output" in step && typeof step.output === "string" ? step.output.trim() : "";
  });
  const summaryPrimary = createMemo(() => clampPreview(primaryText(), SUMMARY_PREVIEW_MAX_LINES));
  const summaryPayload = createMemo(() => clampPreview(payloadText(), SUMMARY_PREVIEW_MAX_LINES));
  const summaryResult = createMemo(() => clampPreview(resultText(), SUMMARY_PREVIEW_MAX_LINES));
  const tokens = createMemo(() => compactTokenBadge(props.row.step));
  const duration = createMemo(() => (props.row.durationMs !== undefined ? secondsText(props.row.durationMs) : undefined));
  const toolLabel = createMemo(() => {
    if (props.row.step.type !== "tool/call") return undefined;
    return props.row.toolName?.trim() || props.row.step.tool?.trim() || undefined;
  });
  const metaLine = createMemo(() => {
    const stepStr = t("web.session.trajectory.inspector.step", { seq: props.row.step.seq });
    return props.groupLabel ? `${props.groupLabel} · ${stepStr}` : stepStr;
  });

  // Reset scroll to top and fall back to Summary if the current tab has no content for the newly selected step.
  createEffect(
    () => props.row.step.seq,
    () => {
      scrollRef?.scrollTo({ x: 0, y: 0, animated: false });
      const cur = tab();
      if (cur === "payload" && payloadText().length === 0) {
        tab.set("summary");
      } else if (cur === "result" && resultText().length === 0 && primaryText().length === 0) {
        tab.set("summary");
      }
    },
  );

  return (
    <View testID="trajectory-inspector" style={{ maxWidth: "46%" }} class="min-h-0 w-96 shrink-0 overflow-hidden rounded-lg border border-line bg-page">
      {/* Header */}
      <View class="shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-side px-3 py-1.5">
        <View class="min-w-0 flex-1 flex-row items-center gap-2">
          <View class={`shrink-0 rounded-sm px-1.5 py-0.5 ${pill().bg}`}>
            <Text class={`text-2xs font-semibold ${pill().fg}`}>{badge().label}</Text>
          </View>
          <Text class="truncate text-2xs font-medium text-muted tabular-nums">{metaLine()}</Text>
        </View>
        <View class="shrink-0 flex-row items-center gap-0.5">
          <If when={host.available() ? props.row.target : undefined}>
            {(target) => (
              <>
                <IconButton
                  testid="trajectory-inspector-open-file"
                  icon="file"
                  size={12}
                  label={t("web.shell.chat.toolOpenFile")}
                  onClick={() =>
                    act({
                      type: "open_file_adjacent",
                      path: resolveTargetPath(target().path, props.sessionCwd),
                      ...(target().line !== undefined ? { line: target().line } : {}),
                    })
                  }
                />
                <If when={target().canDiff}>
                  <IconButton
                    testid="trajectory-inspector-open-diff"
                    icon="diff"
                    size={12}
                    label={t("web.shell.chat.toolOpenDiff")}
                    onClick={() => act({ type: "open_diff_adjacent", path: resolveTargetPath(target().path, props.sessionCwd), staged: false })}
                  />
                </If>
              </>
            )}
          </If>
          <IconButton
            testid="trajectory-inspector-prev"
            icon="moveUp"
            size={12}
            disabled={!props.hasPrev}
            label={t("web.session.trajectory.inspector.prev")}
            onClick={props.onPrev}
          />
          <IconButton
            testid="trajectory-inspector-next"
            icon="moveDown"
            size={12}
            disabled={!props.hasNext}
            label={t("web.session.trajectory.inspector.next")}
            onClick={props.onNext}
          />
          <IconButton
            testid="trajectory-inspector-copy"
            icon={copied() === "all" ? "check" : "copy"}
            size={12}
            label={copied() === "all" ? t("web.devtools.actions.copied") : t("web.session.trajectory.copy")}
            onClick={() => copy("all", copyTextOfStep(props.row))}
          />
          <If when={props.row.markable && props.onMarkWrong !== undefined}>
            <IconButton
              testid="trajectory-inspector-mark"
              icon="warn"
              size={12}
              label={t("web.session.trajectory.markWrong")}
              onClick={() => props.onMarkWrong?.(props.row.step.seq)}
            />
          </If>
          <IconButton testid="trajectory-inspector-close" icon="close" size={12} label={t("web.session.trajectory.inspector.close")} onClick={props.onClose} />
        </View>
      </View>

      {/* Tabs */}
      <View testID="trajectory-inspector-tabs" class="shrink-0 flex-row items-center gap-1 border-b border-line bg-page px-3 pt-1">
        <Each of={TABS} key={(item) => item}>
          {(item) => {
            const active = () => tab() === item();
            const hasContent = () =>
              item() === "summary" ||
              (item() === "payload" && payloadText().length > 0) ||
              (item() === "result" && (resultText().length > 0 || primaryText().length > 0));
            return (
              <View
                role="button"
                testID={`trajectory-inspector-tab-${item()}`}
                accessibilityState={{ selected: active() }}
                onPress={() => {
                  tab.set(item());
                  scrollRef?.scrollTo({ x: 0, y: 0, animated: false });
                }}
                class={`border-b-2 px-2 pt-1 pb-1.5 focus-visible:outline-2 focus-visible:outline-focus ${
                  active() ? "border-accent" : "border-transparent hover:border-line"
                } ${hasContent() ? "" : "opacity-50"}`}
              >
                <Text class={`text-xs ${active() ? "font-medium text-ink" : "text-muted"}`}>{tabLabel(item())}</Text>
              </View>
            );
          }}
        </Each>
      </View>

      {/* Body */}
      <Scroll
        ref={(r) => {
          scrollRef = r;
        }}
        class="min-h-0 flex-1"
        contentClass="gap-3 p-3"
      >
        <If when={tab() === "summary"}>
          <View class="gap-1.5 rounded-md border border-line bg-side/70 px-2.5 py-2">
            <View class="flex-row items-center justify-between gap-2">
              <Text class="text-2xs text-muted">{t("web.session.trajectory.inspector.status")}</Text>
              <Text class={`text-2xs font-medium ${status().color}`}>{status().label}</Text>
            </View>
            <If when={toolLabel()}>
              {(name) => (
                <View class="flex-row items-center justify-between gap-2">
                  <Text class="text-2xs text-muted">{t("web.session.trajectory.inspector.tool")}</Text>
                  <Text class="truncate font-mono text-2xs font-semibold text-ink">{name()}</Text>
                </View>
              )}
            </If>
            <If when={props.row.argSummary}>
              {(arg) => (
                <View class="flex-row items-center justify-between gap-2">
                  <Text class="shrink-0 text-2xs text-muted">{t("web.session.trajectory.input")}</Text>
                  <Text class="min-w-0 truncate font-mono text-2xs text-ink">{arg()}</Text>
                </View>
              )}
            </If>
            <If when={duration()}>
              {(dur) => (
                <View class="flex-row items-center justify-between gap-2">
                  <Text class="text-2xs text-muted">{t("web.session.trajectory.inspector.timing")}</Text>
                  <Text class="text-2xs font-medium text-ink tabular-nums">{dur()}</Text>
                </View>
              )}
            </If>
            <If when={tokens()}>
              {(tok) => (
                <View class="flex-row items-center justify-between gap-2">
                  <Text class="text-2xs text-muted">{t("web.session.trajectory.inspector.tokens")}</Text>
                  <Text class="text-2xs text-ink tabular-nums">{tok()}</Text>
                </View>
              )}
            </If>
            <If when={props.row.resultSummary}>
              {(summary) => (
                <View class="flex-row items-center justify-between gap-2 border-t border-line/60 pt-1.5">
                  <Text class="shrink-0 text-2xs text-muted">{t("web.session.trajectory.inspector.result")}</Text>
                  <Text class={`min-w-0 truncate font-mono text-2xs ${resultColorClass(props.row, summary())}`}>{summary()}</Text>
                </View>
              )}
            </If>
          </View>

          <If when={primaryText().length > 0}>
            <CodeBlockSection
              title={badge().label}
              text={summaryPrimary().text}
              mono={false}
              copied={copied() === "body"}
              copyTestId="trajectory-inspector-copy-body"
              onCopy={() => copy("body", primaryText())}
            />
          </If>

          <If when={payloadText().length > 0}>
            <CodeBlockSection
              title={t("web.session.trajectory.inspector.payload")}
              text={summaryPayload().text}
              mono
              copied={copied() === "payload"}
              copyTestId="trajectory-inspector-copy-payload"
              onCopy={() => copy("payload", payloadText())}
            />
          </If>

          <If when={resultText().length > 0}>
            <CodeBlockSection
              title={t("web.session.trajectory.inspector.result")}
              text={summaryResult().text}
              mono
              copied={copied() === "result"}
              copyTestId="trajectory-inspector-copy-result"
              onCopy={() => copy("result", resultText())}
            />
          </If>
        </If>

        <If when={tab() === "payload"}>
          <If when={payloadText().length > 0} else={<Text class="text-xs text-muted">{t("web.session.trajectory.inspector.empty")}</Text>}>
            <CodeBlockSection
              title={t("web.session.trajectory.inspector.payload")}
              text={clampFullText(payloadText())}
              mono
              copied={copied() === "payload"}
              copyTestId="trajectory-inspector-copy-payload-tab"
              onCopy={() => copy("payload", payloadText())}
            />
          </If>
        </If>

        <If when={tab() === "result"}>
          <If
            when={resultText().length > 0 || primaryText().length > 0}
            else={<Text class="text-xs text-muted">{t("web.session.trajectory.inspector.empty")}</Text>}
          >
            <CodeBlockSection
              title={t("web.session.trajectory.inspector.result")}
              text={clampFullText(resultText().length > 0 ? resultText() : primaryText())}
              mono={resultText().length > 0}
              copied={copied() === "result"}
              copyTestId="trajectory-inspector-copy-result-tab"
              onCopy={() => copy("result", resultText().length > 0 ? resultText() : primaryText())}
            />
          </If>
        </If>
      </Scroll>
    </View>
  );
}
