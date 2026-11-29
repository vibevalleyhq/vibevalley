import { context, effect, signal, Text, View, type JSX, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { KeyStatus } from "@vibevalley/protocol";

import { useDesignHost } from "../host";
import { Icon } from "../Icon";
import { IconButton, OutLink } from "../IconButton";
import type { IconName } from "../icons";
import { KeyMark } from "../KeyField";
import { SecretInput } from "../layout";
import { Hint } from "../Tip";
import { mix } from "../tone";

/** What is being searched for in Settings, lower-cased; "" when nothing. */
export const SettingsSearch = context<() => string>(() => "");

/** The row a search result was picked for, by its label; it scrolls to the middle and flashes once. "" when none. */
export const SettingsTarget = context<() => string>(() => "");

/** How long a picked row keeps its flash. */
export const SETTINGS_FLASH_MS = 1600;

/** `text` cut where `query` (lower-cased) appears, for a result to mark the words it matched. */
export function matchParts(text: string, query: string): readonly { readonly text: string; readonly hit: boolean }[] {
  const at = query === "" ? -1 : text.toLowerCase().indexOf(query);
  if (at < 0) return [{ text, hit: false }];
  return [
    { text: text.slice(0, at), hit: false },
    { text: text.slice(at, at + query.length), hit: true },
    { text: text.slice(at + query.length), hit: false },
  ].filter((part) => part.text !== "");
}

// The first row matching a query scrolls into view once per query, so a search hit below the fold is not missed.
let revealedQuery = "";

/** A section's page: crisp title + 1-line description, optional right action, and grouped cards in a centred 720px reading column (reading pages centre; work surfaces go full width). */
export function SettingsPage(props: {
  title: string;
  description?: string | undefined;
  hint?: string | undefined;
  action?: JSX.Element;
  children: JSX.Element;
}) {
  const subtitle = () => props.description ?? props.hint;
  return (
    <View class="w-full max-w-180 gap-6 self-center pb-10">
      <View class="flex-row items-start justify-between gap-4">
        <View class="min-w-0 flex-1 gap-1">
          <Text role="header" class="text-xl font-semibold text-ink">
            {props.title}
          </Text>
          <If when={subtitle()}>{(line) => <Text class="text-xs leading-relaxed text-muted">{line()}</Text>}</If>
        </View>
        <If when={props.action}>
          <View class="shrink-0 flex-row items-center gap-2 pt-0.5">{props.action}</View>
        </If>
      </View>
      {props.children}
    </View>
  );
}

/** Rows that belong together inside one elevated hairline-bordered card with a quiet section heading and optional scope chip. */
export function SettingsGroup(props: {
  title?: string | undefined;
  note?: string | undefined;
  action?: JSX.Element | undefined;
  testid?: string | undefined;
  children: JSX.Element;
}) {
  const hasHead = () => props.title !== undefined || props.note !== undefined || props.action !== undefined;
  return (
    <View testID={props.testid} class="gap-2">
      <If when={hasHead()}>
        <View class="flex-row items-center justify-between gap-3 px-0.5">
          <View class="min-w-0 flex-1 flex-row items-center gap-2">
            <If when={props.title}>
              {(title) => (
                <Text role="header" class="truncate text-xs font-semibold text-muted">
                  {title()}
                </Text>
              )}
            </If>
          </View>
          <View class="min-w-0 shrink flex-row items-center gap-2">
            <If when={props.note}>{(note) => <Text class="truncate text-2xs text-faint">{note()}</Text>}</If>
            <View class="shrink-0 flex-row items-center gap-2">{props.action}</View>
          </View>
        </View>
      </If>
      <View class="overflow-hidden rounded-xl border border-line bg-elevated">{props.children}</View>
    </View>
  );
}

/** One setting row: optional leading icon, name + 1-line subtitle on the left, right-aligned control, and hairline divider. */
export function SettingRow(props: {
  label: string;
  hint?: string | undefined;
  tip?: string | undefined;
  icon?: IconName | undefined;
  wide?: boolean;
  testid?: string | undefined;
  /** The last row of its group draws no line under it. */
  last?: boolean;
  /** Under the hint, in the label column: a secondary switch, an inline link, or a problem to act on; keeps the control column to one control. */
  below?: JSX.Element | undefined;
  children?: JSX.Element;
}) {
  const designHost = useDesignHost();
  const query = SettingsSearch();
  const target = SettingsTarget();
  const found = () => query() !== "" && designHost.matchesSearch(query(), [props.label, props.hint, props.tip]);
  const picked = () => target() !== "" && target() === props.label;
  const flashing = signal(false);
  let rowRef: ViewRef | undefined;
  effect(() => {
    const q = query();
    if (q === "") revealedQuery = "";
    if (target() !== "" || !found() || revealedQuery === q) return;
    revealedQuery = q;
    rowRef?.reveal({ vertical: "center" });
  });
  effect(() => {
    if (!picked()) return;
    revealedQuery = query();
    rowRef?.reveal({ vertical: "center" });
    flashing.set(true);
    const timer = setTimeout(() => flashing.set(false), SETTINGS_FLASH_MS);
    return () => clearTimeout(timer);
  });
  return (
    <View
      ref={(el) => {
        rowRef = el;
      }}
      testID={props.testid}
      class={`min-h-13 gap-x-4 gap-y-2.5 px-4 py-3 ${props.last === true ? "" : "border-b border-line"} ${
        props.wide === true ? "" : "flex-row flex-wrap items-center justify-between"
      }`}
      style={flashing() ? { backgroundColor: mix("wheat", 0.32) } : found() ? { backgroundColor: mix("wheat", 0.14) } : undefined}
    >
      <View class="min-w-48 flex-1 flex-row items-center gap-3">
        <If when={props.icon}>
          {(name) => (
            <View class="size-7 shrink-0 items-center justify-center rounded-md bg-hover">
              <Icon name={name()} size={14} tone="muted" />
            </View>
          )}
        </If>
        <View class="min-w-0 flex-1 gap-0.5">
          <View class="flex-row items-center gap-1.5">
            <Text class="text-sm font-medium text-ink">{props.label}</Text>
            <If when={props.tip}>{(tip) => <Hint text={tip()} />}</If>
          </View>
          <If when={props.hint}>{(hint) => <Text class="text-xs leading-snug text-muted">{hint()}</Text>}</If>
          <If when={props.below}>
            <View class="flex-row flex-wrap items-center gap-x-3 gap-y-1.5 pt-1">{props.below}</View>
          </If>
        </View>
      </View>
      <If when={props.children}>
        <View class={`max-w-full flex-row flex-wrap items-center gap-2 ${props.wide === true ? "w-full" : "shrink-0 justify-end"}`}>{props.children}</View>
      </If>
    </View>
  );
}

/** A key as a row: whether one is in use as a mark, a field to type a new one, removing it, where to get one, and what goes after (a check). */
export function KeyRow(props: {
  label: string;
  hint?: string;
  tip?: string;
  status: KeyStatus;
  value: string;
  onInput: (value: string) => void;
  control?: { onBlur?: () => void };
  removing: boolean;
  onRemove: (removing: boolean) => void;
  link?: { readonly href: string; readonly label: string };
  placeholder?: string;
  after?: JSX.Element;
  testid?: string;
  last?: boolean;
  /** False where a heading above already says whether a key is set, so the state is not said twice. */
  mark?: boolean;
}) {
  return (
    <SettingRow label={props.label} hint={props.hint} tip={props.tip} testid={props.testid} last={props.last}>
      <If when={props.mark !== false || props.removing}>
        <KeyMark status={props.status} removing={props.removing} />
      </If>
      <View class="w-64 max-w-full" style={{ opacity: props.removing ? 0.4 : 1, pointerEvents: props.removing ? "none" : "auto" }}>
        <SecretInput
          testID="secret"
          accessibilityLabel={props.label}
          placeholder={props.placeholder ?? t("web.base.form.keepEmpty")}
          value={props.value}
          onInput={(v) => props.onInput(v)}
        />
      </View>
      <If when={props.status.source === "settings"}>
        <IconButton
          testid="remove-key"
          icon={props.removing ? "undo" : "delete"}
          tone={props.removing ? undefined : "danger"}
          label={props.removing ? t("web.base.form.keepKey", { label: props.label }) : t("web.base.form.removeKey", { label: props.label })}
          onClick={() => props.onRemove(!props.removing)}
        />
      </If>
      {props.after}
      <If when={props.link}>{(l) => <OutLink href={l().href} label={l().label} />}</If>
    </SettingRow>
  );
}
