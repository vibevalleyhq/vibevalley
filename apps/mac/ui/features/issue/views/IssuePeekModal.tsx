import { computed, signal, Text, View, windowSize, type JSX } from "nsh";
import { Dialog as Base } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { Button } from "../../../design/Button";
import { useModalOverlay } from "../../../design/Dialog";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { fadeAnimation } from "../../../design/motion";
import { VdpAnchor } from "../../../infra/vdpProbe";
import { type BoardCard, cardRepo, cardStatusLabel } from "../model/cards";
import { StatusMark } from "./Marks";
import { createIssueChrome, IssueChromeContext, IssueMoreMenu, IssueNumberPill, IssueParentCrumbView } from "./Sheet";

/** Quick-Peek modal overlay for reviewing and acting on an issue without leaving the board. */
export function IssuePeekModal(props: {
  card: BoardCard;
  blocked: () => boolean;
  instantClose?: boolean | undefined;
  onExpand: (id: string) => void;
  onClose: () => void;
  children: JSX.Element;
}) {
  const expanding = signal(false);
  const instantDismiss = signal(false);
  useModalOverlay(() => !instantDismiss());
  const chrome = createIssueChrome();
  const repo = computed(() => cardRepo(props.card));
  const dims = computed(() => {
    const vp = windowSize();
    const width = Math.min(1260, Math.max(320, Math.min(vp.width - 24, Math.round(vp.width * 0.88))));
    const height = Math.min(940, Math.max(360, Math.min(vp.height - 32, Math.round(vp.height * 0.88))));
    const marginTop = Math.max(16, Math.round((vp.height - height) / 2));
    return { width, height, marginTop };
  });
  const handleExpand = () => {
    if (expanding()) return;
    expanding.set(true);
    setTimeout(() => {
      instantDismiss.set(true);
      props.onExpand(props.card.id);
    }, 24);
  };

  return (
    <Base
      open={!instantDismiss()}
      testID="issue-peek-modal"
      accessibilityLabel={props.card.issue.title}
      animation={expanding() || instantDismiss() || props.instantClose === true ? "none" : fadeAnimation()}
      onOpenChange={(e) => {
        if (!e.open && !instantDismiss() && !props.blocked()) props.onClose();
      }}
      backdropClass="bg-scrim"
      class="mx-auto flex-col overflow-hidden rounded-xl border border-line bg-page shadow-float"
      style={dims()}
    >
      <If when={!instantDismiss()}>
        <VdpAnchor testId="issue-peek-modal" role="dialog" />
      </If>
      <IssueChromeContext.Provider value={chrome}>
        <View testID="issue-peek-surface" class="min-h-0 flex-1">
          <View class="h-11 shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-side px-4">
            <View class="min-w-0 flex-1 flex-row items-center gap-2">
              <IssueParentCrumbView />
              <IssueNumberPill number={props.card.issue.number} />
              <If when={repo()}>
                {(r) => (
                  <View class="h-6 min-w-0 shrink flex-row items-center gap-1 rounded-md border border-line bg-page px-2">
                    <Icon name="folder" size={12} tone="muted" />
                    <Text class="min-w-0 truncate text-xs font-medium text-muted">{r()}</Text>
                  </View>
                )}
              </If>
              <View testID="issue-peek-status" class="h-6 shrink-0 flex-row items-center gap-1.5 rounded-full bg-hover px-2">
                <StatusMark status={props.card.issue.status} size={12} />
                <Text class="text-2xs font-medium text-muted">{cardStatusLabel(props.card)}</Text>
              </View>
            </View>
            <View class="shrink-0 flex-row items-center gap-1.5">
              <IssueMoreMenu issueNumber={props.card.issue.number} />
              <If when={chrome.hasSheet()}>
                <IconButton
                  testid="issue-peek-inspector-toggle"
                  icon="sidebarRight"
                  size={14}
                  pressed={chrome.inspectorVisible()}
                  label={t("web.issue.detail.properties")}
                  onClick={() => chrome.toggleInspector()}
                />
              </If>
              <Button tone="plain" icon="enlarge" testID="issue-peek-expand" onPress={handleExpand}>
                {t("web.issue.peek.expand")}
              </Button>
              <IconButton testid="issue-peek-close" icon="close" size={14} label={t("web.issue.peek.close")} onClick={() => props.onClose()} />
            </View>
          </View>
          <View class="min-h-0 flex-1">{props.children}</View>
        </View>
      </IssueChromeContext.Provider>
    </Base>
  );
}
