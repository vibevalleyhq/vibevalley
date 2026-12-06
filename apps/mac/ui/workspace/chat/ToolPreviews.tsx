import { computed, effect, Scroll, Text, untracked, View, type ScrollRef } from "nsh";
import { DiffView } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { TerminalColor, TerminalLine, ToolField, ToolPreview } from "@vibevalley/protocol";

import { useCopy } from "../../design/copy";
import { mix } from "../../design/tone";
import { variant } from "../../infra/base/dom";
import { ShellIconButton } from "../chrome";

type EditPreview = Extract<ToolPreview, { kind: "edit" }>;
type CommandPreview = Extract<ToolPreview, { kind: "command" }>;
type WebPreview = Extract<ToolPreview, { kind: "web" }>;

const DIFF_ROW_PX = 17;
const DIFF_MAX_PX = 320;

// Terminal colours drawn with the theme's tokens, so output stays legible on code-bg in both themes.
const terminalColorClass: Record<TerminalColor, string> = {
  black: "text-faint",
  red: "text-berry",
  green: "text-ok-ink",
  yellow: "text-warn-ink",
  blue: "text-water",
  magenta: "text-bark",
  cyan: "text-water",
  white: "text-code-ink",
  brightBlack: "text-faint",
  brightRed: "text-berry",
  brightGreen: "text-ok-ink",
  brightYellow: "text-warn-ink",
  brightBlue: "text-water",
  brightMagenta: "text-bark",
  brightCyan: "text-water",
  brightWhite: "text-code-ink",
};

/** +added −removed, the counts an edit's headline carries. */
export function LineCounts(props: { added: number; removed: number }) {
  return (
    <View testID="chat-tool-line-counts" class="shrink-0 flex-row items-center gap-1">
      <Text class="text-2xs font-medium text-ok-ink tabular-nums">{`+${props.added}`}</Text>
      <Text class="text-2xs font-medium text-berry tabular-nums">{`−${props.removed}`}</Text>
    </View>
  );
}

/** This one edit as a unified diff, built by the server from the call's own strings. */
export function EditPatch(props: { preview: EditPreview; testID?: string }) {
  // DiffView scrolls itself and does not grow with its lines: it is given the rows the server counted, up to a cap.
  const height = () => Math.min(DIFF_MAX_PX, props.preview.rows * DIFF_ROW_PX + 8);
  return (
    <View testID={props.testID ?? "chat-tool-patch"} class="overflow-hidden rounded-md border border-line bg-page py-1">
      <DiffView
        patch={props.preview.patch}
        language={props.preview.path}
        layout="unified"
        indicators="classic"
        inline="none"
        lineNumbers={false}
        expandAll
        fontSize={12}
        lineHeight={DIFF_ROW_PX}
        style={{ height: height() }}
        classes={{ lineAdded: "bg-transparent", lineDeleted: "bg-transparent", separator: "bg-hover text-muted" }}
        styles={{ lineAdded: { backgroundColor: mix("leaf", 0.2) }, lineDeleted: { backgroundColor: mix("berry", 0.1) } }}
      />
    </View>
  );
}

function TerminalLines(props: { lines: readonly TerminalLine[] }) {
  return (
    <Each of={props.lines} key="index">
      {(line) => (
        <Text class="min-h-4 font-mono text-xs leading-4 text-code-ink select-text">
          <Each of={line().spans} key="index">
            {(span) => (
              <Text
                class={`${span().color !== undefined ? terminalColorClass[span().color ?? "white"] : span().dim ? "text-faint" : "text-code-ink"} ${span().bold ? "font-semibold" : ""}`}
              >
                {span().text}
              </Text>
            )}
          </Each>
        </Text>
      )}
    </Each>
  );
}

export function CopyTextButton(props: { text: string; label?: string | undefined; testID?: string | undefined }) {
  const { copied, copy: writeCopy, reset } = useCopy();
  let prev = untracked(() => props.text);
  effect(() => {
    const next = props.text;
    if (!Object.is(next, prev)) {
      prev = next;
      reset();
    }
  });
  const copy = () => writeCopy(props.text);
  return (
    <ShellIconButton
      compact
      testID={props.testID}
      icon={copied() ? "check" : "copy"}
      tone={copied() ? "ok-ink" : undefined}
      size={11}
      label={copied() ? t("web.shell.chat.copied") : (props.label ?? t("web.shell.chat.copy"))}
      onPress={copy}
    />
  );
}

/** Flattens structured ANSI terminal lines back into plain copyable text. */
export function terminalOutputText(lines: readonly TerminalLine[]): string {
  return lines.map((line) => line.spans.map((span) => span.text).join("")).join("\n");
}

/** A shell command as a terminal: the command line, then what it printed in its colours. */
export function TerminalBlock(props: { preview: CommandPreview; failed: boolean; running?: boolean | undefined }) {
  let scrollRef: ScrollRef | undefined;
  let pinnedToBottom = true;
  const plainOutput = computed(() => terminalOutputText(props.preview.output));
  const hasOutput = computed(() => props.preview.output.length > 0);
  effect(() => {
    const lineCount = props.preview.output.length;
    if (props.running === true && lineCount > 0 && pinnedToBottom) {
      queueMicrotask(() => scrollRef?.scrollTo({ y: 1_000_000, animated: false }));
    }
  });
  return (
    <View testID="chat-tool-terminal" class={`gap-1 rounded-md border px-2 py-1.5 ${props.failed ? "border-berry" : "border-line"} bg-code-bg`}>
      <If when={props.preview.command.length > 0}>
        <View class="flex-row items-start gap-1.5">
          <Text testID="chat-tool-terminal-command" class="min-w-0 flex-1 font-mono text-xs leading-4 text-code-ink select-text">
            <Text class="text-faint">{"$ "}</Text>
            {props.preview.command}
          </Text>
          <CopyTextButton testID="chat-tool-terminal-copy" text={props.preview.command} />
        </View>
      </If>
      <If when={props.preview.hiddenLines > 0}>
        <Text class="text-2xs text-faint tabular-nums">{t("web.shell.chat.toolHiddenLines", { n: props.preview.hiddenLines })}</Text>
      </If>
      <If when={hasOutput()}>
        <View class={`flex-row items-start gap-1.5 ${props.preview.command.length > 0 ? "border-t border-line/60 pt-1" : ""}`}>
          <Scroll
            ref={(el) => {
              scrollRef = el;
            }}
            testID="chat-tool-terminal-output"
            onScroll={(e) => {
              pinnedToBottom = e.contentSize.height - e.size.height - e.offset.y <= 24;
            }}
            class="max-h-60 min-w-0 flex-1"
            contentClass="gap-0"
          >
            <TerminalLines lines={props.preview.output} />
          </Scroll>
          <CopyTextButton testID="chat-tool-terminal-copy-output" text={plainOutput()} label={t("web.shell.chat.copyOutput")} />
        </View>
      </If>
    </View>
  );
}

/** The exit code a finished command reports, quiet when it is 0. */
export function ExitChip(props: { code: number }) {
  return (
    <View
      testID="chat-tool-exit"
      class="shrink-0 rounded-full border border-line px-1.5 py-px"
      style={props.code !== 0 ? { borderColor: mix("berry", 0.45), backgroundColor: mix("berry", 0.08) } : undefined}
    >
      <Text class={`text-2xs tabular-nums ${props.code !== 0 ? "text-berry" : "text-faint"}`}>{t("web.shell.chat.toolExit", { code: props.code })}</Text>
    </View>
  );
}

/** A fetched page or a search: the address or query, then the start of what came back. */
export function WebBody(props: { preview: WebPreview }) {
  return (
    <View testID="chat-tool-web" class="gap-1.5">
      <Text class="font-mono text-xs text-ink select-text">{props.preview.url ?? props.preview.query ?? ""}</Text>
      <If when={props.preview.excerpt}>
        {(text) => (
          <View class="gap-1">
            <Text class="text-2xs font-semibold text-muted">{t("web.shell.chat.webExcerpt")}</Text>
            <Scroll class="max-h-40 rounded-md border border-line bg-side px-2.5 py-2">
              <Text class="text-xs leading-relaxed text-ink select-text">{text()}</Text>
            </Scroll>
          </View>
        )}
      </If>
    </View>
  );
}

export function FieldRows(props: { fields: readonly ToolField[] }) {
  return (
    <View testID="chat-permission-fields" class="gap-0.5">
      <Each of={props.fields} key={(f) => f.key}>
        {(field) => (
          <View class="flex-row items-start gap-2">
            <Text class="w-20 shrink-0 truncate text-2xs leading-4 text-muted">{field().key}</Text>
            <Text class="min-w-0 flex-1 text-xs leading-4 text-ink select-text">{field().value}</Text>
          </View>
        )}
      </Each>
    </View>
  );
}

/** What a permission request asks to do, as the server reads its input: a command line, the patch, a path or fields. */
export function PermissionPreview(props: { preview: ToolPreview }) {
  return (
    <>
      <If when={variant(props.preview, "kind", "command")}>
        {(cmd) => (
          <View testID="chat-permission-command" class="gap-1 rounded-md border border-line bg-code-bg px-2.5 py-1.5">
            <Text class="font-mono text-xs text-code-ink select-text">
              <Text class="text-faint">{"$ "}</Text>
              {cmd().command}
            </Text>
            <If when={cmd().description}>{(d) => <Text class="text-2xs text-muted">{d()}</Text>}</If>
          </View>
        )}
      </If>
      <If when={variant(props.preview, "kind", "edit")}>
        {(edit) => (
          <View class="gap-1">
            <View class="flex-row items-center gap-2">
              <Text class="min-w-0 flex-1 truncate font-mono text-xs text-muted">{edit().path}</Text>
              <LineCounts added={edit().added} removed={edit().removed} />
            </View>
            <EditPatch preview={edit()} testID="chat-permission-patch" />
          </View>
        )}
      </If>
      <If when={variant(props.preview, "kind", "read")}>
        {(read) => (
          <Text testID="chat-permission-path" class="font-mono text-xs text-ink select-text">
            {read().line !== undefined ? `${read().path}:${read().line}` : read().path}
          </Text>
        )}
      </If>
      <If when={variant(props.preview, "kind", "fields")}>{(f) => <FieldRows fields={f().fields} />}</If>
      <If when={variant(props.preview, "kind", "mcp")}>{(m) => <FieldRows fields={m().fields} />}</If>
      <If when={variant(props.preview, "kind", "subagent")}>
        {(sub) => (
          <View testID="chat-permission-subagent" class="gap-1.5 rounded-md border border-line bg-side px-2.5 py-2">
            <View class="flex-row flex-wrap items-center gap-1.5">
              <View class="rounded-sm bg-hover px-1.5 py-px">
                <Text class="text-2xs font-medium text-ink">{sub().agent ?? t("web.shell.chat.subagentRole")}</Text>
              </View>
              <If when={sub().description}>{(desc) => <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{desc()}</Text>}</If>
            </View>
            <If when={sub().prompt}>
              <Scroll class="max-h-32">
                <Text class="text-xs leading-relaxed text-muted select-text">{sub().prompt}</Text>
              </Scroll>
            </If>
          </View>
        )}
      </If>
    </>
  );
}
