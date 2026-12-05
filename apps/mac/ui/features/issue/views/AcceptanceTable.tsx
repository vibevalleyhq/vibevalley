import { computed, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { AcceptanceProgress, Issue } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Region } from "../../../design/layout";
import { AcceptanceReviewer, EmbeddedBaseView, type HostedBase } from "../../note";

/** The tally of an acceptance table: passed over all, then what failed and what still waits. */
export function AcceptanceProgressMark(props: { readonly progress: AcceptanceProgress }) {
  const passedW = computed(() => (props.progress.total === 0 ? 0 : Math.round((props.progress.passed / props.progress.total) * 96)));
  const naW = computed(() => (props.progress.total === 0 ? 0 : Math.round((props.progress.notApplicable / props.progress.total) * 96)));
  const failedW = computed(() => (props.progress.total === 0 ? 0 : Math.round((props.progress.failed / props.progress.total) * 96)));
  const parts = computed(() =>
    [
      t("web.issue.acceptance.passed", { passed: props.progress.passed, total: props.progress.total }),
      ...(props.progress.failed > 0 ? [t("web.issue.acceptance.failed", { n: props.progress.failed })] : []),
      ...(props.progress.pending > 0 ? [t("web.issue.acceptance.pending", { n: props.progress.pending })] : []),
    ].join(" · "),
  );
  return (
    <View testID="acceptance-progress" class="flex-row items-center gap-2">
      <Text class={`text-xs tabular-nums ${props.progress.failed > 0 ? "text-berry" : "text-muted"}`}>{parts()}</Text>
      <View testID="acceptance-progress-bar" class="h-1.5 w-24 flex-row overflow-hidden rounded-full bg-line">
        <If when={passedW() > 0}>
          <View class="h-full bg-leaf" style={{ width: passedW() }} />
        </If>
        <If when={naW() > 0}>
          <View class="h-full bg-faint" style={{ width: naW() }} />
        </If>
        <If when={failedW() > 0}>
          <View class="h-full bg-berry" style={{ width: failedW() }} />
        </If>
      </View>
    </View>
  );
}

/** The issue's acceptance table where its body embeds it: the tally and the reviewer over the table itself. */
function AcceptanceTable(props: { readonly issue: Issue }) {
  const reviewing = signal(false);
  return (
    <Region testID="issue-acceptance" class="min-w-0 gap-2 py-1">
      <View class="min-h-6 flex-row items-center justify-between gap-2">
        <Text class="text-xs font-semibold text-muted">{t("web.issue.acceptance.title")}</Text>
        <View class="flex-row items-center gap-2">
          <If when={props.issue.acceptance}>{(p) => <AcceptanceProgressMark progress={p()} />}</If>
          <Button
            size="compact"
            tone="quiet"
            icon="diff"
            disabled={(props.issue.acceptance?.total ?? 0) === 0}
            testID="issue-acceptance-review"
            onPress={() => reviewing.set(true)}
          >
            {t("web.note.compareReview.start")}
          </Button>
        </View>
      </View>
      <If when={props.issue.acceptanceNoteId}>
        {(nid) => (
          <>
            <EmbeddedBaseView noteId={nid()} testid="issue-acceptance-table" />
            <AcceptanceReviewer noteId={nid()} open={reviewing()} onClose={() => reviewing.set(false)} />
          </>
        )}
      </If>
    </Region>
  );
}

/** The issue page draws the body's acceptance table itself, with its tally, where the body embeds it. */
export function acceptanceHost(issue: () => Issue): HostedBase | undefined {
  const noteId = issue().acceptanceNoteId;
  return noteId === undefined ? undefined : { noteId, render: () => <AcceptanceTable issue={issue()} /> };
}
