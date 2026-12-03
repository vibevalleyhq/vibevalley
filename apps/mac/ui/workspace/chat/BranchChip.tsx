import { Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Icon } from "../../design/Icon";
import { Bubble } from "../../design/Tip";
import { ago } from "../../infra/base/format";

export interface ComposerBranch {
  readonly name: string;
  /** The worktree the chat works in. */
  readonly path?: string | undefined;
  readonly added?: number | undefined;
  readonly removed?: number | undefined;
  /** When the newest commit on the branch was made, in ms. */
  readonly lastCommitAt?: number | undefined;
}

function branchDetails(b: ComposerBranch): string {
  const lines: string[] = [];
  if (b.path) lines.push(b.path);
  if (b.added !== undefined && b.removed !== undefined) {
    lines.push(b.added + b.removed > 0 ? t("web.shell.chat.branchLines", { added: b.added, removed: b.removed }) : t("web.shell.chat.branchClean"));
  }
  if (b.lastCommitAt !== undefined) lines.push(t("web.shell.chat.branchLastCommit", { ago: ago(b.lastCommitAt, Date.now()) }));
  return lines.join("\n");
}

/** The branch the chat works on; hovering tells the worktree, its uncommitted lines and when it was last committed to. */
export function BranchChip(props: { branch: ComposerBranch }) {
  return (
    <View
      testID="chat-branch"
      accessibilityLabel={props.branch.name}
      tooltip={<Bubble text={branchDetails(props.branch)} placement="top" />}
      class="h-6 min-w-0 shrink flex-row items-center gap-1 overflow-hidden rounded-md px-1.5 hover:bg-hover"
    >
      <View class="shrink-0">
        <Icon name="branch" size={11} tone="muted" />
      </View>
      <Text class="min-w-0 shrink truncate font-mono text-2xs text-muted">{props.branch.name}</Text>
    </View>
  );
}
