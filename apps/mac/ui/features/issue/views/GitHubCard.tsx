import { computed, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { GitHubRef, GitHubRefState } from "@vibevalley/protocol";
import type { ThemeTone } from "@vibevalley/ui/components";

import { Icon } from "../../../design/Icon";
import { Bubble } from "../../../design/Tip";
import { api, background } from "../../../infra/api";

// Water (blue) means work in progress, so an open ref reads as the leaf green GitHub itself uses for open.
const stateTone: Record<GitHubRefState, ThemeTone> = {
  draft: "faint",
  open: "leaf",
  merged: "accent",
  completed: "accent",
  closed: "berry",
};

/** One GitHub pull request or issue as a row: kind icon tinted by its state, its title, then only the facts `gh` gave. The whole row opens it on GitHub. */
export function GitHubCard(props: { item: GitHubRef; testid?: string | undefined }) {
  const refText = computed(() => t("web.issue.github.ref", { repo: props.item.repo, n: props.item.number }));
  const title = computed(() => props.item.title?.trim() || refText());
  // Without a title the ref is the headline; the kind word keeps the second line from going empty.
  const lead = computed(() => (props.item.title?.trim() ? refText() : t(`web.issue.github.kinds.${props.item.kind}`)));
  const branches = computed(() =>
    props.item.head && props.item.base ? t("web.issue.github.branches", { head: props.item.head, base: props.item.base }) : undefined,
  );
  const diff = computed(() => {
    const add = props.item.additions;
    const del = props.item.deletions;
    return add === undefined && del === undefined ? undefined : { add: add ?? 0, del: del ?? 0 };
  });
  const checks = computed(() => {
    const c = props.item.checks;
    return c && c.passed + c.failed + c.pending > 0 ? c : undefined;
  });
  return (
    <View
      role="link"
      testID={props.testid ?? "github-card"}
      accessibilityLabel={t("web.issue.github.open", { ref: refText() })}
      onPress={() => background(api.host.openUrl({ url: props.item.url }))}
      class="min-w-0 flex-row items-start gap-2.5 rounded-lg border border-line bg-page px-3 py-2 hover:border-line-strong hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
    >
      <View class="h-5 shrink-0 items-center justify-center">
        <Icon name={props.item.kind === "pull_request" ? "branch" : "issues"} size={14} tone={props.item.state ? stateTone[props.item.state] : "muted"} />
      </View>
      <View class="min-w-0 flex-1 gap-0.5">
        <View class="min-w-0" tooltip={<Bubble text={title()} />}>
          <Text testID="github-card-title" class="truncate text-sm leading-5 font-medium text-ink">
            {title()}
          </Text>
        </View>
        <View testID="github-card-meta" class="min-w-0 flex-row flex-wrap items-center gap-x-1.5">
          <Text class="text-xs text-muted tabular-nums">{lead()}</Text>
          <If when={props.item.state}>
            {(state) => (
              <>
                <Text class="text-xs text-faint">·</Text>
                <Text testID="github-card-state" class="text-xs text-muted">
                  {t(`web.issue.github.states.${state()}`)}
                </Text>
              </>
            )}
          </If>
          <If when={branches()}>
            {(b) => (
              <>
                <Text class="text-xs text-faint">·</Text>
                <Text class="max-w-64 truncate text-xs text-muted">{b()}</Text>
              </>
            )}
          </If>
          <If when={diff()}>
            {(d) => (
              <>
                <Text class="text-xs text-faint">·</Text>
                <Text class="text-xs text-ok-ink tabular-nums">{`+${d().add}`}</Text>
                <Text class="text-xs text-berry tabular-nums">{`−${d().del}`}</Text>
              </>
            )}
          </If>
          <If when={checks()}>
            {(c) => (
              <>
                <Text class="text-xs text-faint">·</Text>
                <View
                  testID="github-card-checks"
                  accessible
                  accessibilityLabel={t("web.issue.github.checksLabel", { passed: c().passed, failed: c().failed, pending: c().pending })}
                  class="flex-row items-center gap-1.5"
                >
                  <If when={c().passed > 0}>
                    <View class="flex-row items-center gap-0.5">
                      <Icon name="check" size={10} tone="leaf" />
                      <Text class="text-xs text-muted tabular-nums">{String(c().passed)}</Text>
                    </View>
                  </If>
                  <If when={c().failed > 0}>
                    <View class="flex-row items-center gap-0.5">
                      <Icon name="cross" size={10} tone="berry" />
                      <Text class="text-xs text-muted tabular-nums">{String(c().failed)}</Text>
                    </View>
                  </If>
                  <If when={c().pending > 0}>
                    <View class="flex-row items-center gap-0.5">
                      <Icon name="wait" size={10} tone="faint" />
                      <Text class="text-xs text-muted tabular-nums">{String(c().pending)}</Text>
                    </View>
                  </If>
                </View>
              </>
            )}
          </If>
        </View>
      </View>
    </View>
  );
}
