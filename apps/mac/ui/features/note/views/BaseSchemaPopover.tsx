import { computed, Scroll, signal, Text, untracked, View, type JSX } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import {
  BaseColumnKindValues,
  type BaseColumn,
  type BaseColumnConstraints,
  type BaseColumnKind,
  type BaseColumnMutateRequest,
  type BaseSelectOption,
  type BaseSummaryOp,
  type NoteId,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Checkbox } from "../../../design/Checkbox";
import { ConfirmDialog } from "../../../design/ConfirmButton";
import { Select } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { Region } from "../../../design/layout";
import { Popover } from "../../../design/Popover";
import { Bubble } from "../../../design/Tip";
import { verb } from "../../../design/verbs";
import { createAction } from "../../../infra/action";
import { columnKindIcon, optionToneLook } from "./baseModel";

const SWATCH_COLORS = ["stone", "water", "leaf", "wheat", "berry"] as const;
type SwatchColor = (typeof SWATCH_COLORS)[number];
type PopoverPhase = "closed" | "menu" | "edit" | "confirmKind" | "confirmDelete";

interface ColumnDraft {
  readonly name: string;
  readonly kind: BaseColumnKind;
  readonly description: string;
  readonly formula: string;
  readonly agentPrompt: string;
  readonly required: boolean;
  readonly unique: boolean;
  readonly strictOptions: boolean;
  readonly allowCreateOption: boolean;
  readonly frozen: boolean;
  readonly minVal: string;
  readonly maxVal: string;
  readonly pattern: string;
  readonly options: readonly BaseSelectOption[];
}

function draftFromColumn(col: BaseColumn): ColumnDraft {
  return {
    name: col.name,
    kind: col.kind,
    description: col.description ?? "",
    formula: col.formula ?? "",
    agentPrompt: col.agentConfig?.promptTemplate ?? "",
    required: col.constraints?.required === true,
    unique: col.constraints?.unique === true,
    strictOptions: col.constraints?.strictOptions ?? col.constraints?.allowCreateOption !== true,
    allowCreateOption: col.constraints?.allowCreateOption === true,
    frozen: col.frozen === true,
    minVal: col.constraints?.min !== undefined ? String(col.constraints.min) : "",
    maxVal: col.constraints?.max !== undefined ? String(col.constraints.max) : "",
    pattern: col.constraints?.pattern ?? "",
    options: [...(col.options ?? [])],
  };
}

function draftToColumn(col: BaseColumn, d: ColumnDraft): BaseColumn {
  const isSelect = d.kind === "select" || d.kind === "multiSelect";
  const isNumber = d.kind === "number" || d.kind === "rating" || d.kind === "progress";
  const isText = d.kind === "text" || d.kind === "url";
  const minParsed = Number(d.minVal.trim());
  const maxParsed = Number(d.maxVal.trim());
  const constraints: BaseColumnConstraints = {
    ...(d.required ? { required: true } : {}),
    ...(d.unique ? { unique: true } : {}),
    ...(isSelect
      ? {
          strictOptions: d.strictOptions,
          allowCreateOption: d.allowCreateOption,
        }
      : {}),
    ...(isNumber && d.minVal.trim() !== "" && Number.isFinite(minParsed) ? { min: minParsed } : {}),
    ...(isNumber && d.maxVal.trim() !== "" && Number.isFinite(maxParsed) ? { max: maxParsed } : {}),
    ...(isText && d.pattern.trim() !== "" ? { pattern: d.pattern.trim() } : {}),
  };
  return {
    ...col,
    name: d.name.trim() || col.name,
    kind: d.kind,
    ...(d.description.trim() !== "" ? { description: d.description.trim() } : {}),
    frozen: d.frozen,
    constraints,
    ...(isSelect ? { options: [...d.options] } : {}),
    ...(d.kind === "formula" ? { formula: d.formula.trim() } : {}),
    ...(d.kind === "agentAction"
      ? {
          agentConfig: {
            ...col.agentConfig,
            promptTemplate: d.agentPrompt.trim(),
          },
        }
      : {}),
  };
}

function columnKindLabel(kind: BaseColumnKind): string {
  switch (kind) {
    case "text":
      return t("web.note.base.kinds.text");
    case "number":
      return t("web.note.base.kinds.number");
    case "select":
      return t("web.note.base.kinds.select");
    case "multiSelect":
      return t("web.note.base.kinds.multiSelect");
    case "date":
      return t("web.note.base.kinds.date");
    case "checkbox":
      return t("web.note.base.kinds.checkbox");
    case "media":
      return t("web.note.base.kinds.media");
    case "issueRef":
      return t("web.note.base.kinds.issueRef");
    case "agentRef":
      return t("web.note.base.kinds.agentRef");
    case "noteRef":
      return t("web.note.base.kinds.noteRef");
    case "formula":
      return t("web.note.base.kinds.formula");
    case "agentAction":
      return t("web.note.base.kinds.agentAction");
    case "rating":
      return t("web.note.base.kinds.rating");
    case "progress":
      return t("web.note.base.kinds.progress");
    case "url":
      return t("web.note.base.kinds.url");
    case "compare":
      return t("web.note.base.kinds.compare");
  }
}

interface ColumnHeaderPopoverProps {
  readonly noteId: NoteId;
  readonly sheetId: string;
  readonly column: BaseColumn;
  readonly canMutate: boolean;
  readonly onMutateColumn: (req: BaseColumnMutateRequest) => Promise<void> | void;
  readonly trigger: JSX.Element;
  /** View-level quick actions; when present the header opens a short menu first and the full editor sits behind "Edit field…". */
  readonly quick?: ColumnQuickActions | undefined;
  readonly defaultOpen?: boolean | undefined;
  readonly onDismiss?: (() => void) | undefined;
}

export interface ColumnQuickActions {
  readonly onSort: (desc: boolean) => void;
  readonly onGroup?: (() => void) | undefined;
  readonly onHide?: (() => void) | undefined;
  readonly summaryOp?: BaseSummaryOp | undefined;
  readonly onSetSummaryOp?: ((op: BaseSummaryOp | undefined) => void) | undefined;
}

const SUMMARY_OPS: readonly BaseSummaryOp[] = ["count", "countFilled", "countEmpty", "unique", "sum", "avg", "min", "max"];

function MenuRow(props: {
  readonly icon: IconName;
  readonly label: string;
  readonly testid: string;
  readonly danger?: boolean | undefined;
  readonly onPress: () => void;
}) {
  return (
    <View role="button" testID={props.testid} onPress={props.onPress} class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover">
      <Icon name={props.icon} size={12} tone={props.danger === true ? "berry" : "muted"} />
      <Text class={`text-xs ${props.danger === true ? "text-berry" : "text-ink"}`}>{props.label}</Text>
    </View>
  );
}

function ConstraintRow(props: { readonly label: string; readonly hint: string; readonly checked: boolean; readonly onChange: (v: boolean) => void }) {
  return (
    <View class="flex-row items-start gap-2 py-0.5">
      <View class="pt-0.5">
        <Checkbox label={props.label} checked={props.checked} onChange={props.onChange} />
      </View>
      <View role="button" onPress={() => props.onChange(!props.checked)} class="min-w-0 flex-1 gap-0.5">
        <Text class="text-xs text-ink">{props.label}</Text>
        <Text class="text-2xs text-faint">{props.hint}</Text>
      </View>
    </View>
  );
}

/** Column header configurator popover: rename, safe kind switch, options/swatches, constraints, formula/agent prompt, freeze, delete. */
export function ColumnSchemaPopover(props: ColumnHeaderPopoverProps) {
  const initialPhase = (): PopoverPhase => (props.quick !== undefined ? "menu" : "edit");
  const phase = signal<PopoverPhase>(untracked(() => (props.defaultOpen === true ? initialPhase() : "closed")));
  const draft = signal<ColumnDraft>(draftFromColumn(untracked(() => props.column)));
  const newOption = signal<{ readonly label: string; readonly color: SwatchColor }>({ label: "", color: "water" });
  const act = createAction();

  const patchDraft = (patch: Partial<ColumnDraft>) => draft.set({ ...untracked(draft), ...patch });
  const resetDraft = () => {
    draft.set(draftFromColumn(props.column));
    newOption.set({ label: "", color: untracked(newOption).color });
  };

  const popoverOpen = computed(() => phase() === "menu" || phase() === "edit" || phase() === "confirmKind");
  const inEdit = computed(() => phase() === "edit" || phase() === "confirmKind");
  const kindChanged = computed(() => draft().kind !== props.column.kind);
  const isSelectKind = computed(() => draft().kind === "select" || draft().kind === "multiSelect");
  const isNumberKind = computed(() => draft().kind === "number" || draft().kind === "rating" || draft().kind === "progress");
  const isTextKind = computed(() => draft().kind === "text" || draft().kind === "url");

  const closePopover = () => {
    if (untracked(phase) === "confirmDelete") return;
    phase.set("closed");
    props.onDismiss?.();
  };

  const closeWith = (action: () => void) => {
    closePopover();
    action();
  };

  const toggleFrozen = () => {
    if (!props.canMutate) return;
    void Promise.resolve(
      props.onMutateColumn({
        id: props.noteId,
        sheetId: props.sheetId,
        op: "update",
        columnId: props.column.id,
        column: { ...props.column, frozen: props.column.frozen !== true },
      }),
    );
    closePopover();
  };

  const saveChanges = () => {
    if (!props.canMutate || act.pending()) return;
    if (untracked(kindChanged) && untracked(phase) !== "confirmKind") {
      phase.set("confirmKind");
      return;
    }
    const nextCol = draftToColumn(props.column, untracked(draft));
    void act.run(async () => {
      await props.onMutateColumn({
        id: props.noteId,
        sheetId: props.sheetId,
        op: "update",
        columnId: props.column.id,
        column: nextCol,
      });
      closePopover();
    });
  };

  const addOption = () => {
    const opt = untracked(newOption);
    const label = opt.label.trim();
    if (!label) return;
    const slug = label
      .toLowerCase()
      .replace(/[^a-z0-9_\u4e00-\u9fa5]+/gu, "_")
      .replace(/^_|_$/gu, "");
    const value = slug || label;
    patchDraft({ options: [...untracked(draft).options, { value, label, color: opt.color }] });
    newOption.set({ label: "", color: opt.color });
  };

  const deleteColumn = () => {
    if (!props.canMutate || props.column.isPrimary === true || act.pending()) return;
    phase.set("confirmDelete");
  };

  const confirmDeleteColumn = () => {
    void act.run(async () => {
      await props.onMutateColumn({
        id: props.noteId,
        sheetId: props.sheetId,
        op: "delete",
        columnId: props.column.id,
      });
      phase.set("closed");
      props.onDismiss?.();
    });
  };

  return (
    <>
      <Popover
        layer="base-column"
        triggerTestId={`base-col-header-${props.column.id}`}
        open={popoverOpen()}
        onOpenChange={(e) => {
          if (e.open) {
            resetDraft();
            phase.set(initialPhase());
          } else if (untracked(phase) !== "confirmDelete") {
            phase.set("closed");
            props.onDismiss?.();
          }
        }}
        placement="bottom"
        align="start"
        offset={4}
        popupClass={
          phase() === "menu"
            ? "w-52 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float"
            : "w-80 max-h-96 flex-col overflow-hidden rounded-lg border border-line bg-elevated shadow-float"
        }
        trigger={props.trigger}
      >
        <If when={phase() === "menu" ? props.quick : undefined}>
          {(quick) => (
            <Region testID={`base-col-menu-${props.column.id}`} role="menu" class="gap-0.5">
              <MenuRow
                icon="moveUp"
                label={t("web.note.base.colMenu.sortAsc")}
                testid={`base-col-menu-asc-${props.column.id}`}
                onPress={() => closeWith(() => quick().onSort(false))}
              />
              <MenuRow
                icon="moveDown"
                label={t("web.note.base.colMenu.sortDesc")}
                testid={`base-col-menu-desc-${props.column.id}`}
                onPress={() => closeWith(() => quick().onSort(true))}
              />
              <If when={quick().onGroup}>
                {(group) => (
                  <MenuRow
                    icon="catalog"
                    label={t("web.note.base.colMenu.group")}
                    testid={`base-col-menu-group-${props.column.id}`}
                    onPress={() => closeWith(group())}
                  />
                )}
              </If>
              <If when={quick().onHide}>
                {(hide) => (
                  <MenuRow
                    icon="hide"
                    label={t("web.note.base.colMenu.hide")}
                    testid={`base-col-menu-hide-${props.column.id}`}
                    onPress={() => closeWith(hide())}
                  />
                )}
              </If>
              <If when={quick().onSetSummaryOp}>
                {(setSummary) => (
                  <View class="px-1.5 py-1">
                    <Select
                      size="control"
                      label={t("web.note.base.addSummary")}
                      testid={`base-col-menu-summary-${props.column.id}`}
                      value={quick().summaryOp ?? ""}
                      options={[
                        { value: "", label: t("web.note.base.summaryNone") },
                        ...SUMMARY_OPS.map((op) => ({ value: op, label: t(`web.note.base.summary.${op}`) })),
                      ]}
                      onChange={(val) => closeWith(() => setSummary()(val === "" ? undefined : val))}
                    />
                  </View>
                )}
              </If>
              <If when={props.canMutate}>
                <MenuRow
                  icon="pin"
                  label={props.column.frozen === true ? t("web.note.base.colMenu.unfreeze") : t("web.note.base.colMenu.freeze")}
                  testid={`base-col-menu-freeze-${props.column.id}`}
                  onPress={toggleFrozen}
                />
                <View class="my-0.5 h-px bg-line" />
                <MenuRow
                  icon="edit"
                  label={t("web.note.base.colMenu.edit")}
                  testid={`base-col-menu-edit-${props.column.id}`}
                  onPress={() => phase.set("edit")}
                />
                <If when={props.column.isPrimary !== true}>
                  <MenuRow
                    icon="delete"
                    danger
                    label={t("web.note.base.deleteColumn")}
                    testid={`base-col-menu-delete-${props.column.id}`}
                    onPress={deleteColumn}
                  />
                </If>
              </If>
            </Region>
          )}
        </If>
        <If when={inEdit()}>
          {/* nsh does not clip overflow-y-auto children; a Scroll keeps long schemas inside the popup. */}
          <Scroll class="min-h-0 shrink" contentClass="gap-2.5 p-3">
            <Region testID={`base-schema-popover-${props.column.id}`} role="dialog" class="gap-2.5">
              <View class="gap-1">
                <Text class="text-2xs font-semibold text-muted">{t("web.note.base.columnName")}</Text>
                <Input
                  value={draft().name}
                  testID={`base-schema-name-${props.column.id}`}
                  onChange={(e) => patchDraft({ name: e.value })}
                  class="h-7 w-full rounded-sm border border-line bg-page px-2 text-xs text-ink"
                />
              </View>

              <View class="gap-1">
                <Text class="text-2xs font-semibold text-muted">{t("web.note.base.columnKind")}</Text>
                <Select<BaseColumnKind>
                  testid={`base-schema-kind-${props.column.id}`}
                  label={t("web.note.base.columnKind")}
                  value={draft().kind}
                  disabled={props.column.isPrimary === true}
                  size="control"
                  text="xs"
                  searchable
                  options={BaseColumnKindValues.map((k) => ({ value: k, label: columnKindLabel(k) }))}
                  onChange={(k) => {
                    patchDraft({ kind: k });
                    if (untracked(phase) === "confirmKind") phase.set("edit");
                  }}
                />
                <If when={kindChanged()}>
                  <Text testID={`base-schema-kind-warning-${props.column.id}`} class="text-2xs text-warn-ink">
                    {t("web.note.base.kindChangeWarning", { from: columnKindLabel(props.column.kind), to: columnKindLabel(draft().kind) })}
                  </Text>
                </If>
              </View>

              <View class="gap-1">
                <Text class="text-2xs font-semibold text-muted">{t("web.note.base.columnDesc")}</Text>
                <Input
                  value={draft().description}
                  onChange={(e) => patchDraft({ description: e.value })}
                  class="h-7 w-full rounded-sm border border-line bg-page px-2 text-xs text-ink"
                />
              </View>

              <If when={draft().kind === "formula"}>
                <View class="gap-1">
                  <Text class="text-2xs font-semibold text-muted">{t("web.note.base.kinds.formula")}</Text>
                  <Input
                    value={draft().formula}
                    placeholder={t("web.note.base.formulaPlaceholder", { Price: "Price", Qty: "Qty" })}
                    onChange={(e) => patchDraft({ formula: e.value })}
                    class="h-7 w-full rounded-sm border border-line bg-page px-2 font-mono text-xs text-ink"
                  />
                </View>
              </If>

              <If when={draft().kind === "agentAction"}>
                <View class="gap-1">
                  <Text class="text-2xs font-semibold text-muted">{t("web.note.base.agentPrompt")}</Text>
                  <Input
                    value={draft().agentPrompt}
                    onChange={(e) => patchDraft({ agentPrompt: e.value })}
                    class="h-7 w-full rounded-sm border border-line bg-page px-2 text-xs text-ink"
                  />
                </View>
              </If>

              <If when={isSelectKind()}>
                <View class="gap-1.5 rounded-md border border-line bg-page p-2">
                  <Text class="text-2xs font-semibold text-muted">{t("web.note.base.optionsList")}</Text>
                  <View class="gap-1">
                    <Each of={draft().options} key={(opt) => opt.value}>
                      {(opt) => {
                        const look = () => optionToneLook(opt().color);
                        return (
                          <View class="flex-row items-center justify-between gap-1.5">
                            <View class={`h-5 flex-1 flex-row items-center rounded-sm px-1.5 ${look().bgClass}`}>
                              <Text class={`truncate text-2xs font-medium ${look().textClass}`}>{opt().label ?? opt().value}</Text>
                            </View>
                            <View
                              role="button"
                              accessibilityLabel={t("web.base.chips.remove")}
                              tooltip={<Bubble text={t("web.base.chips.remove")} />}
                              onPress={() => patchDraft({ options: untracked(draft).options.filter((o) => o.value !== opt().value) })}
                              class="size-5 items-center justify-center rounded-sm hover:bg-hover"
                            >
                              <Icon name="close" size={11} tone="muted" />
                            </View>
                          </View>
                        );
                      }}
                    </Each>
                  </View>
                  <View class="flex-row items-center gap-1">
                    <Input
                      value={newOption().label}
                      placeholder={t("web.note.base.addOptionPlaceholder")}
                      onChange={(e) => newOption.set({ ...untracked(newOption), label: e.value })}
                      onSubmit={addOption}
                      class="h-6 min-w-0 flex-1 rounded-sm border border-line bg-side px-1.5 text-xs text-ink"
                    />
                    <View class="flex-row items-center gap-0.5">
                      <Each of={SWATCH_COLORS} key={(c) => c}>
                        {(c) => {
                          const look = () => optionToneLook(c());
                          return (
                            <View
                              role="button"
                              onPress={() => newOption.set({ ...untracked(newOption), color: c() })}
                              class={`size-4 items-center justify-center rounded-full border ${
                                newOption().color === c() ? "border-focus" : "border-line"
                              } ${look().bgClass}`}
                              style={look().mixToken !== undefined ? { backgroundColor: `var(--vv-${look().mixToken ?? "water"})` } : undefined}
                            >
                              <If when={newOption().color === c()}>
                                <Icon name="check" size={9} tone="ink" />
                              </If>
                            </View>
                          );
                        }}
                      </Each>
                    </View>
                    <Button size="compact" tone="plain" icon="add" onPress={addOption}>
                      {t("web.note.base.addOption")}
                    </Button>
                  </View>
                </View>
              </If>

              <View class="gap-1">
                <Text class="text-2xs font-semibold text-muted">{t("web.note.base.constraintsTitle")}</Text>
                <ConstraintRow
                  label={t("web.note.base.requiredField")}
                  hint={t("web.note.base.requiredHint")}
                  checked={draft().required}
                  onChange={(v) => patchDraft({ required: v })}
                />
                <ConstraintRow
                  label={t("web.note.base.uniqueField")}
                  hint={t("web.note.base.uniqueHint")}
                  checked={draft().unique}
                  onChange={(v) => patchDraft({ unique: v })}
                />
                <If when={isSelectKind()}>
                  <ConstraintRow
                    label={t("web.note.base.allowCreateOption")}
                    hint={t("web.note.base.allowCreateHint")}
                    checked={draft().allowCreateOption}
                    onChange={(v) => patchDraft({ allowCreateOption: v, strictOptions: !v })}
                  />
                </If>
                <If when={isNumberKind()}>
                  <View class="flex-row items-center gap-1.5">
                    <Input
                      value={draft().minVal}
                      placeholder={t("web.note.base.minValue")}
                      onChange={(e) => patchDraft({ minVal: e.value })}
                      class="h-6 min-w-0 flex-1 rounded-sm border border-line bg-side px-1.5 font-mono text-xs text-ink"
                    />
                    <Input
                      value={draft().maxVal}
                      placeholder={t("web.note.base.maxValue")}
                      onChange={(e) => patchDraft({ maxVal: e.value })}
                      class="h-6 min-w-0 flex-1 rounded-sm border border-line bg-side px-1.5 font-mono text-xs text-ink"
                    />
                  </View>
                </If>
                <If when={isTextKind()}>
                  <Input
                    value={draft().pattern}
                    placeholder={t("web.note.base.pattern")}
                    onChange={(e) => patchDraft({ pattern: e.value })}
                    class="h-6 w-full rounded-sm border border-line bg-side px-1.5 font-mono text-xs text-ink"
                  />
                </If>
              </View>

              <View class="flex-row items-center justify-between gap-2 pt-1">
                <If when={props.column.isPrimary !== true && props.quick === undefined} else={<View />}>
                  <Button
                    size="compact"
                    tone="quiet"
                    icon="delete"
                    disabled={act.pending()}
                    testID={`base-schema-delete-${props.column.id}`}
                    onPress={deleteColumn}
                  >
                    {t("web.note.base.deleteColumn")}
                  </Button>
                </If>
                <Button size="compact" tone="primary" disabled={act.pending()} testID={`base-schema-save-${props.column.id}`} onPress={saveChanges}>
                  {phase() === "confirmKind" ? t("web.note.base.confirmKindChange") : t("web.base.form.save")}
                </Button>
              </View>
            </Region>
          </Scroll>
        </If>
      </Popover>
      <ConfirmDialog
        open={phase() === "confirmDelete"}
        onClose={() => {
          phase.set("closed");
          props.onDismiss?.();
        }}
        question={t("web.note.base.deleteColumnAsk", { name: props.column.name })}
        consequences={[t("web.note.base.deleteColumnDetail")]}
        confirm={verb("delete")}
        busy={act.pending()}
        testid={`base-col-delete-${props.column.id}`}
        onConfirm={confirmDeleteColumn}
      />
    </>
  );
}

/** `+ Add Column` popover creating a new typed column in `sheetId`. */
export function AddColumnPopover(props: {
  readonly noteId: NoteId;
  readonly sheetId: string;
  readonly disabled?: boolean | undefined;
  readonly onMutateColumn: (req: BaseColumnMutateRequest) => Promise<void> | void;
}) {
  const open = signal(false);
  const name = signal("");
  const kind = signal<BaseColumnKind>("text");
  const act = createAction();

  const createColumn = () => {
    const trimmed = untracked(name).trim();
    if (!trimmed || act.pending()) return;
    const id = `c_${
      trimmed
        .toLowerCase()
        .replace(/[^a-z0-9]+/gu, "_")
        .replace(/^_|_$/gu, "") || "col"
    }_${Date.now().toString(36).slice(-4)}`;
    const k = untracked(kind);
    const column: BaseColumn = {
      id,
      name: trimmed,
      kind: k,
      ...(k === "select" || k === "multiSelect"
        ? {
            options: [
              { value: "option_1", label: "Option 1", color: "water" },
              { value: "option_2", label: "Option 2", color: "leaf" },
            ],
            constraints: { strictOptions: true },
          }
        : {}),
    };
    void act.run(async () => {
      await props.onMutateColumn({
        id: props.noteId,
        sheetId: props.sheetId,
        op: "add",
        column,
      });
      name.set("");
      kind.set("text");
      open.set(false);
    });
  };

  return (
    <Popover
      open={open()}
      onOpenChange={(e) => open.set(e.open)}
      placement="bottom"
      align="start"
      offset={4}
      popupClass="w-72 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
      trigger={
        <View
          role="button"
          testID="base-add-column"
          accessibilityLabel={t("web.note.base.addColumn")}
          tooltip={<Bubble text={t("web.note.base.addColumn")} />}
          class="size-6 shrink-0 items-center justify-center rounded-sm hover:bg-hover"
        >
          <Icon name="add" size={12} tone="muted" />
        </View>
      }
    >
      <View testID="base-add-column-popover" class="gap-2">
        <Text class="text-xs font-semibold text-ink">{t("web.note.base.addColumn")}</Text>
        <Input
          autoFocus
          value={name()}
          placeholder={t("web.note.base.columnName")}
          testID="base-add-column-name"
          onChange={(e) => name.set(e.value)}
          onSubmit={createColumn}
          class="h-7 w-full rounded-sm border border-line bg-page px-2 text-xs text-ink"
        />
        <View class="flex-row flex-wrap gap-1">
          <Each of={BaseColumnKindValues} key={(k) => k}>
            {(k) => (
              <View
                role="button"
                testID={`base-add-column-kind-${k()}`}
                onPress={() => kind.set(k())}
                class={`h-6 flex-row items-center gap-1 rounded-sm border px-1.5 ${
                  kind() === k() ? "border-focus bg-selected" : "border-line bg-page hover:bg-hover"
                }`}
              >
                <Icon name={columnKindIcon(k())} size={11} tone={kind() === k() ? "accent" : "muted"} />
                <Text class="text-2xs text-ink">{columnKindLabel(k())}</Text>
              </View>
            )}
          </Each>
        </View>
        <View class="flex-row justify-end">
          <Button size="compact" tone="primary" disabled={props.disabled === true || act.pending()} testID="base-add-column-submit" onPress={createColumn}>
            {t("web.note.base.addColumn")}
          </Button>
        </View>
      </View>
    </Popover>
  );
}
