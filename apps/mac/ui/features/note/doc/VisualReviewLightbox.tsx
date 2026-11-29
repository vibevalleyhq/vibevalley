import { computed, effect, Image, keymap, PanResponder, Scroll, signal, Text, untracked, View, windowSize, type ViewRef } from "nsh";
import { Dialog as Base } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { BaseColumn, BaseRow, Issue, IssueId, MediaAnnotation, NoteId } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { dialogDimensions, useModalOverlay } from "../../../design/Dialog";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { fadeAnimation } from "../../../design/motion";
import { Segmented } from "../../../design/Segmented";
import { Slider } from "../../../design/Slider";
import { baseCellAsText, findSelectOption, optionToneLook } from "../views/baseModel";
import { MediaAnnotationOverlay } from "./MediaAnnotationOverlay";
import { useResolvedNoteMediaSrc } from "./resolveMediaSrc";

export interface VisualReviewRowData {
  readonly row: BaseRow;
  readonly problemText: string;
  readonly solutionText: string;
  readonly moduleText: string;
  readonly statusLabel: string;
  readonly statusColor?: string | undefined;
  readonly beforeSrc: string;
  readonly proposedSrc: string;
  readonly afterSrc: string;
  readonly beforeLabel: string;
  readonly proposedLabel: string;
  readonly afterLabel: string;
}

function matchColumn(columns: readonly BaseColumn[], kind: BaseColumn["kind"], patterns: readonly RegExp[]): BaseColumn | undefined {
  const candidates = columns.filter((c) => c.kind === kind);
  for (const re of patterns) {
    const hit = candidates.find((c) => re.test(c.id) || re.test(c.name));
    if (hit) return hit;
  }
  return undefined;
}

/** Extracts problem, solution, module, status, and Before/Proposed/After media slots from a Base row. */
function extractVisualReviewRow(row: BaseRow, columns: readonly BaseColumn[]): VisualReviewRowData {
  const issueCol = matchColumn(columns, "text", [/^c_issue$/iu, /issue|problem|title|bug|问题|标题/iu]) ?? columns.find((c) => c.kind === "text");
  const solutionCol =
    matchColumn(columns, "text", [/^c_solution$/iu, /solution|fix|proposal|解法|建议/iu]) ?? columns.find((c) => c.kind === "text" && c.id !== issueCol?.id);
  const moduleCol =
    columns.find((c) => (c.kind === "select" || c.kind === "text") && (/^c_module$/iu.test(c.id) || /module|area|模块/iu.test(c.name))) ?? undefined;
  const statusCol =
    matchColumn(columns, "select", [/^c_status$/iu, /status|state|状态/iu]) ?? columns.find((c) => c.kind === "select" && c.id !== moduleCol?.id);

  const mediaCols = columns.filter((c) => c.kind === "media");
  const beforeCol = matchColumn(columns, "media", [/^c_before$/iu, /before|现状/iu]) ?? (mediaCols.length >= 2 ? mediaCols.at(0) : undefined);
  const proposedCol = matchColumn(columns, "media", [/^c_proposed$/iu, /proposed|mock|design|建议/iu]) ?? (mediaCols.length >= 3 ? mediaCols.at(1) : undefined);
  const afterCol =
    matchColumn(columns, "media", [/^c_after$/iu, /after|verified|改后|验收/iu]) ??
    (mediaCols.length >= 3 ? mediaCols.at(2) : mediaCols.length === 2 ? mediaCols.at(1) : mediaCols.at(0));

  const rawModule = moduleCol ? baseCellAsText(row.cells[moduleCol.id]).trim() : "";
  const moduleOpt = moduleCol && moduleCol.kind === "select" ? findSelectOption(moduleCol, rawModule) : undefined;
  const rawStatus = statusCol ? baseCellAsText(row.cells[statusCol.id]).trim() : "";
  const statusOpt = statusCol ? findSelectOption(statusCol, rawStatus) : undefined;

  return {
    row,
    problemText: issueCol ? baseCellAsText(row.cells[issueCol.id]).trim() : row.id,
    solutionText: solutionCol ? baseCellAsText(row.cells[solutionCol.id]).trim() : "",
    moduleText: moduleOpt?.label ?? rawModule,
    statusLabel: statusOpt?.label ?? rawStatus,
    statusColor: statusOpt?.color,
    beforeSrc: beforeCol ? baseCellAsText(row.cells[beforeCol.id]).trim() : "",
    proposedSrc: proposedCol ? baseCellAsText(row.cells[proposedCol.id]).trim() : "",
    afterSrc: afterCol ? baseCellAsText(row.cells[afterCol.id]).trim() : "",
    beforeLabel: beforeCol?.name || t("web.note.doc.reviewDefaultColBefore"),
    proposedLabel: proposedCol?.name || t("web.note.doc.reviewDefaultColProposed"),
    afterLabel: afterCol?.name || t("web.note.doc.reviewDefaultColAfter"),
  };
}

function ReviewStagePanel(props: {
  readonly scopeId: string;
  readonly stageKey: "before" | "proposed" | "after";
  readonly label: string;
  readonly rawSrc: string;
  readonly noteId: NoteId | undefined;
  readonly annotations: readonly MediaAnnotation[];
  readonly issues?: readonly Issue[] | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
}) {
  const resolved = useResolvedNoteMediaSrc(
    () => props.rawSrc,
    () => props.noteId,
  );
  const src = computed(() => resolved() ?? (props.rawSrc.trim() !== "" ? props.rawSrc.trim() : undefined));
  const bounds = signal({ width: 0, height: 0 });
  const natural = signal<{ readonly src: string; readonly width: number; readonly height: number } | undefined>(undefined);

  effect(() => {
    const s = src();
    if (!s) {
      natural.set(undefined);
      return;
    }
    let active = true;
    void Image.getSize(s).then(
      (sz) => active && natural.set({ src: s, width: sz.width, height: sz.height }),
      () => active && natural.set(undefined),
    );
    return () => {
      active = false;
    };
  });

  const stageAnns = computed(() => {
    if (props.stageKey === "before") return props.annotations.filter((a) => a.side === "before");
    if (props.stageKey === "after") return props.annotations.filter((a) => a.side !== "before");
    return [];
  });

  const accentClass = () => (props.stageKey === "after" ? "text-ok-ink" : props.stageKey === "proposed" ? "text-water" : "text-muted");

  return (
    <View testID={`visual-review-stage-${props.stageKey}`} class="min-w-0 flex-1 overflow-hidden rounded-lg border border-line bg-side">
      <View class="flex-row items-center justify-between gap-2 border-b border-line bg-page px-3 py-1.5">
        <Text class={`truncate text-xs font-semibold ${accentClass()}`}>{props.label}</Text>
      </View>
      <View
        onLayout={(e) => bounds.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
        class="relative h-96 w-full items-center justify-center overflow-hidden bg-page p-2"
      >
        <If
          when={src()}
          else={
            <View class="items-center gap-1.5">
              <Icon name="image" size={22} tone="faint" />
              <Text class="text-xs text-faint">{t("web.note.doc.reviewEmptyStage")}</Text>
            </View>
          }
        >
          {(url) => (
            <>
              <Image testID={`visual-review-img-${props.stageKey}`} src={url()} accessibilityLabel={props.label} class="h-full w-full object-contain" />
              <If when={stageAnns().length > 0}>
                <MediaAnnotationOverlay
                  scopeId={`${props.scopeId}-${props.stageKey}`}
                  annotations={stageAnns()}
                  containerWidth={bounds().width > 0 ? bounds().width : 360}
                  containerHeight={bounds().height > 0 ? bounds().height : 384}
                  naturalWidth={natural()?.src === url() ? natural()?.width : undefined}
                  naturalHeight={natural()?.src === url() ? natural()?.height : undefined}
                  showOverlay
                  unresolvedOnly={false}
                  editable={false}
                  issues={props.issues}
                  onOpenIssue={props.onOpenIssue}
                />
              </If>
            </>
          )}
        </If>
      </View>
    </View>
  );
}

function ReviewSliderStage(props: {
  readonly scopeId: string;
  readonly beforeRaw: string;
  readonly afterRaw: string;
  readonly beforeLabel: string;
  readonly afterLabel: string;
  readonly noteId: NoteId | undefined;
  readonly annotations: readonly MediaAnnotation[];
  readonly issues?: readonly Issue[] | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
}) {
  const split = signal(50);
  const stageWidth = signal(0);
  const stageHeight = signal(0);
  let stageRef: ViewRef | undefined;
  let stageLeft = 0;
  let stageSpan = 0;

  const resolvedBefore = useResolvedNoteMediaSrc(
    () => props.beforeRaw,
    () => props.noteId,
  );
  const resolvedAfter = useResolvedNoteMediaSrc(
    () => props.afterRaw,
    () => props.noteId,
  );
  const beforeSrc = computed(() => resolvedBefore() ?? (props.beforeRaw.trim() !== "" ? props.beforeRaw.trim() : undefined));
  const afterSrc = computed(() => resolvedAfter() ?? (props.afterRaw.trim() !== "" ? props.afterRaw.trim() : undefined));

  const emitAtX = (pageX: number) => {
    const w = stageSpan > 0 ? stageSpan : untracked(stageWidth);
    if (w <= 0) return;
    const next = Math.round(Math.min(1, Math.max(0, (pageX - stageLeft) / w)) * 100);
    if (next !== untracked(split)) split.set(next);
  };

  const refreshBounds = (after?: () => void) => {
    void stageRef?.measure().then(
      (measured) => {
        if (measured) {
          stageLeft = measured.pagePosition.x;
          stageSpan = measured.bounds.size.width;
          after?.();
        }
      },
      () => {},
    );
  };

  const pan = PanResponder.create({
    onStartShouldSetPanResponder: () => true,
    onMoveShouldSetPanResponder: () => true,
    onPanResponderGrant: (_e, g) => {
      if (stageSpan > 0) emitAtX(g.x0);
      refreshBounds(() => emitAtX(g.x0));
    },
    onPanResponderMove: (_e, g) => {
      emitAtX(g.moveX);
    },
  });

  const effectiveWidth = () => (stageWidth() > 0 ? stageWidth() : 720);
  const clipWidth = () => Math.round((split() / 100) * effectiveWidth());

  return (
    <View testID="visual-review-slider" class="gap-2.5">
      <View
        ref={(el) => {
          stageRef = el;
        }}
        {...pan.panHandlers}
        testID="visual-review-slider-stage"
        onLayout={(e) => {
          stageWidth.set(e.bounds.size.width);
          stageHeight.set(e.bounds.size.height);
          refreshBounds();
        }}
        class="relative h-96 w-full overflow-hidden rounded-lg border border-line bg-side"
      >
        <If
          when={afterSrc()}
          else={
            <View class="absolute inset-0 items-center justify-center gap-1.5">
              <Icon name="image" size={22} tone="faint" />
              <Text class="text-xs text-faint">{t("web.note.doc.reviewEmptyStage")}</Text>
            </View>
          }
        >
          {(url) => (
            <Image
              testID="visual-review-slider-after"
              src={url()}
              accessibilityLabel={props.afterLabel}
              class="absolute inset-0 h-full w-full object-contain"
            />
          )}
        </If>

        <View testID="visual-review-slider-clip" class="absolute top-0 bottom-0 left-0 overflow-hidden" style={{ width: clipWidth() }}>
          <View class="relative h-full" style={{ width: effectiveWidth() }}>
            <If when={beforeSrc()}>
              {(url) => (
                <Image
                  testID="visual-review-slider-before"
                  src={url()}
                  accessibilityLabel={props.beforeLabel}
                  class="absolute inset-0 h-full w-full object-contain"
                />
              )}
            </If>
          </View>
        </View>

        <View class="pointer-events-none absolute top-0 bottom-0 w-0.5 bg-paper shadow-raise" style={{ left: Math.max(0, clipWidth() - 1) }}>
          <View class="absolute top-1/2 -left-3 -mt-3 size-6 items-center justify-center rounded-full border border-line bg-elevated shadow-float">
            <Icon name="diff" size={12} tone="ink" />
          </View>
        </View>

        <View class="pointer-events-none absolute top-2.5 left-2.5 rounded-sm border border-line bg-elevated/90 px-2 py-0.5">
          <Text class="text-2xs font-semibold text-ink">{props.beforeLabel}</Text>
        </View>
        <View class="pointer-events-none absolute top-2.5 right-2.5 rounded-sm border border-line bg-elevated/90 px-2 py-0.5">
          <Text class="text-2xs font-semibold text-ok-ink">{props.afterLabel}</Text>
        </View>

        <If when={props.annotations.length > 0}>
          <MediaAnnotationOverlay
            scopeId={`${props.scopeId}-slider`}
            annotations={props.annotations}
            containerWidth={stageWidth() > 0 ? stageWidth() : 720}
            containerHeight={stageHeight() > 0 ? stageHeight() : 384}
            showOverlay
            unresolvedOnly={false}
            editable={false}
            issues={props.issues}
            onOpenIssue={props.onOpenIssue}
          />
        </If>
      </View>

      <View class="flex-row items-center gap-3 px-1">
        <View class="min-w-0 flex-1">
          <Slider label={t("web.note.doc.reviewModeSlider")} min={0} max={100} value={split()} onChange={(v) => split.set(v)} />
        </View>
        <View class="flex-row items-center gap-1">
          <Each of={[25, 50, 75] as const} key={(p) => String(p)}>
            {(pct) => (
              <Button size="compact" tone={split() === pct() ? "primary" : "quiet"} onPress={() => split.set(pct())}>
                {`${pct()}%`}
              </Button>
            )}
          </Each>
        </View>
      </View>
    </View>
  );
}

/** Row-level 3-stage visual compare Lightbox for embedded review Bases and Base media cells. */
export function VisualReviewLightbox(props: {
  readonly rows: readonly BaseRow[];
  readonly columns: readonly BaseColumn[];
  readonly rowIndex: number | undefined;
  readonly noteId?: NoteId | undefined;
  readonly annotationsByRowId?: ReadonlyMap<string, readonly MediaAnnotation[]> | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly onRowIndex: (next: number | undefined) => void;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
}) {
  const isOpen = computed(() => props.rowIndex !== undefined && props.rows.length > 0);
  useModalOverlay(isOpen);

  const mode = signal<"side" | "slider">("side");
  const dims = computed(() => dialogDimensions("xl", "fixed", windowSize()));

  const safeIndex = computed(() => {
    const idx = props.rowIndex;
    if (idx === undefined || props.rows.length === 0) return undefined;
    return Math.max(0, Math.min(props.rows.length - 1, idx));
  });

  const activeData = computed((): VisualReviewRowData | undefined => {
    const idx = safeIndex();
    if (idx === undefined) return undefined;
    const row = props.rows.at(idx);
    return row ? extractVisualReviewRow(row, props.columns) : undefined;
  });

  const step = (delta: number) => {
    const idx = untracked(safeIndex);
    const total = props.rows.length;
    if (idx === undefined || total <= 1) return;
    props.onRowIndex((idx + delta + total) % total);
  };

  effect(() => {
    if (!isOpen()) return;
    return keymap.bind(
      {
        up: () => step(-1),
        down: () => step(1),
      },
      { when: "always" },
    );
  });

  const activeAnnotations = computed((): readonly MediaAnnotation[] => {
    const d = activeData();
    if (!d) return [];
    return props.annotationsByRowId?.get(d.row.id) ?? [];
  });

  return (
    <Base
      open={isOpen()}
      testID="visual-review-lightbox"
      accessibilityLabel={activeData()?.problemText ?? t("web.note.doc.reviewTemplateTitle")}
      animation={fadeAnimation()}
      onCancel={() => props.onRowIndex(undefined)}
      onOpenChange={(e) => {
        if (!e.open) props.onRowIndex(undefined);
      }}
      backdropClass="bg-scrim"
      class="mx-auto flex-col overflow-hidden rounded-xl border border-line bg-elevated shadow-float"
      style={dims()}
    >
      <If when={activeData()}>
        {(data) => {
          const statusLook = () => optionToneLook(data().statusColor);
          return (
            <>
              <View class="shrink-0 flex-row flex-wrap items-start justify-between gap-3 border-b border-line bg-side px-4 py-3">
                <View class="min-w-0 flex-1 gap-1">
                  <View class="flex-row flex-wrap items-center gap-2">
                    <Text testID="visual-review-counter" class="font-mono text-xs font-medium text-muted tabular-nums">
                      {`${(safeIndex() ?? 0) + 1} / ${props.rows.length}`}
                    </Text>
                    <If when={data().moduleText !== ""}>
                      <View class="rounded-sm border border-line bg-page px-1.5 py-px">
                        <Text class="text-2xs font-medium text-muted">{data().moduleText}</Text>
                      </View>
                    </If>
                    <If when={data().statusLabel !== ""}>
                      <View class={`rounded-sm px-1.5 py-px ${statusLook().bgClass}`}>
                        <Text class={`text-2xs font-medium ${statusLook().textClass}`}>{data().statusLabel}</Text>
                      </View>
                    </If>
                  </View>
                  <Text testID="visual-review-problem" role="header" class="text-sm font-semibold text-ink">
                    {data().problemText}
                  </Text>
                  <If when={data().solutionText !== ""}>
                    <Text testID="visual-review-solution" class="text-xs leading-relaxed text-muted">
                      {`${t("web.note.doc.reviewDefaultColSolution")}: ${data().solutionText}`}
                    </Text>
                  </If>
                </View>

                <View class="shrink-0 flex-row flex-wrap items-center gap-2">
                  <Segmented
                    testid="visual-review-mode"
                    label={t("web.base.compare.modeLabel")}
                    value={mode()}
                    onChange={(next) => mode.set(next)}
                    options={[
                      { value: "side", label: t("web.note.doc.reviewModeSideBySide") },
                      { value: "slider", label: t("web.note.doc.reviewModeSlider") },
                    ]}
                  />
                  <If when={props.rows.length > 1}>
                    <View class="flex-row items-center gap-1">
                      <IconButton icon="previous" size={14} label={t("web.note.doc.reviewPrevRow")} testid="visual-review-prev" onClick={() => step(-1)} />
                      <IconButton icon="next" size={14} label={t("web.note.doc.reviewNextRow")} testid="visual-review-next" onClick={() => step(1)} />
                    </View>
                  </If>
                  <IconButton
                    icon="close"
                    size={14}
                    label={t("web.base.lightbox.close")}
                    testid="visual-review-close"
                    onClick={() => props.onRowIndex(undefined)}
                  />
                </View>
              </View>

              <Scroll class="min-h-0 flex-1" contentClass="p-4">
                <If
                  when={mode() === "side"}
                  else={
                    <ReviewSliderStage
                      scopeId={`vr-${data().row.id}`}
                      beforeRaw={data().beforeSrc}
                      afterRaw={data().afterSrc}
                      beforeLabel={data().beforeLabel}
                      afterLabel={data().afterLabel}
                      noteId={props.noteId}
                      annotations={activeAnnotations()}
                      issues={props.issues}
                      onOpenIssue={props.onOpenIssue}
                    />
                  }
                >
                  <View testID="visual-review-side-by-side" class="flex-row gap-3">
                    <ReviewStagePanel
                      scopeId={`vr-${data().row.id}`}
                      stageKey="before"
                      label={data().beforeLabel}
                      rawSrc={data().beforeSrc}
                      noteId={props.noteId}
                      annotations={activeAnnotations()}
                      issues={props.issues}
                      onOpenIssue={props.onOpenIssue}
                    />
                    <ReviewStagePanel
                      scopeId={`vr-${data().row.id}`}
                      stageKey="proposed"
                      label={data().proposedLabel}
                      rawSrc={data().proposedSrc}
                      noteId={props.noteId}
                      annotations={activeAnnotations()}
                      issues={props.issues}
                      onOpenIssue={props.onOpenIssue}
                    />
                    <ReviewStagePanel
                      scopeId={`vr-${data().row.id}`}
                      stageKey="after"
                      label={data().afterLabel}
                      rawSrc={data().afterSrc}
                      noteId={props.noteId}
                      annotations={activeAnnotations()}
                      issues={props.issues}
                      onOpenIssue={props.onOpenIssue}
                    />
                  </View>
                </If>
              </Scroll>
            </>
          );
        }}
      </If>
    </Base>
  );
}
