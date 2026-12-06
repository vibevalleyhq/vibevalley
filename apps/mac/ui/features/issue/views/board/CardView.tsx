import { Clipboard, computed, effect, Image, PanResponder, signal, Text, View, type JSX, type ViewRef } from "nsh";
import { MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { BoardCardPreview, Issue } from "@vibevalley/protocol";

import { Icon } from "../../../../design/Icon";
import type { IconName } from "../../../../design/icons";
import { ContextMenu } from "../../../../design/Menu";
import { motionClass, motionDuration, motionOff } from "../../../../design/motion";
import { Bubble } from "../../../../design/Tip";
import { toast } from "../../../../design/toasts";
import { mix, tone } from "../../../../design/tone";
import { fileUrl, useAttachmentFile } from "../../../../infra/attachmentFile";
import { useNow } from "../../../../infra/base/dom";
import { useCollabSlice } from "../../../../infra/frame";
import { actionOf, perform } from "../../../../infra/issueActions";
import { useRouter } from "../../../../infra/router";
import { createEffect } from "../../../../infra/solid";
import { useIntents } from "../../../../infra/state/intent";
import { useVdpNode } from "../../../../infra/vdpProbe";
import {
  type BoardCard,
  cardAgent,
  cardLivePulse,
  type CardLook,
  cardLook,
  cardRepo,
  cardUrgencyTone,
  type Lane,
  laneLabel,
  laneStatus,
  ownStatus,
} from "../../model/cards";
import { type BoardDensity, defaultFields, formatCompactDateLabel, type HierarchyMode, type IssueFieldVisibility } from "../../model/display";
import { useIssues, useNameOf } from "../../model/history";
import { blockerIssuesOf, childIssuesOf, indexedBlockersOf, indexedChildrenOf, type IssueIndex } from "../../model/meta";
import { issueMove, sendMove } from "../../model/moves";
import { changedToast } from "../changeToast";
import { BlockedByChips, CardChildRows, OwnerMark, ParentBadge, TagPills } from "../IssueMetaControls";
import { useLiveIssueWorkers } from "../liveWorkers";
import { AcceptanceMark, CardFace, FlagChip, LiveWorkingFaces, PriorityMark, ProgressMark, StatusMark } from "../Marks";
import type { Drag } from "./dragFsm";

export function DropPlaceholder(props: { lane: Lane; number?: string | undefined; title: string; height: number; compact?: boolean | undefined }) {
  const h = computed(() => Math.max(48, Math.round(props.height)));
  const isCompact = computed(() => props.compact === true);
  return (
    <View
      testID={`drop-placeholder-${props.lane}`}
      class={`pointer-events-none justify-between overflow-hidden rounded-lg border border-dashed border-leaf ${isCompact() ? "mb-1.5 px-2.5 py-1.5" : "mb-2 px-3 py-2.5"}`}
      style={{ height: h(), backgroundColor: mix("leaf", 0.08) }}
    >
      <View class="flex-row items-center justify-between gap-2 opacity-75">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <StatusMark status={laneStatus[props.lane]} size={12} />
          <If when={props.number}>{(num) => <Text class="shrink-0 text-2xs font-medium text-muted tabular-nums">{num()}</Text>}</If>
        </View>
        <Text class="shrink-0 text-2xs font-medium text-leaf">{laneLabel[props.lane]}</Text>
      </View>
      <Text class={`mt-1 line-clamp-2 ${isCompact() ? "text-xs leading-4" : "text-sm leading-[19px]"} font-medium text-ink opacity-55`}>{props.title}</Text>
    </View>
  );
}

function SmallIconButton(props: { label: string; icon: IconName; onPress: () => void; testID?: string }): JSX.Element {
  return (
    <View
      onPress={props.onPress}
      role="button"
      testID={props.testID}
      accessibilityLabel={props.label}
      tooltip={<Bubble text={props.label} />}
      class={`h-6 w-6 shrink-0 items-center justify-center rounded-md ${motionClass("transition-transform duration-120 ease-out")} hover:bg-selected active:translate-y-px`}
    >
      <Icon name={props.icon} size={14} tone="muted" />
    </View>
  );
}

function CardThumbnail(props: { preview: BoardCardPreview }) {
  const file = useAttachmentFile(() => props.preview.attachmentId ?? "");
  const src = computed(() => {
    if (props.preview.url !== undefined && props.preview.url !== "") return props.preview.url;
    const f = file();
    return f ? fileUrl(f.path) : undefined;
  });
  return (
    <If when={src()}>
      {(url) => (
        <View testID="card-preview" class="relative mt-2 h-24 w-full overflow-hidden rounded-md border border-line bg-side">
          <Image testID="card-preview-image" src={url()} class="h-full w-full object-cover" />
          <If when={props.preview.isCompare}>
            <View
              testID="card-preview-compare"
              class="pointer-events-none absolute right-1.5 bottom-1.5 flex-row items-center gap-1 rounded-sm border border-line px-1.5 py-0.5"
              style={{ backgroundColor: mix("elevated", 0.9) }}
            >
              <Icon name="diff" size={10} tone="ink" />
              <Text class="text-2xs font-medium text-ink">{t("web.issue.peek.compareBadge")}</Text>
            </View>
          </If>
        </View>
      )}
    </If>
  );
}

export function CardSurface(props: {
  card: BoardCard;
  hierarchy?: HierarchyMode | undefined;
  density?: BoardDensity | undefined;
  fields?: IssueFieldVisibility | undefined;
  allIssues?: readonly Issue[] | undefined;
  issueIndex?: IssueIndex | undefined;
  look?: CardLook | undefined;
  interactive?: boolean | undefined;
  onOpen?: ((id: string) => void) | undefined;
  onBeforeNestedPress?: (() => void) | undefined;
}) {
  const nameOf = useNameOf();
  const issues = useIssues();
  const fallbackIssues = () => props.allIssues ?? issues();
  const look = computed(() => props.look ?? cardLook(props.card, nameOf(), props.issueIndex?.byId ?? fallbackIssues(), Date.now()));
  const repo = computed(() => cardRepo(props.card));
  const preview = computed(() => props.card.preview);
  const fields = computed(() => props.fields ?? defaultFields);
  const compact = computed(() => props.density === "compact");
  const isInteractive = computed(() => props.interactive !== false);
  const showNumber = computed(() => fields().number && Boolean(look().number));
  const showRepo = computed(() => fields().repo && Boolean(repo()));
  const loud = computed(() => {
    if (!fields().priority) return undefined;
    const pr = look().priority;
    return pr === "urgent" || pr === "high" ? pr : undefined;
  });
  const liveWorkers = useLiveIssueWorkers(() => props.card.issue);
  const hasLiveWorkers = computed(() => fields().agent && liveWorkers().length > 0);
  const assignedCoveredByLive = computed(() => {
    const assigned = cardAgent(props.card);
    return Boolean(assigned && liveWorkers().some((w) => w.agent === assigned));
  });
  const hasFace = computed(() => fields().agent && !assignedCoveredByLive() && (Boolean(cardAgent(props.card)) || props.card.kind === "orchestrator"));
  const showOwner = computed(() => {
    if (!fields().owner || props.card.issue.owner === undefined) return false;
    if ((hasFace() || assignedCoveredByLive()) && props.card.issue.owner.kind === "agent" && props.card.issue.owner.id === cardAgent(props.card)) return false;
    return true;
  });
  const hasTopRow = computed(() => Boolean(showNumber() || showRepo() || loud()));
  // Who works it sits at the bottom-right corner of every card, so the top row keeps the number and repo whole.
  const hasWho = computed(() => hasFace() || showOwner() || hasLiveWorkers());
  const showsStatus = computed(() => ownStatus(props.card.lane, look().status));
  const unassignedTodo = computed(
    () =>
      fields().agent &&
      props.card.kind === "todo" &&
      props.card.lane === "todo" &&
      !ownStatus(props.card.lane, props.card.issue.status) &&
      !cardAgent(props.card),
  );
  const parentIssue = computed(() => {
    const parentId = props.card.issue.parent;
    if (!parentId) return undefined;
    const idx = props.issueIndex;
    return idx ? idx.byId.get(parentId) : fallbackIssues().find((item) => item.id === parentId);
  });
  const blockerIssues = computed(() => {
    const idx = props.issueIndex;
    return idx ? indexedBlockersOf(idx, props.card.issue.id) : blockerIssuesOf(props.card.issue, fallbackIssues());
  });
  const childIssues = computed(() => {
    if (props.hierarchy !== "top_level" && props.hierarchy !== "parents_only") return [];
    const idx = props.issueIndex;
    return idx ? indexedChildrenOf(idx, props.card.issue.id) : childIssuesOf(props.card.issue.id, fallbackIssues());
  });
  const tags = computed(() => (fields().tags ? (props.card.issue.tags ?? []) : []));
  const dateLabel = computed(() => (fields().dates ? formatCompactDateLabel(props.card.issue) : undefined));
  const showProgress = computed(() => (fields().progress ? look().progress : undefined));
  const showPreview = computed(() => (fields().preview ? preview() : undefined));
  const attachmentCount = computed(() => props.card.issue.attachments?.length ?? 0);
  // Two fixed rows so every card keeps the same anchors: how it goes on top, what it is about below.
  const progressRow = computed(
    () =>
      showsStatus() ||
      unassignedTodo() ||
      Boolean(showProgress()) ||
      Boolean(look().acceptance) ||
      Boolean(dateLabel()) ||
      attachmentCount() > 0 ||
      look().flags.length > 0,
  );
  const aboutRow = computed(() => Boolean(parentIssue()) || blockerIssues().length > 0 || tags().length > 0);
  const marks = computed(() => progressRow() || aboutRow());
  const urgency = computed(() => cardUrgencyTone(props.card));
  const now = useNow(30_000);
  const router = useRouter();
  const moves = useIntents(issueMove);
  const quickBusy = signal(false);
  const pulse = computed(() => cardLivePulse(props.card, now()));
  const noop = () => {};
  const openTarget = (id: string) => {
    if (isInteractive()) props.onOpen?.(id);
  };
  const quickAnswer = async (option: string) => {
    if (quickBusy()) return;
    const action = actionOf(props.card.issue, "answer");
    if (!action) {
      props.onOpen?.(props.card.id);
      return;
    }
    quickBusy.set(true);
    try {
      await perform(props.card.issue, action, option);
      toast(t("web.issue.detail.answer"));
    } finally {
      quickBusy.set(false);
    }
  };
  const quickComplete = async () => {
    if (quickBusy()) return;
    const before = props.card.issue.status;
    quickBusy.set(true);
    try {
      const done = await sendMove(moves, { id: props.card.id, status: "done", lane: "done" }).done;
      if (done && done.phase !== "failed") {
        changedToast(t("web.issue.detail.status"), t("shared.status.done"), () => {
          void sendMove(moves, { id: props.card.id, status: before, lane: before });
        });
      }
    } finally {
      quickBusy.set(false);
    }
  };
  const pulseTextClass = (p: NonNullable<ReturnType<typeof pulse>>) => {
    switch (p.tone) {
      case "wheat":
        return "text-warn-ink";
      case "berry":
        return "text-berry";
      case "leaf":
        return "text-ok-ink";
      case "water":
        return "text-water";
      default:
        return "text-muted";
    }
  };
  return (
    <>
      <If when={urgency()}>
        {(u) => <View testID="card-urgency" class="pointer-events-none absolute inset-y-2 left-1 w-0.75 rounded-full" style={{ backgroundColor: tone(u()) }} />}
      </If>
      <If when={hasTopRow()}>
        <View class="flex-row items-center justify-between gap-2">
          <View class="min-w-0 flex-1 flex-row items-center gap-1">
            <If when={showNumber() ? look().number : undefined}>
              {(num) => <Text class="shrink-0 text-2xs font-medium text-faint tabular-nums">{num()}</Text>}
            </If>
            <If when={showNumber() && showRepo()}>
              <Text class="shrink-0 text-2xs text-faint">·</Text>
            </If>
            <If when={showRepo() ? repo() : undefined}>{(r) => <Text class="min-w-0 flex-1 truncate text-2xs text-faint">{r()}</Text>}</If>
          </View>
          <If when={loud()}>{(pr) => <PriorityMark priority={pr()} size={12} />}</If>
        </View>
      </If>
      <Text
        class={`${hasTopRow() ? (compact() ? "mt-1 " : "mt-1.5 ") : ""}line-clamp-2 ${compact() ? "text-xs leading-4" : "text-sm leading-[19px]"} font-medium text-ink`}
      >
        {look().title}
      </Text>
      <If when={pulse()}>
        {(p) => (
          <View
            testID={isInteractive() ? "card-live-pulse" : undefined}
            class={`mt-1.5 gap-1.5 rounded-md px-2 ${compact() ? "py-1" : "py-1.5"}`}
            style={{ backgroundColor: mix(p().tone === "muted" ? "line" : p().tone, p().tone === "muted" ? 0.35 : 0.1) }}
          >
            <View class="min-w-0 flex-row items-center gap-1.5">
              <View
                class={`size-1.5 shrink-0 rounded-full ${p().kind === "working" ? motionClass("animate-pulse") : ""}`}
                style={{ backgroundColor: tone(p().tone) }}
              />
              <Text class={`min-w-0 flex-1 truncate text-2xs font-medium ${pulseTextClass(p())}`}>{p().text}</Text>
              <If when={isInteractive() && p().sessionId && p().kind !== "pr_merged"}>
                <View
                  role="button"
                  testID="card-jump-session"
                  accessibilityLabel={t("web.issue.detail.openTrajectory")}
                  tooltip={<Bubble text={t("web.issue.detail.openTrajectory")} />}
                  onPress={() => {
                    props.onBeforeNestedPress?.();
                    router.navigate(`/runs?session=${encodeURIComponent(p().sessionId!)}`);
                  }}
                  class="shrink-0 rounded-sm p-0.5 opacity-70 hover:bg-hover hover:opacity-100"
                >
                  <Icon name="open" size={11} tone={p().tone === "muted" ? "muted" : p().tone} />
                </View>
              </If>
              <If when={isInteractive() && p().kind === "pr_merged"}>
                <View
                  role="button"
                  testID="card-quick-complete"
                  onPress={() => {
                    props.onBeforeNestedPress?.();
                    void quickComplete();
                  }}
                  class="shrink-0 rounded-sm bg-ok-soft px-1.5 py-0.5 hover:bg-hover"
                >
                  <Text class="text-2xs font-semibold text-ok-ink">{t("shared.act.complete")}</Text>
                </View>
              </If>
            </View>
            <If when={isInteractive() && p().kind === "asking" && (p().quickOptions?.length ?? 0) > 0}>
              <View class="flex-row flex-wrap gap-1">
                <Each of={p().quickOptions ?? []} key={(opt) => opt}>
                  {(opt) => (
                    <View
                      role="button"
                      testID="card-quick-answer"
                      onPress={() => {
                        props.onBeforeNestedPress?.();
                        void quickAnswer(opt());
                      }}
                      class="max-w-full rounded-sm border border-line bg-page px-1.5 py-0.5 hover:bg-hover"
                    >
                      <Text class="truncate text-2xs font-medium text-ink">{opt()}</Text>
                    </View>
                  )}
                </Each>
              </View>
            </If>
          </View>
        )}
      </If>
      <If when={!pulse() ? look().wait : undefined}>{(wait) => <Text class="mt-1 line-clamp-1 text-xs text-water">{wait()}</Text>}</If>
      <If when={showPreview()}>{(pv) => <CardThumbnail preview={pv()} />}</If>
      {/* Only what differs from the lane's default: its own status, high-priority flags first, then progress, dates, attachments. */}
      <If when={marks() || hasWho()}>
        <View class={`${compact() ? "mt-1" : "mt-2"} flex-row items-end gap-2`}>
          <View class="min-w-0 flex-1">
            <If when={marks()}>
              <View testID={isInteractive() ? "card-marks" : undefined} class={compact() ? "gap-1" : "gap-1.5"}>
                <If when={progressRow()}>
                  <View testID={isInteractive() ? "card-progress-row" : undefined} class="min-w-0 flex-row items-center gap-1.5 overflow-hidden">
                    <If when={showsStatus()}>
                      <StatusMark status={look().status} tone={look().statusTone} size={13} />
                    </If>
                    <Each of={look().flags} key={(f) => `${f.tone}:${f.text}`}>
                      {(f) => <FlagChip text={f().text} tone={f().tone} />}
                    </Each>
                    <If when={unassignedTodo()}>
                      <View
                        testID={isInteractive() ? "card-unassigned" : undefined}
                        accessibilityLabel={t("web.issue.card.assignHelper")}
                        class="shrink-0 flex-row items-center gap-1 rounded-sm border border-dashed border-line bg-side px-1.5 py-px"
                      >
                        <Icon name="agents" size={11} tone="muted" />
                        <Text class="text-2xs leading-3.5 font-medium text-muted">{t("web.issue.card.assignHelper")}</Text>
                      </View>
                    </If>
                    <If when={showProgress()}>{(pg) => <ProgressMark done={pg().done} inReview={pg().inReview} total={pg().total} />}</If>
                    <If when={fields().progress ? look().acceptance : undefined}>{(acc) => <AcceptanceMark progress={acc()} />}</If>
                    <If when={dateLabel()}>
                      {(dt) => (
                        <View testID={isInteractive() ? "card-date" : undefined} class="shrink-0 flex-row items-center gap-1">
                          <Icon name="calendar" size={10} tone="muted" />
                          <Text class="text-2xs leading-3.5 text-faint tabular-nums">{dt()}</Text>
                        </View>
                      )}
                    </If>
                    <If when={attachmentCount() > 0}>
                      <View
                        testID={isInteractive() ? "card-attachments" : undefined}
                        accessibilityLabel={t("web.issue.attachments.count", { n: attachmentCount() })}
                        tooltip={<Bubble text={t("web.issue.attachments.count", { n: attachmentCount() })} />}
                        class="shrink-0 flex-row items-center gap-0.5"
                      >
                        <Icon name="attach" size={12} tone="muted" />
                        <Text class="text-2xs text-muted tabular-nums">{String(attachmentCount())}</Text>
                      </View>
                    </If>
                  </View>
                </If>
                <If when={aboutRow()}>
                  <View testID={isInteractive() ? "card-about-row" : undefined} class="min-w-0 flex-row items-center gap-1 overflow-hidden">
                    <If when={parentIssue()}>
                      {(p) => <ParentBadge parent={p()} onOpen={openTarget} testid={isInteractive() ? "card-parent-badge" : undefined} />}
                    </If>
                    <BlockedByChips
                      blockers={blockerIssues()}
                      max={1}
                      onOpen={openTarget}
                      onBeforePress={isInteractive() ? props.onBeforeNestedPress : noop}
                      testid={isInteractive() ? "card-blocked-by" : undefined}
                    />
                    <TagPills tags={tags()} max={parentIssue() || blockerIssues().length > 0 ? 2 : 3} testid={isInteractive() ? "card-tags" : undefined} />
                  </View>
                </If>
              </View>
            </If>
          </View>
          <If when={hasWho()}>
            <View class="ml-auto shrink-0 flex-row items-center gap-1.5 self-end">
              <If when={showOwner() ? props.card.issue.owner : undefined}>
                {(owner) => (
                  <View testID={isInteractive() ? "card-owner" : undefined} class="min-w-0 shrink">
                    <OwnerMark owner={owner()} size={16} />
                  </View>
                )}
              </If>
              <If when={hasLiveWorkers()}>
                <LiveWorkingFaces workers={liveWorkers()} size={18} testid={isInteractive() ? "card-live-workers" : undefined} />
              </If>
              <If when={hasFace()}>
                <CardFace card={props.card} size={18} />
              </If>
            </View>
          </If>
        </View>
      </If>
      <If when={childIssues().length > 0}>
        <CardChildRows children={childIssues()} onBeforeChildPress={isInteractive() ? props.onBeforeNestedPress : noop} onOpenChild={openTarget} />
      </If>
    </>
  );
}

export function CardView(props: {
  card: BoardCard;
  lane: Lane;
  laneKey: string;
  selected: boolean;
  hierarchy?: HierarchyMode | undefined;
  density?: BoardDensity | undefined;
  fields?: IssueFieldVisibility | undefined;
  allIssues?: readonly Issue[] | undefined;
  issueIndex?: IssueIndex | undefined;
  onOpen: (id: string) => void;
  onRetry: (card: BoardCard) => void;
  onPutBack: (card: BoardCard) => void;
  drag: Drag;
  placeable: boolean;
}) {
  const router = useRouter();
  const nameOf = useNameOf();
  const issues = useIssues();
  const collab = useCollabSlice();
  const look = computed(() => cardLook(props.card, nameOf(), props.issueIndex?.byId ?? props.allIssues ?? issues(), Date.now()));
  const compact = computed(() => props.density === "compact");
  const draggable = computed(() => props.card.kind !== "orchestrator" && props.card.move?.state !== "moving");
  // Dragging sends a synthetic press on mouse-up; suppress opening the card right after a drag ends.
  let suppressPressUntil = 0;
  let cardEl: ViewRef | undefined;
  const dragEl = signal<ViewRef | undefined>(undefined);
  effect(() => {
    const id = props.card.id;
    const el = dragEl();
    if (!el) return;
    return props.drag.card(
      id,
      () => props.card.lane,
      () => props.laneKey,
      el,
      () => props.placeable,
    );
  });
  createEffect(
    () => props.selected,
    (sel) => {
      if (sel && cardEl) {
        requestAnimationFrame(() => {
          cardEl?.reveal({ vertical: "nearest", horizontal: "nearest" });
        });
      }
    },
    { defer: true },
  );
  const pan = PanResponder.create({
    // A press opens the card; require Euclidean drag slop (>=8px) to prevent accidental drags on click.
    onMoveShouldSetPanResponder: (_, g) => draggable() && Math.hypot(g.dx, g.dy) >= 8,
    onPanResponderTerminationRequest: () => false,
    onPanResponderGrant: (_, g) => {
      suppressPressUntil = Number.POSITIVE_INFINITY;
      void props.drag.start(props.card, look().number, look().title, g.x0, g.y0);
    },
    onPanResponderMove: (_, g) => props.drag.move(g.moveX, g.moveY),
    onPanResponderRelease: (_, g) => {
      suppressPressUntil = Date.now() + 300;
      const pt = g.moveX !== 0 || g.moveY !== 0 ? { x: g.moveX, y: g.moveY } : { x: g.x0 + g.dx, y: g.y0 + g.dy };
      props.drag.end(true, pt);
    },
    onPanResponderTerminate: () => {
      suppressPressUntil = Date.now() + 300;
      props.drag.end(false);
    },
  });
  // Keep the source card mounted while dragging so its PanResponder never terminates, collapsing its footprint to 0px once measured.
  const isCollapsed = computed(() => props.drag.ghost()?.card.id === props.card.id);
  const beforeGhost = computed(() => {
    const g = props.drag.ghost();
    if (!g || g.card.id === props.card.id) return undefined;
    return props.drag.overKey() === props.laneKey && props.drag.before() === props.card.id ? g : undefined;
  });
  const cardStyle = () => (motionOff() ? undefined : { transitionProperty: "shadow", transitionDuration: motionDuration(180) });
  useVdpNode({
    testId: `issue-card-${props.card.id}`,
    role: "button",
    text: () => look().title,
    getRef: () => cardEl,
    onPress: () => props.onOpen(props.card.id),
  });

  return (
    <View class={isCollapsed() ? "mb-0 overflow-hidden" : ""} style={isCollapsed() ? { height: 0, opacity: 0 } : undefined}>
      <If when={beforeGhost()}>{(g) => <DropPlaceholder lane={props.lane} number={g().number} title={g().title} height={g().h} compact={compact()} />}</If>
      <View ref={(r) => dragEl.set(r)} class={isCollapsed() ? "mb-0" : compact() ? "mb-1.5" : "mb-2"}>
        <ContextMenu
          popupClass="min-w-40 rounded-lg border border-line bg-elevated p-1 shadow-float"
          trigger={
            <View
              {...pan.panHandlers}
              ref={(el) => {
                cardEl = el;
                if (props.selected)
                  requestAnimationFrame(() => {
                    el.reveal({ vertical: "nearest" });
                    el.focus();
                  });
              }}
              onPress={() => {
                if (props.drag.dragging() !== undefined || Date.now() < suppressPressUntil) return;
                props.onOpen(props.card.id);
              }}
              role="button"
              testID="issue-card"
              accessibilityLabel={look().title}
              accessibilityState={{ selected: props.selected, busy: props.card.move?.state === "moving" }}
              class={[
                "group relative overflow-hidden rounded-lg border",
                compact() ? "px-2.5 py-1.5" : "px-3 py-2.5",
                // Selected already draws the accent border; a focus outline or hover shadow on top makes one edge look thicker.
                props.selected
                  ? "border-accent bg-selected"
                  : "border-line bg-elevated hover:border-line-strong hover:shadow-raise focus-visible:outline-2 focus-visible:outline-focus",
                props.card.move?.state === "moving" ? "opacity-70" : "",
              ].join(" ")}
              style={cardStyle()}
            >
              <CardSurface
                card={props.card}
                hierarchy={props.hierarchy}
                density={props.density}
                fields={props.fields}
                allIssues={props.allIssues}
                issueIndex={props.issueIndex}
                look={look()}
                interactive
                onOpen={props.onOpen}
                onBeforeNestedPress={() => {
                  suppressPressUntil = Date.now() + 250;
                }}
              />
            </View>
          }
        >
          <MenuItem
            testID="issue-card-menu-open"
            onSelect={() => router.navigate(`/issues/${props.card.id}`)}
            class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
          >
            <Icon name="open" size={12} tone="muted" />
            <Text class="text-xs text-ink">{t("web.issue.family.openInFull")}</Text>
          </MenuItem>
          <MenuItem
            testID="issue-card-menu-chat"
            onSelect={() => {
              const thread = (collab()?.chat?.channels ?? []).find((c) => c.type === "thread" && c.subjectKind === "issue" && c.subjectId === props.card.id);
              router.navigate(thread ? `/chat/${thread.id}` : "/chat");
            }}
            class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
          >
            <Icon name="chat" size={12} tone="muted" />
            <Text class="text-xs text-ink">{t("web.farm.helper.openChat")}</Text>
          </MenuItem>
          <MenuSeparator class="my-1 h-px bg-line" />
          <If when={look().number}>
            {(num) => (
              <MenuItem
                testID="issue-card-menu-copy-id"
                onSelect={() => {
                  void Clipboard.writeText(num());
                  toast(num());
                }}
                class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
              >
                <Icon name="copy" size={12} tone="muted" />
                <Text class="text-xs text-ink">{`${t("web.base.rich.copy")} ${num()}`}</Text>
              </MenuItem>
            )}
          </If>
          <MenuItem
            testID="issue-card-menu-copy-title"
            onSelect={() => {
              const title = look().title;
              void Clipboard.writeText(title);
              toast(title);
            }}
            class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
          >
            <Icon name="copy" size={12} tone="muted" />
            <Text class="text-xs text-ink">{t("web.base.rich.copy")}</Text>
          </MenuItem>
        </ContextMenu>
        <If when={props.card.move?.state === "failed" ? props.card.move : undefined}>
          {(m) => (
            <View testID="move-failed" class="mt-1 flex-row items-center gap-1 px-1">
              <Text class="min-w-0 flex-1 truncate text-xs text-berry">{m().reason ?? t("web.issue.board.moveFailed")}</Text>
              <SmallIconButton testID="move-retry" label={t("web.issue.board.retryMove")} icon="retry" onPress={() => props.onRetry(props.card)} />
              <SmallIconButton testID="move-put-back" label={t("web.issue.board.putBack")} icon="undo" onPress={() => props.onPutBack(props.card)} />
            </View>
          )}
        </If>
      </View>
    </View>
  );
}
