import { Scroll, Text, View, type JSX } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { Agent, BaseCellValue, BaseColumn, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";
import { noteId as toNoteId, issueId as toIssueId } from "@vibevalley/protocol/schema";

import { Button } from "../../../design/Button";
import { AgentFace } from "../../../design/domain/Face";
import { SearchField } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Popover } from "../../../design/Popover";
import { Dot } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { baseCellAsText, optionToneLook } from "./baseModel";

/** The horizontal inset every grid cell's content sits at; the column header shares it so header text and cell text start on one edge. */

/** A single-select value in the grid: a tone dot beside plain text, so a column of them doesn't read as a wall of pills. */
/** The horizontal inset every grid cell's content sits at; the column header shares it so header text and cell text start on one edge. */
export const BASE_CELL_INSET = "px-1.5";

export type BaseCellNavDirection = "up" | "down" | "left" | "right" | "next" | "prev";

export interface BaseCellContext {
  readonly rowId: string;
  readonly col: BaseColumn;
  readonly cell: BaseCellValue | undefined;
  readonly baseNoteId?: NoteId | undefined;
  readonly notesById: ReadonlyMap<string, Note>;
  readonly issuesById: ReadonlyMap<string, Issue>;
  readonly agentsById: ReadonlyMap<string, Agent>;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly agents: readonly Agent[];
  readonly busy: boolean;
  readonly dense?: boolean | undefined;
  readonly focused?: boolean | undefined;
  readonly errorMessage?: string | undefined;
  /** Writes `next` into the cell, or clears it when undefined. */
  readonly onCommitCell: (colId: string, next: BaseCellValue | undefined) => void;
  readonly onRunAgentRow: (colId: string, rowId: string) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onOpenMedia?: ((rowId: string, colId: string) => void) | undefined;
  readonly onFocusCell?: (() => void) | undefined;
  readonly onNavigateCell?: ((dir: BaseCellNavDirection) => void) | undefined;
  /** Reports when this cell's picker or editor is open so grid arrow keys stay with the picker. */
  readonly onEditingChange?: ((editing: boolean) => void) | undefined;
  /** Opens the editor once without a press, e.g. on the title cell of a row just added. */
  readonly editRequested?: boolean | undefined;
  readonly onEditRequestHandled?: (() => void) | undefined;
}

export function SelectDot(props: { readonly label: string; readonly color?: string | undefined }) {
  return (
    <View class="max-w-full min-w-0 flex-row items-center gap-1.5">
      <Dot tone={optionToneLook(props.color).dot} size={6} ring={false} />
      <Text class="min-w-0 truncate text-xs text-ink">{props.label}</Text>
    </View>
  );
}

function agentStatusTone(status: string): { readonly bg: string; readonly text: string } {
  switch (status) {
    case "done":
    case "completed":
    case "spawned":
      return { bg: "bg-ok-soft", text: "text-ok-ink" };
    case "failed":
    case "error":
      return { bg: "bg-bad-soft", text: "text-berry" };
    case "running":
    case "queued":
    case "working":
      return { bg: "bg-warn-soft", text: "text-warn-ink" };
    default:
      return { bg: "bg-hover", text: "text-muted" };
  }
}

function agentStatusLabel(status: string): string {
  switch (status) {
    case "idle":
      return t("web.note.base.agentStatus.idle");
    case "queued":
      return t("web.note.base.agentStatus.queued");
    case "running":
      return t("web.note.base.agentStatus.running");
    case "working":
      return t("web.note.base.agentStatus.working");
    case "done":
      return t("web.note.base.agentStatus.done");
    case "completed":
      return t("web.note.base.agentStatus.completed");
    case "spawned":
      return t("web.note.base.agentStatus.spawned");
    case "failed":
      return t("web.note.base.agentStatus.failed");
    case "error":
      return t("web.note.base.agentStatus.error");
    default:
      return status;
  }
}

export function MediaPathPopover(props: {
  readonly open: boolean;
  readonly align: "start" | "end";
  readonly draft: string;
  readonly trigger: JSX.Element;
  readonly onOpenChange: (open: boolean) => void;
  readonly onDraftChange: (next: string) => void;
  readonly onSave: () => void;
}) {
  return (
    <Popover
      open={props.open}
      onOpenChange={(e) => props.onOpenChange(e.open)}
      placement="bottom"
      align={props.align}
      offset={4}
      popupClass="w-64 gap-2 rounded-lg border border-line bg-elevated p-2.5 shadow-float"
      trigger={props.trigger}
    >
      <View class="gap-2">
        <Input
          autoFocus
          value={props.draft}
          placeholder="asset/cover.png"
          onChange={(e) => props.onDraftChange(e.value)}
          onSubmit={props.onSave}
          class="h-7 w-full rounded-sm border border-line bg-page px-2 font-mono text-xs text-ink"
        />
        <Button size="compact" tone="primary" onPress={props.onSave}>
          {t("web.base.form.save")}
        </Button>
      </View>
    </Popover>
  );
}

function RefPickerPopover<Opt extends { readonly value: string; readonly label: string }>(props: {
  readonly open: boolean;
  readonly label: string;
  readonly query: string;
  readonly selectedValue: string;
  readonly options: readonly Opt[];
  readonly popupMinWidthClass?: string | undefined;
  readonly trigger: JSX.Element;
  readonly renderItem?: ((opt: () => Opt) => JSX.Element) | undefined;
  readonly onOpenChange: (open: boolean) => void;
  readonly onQueryChange: (next: string) => void;
  readonly onSelect: (value: string) => void;
  readonly onClear: () => void;
}) {
  return (
    <Popover
      open={props.open}
      onOpenChange={(e) => props.onOpenChange(e.open)}
      placement="bottom"
      align="start"
      offset={4}
      popupClass={`${props.popupMinWidthClass ?? "min-w-60"} max-h-72 gap-1 rounded-lg border border-line bg-elevated p-1.5 shadow-float`}
      trigger={props.trigger}
    >
      <View class="gap-1">
        <SearchField value={props.query} onInput={props.onQueryChange} placeholder={t("web.note.base.toolbarSearch")} label={props.label} class="w-full" />
        <Scroll class="max-h-52" contentClass="gap-0.5">
          <View role="button" onPress={props.onClear} class="h-7 flex-row items-center rounded-md px-2 hover:bg-hover">
            <Text class="text-xs text-faint">{t("web.note.base.clearValue")}</Text>
          </View>
          <Each of={props.options} key={(opt) => opt.value}>
            {(opt) => (
              <View
                role="button"
                onPress={() => props.onSelect(opt().value)}
                class="h-7 flex-row items-center justify-between gap-2 rounded-md px-2 hover:bg-hover"
              >
                <If when={props.renderItem !== undefined} else={<Text class="min-w-0 flex-1 truncate text-xs text-ink">{opt().label}</Text>}>
                  <View class="min-w-0 flex-1 flex-row items-center">{props.renderItem?.(opt)}</View>
                </If>
                <If when={props.selectedValue !== "" && props.selectedValue === opt().value}>
                  <Icon name="check" size={12} tone="accent" />
                </If>
              </View>
            )}
          </Each>
        </Scroll>
      </View>
    </Popover>
  );
}

type AgentRunCell = Extract<BaseCellValue, { readonly _tag: "agentRun" }>;

/** An agent column's last run: its state, its summary and the issue it opened. */
function AgentRunResult(props: {
  readonly run: AgentRunCell;
  readonly rowId: string;
  readonly colId: string;
  readonly issuesById: ReadonlyMap<string, Issue>;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  const st = () => agentStatusTone(props.run.status);
  return (
    <>
      <View class={`h-5 items-center justify-center rounded-sm px-1.5 ${st().bg}`}>
        <Text class={`text-2xs font-medium ${st().text}`}>{agentStatusLabel(props.run.status)}</Text>
      </View>
      <If when={props.run.summary}>{(sum) => <Text class="max-w-36 truncate text-2xs text-muted">{sum()}</Text>}</If>
      <If when={props.run.spawnedIssueId}>
        {(issId) => {
          const linked = () => props.issuesById.get(issId());
          return (
            <View
              role="button"
              testID={`base-agent-spawned-issue-${props.rowId}-${props.colId}`}
              onPress={() => props.onOpenIssue(issId())}
              class="h-5 flex-row items-center gap-1 rounded-sm px-1 hover:bg-hover"
            >
              <Icon name="issues" size={10} tone="accent" />
              <Text class="tabular-nums text-2xs font-medium text-ink">{linked() ? `#${linked()?.number}` : issId()}</Text>
            </View>
          );
        }}
      </If>
    </>
  );
}

export function BaseRefActionCells(props: {
  readonly ctx: BaseCellContext;
  readonly popoverOpen: boolean;
  readonly query: string;
  readonly emptyMark: string;
  readonly issueOptions: readonly { readonly value: string; readonly label: string }[];
  readonly noteOptions: readonly { readonly value: string; readonly label: string }[];
  readonly agentOptions: readonly { readonly value: string; readonly label: string; readonly agent: Agent }[];
  readonly onOpenChange: (open: boolean) => void;
  readonly onQueryChange: (next: string) => void;
  readonly onCommitAndClose: (next: BaseCellValue | undefined) => void;
}) {
  const { ctx } = props;
  const openQueryPopover = props.onOpenChange;
  const commitAndClose = props.onCommitAndClose;
  const popoverOpen = () => props.popoverOpen;
  const query = { get: () => props.query, set: (v: string) => props.onQueryChange(v) };
  const emptyMark = () => props.emptyMark;
  const issueOptions = () => props.issueOptions;
  const noteOptions = () => props.noteOptions;
  const agentOptions = () => props.agentOptions;
  return (
    <>
      <If when={ctx.col.kind === "issueRef"}>
        <RefPickerPopover
          open={popoverOpen()}
          label={ctx.col.name}
          query={query.get()}
          selectedValue={ctx.cell?._tag === "issueRef" ? String(ctx.cell.issueId) : ""}
          options={issueOptions()}
          onOpenChange={openQueryPopover}
          onQueryChange={(v) => query.set(v)}
          onSelect={(val) => commitAndClose({ _tag: "issueRef", issueId: toIssueId(val) })}
          onClear={() => commitAndClose({ _tag: "issueRef", issueId: toIssueId("") })}
          trigger={
            <View
              testID={`base-cell-issue-pick-${ctx.rowId}-${ctx.col.id}`}
              class={`h-7 w-full min-w-0 flex-row items-center rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
            >
              <If
                when={ctx.cell?._tag === "issueRef" && ctx.cell.issueId !== "" ? ctx.cell.issueId : undefined}
                else={<Text class="truncate text-xs text-faint">{emptyMark()}</Text>}
              >
                {(issId) => {
                  const iss = () => ctx.issuesById.get(issId());
                  return (
                    <If
                      when={ctx.dense === true}
                      else={
                        <View
                          role="button"
                          testID={`base-cell-issue-link-${ctx.rowId}-${ctx.col.id}`}
                          onPress={() => ctx.onOpenIssue(issId())}
                          class="h-5 max-w-full min-w-0 flex-row items-center gap-1 rounded-sm bg-side px-1.5 hover:bg-selected"
                        >
                          <Icon name="issues" size={11} tone="accent" />
                          <Text class="min-w-0 flex-1 truncate tabular-nums text-2xs font-medium text-ink">
                            {iss() ? `#${iss()?.number} ${iss()?.title}` : issId()}
                          </Text>
                        </View>
                      }
                    >
                      <View
                        role="button"
                        testID={`base-cell-issue-link-${ctx.rowId}-${ctx.col.id}`}
                        onPress={() => ctx.onOpenIssue(issId())}
                        class="max-w-full min-w-0 flex-row items-center gap-1 rounded-xs hover:bg-selected"
                      >
                        <If when={iss()} else={<Text class="min-w-0 truncate text-xs text-ink">{issId()}</Text>}>
                          {(found) => (
                            <>
                              <Text class="shrink-0 text-xs text-muted tabular-nums">{`#${found().number}`}</Text>
                              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{found().title}</Text>
                            </>
                          )}
                        </If>
                      </View>
                    </If>
                  );
                }}
              </If>
            </View>
          }
        />
      </If>

      <If when={ctx.col.kind === "noteRef"}>
        <RefPickerPopover
          open={popoverOpen()}
          label={ctx.col.name}
          query={query.get()}
          selectedValue={ctx.cell?._tag === "noteRef" ? String(ctx.cell.noteId) : ""}
          options={noteOptions()}
          onOpenChange={openQueryPopover}
          onQueryChange={(v) => query.set(v)}
          onSelect={(val) => commitAndClose({ _tag: "noteRef", noteId: toNoteId(val) })}
          onClear={() => commitAndClose({ _tag: "noteRef", noteId: toNoteId("") })}
          trigger={
            <View
              testID={`base-cell-note-pick-${ctx.rowId}-${ctx.col.id}`}
              class={`h-7 w-full min-w-0 flex-row items-center rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
            >
              <If
                when={ctx.cell?._tag === "noteRef" && ctx.cell.noteId !== "" ? ctx.cell.noteId : undefined}
                else={<Text class="truncate text-xs text-faint">{emptyMark()}</Text>}
              >
                {(nid) => (
                  <View
                    role="button"
                    testID={`base-cell-note-link-${ctx.rowId}-${ctx.col.id}`}
                    onPress={() => ctx.onOpenNote(nid())}
                    class={
                      ctx.dense === true
                        ? "max-w-full min-w-0 flex-row items-center rounded-xs hover:bg-selected"
                        : "h-5 max-w-full min-w-0 flex-row items-center gap-1 rounded-sm bg-side px-1.5 hover:bg-selected"
                    }
                  >
                    <If when={ctx.dense !== true}>
                      <Icon name="notes" size={11} tone="accent" />
                    </If>
                    <Text class={`min-w-0 flex-1 truncate text-ink ${ctx.dense === true ? "text-xs" : "text-2xs font-medium"}`}>
                      {ctx.notesById.get(nid())?.title ?? nid()}
                    </Text>
                  </View>
                )}
              </If>
            </View>
          }
        />
      </If>

      <If when={ctx.col.kind === "agentRef"}>
        <RefPickerPopover
          open={popoverOpen()}
          label={ctx.col.name}
          query={query.get()}
          selectedValue={ctx.cell?._tag === "agentRef" ? ctx.cell.agentId : ""}
          options={agentOptions()}
          popupMinWidthClass="min-w-56"
          renderItem={(opt) => (
            <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
              <AgentFace agentId={opt().agent.id} name={opt().agent.name} look={opt().agent.look} size={16} />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{opt().label}</Text>
            </View>
          )}
          onOpenChange={openQueryPopover}
          onQueryChange={(v) => query.set(v)}
          onSelect={(val) => commitAndClose({ _tag: "agentRef", agentId: val })}
          onClear={() => commitAndClose({ _tag: "agentRef", agentId: "" })}
          trigger={
            <View
              role="button"
              testID={`base-cell-agent-${ctx.rowId}-${ctx.col.id}`}
              class={`h-7 w-full min-w-0 flex-row items-center gap-1.5 rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
            >
              <If
                when={ctx.cell?._tag === "agentRef" && ctx.cell.agentId !== "" ? ctx.agentsById.get(ctx.cell.agentId) : undefined}
                else={<Text class="truncate text-xs text-faint">{ctx.cell?._tag === "agentRef" && ctx.cell.agentId ? ctx.cell.agentId : emptyMark()}</Text>}
              >
                {(a) => (
                  <>
                    <AgentFace agentId={a().id} name={a().name} look={a().look} size={16} />
                    <Text class="min-w-0 flex-1 truncate text-xs text-ink">{a().name}</Text>
                  </>
                )}
              </If>
            </View>
          }
        />
      </If>

      <If when={ctx.col.kind === "formula"}>
        <View
          testID={`base-cell-formula-${ctx.rowId}-${ctx.col.id}`}
          tooltip={<If when={ctx.col.formula}>{(expr) => <Bubble text={`fx: ${expr()}`} />}</If>}
          class={ctx.dense === true ? `h-7 flex-row items-center ${BASE_CELL_INSET}` : "h-7 flex-row items-center gap-1.5 rounded-sm bg-side/60 px-2"}
        >
          <If when={ctx.dense !== true}>
            <Text class="font-mono text-2xs font-semibold text-accent">fx</Text>
          </If>
          <Text class="min-w-0 flex-1 truncate text-xs text-ink tabular-nums">{baseCellAsText(ctx.cell) || emptyMark()}</Text>
        </View>
      </If>

      <If when={ctx.col.kind === "agentAction"}>
        <If
          when={ctx.dense === true}
          else={
            // A field row: the run is a small icon on the value's first line, its state and result on the line under it.
            <View testID={`base-cell-agent-action-${ctx.rowId}-${ctx.col.id}`} class="min-w-0 gap-0.5">
              <View class="h-7 flex-row items-center">
                <IconButton
                  icon="play"
                  size={12}
                  label={t("web.note.base.runAgentColumn")}
                  testid={`base-run-row-${ctx.rowId}-${ctx.col.id}`}
                  disabled={ctx.busy}
                  onClick={() => ctx.onRunAgentRow(ctx.col.id, ctx.rowId)}
                />
              </View>
              <If when={ctx.cell?._tag === "agentRun" ? ctx.cell : undefined}>
                {(run) => (
                  <View class={`min-w-0 flex-row flex-wrap items-center gap-1.5 ${BASE_CELL_INSET}`}>
                    <AgentRunResult run={run()} rowId={ctx.rowId} colId={ctx.col.id} issuesById={ctx.issuesById} onOpenIssue={ctx.onOpenIssue} />
                  </View>
                )}
              </If>
            </View>
          }
        >
          <View testID={`base-cell-agent-action-${ctx.rowId}-${ctx.col.id}`} class="w-full min-w-0 flex-row items-center gap-1 overflow-hidden px-1">
            <Button
              size="compact"
              tone="plain"
              icon="play"
              testID={`base-run-row-${ctx.rowId}-${ctx.col.id}`}
              disabled={ctx.busy}
              onPress={() => ctx.onRunAgentRow(ctx.col.id, ctx.rowId)}
            >
              {t("web.note.base.runAgentColumn")}
            </Button>
            <If when={ctx.cell?._tag === "agentRun" ? ctx.cell : undefined}>
              {(run) => <AgentRunResult run={run()} rowId={ctx.rowId} colId={ctx.col.id} issuesById={ctx.issuesById} onOpenIssue={ctx.onOpenIssue} />}
            </If>
          </View>
        </If>
      </If>
    </>
  );
}
