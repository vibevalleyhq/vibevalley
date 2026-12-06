import { computed, signal, Text, View, type InputRef, type ViewRef } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { Issue, IssueRelation } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { EditSession } from "../../../design/Layer";
import { motionClass } from "../../../design/motion";
import { Bubble } from "../../../design/Tip";
import { useTimeout } from "../../../infra/base/timer";
import { useEndpointMutation } from "../../../infra/query";
import { createEffect, untrack } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { BlockedByPicker, DatePropertyEditor, ParentPicker, RelationsPicker, TagEditor } from "./IssueMetaControls";
import { Property, SheetLabel } from "./Sheet";

/** Preview-first wrapping issue title with isomorphic view/edit box model (0px vertical shift) and optional save-status indicator. */
export function TodoTitle(props: {
  value: string;
  shown?: string | undefined;
  editable: boolean;
  state?: "pending" | "failed" | undefined;
  showSaveStatus?: boolean | undefined;
  onCommit: (title: string) => void;
}) {
  const editing = signal(false);
  const savedBadge = signal(false);
  const clearSaved = useTimeout();
  let wasPending = false;
  createEffect(
    () => props.state,
    (next) => {
      if (next === "pending") {
        wasPending = true;
        savedBadge.set(false);
      } else if (wasPending && next === undefined) {
        wasPending = false;
        savedBadge.set(true);
        clearSaved(() => savedBadge.set(false), 1800);
      } else if (next === "failed") {
        wasPending = false;
      }
    },
    { defer: true },
  );
  let titleTrigger: ViewRef | undefined;
  useVdpNode({ testId: "issue-title-trigger", role: "button", getRef: () => titleTrigger });
  let typed = "";
  const displayText = () => props.shown ?? (props.value || t("web.issue.todo.titleHint"));
  const finish = (keep: boolean) => {
    if (!editing()) return;
    editing.set(false);
    const next = typed.replace(/[\r\n]+/gu, " ").trim();
    if (keep && next !== "" && next !== props.value) props.onCommit(next);
  };
  const body = (
    <If
      when={editing()}
      else={
        <View style={props.state === "pending" ? { opacity: 0.72 } : undefined}>
          <If
            when={props.editable}
            else={
              <View class="-mx-2 w-full rounded-md border border-transparent px-2 py-1">
                <Text role="header" testID="issue-title" class="text-2xl leading-snug font-semibold tracking-tight text-ink">
                  {props.shown ?? props.value}
                </Text>
              </View>
            }
          >
            <View
              ref={(el) => {
                titleTrigger = el;
              }}
              role="button"
              testID="issue-title-trigger"
              accessibilityLabel={t("web.issue.detail.rename")}
              tooltip={<Bubble text={t("web.issue.detail.rename")} />}
              onPress={() => {
                typed = props.value;
                editing.set(true);
              }}
              class="-mx-2 w-full rounded-md border border-transparent px-2 py-1 hover:border-line hover:bg-hover"
            >
              <Text role="header" testID="issue-title" class="text-2xl leading-snug font-semibold text-ink">
                {displayText()}
              </Text>
            </View>
          </If>
        </View>
      }
    >
      <TodoTitleInput initial={props.value} onInput={(v) => (typed = v)} onFinish={finish} />
    </If>
  );
  return (
    <View class={props.showSaveStatus === true ? "min-w-0 flex-1" : undefined}>
      {body}
      <If when={props.showSaveStatus === true}>
        <View testID="issue-title-save-status" class="mt-1 h-4 flex-row items-center gap-1">
          <If when={props.state === "pending" || props.state === "failed" || savedBadge()}>
            <If
              when={props.state === "failed"}
              else={
                <If
                  when={props.state === "pending"}
                  else={
                    <>
                      <Icon name="check" size={11} tone="leaf" />
                      <Text class="text-2xs text-leaf">{t("web.agent.saved")}</Text>
                    </>
                  }
                >
                  <View class={motionClass("animate-spin")}>
                    <Icon name="wait" size={11} tone="muted" />
                  </View>
                  <Text class="text-2xs text-muted">{t("web.agent.saving")}</Text>
                </If>
              }
            >
              <Icon name="warn" size={11} tone="berry" />
              <Text class="text-2xs text-berry">{t("web.issue.board.retryMove")}</Text>
            </If>
          </If>
        </View>
      </If>
    </View>
  );
}

function TodoTitleInput(props: { initial: string; onInput: (v: string) => void; onFinish: (keep: boolean) => void }) {
  const draft = signal(untrack(() => props.initial));
  let input: InputRef | undefined;
  return (
    <>
      <EditSession active name="todo-title" inside={() => input} onCommit={() => props.onFinish(true)} onCancel={() => props.onFinish(false)} />
      <Input
        ref={(el) => {
          input = el;
        }}
        multiline
        submitBehavior="submit"
        autoFocus
        testID="issue-title-input"
        value={draft()}
        onChange={(e) => {
          const clean = e.value.replace(/[\r\n]+/gu, " ");
          draft.set(clean);
          props.onInput(clean);
        }}
        onSubmit={() => props.onFinish(true)}
        placeholder={t("web.issue.todo.titleHint")}
        accessibilityLabel={t("web.issue.todo.title")}
        class="-mx-2 w-full rounded-md border border-focus bg-page px-2 py-1 text-2xl leading-snug font-semibold tracking-tight text-ink placeholder:text-faint"
      />
    </>
  );
}

export function NewRepoPopoverBody(props: { onClose: () => void; onMade: (name: string) => void }) {
  const name = signal("");
  const createRepoMut = useEndpointMutation("repo.create");
  const canCreate = computed(() => Boolean(name().trim()) && !createRepoMut.pending());
  const make = async () => {
    const wanted = name().trim();
    if (!wanted) return;
    const made = await createRepoMut.mutate({ name: wanted });
    if (!made) return;
    props.onMade(made.name);
  };
  return (
    <View testID="new-repo-dialog" class="gap-2.5">
      <Text class="text-xs font-semibold text-ink">{t("web.issue.todo.newRepo")}</Text>
      <TextInput
        autoFocus
        value={name()}
        onInput={(v) => name.set(v)}
        onSubmit={() => void make()}
        placeholder={t("web.issue.todo.repoHint")}
        accessibilityLabel={t("web.issue.todo.repoName")}
      />
      <If when={createRepoMut.error()}>{(err) => <Text class="text-xs text-berry">{err()}</Text>}</If>
      <View class="flex-row justify-end gap-1.5">
        <Button size="compact" tone="quiet" onPress={() => props.onClose()}>
          {t("web.issue.never")}
        </Button>
        <Button size="compact" tone="primary" disabled={!canCreate()} onPress={() => void make()}>
          {t("web.issue.todo.create")}
        </Button>
      </View>
    </View>
  );
}

/** Shared sidebar property stack for Parent, BlockedBy, Relations, Tags, StartAt, and DueAt across IssueDetail and TodoDetail. */
export function IssueRelationProperties(props: {
  readonly issueId: string;
  readonly parentId: string;
  readonly blockedBy: readonly string[];
  readonly relations: readonly IssueRelation[];
  readonly tags: readonly string[];
  readonly startAt: number | undefined;
  readonly dueAt: number | undefined;
  readonly allIssues: readonly Issue[];
  readonly disabled: boolean;
  readonly fieldState?: ((field: "parent" | "blockedBy" | "relations") => "pending" | "failed" | undefined) | undefined;
  readonly onOpen: (id: string) => void;
  readonly onParent: (parent: string) => void;
  readonly onBlockedBy: (blockedBy: string[]) => void;
  readonly onRelations: (relations: IssueRelation[]) => void;
  readonly onTags: (tags: string[]) => void;
  readonly onStartAt: (ms: number) => void;
  readonly onDueAt: (ms: number) => void;
}) {
  return (
    <>
      <Property label={t("web.issue.family.parent")} icon={<Icon name="indent" size={13} tone="muted" />} inset>
        <ParentPicker
          issueId={props.issueId}
          parentId={props.parentId}
          allIssues={props.allIssues}
          disabled={props.disabled}
          state={props.fieldState?.("parent")}
          onChange={props.onParent}
        />
      </Property>
      <Property align="start" label={t("web.issue.deps.blockedBy")} icon={<Icon name="lock" size={13} tone="muted" />} inset>
        <BlockedByPicker
          issueId={props.issueId}
          blockedBy={props.blockedBy}
          allIssues={props.allIssues}
          disabled={props.disabled}
          state={props.fieldState?.("blockedBy")}
          onOpen={props.onOpen}
          onChange={props.onBlockedBy}
        />
      </Property>
      <Property align="start" label={t("web.issue.relations.title")} icon={<Icon name="branch" size={13} tone="muted" />} inset>
        <RelationsPicker
          issueId={props.issueId}
          relations={props.relations}
          allIssues={props.allIssues}
          disabled={props.disabled}
          state={props.fieldState?.("relations")}
          onOpen={props.onOpen}
          onChange={props.onRelations}
        />
      </Property>
      <Property align="start" label={t("web.issue.tags.label")} icon={<Icon name="catalog" size={13} tone="muted" />} inset>
        <TagEditor tags={props.tags} disabled={props.disabled} onChange={props.onTags} />
      </Property>
      <SheetLabel divider>{t("web.issue.detail.time")}</SheetLabel>
      <Property label={t("web.issue.dates.startAt")} icon={<Icon name="calendar" size={13} tone="muted" />} inset>
        <DatePropertyEditor
          label={t("web.issue.dates.startAt")}
          value={props.startAt}
          disabled={props.disabled}
          testid="issue-start-at"
          maxMs={props.dueAt}
          onCommit={props.onStartAt}
        />
      </Property>
      <Property label={t("web.issue.dates.dueAt")} icon={<Icon name="calendar" size={13} tone="muted" />} inset>
        <DatePropertyEditor
          label={t("web.issue.dates.dueAt")}
          value={props.dueAt}
          disabled={props.disabled}
          testid="issue-due-at"
          minMs={props.startAt}
          onCommit={props.onDueAt}
        />
      </Property>
    </>
  );
}
