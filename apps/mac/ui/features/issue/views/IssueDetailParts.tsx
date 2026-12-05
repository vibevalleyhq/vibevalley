import { computed, Text, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type ActorRef,
  type Attachment,
  type Deliverable,
  DeliverableValues,
  type Issue,
  type IssueStatus,
  type Priority,
  PriorityValues,
} from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { createAct } from "../../../infra/act";
import { ready } from "../../../infra/query";
import { createMemo } from "../../../infra/solid";
import { useIntents } from "../../../infra/state/intent";
import { useNotes } from "../../note";
import { useIssues } from "../model/history";
import { blockerIssuesOf, closedStatusOf, readOnlyNote, relationIssuesOf } from "../model/meta";
import { issueSet, labeledIssue, sendLabel, updateIssueAttachments } from "../model/write";
import { changedToast } from "./changeToast";
import { BlockedByChips, OwnerMark, OwnerPicker, RelationChips, useOwnerLabel } from "./IssueMetaControls";
import { PriorityMark } from "./Marks";
import { Pick, Property, IssueTrail } from "./Sheet";
import { IssueRelationProperties, TodoTitle } from "./TodoSections";

/** Shared live issue state (optimistic labels, notes list, parent/blockers/relations, and attachment mutations). */
export function useLiveIssueState(issue: () => Issue) {
  const allIssues = useIssues();
  const notesQuery = useNotes(() => ({}));
  const allNotes = computed(() => ready(notesQuery, []));
  const sets = useIntents(issueSet);
  const labeled = createMemo(() => labeledIssue(allIssues().find((item) => item.id === issue().id) ?? issue(), sets.list()));
  const live = () => labeled().issue;
  const setLabel = (label: Omit<Parameters<typeof sendLabel>[1], "id">) => void sendLabel(sets, { id: issue().id, ...label });
  const ownerLabel = useOwnerLabel();
  const parent = createMemo(() => (live().parent ? allIssues().find((item) => item.id === live().parent) : undefined));
  const blockers = createMemo(() => blockerIssuesOf(live(), allIssues()));
  const relations = createMemo(() => relationIssuesOf(live(), allIssues()));
  const attachAct = createAct();
  const addAttachment = (file: Attachment) => {
    const current = (live().attachments ?? []).map((a) => a.id);
    if (current.includes(file.id)) return;
    return attachAct.run(() => updateIssueAttachments(issue().id, [...current, file.id]));
  };
  const removeAttachment = (id: string) => {
    const next = (live().attachments ?? []).filter((a) => a.id !== id).map((a) => a.id);
    return attachAct.run(() => updateIssueAttachments(issue().id, next));
  };
  return {
    allIssues,
    allNotes,
    labeled,
    live,
    setLabel,
    ownerLabel,
    parent,
    blockers,
    relations,
    attachAct,
    addAttachment,
    removeAttachment,
  };
}

/** Shared closed-issue read-only banner rendered at the top of the inspector sheet. */
export function IssueClosedBanner(props: { readonly status: IssueStatus; readonly testid: string; readonly right?: JSX.Element | undefined }) {
  return (
    <If when={closedStatusOf(props.status)}>
      {(closedStatus) => (
        <View
          testID={props.testid}
          class={`mb-3 min-h-9 flex-row items-center gap-2 rounded-lg bg-hover py-1 ${props.right !== undefined ? "pr-1 pl-3" : "px-3"}`}
        >
          <Icon name="lock" size={12} tone="muted" />
          <Text class="min-w-0 flex-1 truncate text-xs text-muted">{readOnlyNote(closedStatus())}</Text>
          {props.right}
        </View>
      )}
    </If>
  );
}

/** Shared detail header: parent trail, editable title, blockers/relations chips, and optional stage metadata. */
export function IssueDetailHeading(props: {
  readonly parentId?: string | undefined;
  readonly parent?: Issue | undefined;
  readonly onOpenParent: (id: string) => void;
  readonly title: string;
  readonly shownTitle?: string | undefined;
  readonly editable: boolean;
  readonly titleState?: Parameters<typeof TodoTitle>[0]["state"];
  readonly showSaveStatus?: boolean | undefined;
  readonly onCommitTitle: (title: string) => void;
  readonly blockers: readonly Issue[];
  readonly relations: ReturnType<typeof relationIssuesOf>;
  readonly stageMeta?: readonly string[] | undefined;
  readonly nowTestId?: string | undefined;
  readonly class?: string | undefined;
}) {
  const hasMetaRow = () => props.blockers.length > 0 || props.relations.length > 0 || (props.stageMeta?.length ?? 0) > 0;
  return (
    <View class={props.class}>
      <IssueTrail parentId={props.parentId} parent={props.parent} onOpenParent={props.onOpenParent} />
      <TodoTitle
        shown={props.shownTitle}
        value={props.title}
        editable={props.editable}
        state={props.titleState}
        showSaveStatus={props.showSaveStatus}
        onCommit={props.onCommitTitle}
      />
      <If when={props.nowTestId !== undefined || hasMetaRow()}>
        <View
          class={`flex-row flex-wrap items-center gap-2 ${hasMetaRow() ? "mt-2.5" : ""}`}
          accessibilityLabel={props.nowTestId ? t("web.issue.detail.now") : undefined}
          testID={props.nowTestId}
        >
          <BlockedByChips blockers={props.blockers} max={6} onOpen={props.onOpenParent} testid="detail-blocked-by" />
          <RelationChips relations={props.relations} max={6} onOpen={props.onOpenParent} testid="detail-relations" />
          <If when={(props.stageMeta?.length ?? 0) > 0}>
            <View class="min-w-0 flex-1 flex-row flex-wrap items-center">
              <Each of={props.stageMeta ?? []} key="index">
                {(part, i) => <Text class="text-xs text-muted tabular-nums">{`${i() > 0 ? " · " : ""}${part()}`}</Text>}
              </Each>
            </View>
          </If>
        </View>
      </If>
    </View>
  );
}

/** Shared Priority selector row for both active issues and todo drafts. */
export function IssuePriorityProperty(props: {
  readonly label?: string | undefined;
  readonly value: Priority;
  readonly state?: Parameters<typeof Pick>[0]["state"];
  readonly disabled?: boolean | undefined;
  readonly onChange: (priority: Priority) => void;
}) {
  const options = computed(() => PriorityValues.map((v) => ({ value: v, label: t(`shared.priority.${v}`) })));
  const label = () => props.label ?? t("web.issue.detail.priority");
  return (
    <Property label={label()} icon={<PriorityMark priority={props.value} size={13} />} inset>
      <Pick
        label={label()}
        testid="issue-priority"
        value={props.value}
        state={props.state}
        disabled={props.disabled}
        onChange={props.onChange}
        options={options()}
        optionMark={(priority) => <PriorityMark priority={priority} size={13} />}
      />
    </Property>
  );
}

/** Shared Deliverable selector row for both active issues and todo drafts. */
export function IssueDeliverProperty(props: {
  readonly value: Deliverable;
  readonly state?: Parameters<typeof Pick>[0]["state"];
  readonly disabled?: boolean | undefined;
  readonly onChange: (deliver: Deliverable) => void;
}) {
  const options = computed(() => DeliverableValues.map((v) => ({ value: v, label: t(`shared.deliverable.${v}`) })));
  return (
    <Property label={t("web.issue.detail.deliver")} icon={<Icon name={props.value === "answer" ? "chat" : "diff"} size={13} tone="muted" />} inset>
      <Pick
        label={t("web.issue.detail.deliver")}
        testid="issue-deliver"
        value={props.value}
        state={props.state}
        disabled={props.disabled}
        onChange={props.onChange}
        options={options()}
      />
    </Property>
  );
}

/** Shared Owner selector row with optional undoable toast. */
export function IssueOwnerProperty(props: {
  readonly owner: ActorRef | undefined;
  readonly allIssues: readonly Issue[];
  readonly disabled?: boolean | undefined;
  readonly state?: Parameters<typeof OwnerPicker>[0]["state"];
  readonly onChange: (owner: ActorRef | undefined) => void;
}) {
  return (
    <Property label={t("web.issue.owner.label")} icon={<OwnerMark owner={props.owner} size={15} />} inset>
      <OwnerPicker
        owner={props.owner}
        allIssues={props.allIssues}
        disabled={props.disabled}
        state={props.state}
        testid="issue-owner"
        onChange={props.onChange}
      />
    </Property>
  );
}

/** Shared owner + relation properties block wired directly to `useLiveIssueState` (used by active issues and families). */
export function LiveIssueMetaProperties(props: {
  readonly issueId: string;
  readonly live: Issue;
  readonly allIssues: readonly Issue[];
  readonly disabled: boolean;
  readonly ownerLabel: () => (owner: ActorRef | undefined) => string;
  readonly ownerState?: Parameters<typeof OwnerPicker>[0]["state"] | undefined;
  readonly fieldState: (field: "blockedBy" | "parent" | "relations") => Parameters<typeof OwnerPicker>[0]["state"];
  readonly setLabel: (label: Omit<Parameters<typeof sendLabel>[1], "id">) => void;
  readonly onOpen: (id: string) => void;
}) {
  return (
    <>
      <IssueOwnerProperty
        owner={props.live.owner}
        allIssues={props.allIssues}
        disabled={props.disabled}
        state={props.ownerState}
        onChange={(owner) => {
          const before = props.live.owner ?? { kind: "user", id: "" };
          props.setLabel({ owner: owner ?? { kind: "user", id: "" } });
          changedToast(t("web.issue.owner.label"), props.ownerLabel()(owner), () => props.setLabel({ owner: before }));
        }}
      />
      <IssueRelationProperties
        issueId={props.issueId}
        parentId={props.live.parent ?? ""}
        blockedBy={props.live.blockedBy}
        relations={props.live.relations ?? []}
        tags={props.live.tags ?? []}
        startAt={props.live.startAt}
        dueAt={props.live.dueAt}
        allIssues={props.allIssues}
        disabled={props.disabled}
        fieldState={props.fieldState}
        onOpen={props.onOpen}
        onParent={(parent) => props.setLabel({ parent })}
        onBlockedBy={(blockedBy) => props.setLabel({ blockedBy })}
        onRelations={(relations) => props.setLabel({ relations })}
        onTags={(tags) => props.setLabel({ tags })}
        onStartAt={(startAt) => props.setLabel({ startAt })}
        onDueAt={(dueAt) => props.setLabel({ dueAt })}
      />
    </>
  );
}
