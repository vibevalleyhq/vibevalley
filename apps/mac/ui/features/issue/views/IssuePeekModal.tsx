import { computed, keymap, signal, Text, View, type JSX } from "nsh";
import { Dialog as Base } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { useModalOverlay } from "../../../design/Dialog";
import { IconButton } from "../../../design/IconButton";
import { fadeAnimation } from "../../../design/motion";
import { useViewport } from "../../../infra/base/viewport";
import { VdpAnchor } from "../../../infra/vdpProbe";
import { type BoardCard, cardStatusLabel } from "../model/cards";
import { StatusMark } from "./Marks";
import { createIssueChrome, IssueChromeContext, IssueMoreMenu, IssueNumberPill, IssueParentCrumbView } from "./Sheet";

/** Quick-Peek modal overlay for reviewing and acting on an issue without leaving the board. */
export function IssuePeekModal(props: {
  card: BoardCard;
  blocked: () => boolean;
  instantClose?: boolean | undefined;
  position?: { index: number; total: number } | undefined;
  onStep?: ((delta: -1 | 1) => void) | undefined;
  onExpand: (id: string) => void;
  onClose: () => void;
  children: JSX.Element;
}) {
  const expanding = signal(false);
  const instantDismiss = signal(false);
  useModalOverlay(() => !instantDismiss());
  const chrome = createIssueChrome();
  const viewport = useViewport();
  const dims = computed(() => {
    const vp = viewport();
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
  keymap.bind(
    {
      e: () => {
        if (!props.blocked() && !instantDismiss()) handleExpand();
      },
      j: () => {
        if (!props.blocked() && !instantDismiss()) props.onStep?.(1);
      },
      k: () => {
        if (!props.blocked() && !instantDismiss()) props.onStep?.(-1);
      },
    },
    { when: "notEditing" },
  );

  return (
    <Base
      open={!instantDismiss()}
      testID="issue-peek-modal"
      accessibilityLabel={props.card.issue.title}
      animation={expanding() || instantDismiss() || props.instantClose === true ? "none" : fadeAnimation()}
      onOpenChange={(e) => {
        if (!e.open && !instantDismiss() && !props.blocked()) {
          if (!chrome.wide() && chrome.drawerOpen()) {
            chrome.closeDrawer();
            return;
          }
          props.onClose();
        }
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
            <View class="min-w-0 flex-1 flex-row items-center gap-1.5 overflow-hidden">
              <IssueParentCrumbView />
              <IssueNumberPill number={props.card.issue.number} />
              <View testID="issue-peek-status" class="h-6 shrink-0 flex-row items-center gap-1.5 rounded-full bg-hover px-2">
                <StatusMark status={props.card.issue.status} size={12} />
                <Text class="text-2xs font-medium text-muted">{cardStatusLabel(props.card)}</Text>
              </View>
            </View>
            <View class="shrink-0 flex-row items-center gap-1.5">
              <If when={props.position && props.position.total > 1 && props.onStep}>
                <View class="mr-1 flex-row items-center gap-0.5">
                  <IconButton
                    testid="issue-peek-prev"
                    icon="back"
                    size={12}
                    label="K"
                    disabled={(props.position?.index ?? 0) <= 0}
                    onClick={() => props.onStep?.(-1)}
                  />
                  <Text class="px-1 text-2xs text-faint tabular-nums">{`${(props.position?.index ?? 0) + 1}/${props.position?.total ?? 0}`}</Text>
                  <IconButton
                    testid="issue-peek-next"
                    icon="next"
                    size={12}
                    label="J"
                    disabled={(props.position?.index ?? 0) >= (props.position?.total ?? 1) - 1}
                    onClick={() => props.onStep?.(1)}
                  />
                </View>
              </If>
              <IconButton testid="issue-peek-expand" icon="open" size={14} label={t("web.issue.peek.expand")} onClick={handleExpand} />
              <If when={chrome.hasSheet()}>
                <IconButton
                  testid="issue-inspector-toggle"
                  icon="sidebarRight"
                  size={14}
                  pressed={chrome.inspectorVisible()}
                  label={t("web.issue.detail.properties")}
                  onClick={() => chrome.toggleInspector()}
                />
              </If>
              <IssueMoreMenu issueNumber={props.card.issue.number} />
              <IconButton testid="issue-peek-close" icon="close" size={14} label={t("web.issue.peek.close")} onClick={() => props.onClose()} />
            </View>
          </View>
          <View class="min-h-0 flex-1">{props.children}</View>
        </View>
      </IssueChromeContext.Provider>
    </Base>
  );
}
