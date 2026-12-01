import { Scroll, signal, Text, untracked, View } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import {
  BaseFilterOpValues,
  BaseRowDensityValues,
  BaseViewKindValues,
  type BaseColumn,
  type BaseDecoration,
  type BaseFilterOp,
  type BaseFilterRule,
  type BaseGalleryConfig,
  type BaseRowDensity,
  type BaseSortRule,
  type BaseViewConfig,
  type BaseViewKind,
  type BaseViewMutateRequest,
  type NoteId,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Checkbox } from "../../../design/Checkbox";
import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { Popover } from "../../../design/Popover";
import { Segmented } from "../../../design/Segmented";
import { Bubble } from "../../../design/Tip";

function rowDensityLabel(density: BaseRowDensity): string {
  switch (density) {
    case "compact":
      return t("web.note.base.rowHeightCompact");
    case "default":
      return t("web.note.base.rowHeightDefault");
    case "comfortable":
      return t("web.note.base.rowHeightComfortable");
  }
}

function baseViewIcon(kind: BaseViewKind): IconName {
  switch (kind) {
    case "table":
      return "log";
    case "board":
      return "catalog";
    case "gallery":
      return "image";
    case "timeline":
      return "calendar";
  }
}

function baseViewLabel(kind: BaseViewKind): string {
  switch (kind) {
    case "table":
      return t("web.note.base.table");
    case "board":
      return t("web.note.base.board");
    case "gallery":
      return t("web.note.base.gallery");
    case "timeline":
      return t("web.note.base.timeline");
  }
}

interface ToolbarViewCtx {
  readonly noteId: NoteId;
  readonly sheetId: string;
  readonly activeView: BaseViewConfig;
  readonly columns: readonly BaseColumn[];
  readonly decoration?: BaseDecoration | undefined;
  readonly canMutate: boolean;
  readonly onMutateView: (req: BaseViewMutateRequest) => Promise<void> | void;
}

/** A toolbar trigger: no frame until hovered; an active one (a filter, sort or group in force) takes the selected fill. */
function toolbarTriggerClass(active: boolean): string {
  return `h-7 shrink-0 flex-row items-center gap-1.5 rounded-md px-2 ${active ? "bg-selected" : "hover:bg-hover"}`;
}

function ToolbarTriggerLabel(props: { readonly active: boolean; readonly children: string }) {
  return <Text class={`max-w-48 truncate text-xs font-medium ${props.active ? "text-ink" : "text-muted"}`}>{props.children}</Text>;
}

function updateActiveView(ctx: ToolbarViewCtx, nextView: BaseViewConfig): void {
  if (!ctx.canMutate) return;
  void Promise.resolve(
    ctx.onMutateView({
      id: ctx.noteId,
      sheetId: ctx.sheetId,
      op: "update",
      viewId: ctx.activeView.id,
      view: nextView,
    }),
  );
}

/** `+ View` popover creating a named Table, Board, Gallery, or Timeline view. */
export function AddViewPopover(props: {
  readonly noteId: NoteId;
  readonly sheetId: string;
  readonly disabled?: boolean | undefined;
  readonly onMutateView: (req: BaseViewMutateRequest) => Promise<void> | void;
  readonly onCreatedView?: ((viewId: string) => void) | undefined;
}) {
  const open = signal(false);
  const name = signal("");
  const kind = signal<BaseViewKind>("table");

  const submit = () => {
    if (props.disabled === true) return;
    const k = untracked(kind);
    const viewName = untracked(name).trim() || baseViewLabel(k);
    const id = `v_${k}_${Date.now().toString(36).slice(-4)}`;
    void Promise.resolve(
      props.onMutateView({
        id: props.noteId,
        sheetId: props.sheetId,
        op: "add",
        view: { id, name: viewName, kind: k },
      }),
    ).then(() => {
      open.set(false);
      name.set("");
      props.onCreatedView?.(id);
    });
  };

  return (
    <Popover
      open={open()}
      onOpenChange={(e) => open.set(e.open)}
      placement="bottom"
      align="start"
      offset={4}
      popupClass="w-64 gap-2 rounded-lg border border-line bg-elevated p-2.5 shadow-float"
      trigger={
        <View
          role="button"
          testID="base-add-view"
          accessibilityLabel={t("web.note.base.addView")}
          tooltip={<Bubble text={t("web.note.base.addView")} />}
          class="size-6 items-center justify-center rounded-md hover:bg-hover"
        >
          <Icon name="add" size={12} tone="muted" />
        </View>
      }
    >
      <View class="gap-2">
        <Input
          autoFocus
          value={name()}
          placeholder={t("web.note.base.addView")}
          onChange={(e) => name.set(e.value)}
          onSubmit={submit}
          class="h-7 w-full rounded-sm border border-line bg-page px-2 text-xs text-ink"
        />
        <View class="flex-row flex-wrap gap-1">
          <Each of={BaseViewKindValues} key={(k) => k}>
            {(k) => (
              <View
                role="button"
                onPress={() => kind.set(k())}
                class={`h-6 flex-row items-center gap-1 rounded-sm border px-2 ${
                  kind() === k() ? "border-focus bg-selected" : "border-line bg-page hover:bg-hover"
                }`}
              >
                <Icon name={baseViewIcon(k())} size={11} tone={kind() === k() ? "accent" : "muted"} />
                <Text class="text-2xs text-ink">{baseViewLabel(k())}</Text>
              </View>
            )}
          </Each>
        </View>
        <View class="flex-row justify-end">
          <Button size="compact" tone="primary" onPress={submit}>
            {t("web.note.base.addView")}
          </Button>
        </View>
      </View>
    </Popover>
  );
}

/** Structured `Filter` popover with `AND` / `OR` conjunction and per-rule column/op/value controls. */
export function BaseFilterPopover(props: ToolbarViewCtx) {
  type FilterConjunction = NonNullable<BaseViewConfig["filterGroup"]>["conjunction"];
  const open = signal(false);
  const rules = (): readonly BaseFilterRule[] => props.activeView.filterGroup?.rules ?? props.activeView.filters ?? [];
  const conjunction = (): FilterConjunction => props.activeView.filterGroup?.conjunction ?? "and";

  const commitRules = (nextConjunction: FilterConjunction, nextRules: readonly BaseFilterRule[]) => {
    updateActiveView(props, {
      ...props.activeView,
      filters: [...nextRules],
      filterGroup: { conjunction: nextConjunction, rules: [...nextRules] },
    });
  };

  const addRule = () => {
    const col = props.columns[0];
    if (col === undefined) return;
    commitRules(conjunction(), [...rules(), { columnId: col.id, op: "contains", value: "" }]);
  };

  return (
    <Popover
      open={open()}
      onOpenChange={(e) => open.set(e.open)}
      placement="bottom"
      align="start"
      offset={4}
      popupClass="w-96 max-h-80 gap-2 overflow-y-auto rounded-lg border border-line bg-elevated p-2.5 shadow-float"
      trigger={
        <View role="button" testID="base-toolbar-filter" class={toolbarTriggerClass(rules().length > 0)}>
          <Icon name="filter" size={12} tone={rules().length > 0 ? "accent" : "muted"} />
          <ToolbarTriggerLabel active={rules().length > 0}>
            {rules().length > 0 ? t("web.note.base.filterSummary", { n: rules().length }) : t("web.note.base.toolbarFilter")}
          </ToolbarTriggerLabel>
        </View>
      }
    >
      <View testID="base-filter-popover" class="gap-2">
        <View class="flex-row items-center justify-between">
          <If when={rules().length >= 2} else={<View />}>
            <View class="flex-row items-center gap-1">
              <View
                role="button"
                testID="base-filter-conjunction-and"
                onPress={() => commitRules("and", rules())}
                class={`h-6 items-center justify-center rounded-sm border px-2 ${
                  conjunction() === "and" ? "border-focus bg-selected" : "border-line bg-page hover:bg-hover"
                }`}
              >
                <Text class="text-2xs font-medium text-ink">{t("web.note.base.conjunctionAnd")}</Text>
              </View>
              <View
                role="button"
                testID="base-filter-conjunction-or"
                onPress={() => commitRules("or", rules())}
                class={`h-6 items-center justify-center rounded-sm border px-2 ${
                  conjunction() === "or" ? "border-focus bg-selected" : "border-line bg-page hover:bg-hover"
                }`}
              >
                <Text class="text-2xs font-medium text-ink">{t("web.note.base.conjunctionOr")}</Text>
              </View>
            </View>
          </If>
          <Button size="compact" tone="plain" icon="add" testID="base-filter-add-rule" onPress={addRule}>
            {t("web.note.base.addFilterRule")}
          </Button>
        </View>

        <If when={rules().length > 0} else={<Text class="text-xs text-faint">{t("web.note.base.noFilters")}</Text>}>
          <View class="gap-1.5">
            <Each of={rules()} key={(_, idx) => String(idx)}>
              {(rule, idx) => (
                <View class="flex-row items-center gap-1">
                  <View
                    role="button"
                    onPress={() => {
                      const colIdx = props.columns.findIndex((c) => c.id === rule().columnId);
                      const nextCol = props.columns[(colIdx + 1) % props.columns.length];
                      if (nextCol === undefined) return;
                      const next = rules().map((r, i) => (i === idx() ? { ...r, columnId: nextCol.id } : r));
                      commitRules(conjunction(), next);
                    }}
                    class="h-6 max-w-24 shrink-0 items-center justify-center rounded-sm border border-line bg-page px-1.5 hover:bg-hover"
                  >
                    <Text class="truncate text-2xs text-ink">{props.columns.find((c) => c.id === rule().columnId)?.name ?? rule().columnId}</Text>
                  </View>
                  <View
                    role="button"
                    onPress={() => {
                      const opIdx = BaseFilterOpValues.indexOf(rule().op);
                      const nextOp: BaseFilterOp = BaseFilterOpValues[(opIdx + 1) % BaseFilterOpValues.length] ?? "eq";
                      const next = rules().map((r, i) => (i === idx() ? { ...r, op: nextOp } : r));
                      commitRules(conjunction(), next);
                    }}
                    class="h-6 shrink-0 items-center justify-center rounded-sm border border-line bg-page px-1.5 hover:bg-hover"
                  >
                    <Text class="font-mono text-2xs text-muted">{rule().op}</Text>
                  </View>
                  <Input
                    value={rule().value ?? ""}
                    onChange={(e) => {
                      const next = rules().map((r, i) => (i === idx() ? { ...r, value: e.value } : r));
                      commitRules(conjunction(), next);
                    }}
                    class="h-6 min-w-0 flex-1 rounded-sm border border-line bg-page px-1.5 text-xs text-ink"
                  />
                  <View
                    role="button"
                    accessibilityLabel={t("web.base.chips.remove")}
                    tooltip={<Bubble text={t("web.base.chips.remove")} />}
                    onPress={() =>
                      commitRules(
                        conjunction(),
                        rules().filter((_, i) => i !== idx()),
                      )
                    }
                    class="size-6 items-center justify-center rounded-sm hover:bg-hover"
                  >
                    <Icon name="close" size={11} tone="muted" />
                  </View>
                </View>
              )}
            </Each>
          </View>
        </If>
      </View>
    </Popover>
  );
}

/** Multi-column `Sort` popover. */
export function BaseSortPopover(props: ToolbarViewCtx) {
  const open = signal(false);
  const sorts = (): readonly BaseSortRule[] => props.activeView.sorts ?? [];
  const sortSummary = (): string => {
    const first = sorts()[0];
    const col = first === undefined ? undefined : props.columns.find((c) => c.id === first.columnId);
    if (first === undefined || col === undefined) return t("web.note.base.toolbarSort");
    if (sorts().length > 1) return t("web.note.base.sortCount", { n: sorts().length });
    return t("web.note.base.sortSummary", { field: col.name, dir: first.desc ? t("web.note.base.sortDesc") : t("web.note.base.sortAsc") });
  };

  const commitSorts = (next: readonly BaseSortRule[]) => {
    updateActiveView(props, { ...props.activeView, sorts: [...next] });
  };

  const addSort = () => {
    const col = props.columns.find((c) => !sorts().some((s) => s.columnId === c.id)) ?? props.columns[0];
    if (col === undefined) return;
    commitSorts([...sorts(), { columnId: col.id, desc: false }]);
  };

  return (
    <Popover
      open={open()}
      onOpenChange={(e) => open.set(e.open)}
      placement="bottom"
      align="start"
      offset={4}
      popupClass="w-80 max-h-72 gap-2 overflow-y-auto rounded-lg border border-line bg-elevated p-2.5 shadow-float"
      trigger={
        <View role="button" testID="base-toolbar-sort" class={toolbarTriggerClass(sorts().length > 0)}>
          <Icon name={sorts().length === 1 && sorts()[0]?.desc === true ? "moveDown" : "moveUp"} size={12} tone={sorts().length > 0 ? "accent" : "muted"} />
          <ToolbarTriggerLabel active={sorts().length > 0}>{sortSummary()}</ToolbarTriggerLabel>
        </View>
      }
    >
      <View testID="base-sort-popover" class="gap-2">
        <View class="flex-row items-center justify-between">
          <Text class="text-xs font-semibold text-ink">{t("web.note.base.toolbarSort")}</Text>
          <Button size="compact" tone="plain" icon="add" testID="base-sort-add-rule" onPress={addSort}>
            {t("web.note.base.addSortRule")}
          </Button>
        </View>
        <If when={sorts().length > 0} else={<Text class="text-xs text-faint">{t("web.note.base.noSorts")}</Text>}>
          <View class="gap-1.5">
            <Each of={sorts()} key={(s) => s.columnId}>
              {(rule, idx) => (
                <View class="flex-row items-center gap-1.5">
                  <View
                    role="button"
                    onPress={() => {
                      const cur = props.columns.findIndex((c) => c.id === rule().columnId);
                      const nextCol = props.columns[(cur + 1) % props.columns.length];
                      if (nextCol === undefined) return;
                      commitSorts(sorts().map((s, i) => (i === idx() ? { ...s, columnId: nextCol.id } : s)));
                    }}
                    class="h-6 min-w-0 flex-1 justify-center rounded-sm border border-line bg-page px-2 hover:bg-hover"
                  >
                    <Text class="truncate text-xs text-ink">{props.columns.find((c) => c.id === rule().columnId)?.name ?? rule().columnId}</Text>
                  </View>
                  <View
                    role="button"
                    onPress={() => commitSorts(sorts().map((s, i) => (i === idx() ? { ...s, desc: !s.desc } : s)))}
                    class="h-6 shrink-0 items-center justify-center rounded-sm border border-line bg-page px-2 hover:bg-hover"
                  >
                    <Text class="text-2xs text-ink">{rule().desc ? t("web.note.base.descending") : t("web.note.base.ascending")}</Text>
                  </View>
                  <View
                    role="button"
                    accessibilityLabel={t("web.base.chips.remove")}
                    tooltip={<Bubble text={t("web.base.chips.remove")} />}
                    onPress={() => commitSorts(sorts().filter((_, i) => i !== idx()))}
                    class="size-6 items-center justify-center rounded-sm hover:bg-hover"
                  >
                    <Icon name="close" size={11} tone="muted" />
                  </View>
                </View>
              )}
            </Each>
          </View>
        </If>
      </View>
    </Popover>
  );
}

/** `Group` + `hideEmptyGroups` popover. */
export function BaseGroupPopover(props: ToolbarViewCtx) {
  const open = signal(false);
  const groupCols = () => props.columns.filter((c) => c.kind === "select" || c.kind === "multiSelect" || c.kind === "text");
  const hasGroup = () => (props.activeView.groupBy ?? "") !== "";
  const groupSummary = (): string => {
    const col = props.columns.find((c) => c.id === props.activeView.groupBy);
    return col === undefined ? t("web.note.base.toolbarGroup") : t("web.note.base.groupSummary", { field: col.name });
  };

  return (
    <Popover
      open={open()}
      onOpenChange={(e) => open.set(e.open)}
      placement="bottom"
      align="start"
      offset={4}
      popupClass="w-60 gap-2 rounded-lg border border-line bg-elevated p-2.5 shadow-float"
      trigger={
        <View role="button" testID="base-toolbar-group" class={toolbarTriggerClass(hasGroup())}>
          <Icon name="catalog" size={12} tone={hasGroup() ? "accent" : "muted"} />
          <ToolbarTriggerLabel active={hasGroup()}>{groupSummary()}</ToolbarTriggerLabel>
        </View>
      }
    >
      <View class="gap-1.5">
        <View
          role="button"
          onPress={() => {
            const { groupBy: _removed, ...rest } = props.activeView;
            updateActiveView(props, rest);
          }}
          class="h-6 flex-row items-center justify-between rounded-sm px-2 hover:bg-hover"
        >
          <Text class="text-xs text-faint">{t("web.base.form.unset")}</Text>
          <If when={!hasGroup()}>
            <Icon name="check" size={12} tone="accent" />
          </If>
        </View>
        <Each of={groupCols()} key={(c) => c.id}>
          {(c) => (
            <View
              role="button"
              onPress={() => updateActiveView(props, { ...props.activeView, groupBy: c().id })}
              class="h-6 flex-row items-center justify-between rounded-sm px-2 hover:bg-hover"
            >
              <Text class="truncate text-xs text-ink">{c().name}</Text>
              <If when={props.activeView.groupBy === c().id}>
                <Icon name="check" size={12} tone="accent" />
              </If>
            </View>
          )}
        </Each>
        <View class="border-t border-line pt-1.5">
          <View class="h-6 flex-row items-center gap-2 px-2">
            <Checkbox
              label={t("web.note.base.hideEmptyGroups")}
              checked={props.activeView.hideEmptyGroups === true}
              onChange={(checked) => updateActiveView(props, { ...props.activeView, hideEmptyGroups: checked })}
            />
            <Text class="text-xs text-ink">{t("web.note.base.hideEmptyGroups")}</Text>
          </View>
        </View>
      </View>
    </Popover>
  );
}

/** `Fields` visibility popover, plus the table's row height, the cards' empty fields, or the gallery's card settings for the shown view. */
export function BaseFieldsPopover(
  props: ToolbarViewCtx & {
    /** The kind on screen, which can run ahead of `activeView.kind` while a switch is saving. */
    readonly viewKind: BaseViewKind;
  },
) {
  const open = signal(false);
  const hiddenSet = () => new Set(props.activeView.hiddenColumns ?? []);

  const toggleColumn = (colId: string) => {
    const cur = new Set(hiddenSet());
    if (cur.has(colId)) cur.delete(colId);
    else cur.add(colId);
    updateActiveView(props, { ...props.activeView, hiddenColumns: [...cur] });
  };

  const updateGallery = (patch: Partial<BaseGalleryConfig>) => {
    updateActiveView(props, {
      ...props.activeView,
      gallery: { ...props.activeView.gallery, ...patch },
    });
  };

  const mediaCols = () => props.columns.filter((c) => c.kind === "media");

  return (
    <Popover
      open={open()}
      onOpenChange={(e) => open.set(e.open)}
      placement="bottom"
      align="end"
      offset={4}
      popupClass="w-72 max-h-96 gap-2.5 overflow-y-auto rounded-lg border border-line bg-elevated p-2.5 shadow-float"
      trigger={
        <View role="button" testID="base-toolbar-fields" class={toolbarTriggerClass(false)}>
          <Icon name="settings" size={12} tone="muted" />
          <ToolbarTriggerLabel active={false}>{t("web.note.base.toolbarFields")}</ToolbarTriggerLabel>
        </View>
      }
    >
      <View class="gap-2.5">
        <If when={props.viewKind === "table"}>
          <View class="gap-1.5 border-b border-line pb-2.5">
            <Text class="text-2xs font-semibold text-muted">{t("web.note.base.rowHeight")}</Text>
            <Segmented
              block
              testid="base-row-density"
              label={t("web.note.base.rowHeight")}
              value={props.activeView.rowDensity ?? "default"}
              onChange={(d: BaseRowDensity) => updateActiveView(props, { ...props.activeView, rowDensity: d })}
              options={BaseRowDensityValues.map((d) => ({ value: d, label: rowDensityLabel(d) }))}
            />
          </View>
        </If>
        <View class="gap-1">
          <Text class="text-2xs font-semibold text-muted">{t("web.note.base.toolbarFields")}</Text>
          <Scroll class="max-h-64" contentClass="gap-0.5">
            <Each of={props.columns} key={(col) => col.id}>
              {(col) => (
                // The design Checkbox is the box only: its label is what a screen reader says, so the name is drawn beside it.
                <View class="h-6 flex-row items-center gap-2 px-0.5">
                  <Checkbox
                    label={col().name}
                    checked={!hiddenSet().has(col().id)}
                    disabled={col().isPrimary === true}
                    onChange={() => toggleColumn(col().id)}
                  />
                  <Text class={`min-w-0 flex-1 truncate text-xs ${col().isPrimary === true ? "text-muted" : "text-ink"}`}>{col().name}</Text>
                </View>
              )}
            </Each>
          </Scroll>
        </View>

        <If when={props.viewKind === "board" || props.viewKind === "gallery"}>
          <View class="border-t border-line pt-2">
            <View class="h-6 flex-row items-center gap-2 px-0.5">
              <Checkbox
                testid="base-show-empty-fields"
                label={t("web.note.base.showEmptyFields")}
                checked={props.activeView.showEmptyFields === true}
                onChange={(checked) => updateActiveView(props, { ...props.activeView, showEmptyFields: checked })}
              />
              <Text class="text-xs text-ink">{t("web.note.base.showEmptyFields")}</Text>
            </View>
          </View>
        </If>

        <If when={props.activeView.kind === "gallery"}>
          <View class="gap-1.5 border-t border-line pt-2">
            <Text class="text-2xs font-semibold text-muted">{t("web.note.base.gallerySettings")}</Text>
            <If when={mediaCols().length > 0}>
              <View class="flex-row flex-wrap items-center gap-1">
                <Text class="text-2xs text-muted">{t("web.note.base.coverColumn")}</Text>
                <Each of={mediaCols()} key={(mc) => mc.id}>
                  {(mc) => (
                    <View
                      role="button"
                      onPress={() => updateGallery({ coverColumnId: mc().id })}
                      class={`h-6 items-center justify-center rounded-sm border px-1.5 ${
                        props.activeView.gallery?.coverColumnId === mc().id ? "border-focus bg-selected" : "border-line bg-page hover:bg-hover"
                      }`}
                    >
                      <Text class="text-2xs text-ink">{mc().name}</Text>
                    </View>
                  )}
                </Each>
              </View>
            </If>
            <View class="flex-row flex-wrap items-center gap-1">
              <Text class="text-2xs text-muted">{t("web.note.base.aspectRatio")}</Text>
              <Each
                of={
                  [
                    { value: "2:3", label: t("web.note.base.aspect2x3") },
                    { value: "16:9", label: t("web.note.base.aspect16x9") },
                    { value: "1:1", label: t("web.note.base.aspect1x1") },
                    { value: "auto", label: t("web.note.base.aspectAuto") },
                  ] as const
                }
                key={(opt) => opt.value}
              >
                {(opt) => (
                  <View
                    role="button"
                    onPress={() => updateGallery({ aspectRatio: opt().value })}
                    class={`h-6 items-center justify-center rounded-sm border px-1.5 ${
                      (props.activeView.gallery?.aspectRatio ?? "16:9") === opt().value ? "border-focus bg-selected" : "border-line bg-page hover:bg-hover"
                    }`}
                  >
                    <Text class="text-2xs text-ink">{opt().label}</Text>
                  </View>
                )}
              </Each>
            </View>
            <View class="flex-row flex-wrap items-center gap-1">
              <Text class="text-2xs text-muted">{t("web.note.base.cardFit")}</Text>
              <Each
                of={
                  [
                    { value: "cover", label: t("web.note.base.fitCover") },
                    { value: "contain", label: t("web.note.base.fitContain") },
                  ] as const
                }
                key={(opt) => opt.value}
              >
                {(opt) => (
                  <View
                    role="button"
                    onPress={() => updateGallery({ fit: opt().value })}
                    class={`h-6 items-center justify-center rounded-sm border px-1.5 ${
                      (props.activeView.gallery?.fit ?? "cover") === opt().value ? "border-focus bg-selected" : "border-line bg-page hover:bg-hover"
                    }`}
                  >
                    <Text class="text-2xs text-ink">{opt().label}</Text>
                  </View>
                )}
              </Each>
            </View>
          </View>
        </If>
      </View>
    </Popover>
  );
}
