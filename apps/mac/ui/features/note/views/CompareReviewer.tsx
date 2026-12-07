import { computed, effect, keymap, PanResponder, signal, Text, untracked, View, type ViewRef } from "nsh";
import { Button as Press, Dialog as Base, Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { BaseCellValue, BaseColumn, BaseRow, ComparePair, MediaAnnotation, NoteId } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { useDesignProbe } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Region } from "../../../design/layout";
import { fadeAnimation } from "../../../design/motion";
import { Segmented } from "../../../design/Segmented";
import { VvResolvedMedia } from "../../../design/VvResolvedMedia";
import { useViewport } from "../../../infra/base/viewport";
import { imageDiffMask } from "../../../infra/rich";
import type { VvImageDiffMask } from "../../../infra/rich.gen";
import { MediaAnnotationOverlay } from "../doc/MediaAnnotationOverlay";
import { useResolvedNoteMediaSrc } from "../doc/resolveMediaSrc";
import { baseCellAsText, findSelectOption, optionToneLook } from "./baseModel";
import { compareShotsOf } from "./CompareShots";

export type CompareMode = "side" | "slider" | "toggle" | "diff";
const MODES: readonly CompareMode[] = ["side", "slider", "toggle", "diff"];
const DIFF_WIDTH = 512;
const ZOOMS = [1, 1.5, 2, 3, 4] as const;

/** What the reviewer writes: cells of one row (a verdict or evidence), or a new finding row. */
export interface CompareReviewWrites {
  readonly setCells: (rowId: string, cells: Readonly<Record<string, BaseCellValue>>) => void;
  /** A new row; `rowId` names it so an annotation can point at it before it exists. */
  readonly addRow: (cells: Readonly<Record<string, BaseCellValue>>, rowId?: string) => void;
}

/** The columns the reviewer reads and writes, found by the acceptance table's fixed ids, else by kind. */
function reviewColumns(columns: readonly BaseColumn[]) {
  const byId = (id: string) => columns.find((c) => c.id === id);
  return {
    compare: byId("c_compare") ?? columns.find((c) => c.kind === "compare"),
    standard: byId("c_standard") ?? columns.find((c) => c.isPrimary === true) ?? columns.find((c) => c.kind === "text"),
    result: byId("c_result"),
    proof: byId("c_proof"),
    kind: byId("c_kind"),
  };
}

const text = (value: string): BaseCellValue => ({ _tag: "text", value });

function Stage(props: {
  readonly src: string | undefined;
  readonly label: string;
  readonly testID: string;
  readonly zoom: number;
  readonly pan: { readonly x: number; readonly y: number };
  readonly overlay?: string | undefined;
}) {
  return (
    <View testID={props.testID} class="relative min-h-0 min-w-0 flex-1 overflow-hidden rounded-lg border border-line bg-side">
      <View class="absolute inset-0" style={{ transform: [{ translateX: props.pan.x }, { translateY: props.pan.y }, { scale: props.zoom }] }}>
        <VvResolvedMedia
          src={() => props.src}
          accessibilityLabel={props.label}
          class="h-full w-full"
          imageClass="object-contain"
          fallback={
            <View class="h-full w-full items-center justify-center gap-1.5">
              <Icon name="image" size={22} tone="faint" />
              <Text class="text-xs text-faint">{t("web.note.compareReview.noBefore")}</Text>
            </View>
          }
        />
        <If when={props.overlay}>
          {(mask) => (
            <View class="pointer-events-none absolute inset-0 opacity-80">
              <VvResolvedMedia
                testID="compare-review-diff-mask"
                src={() => mask()}
                accessibilityLabel={props.label}
                class="h-full w-full"
                imageClass="object-contain"
              />
            </View>
          )}
        </If>
      </View>
      <View class="pointer-events-none absolute top-2 left-2 rounded-sm bg-ink/70 px-1.5 py-px">
        <Text class="text-2xs font-semibold text-paper">{props.label}</Text>
      </View>
    </View>
  );
}

/**
 * The full-screen reviewer of a Base's compare shots: one row at a time, from the first still pending, its groups as
 * tabs and four ways to look (side by side, a slider, hold to toggle, the difference Rust computes). Zoom and pan
 * apply to both sides at once; the keyboard writes the verdict.
 *
 * It closes itself on Esc through its dialog; when a shared layer stack exists, the dialog's `onCancel` is the one
 * place to hand to it.
 */
export function CompareReviewer(props: {
  readonly open: boolean;
  readonly rows: readonly BaseRow[];
  readonly columns: readonly BaseColumn[];
  readonly noteId: NoteId | undefined;
  readonly startRowId?: string | undefined;
  readonly writes: CompareReviewWrites;
  readonly onClose: () => void;
}) {
  const cols = computed(() => reviewColumns(props.columns));
  const reviewable = computed(() => {
    const compareId = cols().compare?.id;
    return compareId === undefined ? [] : props.rows.filter((r) => compareShotsOf(r.cells[compareId]).length > 0);
  });
  const rowId = signal<string | undefined>(undefined);
  const mode = signal<CompareMode>("side");
  const shotLabel = signal<string | undefined>(undefined);
  const zoom = signal(1);
  const pan = signal({ x: 0, y: 0 });
  const split = signal(50);
  const holding = signal(false);
  const editing = signal<"note" | "finding" | undefined>(undefined);
  // `A` draws a box on the after shot; the box drawn waits here for the finding's words.
  const annotating = signal(false);
  const pendingBox = signal<MediaAnnotation | undefined>(undefined);
  const stageSize = signal({ width: 0, height: 0 });
  const afterNatural = signal<{ readonly width: number; readonly height: number } | undefined>(undefined);
  const draft = signal("");

  effect(() => {
    if (!props.open) return;
    const rows = untracked(reviewable);
    const resultId = untracked(cols).result?.id;
    const start =
      props.startRowId ?? rows.find((r) => resultId === undefined || ["", "pending"].includes(baseCellAsText(r.cells[resultId]).trim()))?.id ?? rows[0]?.id;
    rowId.set(start);
    zoom.set(1);
    pan.set({ x: 0, y: 0 });
  });

  const index = computed(() => {
    const id = rowId();
    const at = reviewable().findIndex((r) => r.id === id);
    return at >= 0 ? at : 0;
  });
  const row = computed(() => reviewable().at(index()));
  const shots = computed((): readonly ComparePair[] => {
    const r = row();
    const id = cols().compare?.id;
    return r && id ? compareShotsOf(r.cells[id]) : [];
  });
  const pair = computed(() => shots().find((p) => p.label === shotLabel()) ?? shots()[0]);
  const shotsAll = shots;
  const standard = computed(() => {
    const r = row();
    const id = cols().standard?.id;
    return r && id ? baseCellAsText(r.cells[id]) : (r?.id ?? "");
  });
  const result = computed(() => {
    const r = row();
    const col = cols().result;
    if (!r || !col) return undefined;
    const raw = baseCellAsText(r.cells[col.id]).trim();
    return raw === "" ? undefined : { raw, option: findSelectOption(col, raw) };
  });

  const resolvedBefore = useResolvedNoteMediaSrc(
    () => pair()?.before ?? "",
    () => props.noteId,
  );
  const resolvedAfter = useResolvedNoteMediaSrc(
    () => pair()?.after ?? "",
    () => props.noteId,
  );
  const before = computed(() => resolvedBefore());
  const after = computed(() => resolvedAfter());
  const diff = signal<VvImageDiffMask | undefined>(undefined);
  effect(() => {
    diff.set(undefined);
    if (mode() !== "diff") return;
    const b = before();
    const a = after();
    if (b === undefined || a === undefined) return;
    let live = true;
    void imageDiffMask(b, a, DIFF_WIDTH)?.then((mask) => {
      if (live) diff.set(mask);
    });
    return () => {
      live = false;
    };
  });

  const step = (delta: number) => {
    const rows = untracked(reviewable);
    if (rows.length === 0) return;
    const next = rows.at((untracked(index) + delta + rows.length) % rows.length);
    rowId.set(next?.id);
    shotLabel.set(undefined);
  };
  const setResult = (value: "pass" | "fail") => {
    const r = untracked(row);
    const col = untracked(cols).result;
    if (r && col) props.writes.setCells(r.id, { [col.id]: text(value) });
  };
  const commitDraft = () => {
    const what = untracked(editing);
    const body = untracked(draft).trim();
    editing.set(undefined);
    draft.set("");
    const r = untracked(row);
    const c = untracked(cols);
    if (!r || body === "") return;
    if (what === "note" && c.proof) props.writes.setCells(r.id, { [c.proof.id]: text(body) });
    if (what === "finding" && c.standard) {
      const current = untracked(pair);
      const box = untracked(pendingBox);
      pendingBox.set(undefined);
      const findingId = box !== undefined ? `f_${box.id}` : undefined;
      const linked = box !== undefined ? { ...box, title: body, baseRowId: findingId } : undefined;
      const findingPair = current !== undefined ? { ...current, annotations: linked !== undefined ? [linked] : [] } : undefined;
      if (linked !== undefined && current !== undefined && c.compare !== undefined) {
        const shots = untracked(shotsAll).map((p) => (p.label === current.label ? { ...p, annotations: [...(p.annotations ?? []), linked] } : p));
        props.writes.setCells(r.id, { [c.compare.id]: { _tag: "compare", shots } });
      }
      props.writes.addRow(
        {
          [c.standard.id]: text(body),
          ...(c.kind ? { [c.kind.id]: text("finding") } : {}),
          ...(c.result ? { [c.result.id]: text("fail") } : {}),
          ...(c.compare !== undefined && findingPair !== undefined ? { [c.compare.id]: { _tag: "compare", shots: [findingPair] } } : {}),
        },
        findingId,
      );
    }
  };
  const startAnnotating = () => {
    if (untracked(pair) === undefined) {
      startEditing("finding");
      return;
    }
    zoom.set(1);
    pan.set({ x: 0, y: 0 });
    annotating.set(true);
  };
  const onBoxes = (next: readonly MediaAnnotation[]) => {
    const known = untracked(pair)?.annotations ?? [];
    const drawn = next.find((a) => !known.some((k) => k.id === a.id));
    annotating.set(false);
    if (drawn === undefined) return;
    pendingBox.set(drawn);
    startEditing("finding");
  };
  const startEditing = (what: "note" | "finding") => {
    const r = untracked(row);
    const proofId = untracked(cols).proof?.id;
    draft.set(what === "note" && r && proofId ? baseCellAsText(r.cells[proofId]) : "");
    editing.set(what);
  };
  const zoomBy = (dir: 1 | -1) => {
    const at = ZOOMS.findIndex((z) => z >= untracked(zoom));
    const next = ZOOMS[Math.max(0, Math.min(ZOOMS.length - 1, (at < 0 ? 0 : at) + dir))] ?? 1;
    zoom.set(next);
    if (next === 1) pan.set({ x: 0, y: 0 });
  };

  const keysLive = computed(() => props.open && editing() === undefined && !annotating());
  effect(() => {
    if (!keysLive()) return;
    return keymap.bind(
      {
        left: () => step(-1),
        right: () => step(1),
        k: () => step(-1),
        j: () => step(1),
        "1": () => mode.set("side"),
        "2": () => mode.set("slider"),
        "3": () => mode.set("toggle"),
        "4": () => mode.set("diff"),
        p: () => setResult("pass"),
        f: () => setResult("fail"),
        n: () => startEditing("note"),
        a: () => startAnnotating(),
        "=": () => zoomBy(1),
        "-": () => zoomBy(-1),
        "0": () => {
          zoom.set(1);
          pan.set({ x: 0, y: 0 });
        },
      },
      { when: "always" },
    );
  });
  const toggling = computed(() => props.open && mode() === "toggle" && editing() === undefined);
  effect(() => {
    if (!toggling()) return;
    return keymap.bind("space", () => holding.set(!untracked(holding)), { when: "always" });
  });

  let panStart = { x: 0, y: 0 };
  const panner = PanResponder.create({
    onStartShouldSetPanResponder: () => untracked(zoom) > 1,
    onMoveShouldSetPanResponder: () => untracked(zoom) > 1,
    onPanResponderGrant: () => {
      panStart = untracked(pan);
    },
    onPanResponderMove: (_e, g) => pan.set({ x: panStart.x + g.dx, y: panStart.y + g.dy }),
  });

  let sliderRef: ViewRef | undefined;
  let sliderLeft = 0;
  let sliderWidth = 0;
  const slideTo = (pageX: number) => {
    if (sliderWidth <= 0) return;
    split.set(Math.round(Math.min(1, Math.max(0, (pageX - sliderLeft) / sliderWidth)) * 100));
  };
  const slider = PanResponder.create({
    onStartShouldSetPanResponder: () => true,
    onMoveShouldSetPanResponder: () => true,
    onPanResponderGrant: (_e, g) => {
      void sliderRef?.measure().then((m) => {
        if (!m) return;
        sliderLeft = m.pagePosition.x;
        sliderWidth = m.bounds.size.width;
        slideTo(g.x0);
      });
    },
    onPanResponderMove: (_e, g) => slideTo(g.moveX),
  });

  const vp = useViewport();
  const size = computed(() => {
    const w = vp();
    return { width: Math.max(480, w.width - 48), height: Math.max(360, w.height - 48), marginTop: 24 };
  });
  const resultLook = computed(() => optionToneLook(result()?.option?.color));

  return (
    <Base
      open={props.open}
      testID="compare-reviewer"
      accessibilityLabel={t("web.note.compareReview.title")}
      animation={fadeAnimation()}
      onCancel={() => (untracked(annotating) ? annotating.set(false) : props.onClose())}
      onOpenChange={(e) => {
        if (!e.open) props.onClose();
      }}
      backdropClass="bg-scrim"
      class="mx-auto flex-col overflow-hidden rounded-xl border border-line bg-elevated shadow-float"
      style={size()}
    >
      <If when={props.open}>
        {() => {
          useDesignProbe(
            () => "compare-reviewer",
            () => ({ role: "dialog" }),
          );
          return null;
        }}
      </If>
      <View class="shrink-0 flex-row flex-wrap items-center justify-between gap-3 border-b border-line bg-side px-4 py-2.5">
        <View class="min-w-0 flex-1 gap-0.5">
          <View class="flex-row items-center gap-2">
            <Text testID="compare-review-counter" class="text-xs text-muted tabular-nums">
              {t("web.note.compareReview.counter", { n: index() + 1, total: reviewable().length })}
            </Text>
            <If when={result()}>
              {(r) => (
                <View testID="compare-review-result" class={`rounded-sm px-1.5 py-px ${resultLook().bgClass}`}>
                  <Text class={`text-2xs font-medium ${resultLook().textClass}`}>{r().option?.label ?? r().raw}</Text>
                </View>
              )}
            </If>
          </View>
          <Text testID="compare-review-standard" role="header" class="truncate text-sm font-semibold text-ink">
            {standard()}
          </Text>
        </View>
        <View class="shrink-0 flex-row flex-wrap items-center gap-2">
          <Segmented
            testid="compare-review-mode"
            label={t("web.note.compareReview.title")}
            value={mode()}
            onChange={(next) => mode.set(next)}
            options={MODES.map((m) => ({ value: m, label: t(`web.note.compareReview.modes.${m}`) }))}
          />
          <IconButton icon="minus" size={14} label={t("web.note.compareReview.zoomOut")} testid="compare-review-zoom-out" onClick={() => zoomBy(-1)} />
          <Text class="w-10 text-center text-2xs text-muted tabular-nums">{`${Math.round(zoom() * 100)}%`}</Text>
          <IconButton icon="add" size={14} label={t("web.note.compareReview.zoomIn")} testid="compare-review-zoom-in" onClick={() => zoomBy(1)} />
          <IconButton icon="previous" size={14} label={t("web.note.compareReview.prev")} testid="compare-review-prev" onClick={() => step(-1)} />
          <IconButton icon="next" size={14} label={t("web.note.compareReview.next")} testid="compare-review-next" onClick={() => step(1)} />
          <IconButton icon="close" size={14} label={t("web.note.compareReview.close")} testid="compare-review-close" onClick={() => props.onClose()} />
        </View>
      </View>

      <If when={shots().length > 1}>
        <View testID="compare-review-groups" class="shrink-0 flex-row gap-1 border-b border-line px-4 py-1.5">
          <Each of={shots()} key={(p) => p.label}>
            {(p) => (
              <Button
                size="compact"
                tone={pair()?.label === p().label ? "primary" : "quiet"}
                testID={`compare-review-group-${p().label}`}
                onPress={() => shotLabel.set(p().label)}
              >
                {p().label}
              </Button>
            )}
          </Each>
        </View>
      </If>

      <View class="min-h-0 flex-1 p-3" {...panner.panHandlers}>
        <If
          when={pair()}
          else={
            <View class="flex-1 items-center justify-center">
              <Text class="text-sm text-muted">{t("web.note.compareReview.noShots")}</Text>
            </View>
          }
        >
          <If when={annotating()}>
            <View
              testID="compare-review-annotate"
              onLayout={(e) => stageSize.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
              class="relative min-h-0 flex-1 overflow-hidden rounded-lg border border-focus bg-side"
            >
              <VvResolvedMedia
                src={() => after()}
                accessibilityLabel={t("web.note.compareReview.after")}
                class="absolute inset-0"
                imageClass="object-contain"
                onDimensions={(d) => afterNatural.set(d)}
              />
              <MediaAnnotationOverlay
                scopeId="compare-review"
                annotations={pair()?.annotations ?? []}
                containerWidth={stageSize().width > 0 ? stageSize().width : 720}
                containerHeight={stageSize().height > 0 ? stageSize().height : 480}
                naturalWidth={afterNatural()?.width}
                naturalHeight={afterNatural()?.height}
                showOverlay
                unresolvedOnly={false}
                addMode
                editable
                renderPopover={false}
                onChange={onBoxes}
                onExitAddMode={() => annotating.set(false)}
              />
              <View class="pointer-events-none absolute top-2 left-2 rounded-sm bg-ink/70 px-1.5 py-px">
                <Text class="text-2xs font-semibold text-paper">{t("web.note.compareReview.drawHint")}</Text>
              </View>
            </View>
          </If>
          <If when={!annotating() && mode() === "side"}>
            <Region testID="compare-review-side" class="min-h-0 flex-1 flex-row gap-3">
              <Stage testID="compare-review-before" src={before()} label={t("web.note.compareReview.before")} zoom={zoom()} pan={pan()} />
              <Stage testID="compare-review-after" src={after()} label={t("web.note.compareReview.after")} zoom={zoom()} pan={pan()} />
            </Region>
          </If>
          <If when={!annotating() && mode() === "slider"}>
            {() => {
              useDesignProbe(
                () => "compare-review-slider",
                () => ({ role: "region", getRef: () => sliderRef }),
              );
              return (
                <View
                  testID="compare-review-slider"
                  ref={(el) => {
                    sliderRef = el;
                  }}
                  {...slider.panHandlers}
                  class="relative min-h-0 flex-1"
                >
                  <View class="absolute inset-0 flex-row">
                    <Stage testID="compare-review-slider-after" src={after()} label={t("web.note.compareReview.after")} zoom={zoom()} pan={pan()} />
                  </View>
                  <View class="absolute top-0 bottom-0 left-0 overflow-hidden" style={{ width: `${split()}%` }}>
                    <View class="absolute top-0 bottom-0 left-0 flex-row" style={{ width: `${split() > 0 ? 10_000 / split() : 100}%` }}>
                      <Stage testID="compare-review-slider-before" src={before()} label={t("web.note.compareReview.before")} zoom={zoom()} pan={pan()} />
                    </View>
                  </View>
                  <View class="pointer-events-none absolute top-0 bottom-0 w-0.5 bg-paper shadow-raise" style={{ left: `${split()}%` }} />
                </View>
              );
            }}
          </If>
          <If when={!annotating() && mode() === "toggle"}>
            {() => {
              useDesignProbe(
                () => "compare-review-toggle",
                () => ({ role: "region" }),
              );
              return (
                <Press
                  testID="compare-review-toggle"
                  accessibilityLabel={t("web.note.compareReview.holdHint")}
                  onPressDown={() => holding.set(true)}
                  onPressUp={() => holding.set(false)}
                  class="min-h-0 flex-1 flex-row"
                >
                  <Stage
                    testID={holding() ? "compare-review-toggle-before" : "compare-review-toggle-after"}
                    src={holding() ? before() : after()}
                    label={holding() ? t("web.note.compareReview.before") : t("web.note.compareReview.after")}
                    zoom={zoom()}
                    pan={pan()}
                  />
                </Press>
              );
            }}
          </If>
          <If when={!annotating() && mode() === "diff"}>
            <Region testID="compare-review-diff" class="min-h-0 flex-1 flex-row">
              <Stage
                testID="compare-review-diff-after"
                src={after()}
                label={t("web.note.compareReview.after")}
                zoom={zoom()}
                pan={pan()}
                overlay={diff()?.maskDataUrl ?? undefined}
              />
            </Region>
          </If>
        </If>
      </View>

      <View class="shrink-0 gap-2 border-t border-line bg-side px-4 py-2.5">
        <If when={editing()}>
          {(what) => (
            <View class="flex-row items-center gap-2">
              <Input
                autoFocus
                testID="compare-review-input"
                value={draft()}
                onChange={(e) => draft.set(e.value)}
                onSubmit={commitDraft}
                placeholder={what() === "note" ? t("web.note.compareReview.notePlaceholder") : t("web.note.compareReview.findingPlaceholder")}
                class="h-8 min-w-0 flex-1 rounded-md border border-focus bg-page px-2.5 text-sm text-ink placeholder:text-faint"
              />
              <Button size="compact" tone="primary" testID="compare-review-input-save" onPress={commitDraft}>
                {t("web.note.compareReview.save")}
              </Button>
            </View>
          )}
        </If>
        <View class="flex-row flex-wrap items-center justify-between gap-2">
          <View class="flex-row items-center gap-1.5">
            <Button size="compact" tone="primary" icon="check" testID="compare-review-pass" onPress={() => setResult("pass")}>
              {t("web.note.compareReview.pass")}
            </Button>
            <Button size="compact" tone="quiet" icon="cross" testID="compare-review-fail" onPress={() => setResult("fail")}>
              {t("web.note.compareReview.fail")}
            </Button>
            <Button size="compact" tone="quiet" icon="edit" testID="compare-review-note" onPress={() => startEditing("note")}>
              {t("web.note.compareReview.note")}
            </Button>
            <Button size="compact" tone="quiet" icon="warn" testID="compare-review-finding" onPress={() => startAnnotating()}>
              {t("web.note.compareReview.finding")}
            </Button>
          </View>
          <View class="flex-row items-center gap-3">
            <If when={diff()}>
              {(d) => {
                useDesignProbe(
                  () => "compare-review-diff-stats",
                  () => ({ role: "text" }),
                );
                return (
                  <Text testID="compare-review-diff-stats" class="text-2xs text-muted tabular-nums">
                    {d().ok
                      ? `${t("web.note.compareReview.changed", { pct: Math.round(d().changed * 1000) / 10 })} · ${t("web.note.compareReview.sizes", {
                          bw: d().beforeWidth,
                          bh: d().beforeHeight,
                          aw: d().afterWidth,
                          ah: d().afterHeight,
                        })}`
                      : t("web.note.compareReview.diffUnavailable", { reason: d().error ?? "" })}
                  </Text>
                );
              }}
            </If>
            <Text class="text-2xs text-faint">{t("web.note.compareReview.keys")}</Text>
          </View>
        </View>
      </View>
    </Base>
  );
}
