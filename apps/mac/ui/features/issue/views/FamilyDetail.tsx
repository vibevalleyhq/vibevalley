import { computed, signal, Text, untracked, View } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { isClosedIssueStatus, ISSUE_STATUS_ORDER, type Attachment, type Issue, type IssueStatus } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Diagram } from "../../../design/code/Diagram";
import { TextArea } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { RichPreviewModal, type RichPreviewPayload } from "../../../design/RichPreviewModal";
import { Segmented } from "../../../design/Segmented";
import { toast } from "../../../design/toasts";
import { tone } from "../../../design/tone";
import { createAct } from "../../../infra/act";
import { api, newSendKey, reasonOf } from "../../../infra/api";
import { dateClockText } from "../../../infra/base/format";
import { omitUndefined } from "../../../infra/base/omit";
import { ready, useQueryClient } from "../../../infra/query";
import { createMemo } from "../../../infra/solid";
import { useIntents } from "../../../infra/state/intent";
import { useVdpNode, VdpAnchor } from "../../../infra/vdpProbe";
import { IssueBodyEditor, IssueNotes, useNotes } from "../../note";
import { createIssueActs } from "../model/acts";
import { useIssues } from "../model/history";
import { blockerIssuesOf, childIssuesOf, relationIssuesOf } from "../model/meta";
import { issueSet, labeledIssue, sendLabel, updateIssueAttachments } from "../model/write";
import { ActLines } from "./ActLines";
import { changedToast } from "./changeToast";
import { IssueActivity } from "./IssueActivity";
import { IssueAttachments } from "./IssueAttachments";
import {
  BlockedByChips,
  BlockedByPicker,
  DatePropertyEditor,
  OwnerMark,
  OwnerPicker,
  ParentPicker,
  RelationChips,
  RelationsPicker,
  TagEditor,
  TagPills,
  useOwnerLabel,
} from "./IssueMetaControls";
import { StatusMark } from "./Marks";
import { IssueChromeContext, IssueSheet, IssueTrail, Property, ReadOnlyValue, SheetLabel, useIssueDanger } from "./Sheet";
import { criteriaList, TodoCriteriaSection, TodoTitle, toggleCriterionLine } from "./TodoSections";

type FamilyGroupMode = "status" | "owner" | "blocker";

function sanitizeMermaidLabel(raw: string): string {
  const clean = raw
    .replace(/[\r\n"[\]<>`]+/gu, " ")
    .replace(/\s+/gu, " ")
    .trim();
  return clean.length > 28 ? `${clean.slice(0, 27)}…` : clean;
}

function dagClassOfStatus(status: IssueStatus, blocked: boolean): string {
  if (isClosedIssueStatus(status)) return "done";
  if (blocked) return "blocked";
  if (status === "in_progress" || status === "in_review") return "active";
  return "pending";
}

/** Projects a parent family issue, its direct children, statuses, and `blockedBy` edges into a deterministic Mermaid flowchart. */
export function buildFamilyMermaidDag(parent: Issue, children: readonly Issue[], allIssues: readonly Issue[] = []): string {
  const lines: string[] = [
    "flowchart LR",
    `  classDef done fill:${tone("ok-soft")},stroke:${tone("leaf")},color:${tone("ok-ink")}`,
    `  classDef active fill:${tone("selected")},stroke:${tone("water")},color:${tone("ink")}`,
    `  classDef blocked fill:${tone("warn-soft")},stroke:${tone("wheat")},color:${tone("warn-ink")}`,
    `  classDef pending fill:${tone("side")},stroke:${tone("line")},color:${tone("muted")}`,
  ];
  const byId = new Map<string, Issue>();
  for (const item of allIssues) byId.set(item.id, item);
  byId.set(parent.id, parent);
  for (const child of children) byId.set(child.id, child);

  const parentNode = `n_${parent.number}`;
  lines.push(`  ${parentNode}["#${parent.number} ${sanitizeMermaidLabel(parent.title)}"]`);
  lines.push(`  class ${parentNode} ${dagClassOfStatus(parent.status, parent.blockedBy.length > 0)}`);

  const sortedChildren = [...children].toSorted((a, b) => a.number - b.number);
  const childIds = new Set(sortedChildren.map((c) => c.id));
  const extraBlockers = new Map<string, Issue>();

  for (const child of sortedChildren) {
    const cNode = `n_${child.number}`;
    const statusText = t(`shared.status.${child.status}`);
    const hasOpenBlocker = child.blockedBy.some((bid) => {
      const b = byId.get(bid);
      return b !== undefined && !isClosedIssueStatus(b.status);
    });
    lines.push(`  ${cNode}["#${child.number} ${sanitizeMermaidLabel(child.title)} · ${sanitizeMermaidLabel(statusText)}"]`);
    lines.push(`  class ${cNode} ${dagClassOfStatus(child.status, hasOpenBlocker)}`);

    const intraBlockers = child.blockedBy.filter((bid) => childIds.has(bid));
    if (intraBlockers.length === 0) {
      lines.push(`  ${parentNode} --> ${cNode}`);
    } else {
      lines.push(`  ${parentNode} -.-> ${cNode}`);
    }
    for (const bid of child.blockedBy) {
      const blocker = byId.get(bid);
      if (!blocker) continue;
      if (!childIds.has(bid) && bid !== parent.id) {
        extraBlockers.set(blocker.id, blocker);
      }
      lines.push(`  n_${blocker.number} -.->|blocks| ${cNode}`);
    }
  }

  for (const ext of [...extraBlockers.values()].toSorted((a, b) => a.number - b.number)) {
    const extNode = `n_${ext.number}`;
    lines.push(`  ${extNode}["#${ext.number} ${sanitizeMermaidLabel(ext.title)}"]`);
    lines.push(`  class ${extNode} ${dagClassOfStatus(ext.status, false)}`);
  }

  return lines.join("\n");
}

export function FamilyDetail(props: { issue: Issue; children: Issue[]; onOpen: (id: string) => void; onClose: (review: boolean) => void }) {
  useVdpNode({ testId: "family-detail", role: "region" });
  const queries = useQueryClient();
  const chrome = IssueChromeContext();
  const allIssues = useIssues();
  const notesQuery = useNotes(() => ({}));
  const allNotes = computed(() => ready(notesQuery, []));
  const sets = useIntents(issueSet);
  const labeled = createMemo(() => labeledIssue(allIssues().find((item) => item.id === props.issue.id) ?? props.issue, sets.list()));
  const live = () => labeled().issue;
  const open = computed(() => !isClosedIssueStatus(live().status));
  const setLabel = (label: Omit<Parameters<typeof sendLabel>[1], "id">) => void sendLabel(sets, { id: props.issue.id, ...label });
  const ownerLabel = useOwnerLabel();
  const parent = createMemo(() => (live().parent ? allIssues().find((item) => item.id === live().parent) : undefined));
  const blockers = createMemo(() => blockerIssuesOf(live(), allIssues()));
  const relations = createMemo(() => relationIssuesOf(live(), allIssues()));
  const acts = createIssueActs(() => props.issue, {
    act: createAct(),
    complete: () => props.onClose(true),
    close: () => props.onClose(false),
    told: (title, description) => toast(t("shared.join.labeled", { label: title, text: description })),
  });
  const attachAct = createAct();
  const quickAddAct = createAct();
  const quickAddTitle = signal("");
  const statusFilter = signal<"all" | IssueStatus>("all");
  const groupMode = signal<FamilyGroupMode>("status");
  const dagPreview = signal<RichPreviewPayload | undefined>(undefined);

  const addAttachment = (file: Attachment) => {
    const current = (live().attachments ?? []).map((a) => a.id);
    if (current.includes(file.id)) return;
    return attachAct.run(() => updateIssueAttachments(props.issue.id, [...current, file.id]));
  };
  const removeAttachment = (id: string) => {
    const next = (live().attachments ?? []).filter((a) => a.id !== id).map((a) => a.id);
    return attachAct.run(() => updateIssueAttachments(props.issue.id, next));
  };
  const criteriaAct = createAct();
  const commitCriteria = (nextLines: readonly string[]) =>
    criteriaAct.run(async () => {
      await api.issue.update({ id: live().id, criteria: [...nextLines] });
      await queries.invalidate({ prefix: ["issues"] });
    });
  const toggleCriterion = (index: number) => {
    if (!open() || criteriaAct.busy()) return;
    const current = live().criteria ?? [];
    if (index < 0 || index >= current.length) return;
    const nextLines = current.map((line, idx) => (idx === index ? toggleCriterionLine(line) : line));
    void commitCriteria(nextLines);
  };

  const mergedIssues = computed(() => (allIssues().length > 0 ? allIssues() : [live(), ...props.children]));
  const children = computed(() => {
    const direct = childIssuesOf(live().id, mergedIssues());
    return direct.length > 0 ? direct : props.children;
  });
  const doneCount = computed(() => children().filter((c) => isClosedIssueStatus(c.status)).length);
  const progressBarPx = computed(() => (children().length === 0 ? 0 : Math.round((doneCount() / children().length) * 96)));
  const availableStatuses = computed(() => ISSUE_STATUS_ORDER.filter((st) => children().some((c) => c.status === st)));
  const filteredChildren = computed(() => {
    const st = statusFilter();
    return st === "all" ? children() : children().filter((c) => c.status === st);
  });

  const groupedChildren = computed(() => {
    const list = filteredChildren();
    const mode = groupMode();
    if (mode === "status") {
      const buckets = new Map<string, { readonly key: string; readonly label: string; readonly items: Issue[] }>();
      for (const st of ISSUE_STATUS_ORDER) {
        const matched = list.filter((c) => c.status === st);
        if (matched.length > 0) {
          buckets.set(st, { key: st, label: t(`shared.status.${st}`), items: matched });
        }
      }
      return [...buckets.values()];
    }
    if (mode === "owner") {
      const buckets = new Map<string, { readonly key: string; readonly label: string; readonly items: Issue[] }>();
      for (const c of list) {
        const key = c.owner ? `${c.owner.kind}:${c.owner.id}` : "_unassigned";
        const label = c.owner ? (c.owner.kind === "user" ? c.owner.id : c.owner.id) : t("web.issue.owner.unassigned");
        const existing = buckets.get(key);
        if (existing) existing.items.push(c);
        else buckets.set(key, { key, label, items: [c] });
      }
      return [...buckets.values()];
    }
    const blocked: Issue[] = [];
    const unblocked: Issue[] = [];
    const byId = new Map(mergedIssues().map((i) => [i.id, i]));
    for (const c of list) {
      const hasOpenBlocker = c.blockedBy.some((bid) => {
        const b = byId.get(bid);
        return b !== undefined && !isClosedIssueStatus(b.status);
      });
      if (hasOpenBlocker) blocked.push(c);
      else unblocked.push(c);
    }
    const out: { readonly key: string; readonly label: string; readonly items: Issue[] }[] = [];
    if (blocked.length > 0) out.push({ key: "blocked", label: t("web.issue.deps.blockedBy"), items: blocked });
    if (unblocked.length > 0) out.push({ key: "ready", label: t("web.issue.family.filterAll"), items: unblocked });
    return out;
  });

  const dagSource = computed(() => buildFamilyMermaidDag(live(), children(), mergedIssues()));

  const createChildIssue = () => {
    const title = untracked(quickAddTitle).trim();
    if (!title || quickAddAct.busy() || !open()) return;
    void quickAddAct
      .run(async () => {
        await api.issue.create(
          omitUndefined({
            title,
            parent: live().id,
            repo: live().repo,
            requestKey: newSendKey(),
          }),
        );
        quickAddTitle.set("");
        await queries.invalidate({ prefix: ["issues"] });
      })
      .catch((e) => toast(reasonOf(e), "bad"));
  };

  const needsBox = () =>
    Boolean(acts.box()) || props.issue.stage.acts.some((action) => action.act === "reopen" && action.does === "move" && action.words === "required");

  const heading = (
    <View class="min-w-0">
      <IssueTrail parentId={live().parent} parent={parent()} onOpenParent={props.onOpen} />
      <TodoTitle value={live().title} editable={open()} onCommit={(title) => setLabel({ title })} />
      {/* The stage lives in the panel's status row; under the title only what that row does not say. */}
      <If when={blockers().length > 0 || relations().length > 0}>
        <View class="mt-2.5 flex-row flex-wrap items-center gap-2">
          <BlockedByChips blockers={blockers()} max={6} onOpen={props.onOpen} testid="detail-blocked-by" />
          <RelationChips relations={relations()} max={6} onOpen={props.onOpen} testid="detail-relations" />
        </View>
      </If>
    </View>
  );

  const hasAboveChildren = computed(() => Boolean(live().description) || Boolean(live().bodyNoteId) || open() || (live().attachments?.length ?? 0) > 0);

  const main = (
    <>
      <ActLines issue={props.issue.id} />
      <If when={needsBox()}>
        <View class="mb-5">
          <TextArea accessibilityLabel={t("shared.act.tell")} value={acts.text()} onInput={acts.setText} />
        </View>
      </If>
      <IssueBodyEditor
        issue={live()}
        editable={open()}
        notes={allNotes()}
        onOpenIssue={props.onOpen}
        onBodyNoteHref={(href) => chrome?.setBodyNoteHref(href)}
        sectionTitle={t("web.issue.todo.description")}
        emptyLabel={t("web.issue.todo.addDescription")}
        testid="issue-requirement"
      />
      <IssueAttachments
        files={live().attachments ?? []}
        editable={open()}
        busy={attachAct.busy()}
        first={false}
        onAdd={addAttachment}
        onRemove={removeAttachment}
      />
      <If when={(live().criteria ?? []).length > 0}>
        <TodoCriteriaSection
          value={(live().criteria ?? []).join("\n")}
          criteria={live().criteria ?? []}
          checks={live().checks}
          editable={open()}
          busy={criteriaAct.busy()}
          onInput={(v) => void commitCriteria(criteriaList(v))}
          onToggle={(index) => toggleCriterion(index)}
        />
      </If>

      <View testID="issue-sub-issues" class={hasAboveChildren() ? "mt-7 border-t border-line pt-5" : ""}>
        <View testID="family-children-panel">
          <View class="mb-2.5 flex-row flex-wrap items-center justify-between gap-2">
            <View class="flex-row items-center gap-2">
              <Text class="text-xs font-semibold text-muted">{t("web.issue.family.children")}</Text>
              <If when={children().length > 0}>
                <Text testID="issue-sub-progress-text" class="text-xs text-muted tabular-nums">
                  {t("web.issue.family.subProgress", { done: doneCount(), total: children().length })}
                </Text>
                <View testID="issue-sub-progress-bar" class="h-1.5 w-24 overflow-hidden rounded-full bg-line">
                  <View class="h-full rounded-full bg-leaf" style={{ width: progressBarPx() }} />
                </View>
              </If>
            </View>
            <Segmented
              testid="family-group-mode"
              label={t("web.issue.family.children")}
              value={groupMode()}
              onChange={(m) => groupMode.set(m)}
              options={[
                { value: "status", label: t("web.issue.family.groupByStatus") },
                { value: "owner", label: t("web.issue.family.groupByOwner") },
                { value: "blocker", label: t("web.issue.family.groupByBlocker") },
              ]}
            />
          </View>

          <If when={availableStatuses().length > 1}>
            <View
              testID="family-status-filters"
              role="tablist"
              class="mb-2.5 flex-row flex-wrap items-center gap-0.5 self-start rounded-md border border-line bg-side p-0.5"
            >
              <View
                role="tab"
                testID="family-filter-all"
                accessibilityState={{ selected: statusFilter() === "all" }}
                onPress={() => statusFilter.set("all")}
                class={`h-6 items-center justify-center rounded-sm px-2 focus-visible:outline-2 focus-visible:outline-focus ${
                  statusFilter() === "all" ? "bg-elevated shadow-raise" : "hover:bg-hover"
                }`}
              >
                <Text class={`text-xs font-medium ${statusFilter() === "all" ? "text-ink" : "text-muted"}`}>{t("web.issue.family.filterAll")}</Text>
              </View>
              <Each of={availableStatuses()} key={(st) => st}>
                {(st) => (
                  <View
                    role="tab"
                    testID={`family-filter-${st()}`}
                    accessibilityState={{ selected: statusFilter() === st() }}
                    onPress={() => statusFilter.set(st())}
                    class={`h-6 items-center justify-center rounded-sm px-2 focus-visible:outline-2 focus-visible:outline-focus ${
                      statusFilter() === st() ? "bg-elevated shadow-raise" : "hover:bg-hover"
                    }`}
                  >
                    <Text class={`text-xs font-medium ${statusFilter() === st() ? "text-ink" : "text-muted"}`}>{t(`shared.status.${st()}`)}</Text>
                  </View>
                )}
              </Each>
            </View>
          </If>

          <If when={groupedChildren().length > 0}>
            <View class="gap-2">
              <Each of={groupedChildren()} key={(g) => g.key}>
                {(group) => (
                  <View testID={`family-group-${group().key}`} class="overflow-hidden rounded-lg border border-line bg-page">
                    <If when={groupedChildren().length > 1 || groupMode() !== "status"}>
                      <View class="flex-row items-center justify-between border-b border-line bg-side px-3 py-1.5">
                        <Text class="text-2xs font-semibold text-muted">{group().label}</Text>
                        <Text class="text-2xs text-faint tabular-nums">{String(group().items.length)}</Text>
                      </View>
                    </If>
                    <Each of={group().items} key={(child) => child.id}>
                      {(child, i) => {
                        const childBlockers = () => blockerIssuesOf(child(), mergedIssues());
                        return (
                          <View
                            role="button"
                            testID="sub-issue-row"
                            accessibilityLabel={child().title}
                            onPress={() => props.onOpen(child().id)}
                            class={`w-full flex-row items-center gap-2.5 px-3.5 py-2 hover:bg-hover ${i() < group().items.length - 1 ? "border-b border-line" : ""}`}
                          >
                            <StatusMark status={child().status} size={13} />
                            <Text class="w-10 shrink-0 text-xs text-faint tabular-nums">{`#${child().number}`}</Text>
                            <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{child().title}</Text>
                            <If when={childBlockers().length > 0}>
                              <BlockedByChips blockers={childBlockers()} max={2} compact onOpen={props.onOpen} />
                            </If>
                            <TagPills tags={child().tags ?? []} max={2} />
                            <If when={child().owner}>{(o) => <OwnerMark owner={o()} size={15} />}</If>
                            <Text class="shrink-0 text-xs text-muted">{t(`shared.status.${child().status}`)}</Text>
                          </View>
                        );
                      }}
                    </Each>
                  </View>
                )}
              </Each>
            </View>
          </If>

          <If when={open()}>
            <View class="mt-2.5 flex-row items-center gap-2">
              <Input
                submitBehavior="submit"
                testID="family-quick-add-input"
                value={quickAddTitle()}
                disabled={quickAddAct.busy()}
                onChange={(e) => quickAddTitle.set(e.value)}
                onSubmit={createChildIssue}
                placeholder={t("web.issue.family.addChildPlaceholder")}
                accessibilityLabel={t("web.issue.family.addChildAction")}
                class="min-w-0 flex-1 rounded-md border border-line bg-page px-2.5 py-1.5 text-sm text-ink placeholder:text-faint focus:border-focus"
              />
              <Button
                size="control"
                tone="plain"
                icon="add"
                testID="family-quick-add-btn"
                disabled={quickAddAct.busy() || quickAddTitle().trim() === ""}
                onPress={createChildIssue}
              >
                {t("web.issue.family.addChildAction")}
              </Button>
            </View>
          </If>
        </View>
      </View>

      <If when={children().length > 0}>
        <View testID="family-dag-section" class="mt-7 border-t border-line pt-5">
          <VdpAnchor testId="family-dag-section" role="region" />
          <View class="mb-2 flex-row items-center justify-between gap-2">
            <View class="flex-row items-center gap-1.5">
              <Icon name="branch" size={13} tone="muted" />
              <Text class="text-xs font-semibold text-muted">{t("web.issue.family.dagTitle")}</Text>
            </View>
            <Button
              size="compact"
              tone="quiet"
              icon="enlarge"
              testID="family-dag-expand"
              onPress={() => dagPreview.set({ kind: "mermaid", source: dagSource() })}
            >
              {t("web.issue.family.openInFull")}
            </Button>
          </View>
          <Diagram source={dagSource()} interactive onPress={(ev) => dagPreview.set({ kind: "mermaid", source: ev.source })} class="my-0" />
          <RichPreviewModal payload={dagPreview()} onClose={() => dagPreview.set(undefined)} />
        </View>
      </If>

      <IssueNotes
        issue={live().id}
        heading={
          <View class="mt-7 border-t border-line pt-5">
            <Text class="text-xs font-semibold text-muted">{t("web.note.issue.title")}</Text>
          </View>
        }
      />
      <IssueActivity issue={live()} />
    </>
  );

  // Close is destructive and sits in the top bar's more menu, not among the panel's acts.
  const panelActs = computed(() => props.issue.stage.acts.filter((action) => action.act !== "close"));
  useIssueDanger(() =>
    props.issue.stage.acts.some((action) => action.act === "close")
      ? { label: t("web.issue.detail.discardIssue"), testid: "issue-discard", disabled: acts.disabled("close"), run: () => acts.go("close") }
      : undefined,
  );
  const side = (
    <>
      <SheetLabel first>{t("web.issue.detail.properties")}</SheetLabel>
      <Property label={t("web.issue.detail.status")} icon={<StatusMark status={live().status} size={13} />}>
        <ReadOnlyValue>{t(`shared.stage.${props.issue.stage.state}`)}</ReadOnlyValue>
      </Property>
      <If when={live().repo}>
        {(repo) => (
          <Property label={t("web.issue.detail.repo")} icon={<Icon name="folder" size={13} tone="muted" />}>
            <ReadOnlyValue>{repo()}</ReadOnlyValue>
          </Property>
        )}
      </If>
      <Property label={t("web.issue.family.children")} icon={<Icon name="issues" size={13} tone="muted" />}>
        <Text class="text-sm text-ink tabular-nums">{String(children().length)}</Text>
      </Property>
      <Property label={t("web.issue.owner.label")} icon={<OwnerMark owner={live().owner} size={15} />} inset trailing>
        <OwnerPicker
          owner={live().owner}
          allIssues={allIssues()}
          disabled={!open()}
          state={labeled().state("owner")}
          testid="issue-owner"
          onChange={(owner) => {
            const before = live().owner ?? { kind: "user", id: "" };
            setLabel({ owner: owner ?? { kind: "user", id: "" } });
            changedToast(t("web.issue.owner.label"), ownerLabel()(owner), () => setLabel({ owner: before }));
          }}
        />
      </Property>
      <Property label={t("web.issue.family.parent")} icon={<Icon name="indent" size={13} tone="muted" />} inset trailing>
        <ParentPicker
          issueId={live().id}
          parentId={live().parent ?? ""}
          allIssues={allIssues()}
          disabled={!open()}
          state={labeled().state("parent")}
          onChange={(parent) => setLabel({ parent })}
        />
      </Property>
      <Property align="start" label={t("web.issue.deps.blockedBy")} icon={<Icon name="lock" size={13} tone="muted" />} inset>
        <BlockedByPicker
          issueId={live().id}
          blockedBy={live().blockedBy}
          allIssues={allIssues()}
          disabled={!open()}
          state={labeled().state("blockedBy")}
          onOpen={props.onOpen}
          onChange={(blockedBy) => setLabel({ blockedBy })}
        />
      </Property>
      <Property align="start" label={t("web.issue.relations.title")} icon={<Icon name="branch" size={13} tone="muted" />} inset>
        <RelationsPicker
          issueId={live().id}
          relations={live().relations ?? []}
          allIssues={allIssues()}
          disabled={!open()}
          state={labeled().state("relations")}
          onOpen={props.onOpen}
          onChange={(relations) => setLabel({ relations })}
        />
      </Property>
      <Property align="start" label={t("web.issue.tags.label")} icon={<Icon name="catalog" size={13} tone="muted" />} inset>
        <TagEditor tags={live().tags ?? []} disabled={!open()} onChange={(tags) => setLabel({ tags })} />
      </Property>
      <SheetLabel divider>{t("web.issue.detail.time")}</SheetLabel>
      <Property label={t("web.issue.dates.startAt")} icon={<Icon name="calendar" size={13} tone="muted" />} inset trailing>
        <DatePropertyEditor
          label={t("web.issue.dates.startAt")}
          value={live().startAt}
          disabled={!open()}
          testid="issue-start-at"
          maxMs={live().dueAt}
          onCommit={(startAt) => setLabel({ startAt })}
        />
      </Property>
      <Property label={t("web.issue.dates.dueAt")} icon={<Icon name="calendar" size={13} tone="muted" />} inset trailing>
        <DatePropertyEditor
          label={t("web.issue.dates.dueAt")}
          value={live().dueAt}
          disabled={!open()}
          testid="issue-due-at"
          minMs={live().startAt}
          onCommit={(dueAt) => setLabel({ dueAt })}
        />
      </Property>
      <Property label={t("web.issue.detail.opened")} icon={<Icon name="clock" size={13} tone="muted" />}>
        <Text class="text-sm text-ink tabular-nums">{dateClockText(props.issue.createdAt)}</Text>
      </Property>
      <If when={props.issue.closedAt}>
        {(at) => (
          <Property label={t("web.issue.detail.closedAt")} icon={<Icon name="clock" size={13} tone="muted" />}>
            <Text class="text-sm text-ink tabular-nums">{dateClockText(at())}</Text>
          </Property>
        )}
      </If>
      <If when={panelActs().length > 0}>
        <View class="mt-4 flex-row flex-wrap items-center gap-2 border-t border-line pt-4">
          <Each of={panelActs()} key={(action) => action.act}>
            {(action) => (
              <Button testID={`act-${action().act}`} disabled={acts.disabled(action().act)} tone="plain" onPress={() => acts.go(action().act)}>
                {acts.label(action().act)}
              </Button>
            )}
          </Each>
        </View>
      </If>
    </>
  );

  return (
    <View testID="issue-family" class="min-h-0 flex-1">
      <IssueSheet heading={heading} main={main} side={side} />
    </View>
  );
}
