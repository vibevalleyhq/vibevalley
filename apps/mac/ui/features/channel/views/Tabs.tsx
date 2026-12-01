import { computed, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { type Channel, type CronView, ISSUE_STATUS_TONES } from "@vibevalley/protocol";

import { Button, ButtonLink } from "../../../design/Button";
import { ConfirmDialog } from "../../../design/ConfirmButton";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Empty } from "../../../design/layout";
import { Dot } from "../../../design/Tag";
import { verb } from "../../../design/verbs";
import { createAct } from "../../../infra/act";
import { api } from "../../../infra/api";
import { useNow } from "../../../infra/base/dom";
import { useBoardSlice, useCollabSlice, useOpsSlice, useSessionsSlice } from "../../../infra/frame";
import { useRouter } from "../../../infra/router";
import { chatPath, sessionThreadOf } from "../model/places";
import { HelperFace, sessionPhaseText } from "./presence";

/** The issues worked in this channel: those of the sessions arranged here (the general holds sessions arranged nowhere). */
export function ChannelIssues(props: { channel: Channel }) {
  const sessionsSlice = useSessionsSlice();
  const board = useBoardSlice();
  const collab = useCollabSlice();
  const router = useRouter();
  const now = useNow();
  const rows = computed(() => {
    const here = (sessionsSlice()?.sessions ?? []).filter((h) => {
      if (h.freeUser === true || h.issue === undefined) return false;
      return h.channel ? h.channel === props.channel.id : props.channel.default;
    });
    const issues = board()?.issues ?? [];
    return here.flatMap((h) => {
      const issue = issues.find((i) => i.id === h.issue);
      return issue ? [{ issue, session: h }] : [];
    });
  });
  return (
    <If
      when={rows().length > 0}
      else={
        <View class="flex-1 p-4">
          <Empty
            testid="tab-empty"
            icon="issues"
            title={t("web.channel.issues.emptyTitle")}
            description={t("web.channel.issues.empty")}
            action={
              <ButtonLink href="/issues" size="compact" icon="issues">
                {t("web.channel.issues.openBoard")}
              </ButtonLink>
            }
          />
        </View>
      }
    >
      <Scroll class="flex-1" contentClass="gap-1 p-4">
        <Each of={rows()} key={(r) => `${r.issue.id}:${r.session.id}`}>
          {(r) => {
            const thread = () => sessionThreadOf(collab()?.chat, r().session);
            return (
              <View
                role="link"
                testID={`channel-issue-${r().issue.number}`}
                onPress={() => router.navigate(`/issues/${encodeURIComponent(r().issue.id)}`)}
                class="flex-row items-center gap-3 rounded-lg px-3 py-2.5 hover:bg-hover"
              >
                <Dot tone={ISSUE_STATUS_TONES[r().issue.status]} size={8} ring={false} />
                <View class="min-w-0 flex-1 gap-0.5">
                  <View class="flex-row items-baseline gap-2">
                    <Text class="shrink-0 text-xs font-medium text-muted tabular-nums">{`#${r().issue.number}`}</Text>
                    <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{r().issue.title}</Text>
                  </View>
                  <View class="flex-row items-center gap-1.5">
                    <HelperFace agent={r().session.profile ?? ""} runtime={r().session.runtime} size={16} />
                    <Text class="min-w-0 flex-1 truncate text-xs text-muted">{`${r().session.name} · ${sessionPhaseText(r().session, now())}`}</Text>
                  </View>
                </View>
                <If when={thread()}>
                  {(shown) => (
                    <Button icon="thread" size="compact" tone="quiet" class="shrink-0" onPress={() => router.navigate(chatPath(shown()))}>
                      {t("web.channel.issues.thread")}
                    </Button>
                  )}
                </If>
              </View>
            );
          }}
        </Each>
      </Scroll>
    </If>
  );
}

/** `onExample` puts an example request in the channel's box: a cron is made by asking the assistant. */
export function Crons(props: { channel: Channel; onExample: (text: string) => void }) {
  const ops = useOpsSlice();
  const crons = computed(() => (ops()?.crons ?? []).filter((s) => s.channel === props.channel.id));
  return (
    <If
      when={crons().length > 0}
      else={
        <View class="flex-1 p-4">
          <Empty
            testid="tab-empty"
            icon="clock"
            title={t("web.channel.crons.emptyTitle")}
            description={t("web.channel.crons.empty")}
            action={
              <Button size="compact" icon="chat" testID="cron-example" onPress={() => props.onExample(t("web.channel.crons.example"))}>
                {t("web.channel.crons.example")}
              </Button>
            }
          />
        </View>
      }
    >
      <Scroll class="flex-1" contentClass="gap-2.5 p-4">
        <Each of={crons()} key={(s) => s.id}>
          {(s) => <CronCard s={s()} />}
        </Each>
      </Scroll>
    </If>
  );
}

function CronCard(props: { s: CronView }) {
  const deleting = signal(false);
  const act = createAct();
  const setEnabled = (enabled: boolean) => {
    const id = props.s.id;
    return act.run(() => api.cron.update({ id, enabled }));
  };
  const remove = () => {
    const id = props.s.id;
    return act.run(() => api.cron.delete({ id }));
  };
  const meta = computed(() =>
    [
      props.s.whenText,
      props.s.pending ? props.s.nextText : t("web.channel.crons.next", { next: props.s.nextText }),
      ...(props.s.agent ? [t("web.channel.crons.direct", { agent: props.s.agent })] : []),
      // Only an orchestrator has the cron tool, so an agent's cron is the orchestrator's.
      ...(props.s.by === "agent" ? [t("web.channel.crons.byOrchestrator")] : []),
    ].join(" · "),
  );
  return (
    <View
      testID={`cron-${props.s.id}`}
      accessibilityLabel={t("web.channel.crons.label", { name: props.s.name })}
      class={`flex-row items-start gap-3 rounded-lg border border-line bg-page px-3.5 py-3 ${!(props.s.enabled || props.s.pending) ? "border-dashed" : ""}`}
    >
      <View class="mt-0.5 h-8 w-8 shrink-0 items-center justify-center rounded-md bg-side">
        <Icon name="clock" size={16} tone={props.s.enabled || props.s.pending ? "ink" : "muted"} />
      </View>
      <View class="min-w-0 flex-1 gap-1">
        <View class="flex-row flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <Text class="text-sm font-semibold text-ink">{props.s.name}</Text>
          <Text class="min-w-0 truncate text-xs text-muted">{meta()}</Text>
        </View>
        <Text class="text-sm text-ink">{props.s.text}</Text>
      </View>
      <If
        when={props.s.pending}
        else={
          <View class="shrink-0 flex-row items-center gap-1.5">
            <Button tone={props.s.enabled ? "primary" : "plain"} testID="cron-toggle" onPress={() => void setEnabled(!props.s.enabled)}>
              {props.s.enabled ? t("web.channel.crons.on") : t("web.channel.crons.off")}
            </Button>
            <IconButton
              icon="delete"
              tone="danger"
              testid="delete"
              label={t("web.channel.crons.removeWhich", { name: props.s.name })}
              onClick={() => deleting.set(true)}
            />
            <ConfirmDialog
              open={deleting()}
              onClose={() => deleting.set(false)}
              question={t("web.channel.crons.removeAsk", { name: props.s.name })}
              confirm={verb("delete")}
              testid="cron-delete"
              onConfirm={() => remove()}
            />
          </View>
        }
      >
        <View class="shrink-0 flex-row items-center gap-1.5">
          <Button
            tone="primary"
            icon="check"
            accessibilityLabel={t("web.channel.crons.approveWhich", { name: props.s.name })}
            onPress={() => void setEnabled(true)}
          >
            {t("web.channel.crons.approve")}
          </Button>
          <Button icon="cross" accessibilityLabel={t("web.channel.crons.refuseWhich", { name: props.s.name })} onPress={() => void remove()}>
            {verb("dismiss")}
          </Button>
        </View>
      </If>
    </View>
  );
}
