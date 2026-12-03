import { context, effect, keymap, Scroll, signal, Text, untracked, View, type JSX } from "nsh";
import { MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { Issue } from "@vibevalley/protocol";

import { ConfirmDialog } from "../../../design/ConfirmButton";
import { useCopy } from "../../../design/copy";
import { Select } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Menu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { Bubble } from "../../../design/Tip";
import { mix } from "../../../design/tone";
import { useRouter } from "../../../infra/router";
import { createEffect } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import type { Tone } from "../model/cards";

export interface IssueDangerAction {
  readonly label: string;
  readonly testid: string;
  /** Asked in a dialog first; left out when the act opens a dialog of its own. */
  readonly question?: string | undefined;
  readonly consequences?: readonly string[] | undefined;
  readonly disabled?: boolean | undefined;
  readonly run: () => unknown;
}

export interface IssueParentCrumb {
  readonly id: string;
  readonly number?: number | undefined;
  readonly title?: string | undefined;
  readonly open: (id: string) => void;
}

export interface IssueChrome {
  readonly hasSheet: () => boolean;
  readonly wide: () => boolean;
  readonly desktopOpen: () => boolean;
  readonly drawerOpen: () => boolean;
  readonly inspectorVisible: () => boolean;
  readonly bodyNoteHref: () => string | undefined;
  readonly trajectoryHref: () => string | undefined;
  readonly danger: () => IssueDangerAction | undefined;
  readonly parentCrumb: () => IssueParentCrumb | undefined;
  readonly mountSheet: () => void;
  readonly unmountSheet: () => void;
  readonly setWide: (on: boolean) => void;
  readonly toggleInspector: () => void;
  readonly closeDrawer: () => void;
  readonly setBodyNoteHref: (href: string | undefined) => void;
  readonly setTrajectoryHref: (href: string | undefined) => void;
  readonly setDanger: (action: IssueDangerAction | undefined) => void;
  readonly setParentCrumb: (crumb: IssueParentCrumb | undefined) => void;
}

export const IssueChromeContext = context<IssueChrome | undefined>(undefined);

/** One toggle shared by IssueView's top bar and the sheet's desktop/drawer split. */
export function createIssueChrome(): IssueChrome {
  const sheetCount = signal(0);
  const wide = signal(true);
  const desktopOpen = signal(true);
  const drawerOpen = signal(false);
  const bodyNoteHref = signal<string | undefined>(undefined);
  const trajectoryHref = signal<string | undefined>(undefined);
  const danger = signal<IssueDangerAction | undefined>(undefined);
  const parentCrumb = signal<IssueParentCrumb | undefined>(undefined);
  return {
    hasSheet: () => sheetCount() > 0,
    wide,
    desktopOpen,
    drawerOpen,
    inspectorVisible: () => (wide() ? desktopOpen() : drawerOpen()),
    bodyNoteHref,
    trajectoryHref,
    danger,
    parentCrumb,
    mountSheet: () => sheetCount.set(untracked(sheetCount) + 1),
    unmountSheet: () => sheetCount.set(Math.max(0, untracked(sheetCount) - 1)),
    setWide: (on) => {
      if (untracked(wide) !== on) wide.set(on);
      if (on && untracked(drawerOpen)) drawerOpen.set(false);
    },
    toggleInspector: () => {
      if (untracked(wide)) desktopOpen.set(!untracked(desktopOpen));
      else drawerOpen.set(!untracked(drawerOpen));
    },
    closeDrawer: () => {
      if (untracked(drawerOpen)) drawerOpen.set(false);
    },
    setBodyNoteHref: (href) => bodyNoteHref.set(href),
    setTrajectoryHref: (href) => trajectoryHref.set(href),
    setDanger: (action) => danger.set(action),
    setParentCrumb: (crumb) => parentCrumb.set(crumb),
  };
}

export function useIssueDanger(action: () => IssueDangerAction | undefined) {
  const chrome = IssueChromeContext();
  effect(() => {
    if (!chrome) return;
    chrome.setDanger(action());
    return () => chrome.setDanger(undefined);
  });
}

const issueMorePopupClass = `min-w-48 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
import { menuRowClass } from "../../../design/MenuRow";

/** Overflow actions menu placed in the Issue top bar so secondary links stay out of the main content flow. */
export function IssueMoreMenu(props: { issueNumber?: number | undefined; onExpand?: (() => void) | undefined }) {
  const chrome = IssueChromeContext();
  const router = useRouter();
  const { copy } = useCopy({ toast: true });
  const hasAny = () =>
    props.onExpand !== undefined ||
    chrome?.bodyNoteHref() !== undefined ||
    chrome?.trajectoryHref() !== undefined ||
    chrome?.danger() !== undefined ||
    props.issueNumber !== undefined;
  const menuOpen = signal(false);
  const asking = signal<IssueDangerAction | undefined>(undefined);
  useVdpNode({
    testId: "issue-more-menu",
    role: "button",
    onPress: () => menuOpen.set(!untracked(menuOpen)),
  });
  if (untracked(() => props.onExpand !== undefined)) {
    useVdpNode({
      testId: "issue-peek-expand",
      role: "menuitem",
      onPress: () => {
        menuOpen.set(false);
        props.onExpand?.();
      },
    });
  }
  let confirming: IssueDangerAction | undefined;
  const pickDanger = (action: IssueDangerAction) => {
    if (action.disabled === true) return;
    if (action.question === undefined) void action.run();
    else {
      confirming = action;
      asking.set(action);
    }
  };
  return (
    <If when={hasAny()}>
      <Menu
        open={menuOpen()}
        onOpenChange={(e) => menuOpen.set(e.open)}
        placement="bottom"
        align="end"
        offset={4}
        popupClass={issueMorePopupClass}
        popupStartingClass={popupTransition("opacity-0 scale-95")}
        popupEndingClass={popupTransition("opacity-0 scale-95")}
        trigger={
          <View
            testID="issue-more-menu"
            accessibilityLabel={t("web.note.page.more")}
            class={`size-7 items-center justify-center rounded-md ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:scale-95 focus-visible:outline-2 focus-visible:outline-focus aria-expanded:bg-selected`}
          >
            <Icon name="more" size={14} tone="muted" />
          </View>
        }
      >
        <If when={props.onExpand !== undefined}>
          {() => (
            <MenuItem
              testID="issue-peek-expand"
              onSelect={() => {
                menuOpen.set(false);
                props.onExpand?.();
              }}
              class={menuRowClass}
            >
              <Icon name="enlarge" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.issue.peek.expand")}</Text>
            </MenuItem>
          )}
        </If>
        <If when={chrome?.bodyNoteHref()}>
          {(href) => (
            <MenuItem testID="issue-open-body-note" onSelect={() => router.navigate(href())} class={menuRowClass}>
              <Icon name="notes" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.canvas.openPage")}</Text>
            </MenuItem>
          )}
        </If>
        <If when={chrome?.trajectoryHref()}>
          {(href) => (
            <MenuItem testID="issue-open-trajectory" onSelect={() => router.navigate(href())} class={menuRowClass}>
              <Icon name="log" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.issue.detail.openTrajectory")}</Text>
            </MenuItem>
          )}
        </If>
        <If when={props.issueNumber !== undefined}>
          {() => (
            <MenuItem testID="issue-copy-ref" onSelect={() => copy(`#${props.issueNumber}`)} class={menuRowClass}>
              <Icon name="copy" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{`${t("web.base.rich.copy")} #${props.issueNumber}`}</Text>
            </MenuItem>
          )}
        </If>
        <If when={chrome?.danger()}>
          {(action) => (
            <>
              <MenuSeparator class="my-1 h-px bg-line" />
              <MenuItem
                testID={action().testid}
                onSelect={() => pickDanger(action())}
                class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft"
              >
                <Icon name="delete" size={13} tone="berry" />
                <Text class="min-w-0 flex-1 truncate text-xs text-berry">{action().label}</Text>
              </MenuItem>
            </>
          )}
        </If>
      </Menu>
      <ConfirmDialog
        open={asking() !== undefined}
        onClose={() => asking.set(undefined)}
        question={asking()?.question ?? asking()?.label ?? ""}
        consequences={asking()?.consequences}
        confirm={asking()?.label ?? ""}
        testid={asking()?.testid ?? "issue-danger"}
        onConfirm={() => {
          // The dialog closes (clearing `asking`) before it confirms, so the act was kept aside when it was asked.
          if (confirming) void confirming.run();
          confirming = undefined;
        }}
      />
    </If>
  );
}

/** A string or number child as words in `class`; anything else as it is. */
function Say(props: { children?: JSX.Element; class?: string }) {
  return (
    <If when={typeof props.children === "string" || typeof props.children === "number"} else={props.children}>
      <Text class={props.class ?? "text-sm text-ink"}>{props.children}</Text>
    </If>
  );
}

/** The width a view is laid out at, for what CSS did with a container query. */
export function useWidth() {
  const width = signal(0);
  return { width, onLayout: (e: { bounds: { size: { width: number } } }) => width.set(e.bounds.size.width) };
}

/** An issue laid out as a page: what it is and the talk about it on the left, its properties and actions on the right. */
export function IssueSheet(props: { heading: JSX.Element; main: JSX.Element; side: JSX.Element }) {
  const chrome = IssueChromeContext();
  const box = useWidth();
  // Until it is laid out it is taken as wide: the page is wide far more often.
  const wide = () => box.width() === 0 || box.width() >= 760;
  effect(() => {
    if (!chrome) return;
    chrome.mountSheet();
    return () => chrome.unmountSheet();
  });
  effect(() => {
    chrome?.setWide(wide());
  });
  const desktopOpen = () => (chrome ? chrome.desktopOpen() : true);
  const drawerOpen = () => (chrome ? chrome.drawerOpen() : false);
  return (
    <View onLayout={box.onLayout} class="relative min-h-0 flex-1 flex-row">
      <Scroll testID="issue-scroll" class="min-h-0 min-w-0 flex-1" contentClass="w-full min-w-0">
        <View class={`w-full min-w-0 max-w-4xl self-center ${wide() ? "px-8 pt-6 pb-14" : "px-4 pt-4 pb-10"}`}>
          {props.heading}
          <View class="mt-6 min-w-0">{props.main}</View>
        </View>
      </Scroll>
      <If when={wide() && desktopOpen()}>
        <View testID="issue-inspector" class="h-full min-h-0 w-76 shrink-0 border-l border-line bg-side">
          <Scroll testID="issue-inspector-scroll" class="min-h-0 flex-1" contentClass="px-4 pt-4 pb-10">
            {props.side}
          </Scroll>
        </View>
      </If>
      <If when={!wide() && drawerOpen()}>
        <View testID="issue-inspector-backdrop" class="absolute inset-0 z-20 bg-scrim" onPress={() => chrome?.closeDrawer()} />
        <View testID="issue-inspector" class="absolute top-0 right-0 bottom-0 z-30 w-76 max-w-full border-l border-line bg-side shadow-float">
          <View class="h-10 shrink-0 flex-row items-center justify-between border-b border-line px-4">
            <Text class="text-xs font-semibold text-muted">{t("web.issue.detail.properties")}</Text>
            <IconButton icon="close" size={14} label={t("web.issue.sheet.less")} onClick={() => chrome?.closeDrawer()} />
          </View>
          <Scroll testID="issue-inspector-scroll" class="min-h-0 flex-1" contentClass="px-4 pt-3 pb-10">
            {props.side}
          </Scroll>
        </View>
      </If>
    </View>
  );
}

/** Fixed-width leading-icon field column aligned cleanly with the right-hand value column. */
export function Property(props: { label: string; icon?: JSX.Element; align?: "center" | "start"; inset?: boolean; children: JSX.Element }) {
  const start = () => props.align === "start";
  return (
    <View class={`min-h-8 flex-row gap-2 py-0.5 ${start() ? "items-start" : "items-center"}`}>
      <View testID="property-field" class={`w-26 shrink-0 flex-row items-center gap-1.5 ${start() ? "h-7" : ""}`}>
        <View class="w-4 shrink-0 items-center justify-center">
          <If when={props.icon}>{props.icon}</If>
        </View>
        <Text class="min-w-0 flex-1 truncate text-xs text-muted">{props.label}</Text>
      </View>
      <View testID="property-value" class={`min-w-0 flex-1 ${props.inset === true ? "" : "px-2"}`}>
        <Say>{props.children}</Say>
      </View>
    </View>
  );
}

/** A second-level part: folded until asked for, its summary beside the label. */
export function Fold(props: {
  label: string;
  summary?: string | undefined;
  open?: boolean;
  defaultOpen?: boolean;
  bordered?: boolean;
  leading?: JSX.Element;
  aside?: JSX.Element;
  testID?: string;
  onToggle?: (open: boolean) => void;
  children: JSX.Element;
}) {
  const localOpen = signal(untracked(() => props.defaultOpen ?? false));
  const open = () => props.open ?? localOpen();
  const toggle = () => {
    const next = !open();
    if (props.open === undefined) localOpen.set(next);
    props.onToggle?.(next);
  };
  return (
    <View class={props.bordered === false ? "" : "border-b border-line"}>
      <View class="flex-row items-center gap-2">
        <View
          role="button"
          testID={props.testID}
          accessibilityState={{ expanded: open() }}
          onPress={toggle}
          class="-mx-2 min-w-0 flex-1 flex-row items-center gap-2 rounded-md px-2 py-2.5 hover:bg-hover"
        >
          <View class="size-3.5 shrink-0 items-center justify-center" style={{ transform: [{ rotate: open() ? "90deg" : "0deg" }] }}>
            <Icon name="expand" size={10} tone="muted" />
          </View>
          {props.leading}
          <Text class="shrink-0 text-sm font-semibold text-ink">{props.label}</Text>
          <If when={props.summary}>
            <Text class="min-w-0 truncate text-xs text-muted tabular-nums">{props.summary}</Text>
          </If>
        </View>
        {props.aside}
      </View>
      <If when={open()}>
        <View class="pb-3 pl-5.5">{props.children}</View>
      </If>
    </View>
  );
}

/** The properties asked about less often, behind More. */
export function More(props: { children: JSX.Element }) {
  const open = signal(false);
  return (
    <View class="mt-2">
      <View
        role="button"
        testID="sheet-more"
        onPress={() => open.set(!open())}
        class="-mx-1.5 flex-row items-center gap-1.5 self-start rounded-md px-1.5 py-1 hover:bg-hover"
      >
        <View class="size-3.5 shrink-0 items-center justify-center" style={{ transform: [{ rotate: open() ? "90deg" : "0deg" }] }}>
          <Icon name="expand" size={10} tone="muted" />
        </View>
        <Text class="text-xs font-medium text-muted">{open() ? t("web.issue.sheet.less") : t("web.issue.sheet.more")}</Text>
      </View>
      <If when={open()}>
        <View class="mt-1">{props.children}</View>
      </If>
    </View>
  );
}

export function SheetLabel(props: { first?: boolean; divider?: boolean; children: JSX.Element }) {
  const chrome = IssueChromeContext();
  // Narrow drawer already renders a sticky Properties header above `side`; suppress the duplicate leading Properties label there.
  const duplicateDrawerHeading = () => props.first === true && chrome !== undefined && !chrome.wide() && props.children === t("web.issue.detail.properties");
  const spacing = () => (props.first === true ? "mt-0 mb-2.5" : props.divider === true ? "mt-4 mb-2.5 border-t border-line pt-4" : "mt-6 mb-2.5");
  return (
    <If when={!duplicateDrawerHeading()}>
      <View class={`${spacing()} flex-row items-baseline`}>
        <Say class="text-xs font-semibold text-muted">{props.children}</Say>
      </View>
    </If>
  );
}

/** A tinted box: the status, a conflict, nothing to merge. */
export function Note(props: { tone?: Tone | undefined; children: JSX.Element; class?: string | undefined }) {
  return (
    <View
      class={`rounded-lg px-3.5 py-3 ${props.tone ? "" : "bg-hover"} ${props.class ?? ""}`}
      style={props.tone ? { backgroundColor: mix(props.tone, 0.14) } : undefined}
    >
      <Say>{props.children}</Say>
    </View>
  );
}

export function Pick<V extends string>(props: {
  label: string;
  value: V;
  options: readonly { value: V; label: string }[];
  placeholder?: ("" extends V ? string : never) | undefined;
  onChange: (v: V) => void;
  disabled?: boolean;
  testid?: string;
  state?: "pending" | "failed" | undefined;
  searchable?: boolean | undefined;
  searchPlaceholder?: string | undefined;
  emptyText?: string | undefined;
  /** The same mark the board shows for the value. */
  optionMark?: ((value: V) => JSX.Element) | undefined;
  /** While open, 1–9 choose the option at that place. */
  numberKeys?: boolean | undefined;
  /** A key that opens it from anywhere on the page while nothing is being typed (`s` for status). */
  openKey?: string | undefined;
}) {
  const shown = () => props.options.find((o) => o.value === props.value)?.label ?? props.placeholder ?? "";
  const known = (v: string): v is V => props.options.some((o) => o.value === v);
  const markOf = (v: string) => (known(v) ? props.optionMark?.(v) : undefined);
  // Open as the select reports it; `forced` holds it open only after the key opened it, so presses stay the select's own.
  const open = signal(false);
  const forced = signal(false);
  const numberOf = (v: string) => {
    const at = props.options.findIndex((o) => o.value === v);
    return at >= 0 && at < 9 ? at + 1 : undefined;
  };
  effect(() => {
    const key = props.openKey;
    if (key === undefined || props.disabled === true) return;
    // Over the focused view: after Escape the focus is back on the select's trigger, whose own typeahead would eat the key.
    return keymap.bind(key, () => forced.set(true), { when: "notEditing", overFocused: true });
  });
  effect(() => {
    if (!(open() || forced()) || props.numberKeys !== true) return;
    const count = Math.min(
      9,
      untracked(() => props.options.length),
    );
    const bindings: Record<string, () => void> = {};
    for (let n = 1; n <= count; n++) {
      bindings[String(n)] = () => {
        const option = untracked(() => props.options[n - 1]);
        open.set(false);
        forced.set(false);
        if (option !== undefined && option.value !== untracked(() => props.value)) props.onChange(option.value);
      };
    }
    return keymap.bind(bindings, { when: "always", overFocused: true });
  });
  return (
    <If
      when={props.disabled === true}
      else={
        <Select
          quiet
          size="control"
          label={props.label}
          value={props.value}
          options={props.options}
          placeholder={props.placeholder}
          onChange={props.onChange}
          testid={props.testid}
          state={props.state}
          searchable={props.searchable}
          searchPlaceholder={props.searchPlaceholder}
          emptyText={props.emptyText}
          open={forced() ? true : undefined}
          onOpenChange={(next) => {
            open.set(next);
            if (!next) forced.set(false);
          }}
          renderOption={
            props.optionMark === undefined
              ? undefined
              : (entry) => (
                  <View class="min-w-0 flex-1 flex-row items-center gap-2">
                    <View class="w-4 shrink-0 items-center justify-center">{markOf(entry.value)}</View>
                    <Text class="min-w-0 flex-1 truncate text-sm text-ink group-selected:font-medium">{entry.title}</Text>
                    <If when={props.numberKeys === true ? numberOf(entry.value) : undefined}>
                      {(n) => <Text class="shrink-0 text-2xs text-faint tabular-nums">{String(n())}</Text>}
                    </If>
                  </View>
                )
          }
        />
      }
    >
      <View testID={props.testid} accessibilityLabel={props.label} class="min-h-7 min-w-0 flex-row items-center px-2">
        <ReadOnlyValue empty={props.value === ""}>{shown()}</ReadOnlyValue>
      </View>
    </If>
  );
}

export function ReadOnlyValue(props: { children: string; empty?: boolean | undefined }) {
  return (
    <View testID="readonly-value" class="min-h-7 min-w-0 flex-1 flex-row items-center">
      <Text class={`min-w-0 flex-1 truncate text-sm ${props.empty === true ? "text-faint" : "text-muted"}`}>{props.children}</Text>
    </View>
  );
}

/** Clickable `#number` pill that copies the issue reference with transient check feedback. */
export function IssueNumberPill(props: { number: number }) {
  const { copied, copy: writeCopy, reset } = useCopy({ toast: true });
  createEffect(() => props.number, reset, { defer: true });
  const copy = () => writeCopy(`#${props.number}`);
  return (
    <View
      role="button"
      testID="issue-copy-id"
      accessibilityLabel={copied() ? t("web.base.rich.copied") : t("web.base.rich.copy")}
      tooltip={<Bubble text={copied() ? t("web.base.rich.copied") : t("web.base.rich.copy")} />}
      onPress={copy}
      class={`group relative h-7 shrink-0 flex-row items-center rounded-md pr-5 pl-1.5 ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:scale-95 focus-visible:outline-2 focus-visible:outline-focus`}
    >
      <Text class={`text-sm font-medium tabular-nums ${copied() ? "text-leaf" : "text-ink"}`}>{`#${props.number}`}</Text>
      <View
        class={`pointer-events-none absolute top-0 right-1 bottom-0 items-center justify-center ${
          copied() ? "opacity-100" : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100"
        }`}
      >
        <Icon name={copied() ? "check" : "copy"} size={12} tone={copied() ? "leaf" : "muted"} />
      </View>
    </View>
  );
}

export function IssueParentCrumbView() {
  const chrome = IssueChromeContext();
  return (
    <If when={chrome?.parentCrumb()}>
      {(crumb) => {
        const full = () => (crumb().number !== undefined ? `#${crumb().number} ${crumb().title ?? ""}`.trim() : t("web.issue.family.parent"));
        return (
          <View accessibilityLabel={t("web.issue.detail.trail")} testID="issue-trail" class="min-w-0 shrink flex-row items-center gap-1.5 overflow-hidden">
            <View
              role="button"
              testID="parent-issue"
              accessibilityLabel={full()}
              tooltip={<Bubble text={full()} />}
              onPress={() => crumb().open(crumb().id)}
              class="h-7 min-w-0 max-w-52 shrink flex-row items-center overflow-hidden rounded-md px-1.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Text class="min-w-0 flex-1 truncate text-sm font-medium text-muted tabular-nums">{full()}</Text>
            </View>
            <View class="shrink-0">
              <Icon name="next" size={10} tone="faint" />
            </View>
          </View>
        );
      }}
    </If>
  );
}

export function IssueTrail(props: {
  parentId?: string | undefined;
  parent?: Pick<Issue, "number" | "title"> | undefined;
  onOpenParent?: ((id: string) => void) | undefined;
}) {
  const chrome = IssueChromeContext();
  effect(() => {
    if (!chrome) return;
    const id = props.parentId;
    chrome.setParentCrumb(
      id === undefined ? undefined : { id, number: props.parent?.number, title: props.parent?.title, open: (target) => props.onOpenParent?.(target) },
    );
    return () => chrome.setParentCrumb(undefined);
  });
  return <></>;
}
