import { Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Dialog } from "../../../../design/Dialog";
import { Kbd } from "../../../../design/layout";

type ShortcutKey =
  | "web.issue.shortcuts.new"
  | "web.issue.shortcuts.next"
  | "web.issue.shortcuts.previous"
  | "web.issue.shortcuts.peek"
  | "web.issue.shortcuts.open"
  | "web.issue.shortcuts.status"
  | "web.issue.shortcuts.palette"
  | "web.issue.shortcuts.help";

/** The board's keys, in the order a user meets them; `keys` are shown as keycaps. */
export const ISSUE_SHORTCUTS: readonly { readonly keys: readonly string[]; readonly label: ShortcutKey }[] = [
  { keys: ["C"], label: "web.issue.shortcuts.new" },
  { keys: ["J", "↓"], label: "web.issue.shortcuts.next" },
  { keys: ["K", "↑"], label: "web.issue.shortcuts.previous" },
  { keys: ["↵"], label: "web.issue.shortcuts.peek" },
  { keys: ["E"], label: "web.issue.shortcuts.open" },
  { keys: ["S"], label: "web.issue.shortcuts.status" },
  { keys: ["⌘K"], label: "web.issue.shortcuts.palette" },
  { keys: ["?"], label: "web.issue.shortcuts.help" },
];

/** Every key the issues page answers to, opened with `?` or the toolbar's keyboard button. */
export function ShortcutSheet(props: { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={props.open} onClose={props.onClose} title={t("web.issue.shortcuts.title")} size="sm" testid="issue-shortcuts">
      <View class="gap-1.5">
        <Each of={ISSUE_SHORTCUTS} key={(s) => s.label}>
          {(s) => (
            <View testID="issue-shortcut-row" class="min-h-7 flex-row items-center gap-3">
              <Text class="min-w-0 flex-1 text-sm text-ink">{t(s().label)}</Text>
              <View class="shrink-0 flex-row items-center gap-1">
                <Each of={s().keys} key={(k) => k}>
                  {(k) => <Kbd size="sm">{k()}</Kbd>}
                </Each>
              </View>
            </View>
          )}
        </Each>
      </View>
    </Dialog>
  );
}
