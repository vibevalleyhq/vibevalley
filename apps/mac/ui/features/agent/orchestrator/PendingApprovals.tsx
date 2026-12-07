import { Scroll, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { SessionApproval } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Icon } from "../../../design/Icon";
import { Banner } from "../../../design/layout";
import { motionClass } from "../../../design/motion";
import { Bubble } from "../../../design/Tip";
import { createAct } from "../../../infra/act";
import { api, reasonOf } from "../../../infra/api";
import { momentText, wallClockText } from "../../../infra/base/format";
import { useInterval } from "../../../infra/base/timer";
import { useInboxSlice, useSession } from "../../../infra/frame";
import { resourceTag, useQuery, useQueryClient, sessionApprovalsQuery } from "../../../infra/query";

const approvalsQuery = (id: string) => sessionApprovalsQuery({ id });

export function PendingApprovals(props: { id: string }) {
  const client = useQueryClient();
  const inbox = useInboxSlice();
  const session = useSession(() => props.id);
  const query = useQuery(() => approvalsQuery(props.id), {
    revision: () => `${inbox()?.seq ?? 0}:${session()?.phase._tag ?? ""}`,
  });
  useInterval(() => {
    void query.refetch();
  }, 3_000);
  const pending = () => query.data()?.filter((approval) => approval.id === props.id) ?? [];
  const act = createAct();
  const decide = async (approval: SessionApproval, approved: boolean) => {
    if (act.busy()) return;
    await act.run(async () => {
      const { id, taskId, toolCallId } = approval;
      try {
        await api.session.approval.resolve({ id, taskId, toolCallId, approved });
      } finally {
        await client.invalidateTags([resourceTag.sessionApprovals(id)]);
      }
    });
  };
  return (
    <If
      when={query.error()}
      else={
        <If when={pending().length > 0}>
          <View testID="orchestrator-approvals" class="shrink-0 overflow-hidden rounded-lg border border-line bg-page">
            <View class="flex-row items-center justify-between gap-2 border-b border-line bg-warn-soft px-3.5 py-2">
              <View class="min-w-0 flex-1 flex-row items-center gap-2">
                <Icon name="warn" size={14} />
                <Text role="header" class="truncate text-sm font-semibold text-ink">
                  {t("web.orchestrator.approval.title")}
                </Text>
              </View>
              <View class="h-5 flex-row items-center rounded-full bg-warn-soft px-2">
                <Text class="text-2xs font-medium text-warn-ink tabular-nums">{String(pending().length)}</Text>
              </View>
            </View>
            <Scroll class="max-h-72 shrink">
              <Each of={pending()} key={(item) => item.toolCallId}>
                {(item, index) => <ApprovalRow item={item()} first={index() === 0} busy={act.busy()} onDecide={(ok) => void decide(item(), ok)} />}
              </Each>
            </Scroll>
          </View>
        </If>
      }
    >
      <View class="shrink-0 gap-2">
        <Banner testID="orchestrator-approvals-error">{t("web.orchestrator.approval.unavailable", { why: reasonOf(query.error()) })}</Banner>
        <View class="flex-row">
          <Button size="compact" icon="refresh" testID="orchestrator-approvals-retry" disabled={query.fetching()} onPress={() => void query.refetch()}>
            {t("web.orchestrator.approval.retry")}
          </Button>
        </View>
      </View>
    </If>
  );
}

function ApprovalRow(props: { item: SessionApproval; first: boolean; busy: boolean; onDecide: (approved: boolean) => void }) {
  // Only the first call opens its input at once; the rest stay one line until asked, so the list fits.
  const expanded = signal(untracked(() => props.first));
  return (
    <View class={`gap-2 px-3.5 py-3 ${props.first ? "" : "border-t border-line"}`}>
      <View class="flex-row items-center justify-between gap-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-2">
          <View class="rounded-sm bg-side px-2 py-0.5">
            <Text class="truncate font-mono text-xs font-semibold text-ink">{props.item.toolName}</Text>
          </View>
        </View>
        <View tooltip={<Bubble text={momentText(props.item.requestedAtMs)} />} class="shrink-0">
          <Text class="text-xs text-muted tabular-nums">{wallClockText(props.item.requestedAtMs)}</Text>
        </View>
      </View>
      <Text class="text-sm leading-relaxed text-ink">{props.item.reason}</Text>
      <View class="gap-1">
        <View
          role="button"
          accessibilityState={{ expanded: expanded() }}
          onPress={() => expanded.set(!expanded())}
          class="group -ml-1 h-6 flex-row items-center gap-1 self-start rounded-sm px-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
        >
          <View
            class={`size-3.5 shrink-0 items-center justify-center ${motionClass("transition-transform duration-120 ease-out")}`}
            style={{ transform: [{ rotate: expanded() ? "90deg" : "0deg" }] }}
          >
            <Icon name="expand" size={10} tone="faint" />
          </View>
          <Text class="text-xs font-medium text-muted group-hover:text-ink">{t("web.session.trajectory.input")}</Text>
        </View>
        <If when={expanded()}>
          <View class="rounded-md bg-side px-2.5 py-2">
            <Text class="font-mono text-xs leading-relaxed text-ink select-text">{props.item.argumentsJson}</Text>
          </View>
        </If>
      </View>
      <View class="flex-row items-center gap-2 pt-0.5">
        <Button tone="primary" icon="ticked" testID={`approval-allow-${props.item.toolCallId}`} disabled={props.busy} onPress={() => props.onDecide(true)}>
          {t("web.orchestrator.approval.allow")}
        </Button>
        <Button tone="danger" icon="close" testID={`approval-deny-${props.item.toolCallId}`} disabled={props.busy} onPress={() => props.onDecide(false)}>
          {t("web.orchestrator.approval.deny")}
        </Button>
      </View>
    </View>
  );
}
