import { computed, keymap, Scroll, signal, Text, untracked, View, type InputRef, type JSX, type ViewRef } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { BaseCellValue } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { CellTrigger } from "../../../design/CellTrigger";
import { Checkbox } from "../../../design/Checkbox";
import { DatePicker } from "../../../design/DatePicker";
import { SearchField } from "../../../design/Field";
import { useDesignHost, useDesignProbe } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { EditSession } from "../../../design/Layer";
import { Pressable } from "../../../design/layout";
import { Popover } from "../../../design/Popover";
import { Bubble } from "../../../design/Tip";
import { createEffect } from "../../../infra/solid";
import { BASE_CELL_INSET, BaseRefActionCells, MediaPathPopover, SelectDot, type BaseCellContext, type BaseCellNavDirection } from "./BaseCellPopovers";
import { BaseMediaThumb, SelectPill, urlDomainOf } from "./baseCellPrimitives";
import {
  baseCellAsBool,
  baseCellAsNumber,
  baseCellItems,
  baseCellAsText,
  findSelectOption,
  formatBaseNumber,
  formatCompactDateCell,
  parseDateRangeCell,
  ratingRangeOf,
} from "./baseModel";
import { CompareThumbs } from "./CompareShots";
export { BASE_CELL_INSET, type BaseCellContext, type BaseCellNavDirection };

/** Zero-overflow Base cell control with silent triggers, root Popover pickers, inline error rings, and grid keyboard navigation. */
export function BaseCellControl(props: BaseCellContext) {
  const designHost = useDesignHost();
  const editing = signal(false);
  const popoverOpen = signal(false);
  createEffect(
    () => editing() || popoverOpen(),
    (busy) => props.onEditingChange?.(busy),
  );
  const query = signal("");
  const draft = signal("");
  const draftTotal = signal("100");

  // Reset transient editor/popover state when a recycled `<List>` row binds to another cell.
  createEffect(
    () => `${props.rowId}:${props.col.id}`,
    () => {
      editing.set(false);
      popoverOpen.set(false);
      query.set("");
      draft.set("");
      draftTotal.set("100");
    },
    { defer: true },
  );

  const textVal = computed(() => baseCellAsText(props.cell));
  // A grid leaves an empty cell blank; the drawer and gallery keep a dash so the field still reads as present.
  const emptyMark = () => (props.dense === true ? "" : "—");
  const numVal = computed(() => (props.cell?._tag === "number" ? formatBaseNumber(props.cell.value) : textVal()));
  const boolVal = computed(() => baseCellAsBool(props.cell));
  const cellItems = computed(() => baseCellItems(props.cell));
  const parsedDate = computed(() => parseDateRangeCell(textVal()));
  const compactDateLabel = computed(() => formatCompactDateCell(textVal()));

  const progressInfo = computed(() => {
    const cell = props.cell;
    if (cell?._tag === "progress") {
      const pct = cell.total !== undefined && cell.total > 0 ? Math.round((cell.current / cell.total) * 100) : Math.round(cell.current);
      return { current: cell.current, total: cell.total ?? 100, percent: Math.max(0, Math.min(100, Math.round(pct))) };
    }
    const rawNum = Math.round(baseCellAsNumber(cell));
    return { current: rawNum, total: 100, percent: Math.max(0, Math.min(100, rawNum)) };
  });

  const issueOptions = computed(() => {
    const q = query().trim().toLowerCase();
    return props.issues
      .filter((iss) => !q || `#${iss.number} ${iss.title}`.toLowerCase().includes(q))
      .map((iss) => ({ value: String(iss.id), label: `#${iss.number} ${iss.title}`, number: iss.number }));
  });
  const noteOptions = computed(() => {
    const q = query().trim().toLowerCase();
    return props.notes.filter((n) => !q || n.title.toLowerCase().includes(q)).map((n) => ({ value: String(n.id), label: n.title }));
  });
  const agentOptions = computed(() => {
    const q = query().trim().toLowerCase();
    return props.agents
      .filter((a) => !q || a.name.toLowerCase().includes(q) || a.id.toLowerCase().includes(q))
      .map((a) => ({ value: a.id, label: a.name, agent: a }));
  });

  const selectOptions = computed(() => {
    const q = query().trim().toLowerCase();
    const list = props.col.options ?? [];
    return q ? list.filter((opt) => (opt.label ?? opt.value).toLowerCase().includes(q) || opt.value.toLowerCase().includes(q)) : list;
  });

  // A grid press only selects: the grid has a focus to move, drawer and gallery cells don't.
  const selectFirst = (): boolean => {
    if (props.onFocusCell === undefined || props.focused === true) return false;
    props.onFocusCell();
    return true;
  };

  const pressTextCell = () => {
    if (!selectFirst()) startTextEdit();
  };

  const startTextEdit = () => {
    if (props.busy) return;
    props.onFocusCell?.();
    draft.set(props.col.kind === "number" ? String(baseCellAsNumber(props.cell)) : textVal());
    editing.set(true);
  };

  const commitTextEdit = () => {
    if (!untracked(editing)) return;
    const raw = untracked(draft);
    editing.set(false);
    if (props.col.kind === "number") {
      const parsed = Number(raw.trim());
      props.onCommitCell(props.col.id, { _tag: "number", value: Number.isFinite(parsed) ? parsed : 0 });
      return;
    }
    props.onCommitCell(props.col.id, { _tag: "text", value: raw });
  };

  const activateFocusedCell = () => {
    props.onFocusCell?.();
    switch (props.col.kind) {
      case "text":
      case "number":
        startTextEdit();
        return;
      case "checkbox":
        props.onCommitCell(props.col.id, { _tag: "bool", value: !untracked(boolVal) });
        return;
      case "select":
      case "multiSelect":
      case "issueRef":
      case "noteRef":
      case "agentRef":
      case "url":
      case "media":
        query.set("");
        draft.set(textVal());
        popoverOpen.set(true);
        return;
      case "progress": {
        const cur = untracked(progressInfo);
        draft.set(String(cur.current));
        draftTotal.set(String(cur.total));
        popoverOpen.set(true);
        return;
      }
      case "date":
        editing.set(true);
        return;
      case "rating": {
        const cur = Math.round(baseCellAsNumber(props.cell));
        const { min, max } = ratingRangeOf(props.col);
        props.onCommitCell(props.col.id, { _tag: "number", value: cur >= max ? Math.max(1, min) : cur + 1 });
        return;
      }
      case "agentAction":
        props.onRunAgentRow(props.col.id, props.rowId);
        return;
      case "formula":
      case "compare":
        return;
    }
  };

  createEffect(
    () => props.editRequested === true,
    (requested) => {
      if (!requested) return;
      props.onEditRequestHandled?.();
      activateFocusedCell();
    },
  );

  createEffect(
    () => props.focused === true && !editing() && !popoverOpen(),
    (active) => {
      if (!active) return;
      const offs = [
        keymap.bind("return", () => activateFocusedCell(), { when: "always" }),
        keymap.bind("space", () => activateFocusedCell(), { when: "always" }),
        keymap.bind(
          "backspace",
          () => {
            if (props.col.kind !== "formula" && props.col.kind !== "agentAction") {
              props.onCommitCell(props.col.id, undefined);
            }
          },
          { when: "always" },
        ),
      ];
      return () => {
        for (const off of offs) off();
      };
    },
  );

  const shellClass = computed(() => {
    const base = "group/cell w-full min-w-0 flex-1 overflow-hidden rounded-sm";
    if ((props.errorMessage ?? "") !== "") return `${base} border border-bad bg-bad-soft/20`;
    // Selected and editing share one quiet frame, so starting to type moves nothing and darkens nothing.
    if (props.focused === true || editing()) return `${base} outline-1 -outline-offset-1 outline-focus`;
    return base;
  });

  const cancelTextEdit = () => editing.set(false);
  const isTextLike = () => props.col.kind === "text" || props.col.kind === "number";
  // The caret lands after the text, as in a spreadsheet cell, instead of the whole value selected in the accent color.
  const caretAtEnd = (input: InputRef) => input.setSelection(untracked(draft).length);

  const canCreateOption = () => props.col.constraints?.allowCreateOption === true;
  const openPopoverWith =
    (onOpen: () => void, focus = true) =>
    (open: boolean) => {
      if (open && selectFirst()) return;
      popoverOpen.set(open);
      if (open) {
        if (focus) props.onFocusCell?.();
        onOpen();
      }
    };
  const openQueryPopover = openPopoverWith(() => query.set(""));
  const commitAndClose = (value: BaseCellValue | undefined) => {
    props.onCommitCell(props.col.id, value);
    popoverOpen.set(false);
  };

  let cellShellRef: ViewRef | undefined;
  let textInput: InputRef | undefined;
  if (designHost.isProbeEnabled()) {
    const shellTestId = untracked(() => `base-cell-shell-${props.rowId}-${props.col.id}`);
    designHost.useProbe({
      testId: shellTestId,
      role: "group",
      clipsChildren: true,
      getRef: () => cellShellRef,
    });
  }

  return (
    <View
      ref={(el) => {
        cellShellRef = el;
      }}
      testID={`base-cell-shell-${props.rowId}-${props.col.id}`}
      tooltip={<If when={props.errorMessage}>{(msg) => <Bubble text={msg()} />}</If>}
      class={shellClass()}
    >
      <EditSession active={editing() && isTextLike()} name="base-cell-edit" inside={() => cellShellRef} onCommit={commitTextEdit} onCancel={cancelTextEdit} />
      <If when={isTextLike()}>
        <If
          when={editing()}
          else={
            <Pressable
              testID={`base-cell-${props.rowId}-${props.col.id}`}
              text={textVal}
              onPress={pressTextCell}
              class={`h-7 justify-center rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
            >
              <Text
                class={
                  props.col.kind === "number"
                    ? `truncate text-xs tabular-nums ${props.dense === true ? "text-right" : ""} ${props.cell ? "text-ink" : "text-faint"}`
                    : `truncate text-xs ${props.col.isPrimary === true ? "font-medium" : ""} ${textVal() ? "text-ink" : "text-faint"}`
                }
              >
                {props.col.kind === "number" ? (props.cell ? numVal() : emptyMark()) : textVal() || emptyMark()}
              </Text>
            </Pressable>
          }
        >
          {() => {
            useDesignProbe(
              () => `base-cell-input-${props.rowId}-${props.col.id}`,
              () => ({ role: "textbox", text: draft, getRef: () => textInput }),
            );
            return (
              <Input
                autoFocus
                ref={(el) => {
                  textInput = el;
                }}
                testID={`base-cell-input-${props.rowId}-${props.col.id}`}
                value={draft()}
                submitBehavior="submit"
                onChange={(e) => draft.set(e.value)}
                onSubmit={commitTextEdit}
                onFocus={() => {
                  if (textInput !== undefined) caretAtEnd(textInput);
                }}
                class={
                  props.col.kind === "number"
                    ? `h-7 w-full bg-transparent ${BASE_CELL_INSET} tabular-nums text-xs text-ink ${props.dense === true ? "text-right" : ""}`
                    : `h-7 w-full bg-transparent ${BASE_CELL_INSET} text-xs ${props.col.isPrimary === true ? "font-medium" : ""} text-ink`
                }
              />
            );
          }}
        </If>
      </If>

      <If when={props.col.kind === "select" || props.col.kind === "multiSelect"}>
        {() => {
          const isMulti = () => props.col.kind === "multiSelect";
          const hasValue = () => (isMulti() ? cellItems().length > 0 : textVal() !== "");
          const singleOpt = () => findSelectOption(props.col, textVal());
          const pickOption = (value: string) => {
            if (isMulti()) {
              const cur = untracked(cellItems);
              const next = cur.includes(value) ? cur.filter((x) => x !== value) : [...cur, value];
              props.onCommitCell(props.col.id, { _tag: "strings", items: next });
            } else {
              props.onCommitCell(props.col.id, { _tag: "text", value });
              popoverOpen.set(false);
            }
          };
          return (
            <CellTrigger
              selectFirst={selectFirst}
              open={popoverOpen()}
              onOpenChange={(e) => {
                popoverOpen.set(e.open);
                if (e.open) {
                  props.onFocusCell?.();
                  query.set("");
                }
              }}
              triggerTestId={`base-cell-${isMulti() ? "multi" : "select"}-${props.rowId}-${props.col.id}`}
              containerId={`base-cell-shell-${props.rowId}-${props.col.id}`}
              accessibilityLabel={props.col.name}
              triggerClass={`h-7 w-full min-w-0 flex-row items-center${isMulti() ? " gap-1" : ""} overflow-hidden rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
              popupClass={`${isMulti() ? "min-w-56" : "min-w-52"} max-h-72 gap-1 rounded-lg border border-line bg-elevated p-1.5 shadow-float`}
              trigger={
                <If when={hasValue()} else={<Text class="truncate text-xs text-faint">{emptyMark()}</Text>}>
                  <If
                    when={isMulti()}
                    else={
                      <If when={props.dense === true} else={<SelectPill label={singleOpt()?.label ?? textVal()} color={singleOpt()?.color} />}>
                        <SelectDot label={singleOpt()?.label ?? textVal()} color={singleOpt()?.color} />
                      </If>
                    }
                  >
                    <Each of={cellItems().slice(0, 2)} key={(val) => val}>
                      {(val) => {
                        const opt = () => findSelectOption(props.col, val());
                        return <SelectPill label={opt()?.label ?? val()} color={opt()?.color} />;
                      }}
                    </Each>
                    <If when={cellItems().length > 2}>
                      <View class="h-5 shrink-0 items-center justify-center rounded-sm bg-hover px-1">
                        <Text class="text-2xs text-muted tabular-nums">{`+${cellItems().length - 2}`}</Text>
                      </View>
                    </If>
                  </If>
                </If>
              }
            >
              <View class="gap-1">
                <SearchField
                  value={query()}
                  onInput={(v) => query.set(v)}
                  placeholder={t("web.note.base.toolbarSearch")}
                  label={props.col.name}
                  class="w-full"
                />
                <Scroll class="max-h-52" contentClass="gap-0.5">
                  <Each of={selectOptions()} key={(opt) => opt.value}>
                    {(opt) => {
                      const selected = () => (isMulti() ? cellItems().includes(opt().value) : textVal() === opt().value);
                      return (
                        <Pressable
                          role="option"
                          testID={isMulti() ? undefined : `base-cell-select-opt-${props.rowId}-${props.col.id}-${opt().value}`}
                          text={() => opt().label ?? opt().value}
                          onPress={() => pickOption(opt().value)}
                          class="h-7 flex-row items-center justify-between gap-2 rounded-md px-2 hover:bg-hover"
                        >
                          <SelectPill label={opt().label ?? opt().value} color={opt().color} />
                          <If when={selected()}>
                            <Icon name="check" size={12} tone="accent" />
                          </If>
                        </Pressable>
                      );
                    }}
                  </Each>
                  <If when={canCreateOption() && query().trim() !== "" && !selectOptions().some((o) => o.value === query().trim())}>
                    <View
                      role="button"
                      onPress={() => {
                        const nextVal = query().trim();
                        if (isMulti()) {
                          const cur = untracked(cellItems);
                          if (!cur.includes(nextVal)) props.onCommitCell(props.col.id, { _tag: "strings", items: [...cur, nextVal] });
                          query.set("");
                        } else {
                          props.onCommitCell(props.col.id, { _tag: "text", value: nextVal });
                          popoverOpen.set(false);
                        }
                      }}
                      class="h-7 flex-row items-center gap-1.5 rounded-md px-2 hover:bg-hover"
                    >
                      <Icon name="add" size={12} tone="accent" />
                      <Text class="truncate text-xs text-accent">{t("web.note.base.createOption", { value: query().trim() })}</Text>
                    </View>
                  </If>
                </Scroll>
                <If when={hasValue()}>
                  <View class="my-0.5 h-px bg-line" />
                  <Pressable
                    testID={`base-cell-${isMulti() ? "multi" : "select"}-clear-${props.rowId}-${props.col.id}`}
                    onPress={() => {
                      props.onCommitCell(props.col.id, isMulti() ? { _tag: "strings", items: [] } : { _tag: "text", value: "" });
                      popoverOpen.set(false);
                    }}
                    class="h-7 flex-row items-center gap-1.5 rounded-md px-2 hover:bg-hover"
                  >
                    <Icon name="close" size={12} tone="faint" />
                    <Text class="text-xs text-muted">{t("web.note.base.clearValue")}</Text>
                  </Pressable>
                </If>
              </View>
            </CellTrigger>
          );
        }}
      </If>

      <If when={props.col.kind === "date"}>
        <If
          when={editing()}
          else={
            <View
              role="button"
              testID={`base-cell-date-${props.rowId}-${props.col.id}`}
              onPress={() => {
                if (!props.busy && !selectFirst()) editing.set(true);
              }}
              class={`h-7 w-full min-w-0 flex-row items-center gap-1.5 rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
            >
              <If when={props.dense !== true}>
                <Icon name="calendar" size={12} tone={compactDateLabel() ? "muted" : "faint"} />
              </If>
              <Text class={`min-w-0 flex-1 truncate text-xs ${compactDateLabel() ? "text-ink tabular-nums" : "text-faint"}`}>
                {compactDateLabel() || emptyMark()}
              </Text>
            </View>
          }
        >
          <DatePicker
            defaultOpen
            testid={`base-cell-date-${props.rowId}-${props.col.id}`}
            label={props.col.name}
            size="control"
            quiet
            disabled={props.busy}
            range={parsedDate().isRange || props.col.constraints?.isRange === true}
            value={parsedDate().isRange ? [parsedDate().start, parsedDate().end] : parsedDate().start}
            onOpenChange={(open) => {
              if (!open) editing.set(false);
            }}
            onChange={(next) => {
              let serialized = "";
              if (typeof next === "string") {
                serialized = next;
              } else if (Array.isArray(next)) {
                const [s, e] = next;
                if (s && e) serialized = s === e ? s : `${s} -> ${e}`;
                else serialized = s ?? e ?? "";
              }
              props.onCommitCell(props.col.id, { _tag: "text", value: serialized });
              editing.set(false);
            }}
          />
        </If>
      </If>

      <If when={props.col.kind === "checkbox"}>
        <View class={`h-7 flex-row items-center ${BASE_CELL_INSET}`}>
          <Checkbox
            testid={`base-cell-check-${props.rowId}-${props.col.id}`}
            label={props.col.name}
            checked={boolVal()}
            disabled={props.busy}
            onChange={(checked) => props.onCommitCell(props.col.id, { _tag: "bool", value: checked })}
          />
        </View>
      </If>

      <If when={props.col.kind === "rating"}>
        <View testID={`base-cell-rating-${props.rowId}-${props.col.id}`} class={`h-7 flex-row items-center gap-0.5 ${BASE_CELL_INSET}`}>
          <Each of={Array.from({ length: ratingRangeOf(props.col).max }, (_, idx) => idx + 1)} key={(n) => String(n)}>
            {(star) => {
              const filled = () => Math.round(baseCellAsNumber(props.cell)) >= star();
              return (
                <View
                  role="button"
                  testID={`base-cell-rating-${props.rowId}-${props.col.id}-${star()}`}
                  accessibilityLabel={t("web.note.base.ratingStar", { n: star() })}
                  tooltip={<Bubble text={t("web.note.base.ratingStar", { n: star() })} />}
                  onPress={() => {
                    // Pressing the current star clears the rating rather than writing 0, which `min` may refuse.
                    const current = Math.round(baseCellAsNumber(props.cell));
                    props.onCommitCell(props.col.id, current === star() ? undefined : { _tag: "number", value: star() });
                  }}
                  class={`size-4 items-center justify-center rounded-xs hover:bg-hover ${filled() ? "" : "opacity-40 hover:opacity-100"}`}
                >
                  <Icon name="react" size={12} tone={filled() ? "warn-ink" : "faint"} />
                </View>
              );
            }}
          </Each>
          {/* Beside a wider field the score is also spelled out; a grid column has room for the marks only. */}
          <If when={props.dense !== true && Math.round(baseCellAsNumber(props.cell)) > 0}>
            <Text class="ml-1.5 text-xs text-muted tabular-nums">{`${Math.round(baseCellAsNumber(props.cell))}/${ratingRangeOf(props.col).max}`}</Text>
          </If>
        </View>
      </If>

      <If when={props.col.kind === "progress"}>
        <Popover
          open={popoverOpen()}
          onOpenChange={(e) =>
            openPopoverWith(() => {
              const info = untracked(progressInfo);
              draft.set(String(info.current));
              draftTotal.set(String(info.total));
            })(e.open)
          }
          placement="bottom"
          align="start"
          offset={4}
          popupClass="w-56 gap-2 rounded-lg border border-line bg-elevated p-2.5 shadow-float"
          trigger={
            <View
              role="button"
              testID={`base-cell-progress-${props.rowId}-${props.col.id}`}
              class={`h-7 w-full min-w-0 flex-row items-center gap-1.5 rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
            >
              <View class="h-1.5 flex-1 overflow-hidden rounded-full bg-hover">
                <View class="h-full rounded-full bg-accent" style={{ width: `${progressInfo().percent}%` }} />
              </View>
              <Text class="shrink-0 text-2xs text-muted tabular-nums">{`${progressInfo().percent}%`}</Text>
            </View>
          }
        >
          <View class="gap-2">
            <Text class="text-xs font-semibold text-ink">{props.col.name}</Text>
            <View class="flex-row items-center gap-1.5">
              <Input
                value={draft()}
                testID={`base-cell-progress-cur-${props.rowId}-${props.col.id}`}
                onChange={(e) => draft.set(e.value)}
                class="h-7 min-w-0 flex-1 rounded-sm border border-line bg-page px-2 tabular-nums text-xs text-ink"
              />
              <Text class="text-xs text-muted">/</Text>
              <Input
                value={draftTotal()}
                testID={`base-cell-progress-tot-${props.rowId}-${props.col.id}`}
                onChange={(e) => draftTotal.set(e.value)}
                class="h-7 min-w-0 flex-1 rounded-sm border border-line bg-page px-2 tabular-nums text-xs text-ink"
              />
            </View>
            <Button
              size="compact"
              tone="primary"
              testID={`base-cell-progress-save-${props.rowId}-${props.col.id}`}
              onPress={() => {
                const cur = Number(untracked(draft));
                const tot = Number(untracked(draftTotal));
                const current = Number.isFinite(cur) ? cur : 0;
                const total = Number.isFinite(tot) && tot > 0 ? tot : 100;
                props.onCommitCell(props.col.id, { _tag: "progress", current, total });
                popoverOpen.set(false);
              }}
            >
              {t("web.base.form.save")}
            </Button>
          </View>
        </Popover>
      </If>

      <If when={props.col.kind === "url"}>
        <Popover
          open={popoverOpen()}
          onOpenChange={(e) => openPopoverWith(() => draft.set(textVal()))(e.open)}
          placement="bottom"
          align="start"
          offset={4}
          popupClass="w-64 gap-2 rounded-lg border border-line bg-elevated p-2.5 shadow-float"
          trigger={
            <View
              testID={`base-cell-url-${props.rowId}-${props.col.id}`}
              class={`h-7 w-full min-w-0 flex-row items-center gap-1 rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
            >
              <If when={textVal().trim()} else={<Text class="min-w-0 flex-1 truncate text-xs text-faint">{emptyMark()}</Text>}>
                {(rawUrl) => (
                  <View
                    role="button"
                    testID={`base-cell-url-open-${props.rowId}-${props.col.id}`}
                    onPress={() => void designHost.openExternal(rawUrl())}
                    class="min-w-0 flex-1 flex-row items-center gap-1"
                  >
                    <If when={props.dense !== true}>
                      <Icon name="link" size={11} tone="accent" />
                    </If>
                    <Text class="min-w-0 flex-1 truncate text-xs text-ink underline">{urlDomainOf(rawUrl())}</Text>
                  </View>
                )}
              </If>
              <If when={props.dense !== true}>
                <Icon name="edit" size={10} tone="faint" />
              </If>
            </View>
          }
        >
          <View class="gap-2">
            <Input
              autoFocus
              value={draft()}
              placeholder="https://..."
              onChange={(e) => draft.set(e.value)}
              onSubmit={() => {
                props.onCommitCell(props.col.id, { _tag: "text", value: untracked(draft).trim() });
                popoverOpen.set(false);
              }}
              class="h-7 w-full rounded-sm border border-line bg-page px-2 font-mono text-xs text-ink"
            />
            <View class="flex-row justify-end gap-1.5">
              <If when={draft().trim()}>
                <Button size="compact" tone="quiet" onPress={() => void designHost.openExternal(untracked(draft).trim())}>
                  {t("web.note.canvas.openPage")}
                </Button>
              </If>
              <Button
                size="compact"
                tone="primary"
                onPress={() => {
                  props.onCommitCell(props.col.id, { _tag: "text", value: untracked(draft).trim() });
                  popoverOpen.set(false);
                }}
              >
                {t("web.base.form.save")}
              </Button>
            </View>
          </View>
        </Popover>
      </If>

      <If when={props.col.kind === "compare"}>
        <CompareThumbs
          rowId={props.rowId}
          colId={props.col.id}
          cell={props.cell}
          noteId={props.baseNoteId}
          dense={props.dense}
          onOpen={() => props.onOpenMedia?.(props.rowId, props.col.id)}
        />
      </If>

      <If when={props.col.kind === "media"}>
        {() => {
          const mediaPopover = (align: "start" | "end", trigger: JSX.Element) => (
            <MediaPathPopover
              open={popoverOpen()}
              align={align}
              draft={draft()}
              onOpenChange={openPopoverWith(() => draft.set(textVal()), false)}
              onDraftChange={(v) => draft.set(v)}
              onSave={() => commitAndClose({ _tag: "text", value: untracked(draft).trim() })}
              trigger={trigger}
            />
          );
          return (
            <View class={`w-full min-w-0 flex-row items-center justify-between gap-1 px-1 ${props.dense === true ? "h-7" : "h-8"}`}>
              <If
                when={cellItems()[0]}
                else={mediaPopover(
                  "start",
                  <View
                    role="button"
                    testID={`base-cell-media-${props.rowId}-${props.col.id}`}
                    class="h-7 flex-1 flex-row items-center gap-1 rounded-sm px-1 hover:bg-hover"
                  >
                    <If when={props.dense !== true}>
                      <Icon name="image" size={12} tone="faint" />
                      <Text class="truncate text-xs text-faint">—</Text>
                    </If>
                  </View>,
                )}
              >
                {(firstSrc) => (
                  <View testID={`base-cell-media-${props.rowId}-${props.col.id}`} class="flex-1 flex-row items-center justify-between gap-1">
                    <BaseMediaThumb
                      testID={`base-cell-media-thumb-${props.rowId}-${props.col.id}`}
                      imgTestID={`base-cell-media-img-${props.rowId}-${props.col.id}`}
                      sizeClass={props.dense === true ? "h-6 w-9" : "h-8 w-12"}
                      rawSrc={firstSrc()}
                      extraCount={Math.max(0, cellItems().length - 1)}
                      baseNoteId={props.baseNoteId}
                      label={props.col.name}
                      onOpen={() => {
                        if (props.onOpenMedia) props.onOpenMedia(props.rowId, props.col.id);
                        else {
                          draft.set(textVal());
                          popoverOpen.set(true);
                        }
                      }}
                    />
                    {mediaPopover(
                      "end",
                      <View
                        role="button"
                        testID={`base-cell-media-edit-${props.rowId}-${props.col.id}`}
                        accessibilityLabel={t("web.note.base.editValue")}
                        tooltip={<Bubble text={t("web.note.base.editValue")} />}
                        class="size-5 shrink-0 items-center justify-center rounded-sm opacity-0 group-hover/cell:opacity-100 group-focus-within/cell:opacity-100 focus-visible:opacity-100 hover:bg-hover"
                      >
                        <Icon name="edit" size={11} tone="muted" />
                      </View>,
                    )}
                  </View>
                )}
              </If>
            </View>
          );
        }}
      </If>

      <BaseRefActionCells
        ctx={props}
        popoverOpen={popoverOpen()}
        query={query()}
        emptyMark={emptyMark()}
        issueOptions={issueOptions()}
        noteOptions={noteOptions()}
        agentOptions={agentOptions()}
        onOpenChange={openQueryPopover}
        onQueryChange={(v) => query.set(v)}
        onCommitAndClose={commitAndClose}
      />
    </View>
  );
}
