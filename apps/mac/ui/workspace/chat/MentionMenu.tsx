import { Scroll, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Icon } from "../../design/Icon";
import type { MentionFileItem } from "./chatHelpers";

/** Workspace files matching `@query`, shown above the composer input. */
export function MentionMenu(props: { readonly items: readonly MentionFileItem[]; readonly active: number; readonly onPick: (item: MentionFileItem) => void }) {
  return (
    <View testID="chat-mention-menu" accessibilityLabel={t("web.shell.chat.mentionTitle")} class="border-b border-line px-1.5 pt-1.5 pb-1">
      <If when={props.items.length > 0} else={<Text class="px-2 py-1.5 text-xs text-muted">{t("web.shell.chat.mentionEmpty")}</Text>}>
        <Scroll class="max-h-52" contentClass="gap-px">
          <Each of={props.items} key={(item) => item.path}>
            {(item, i) => (
              <View
                role="button"
                testID={`chat-mention-${item().name}`}
                accessibilityState={{ selected: i() === props.active }}
                onPress={() => props.onPick(item())}
                class={`h-7 flex-row items-center gap-2 rounded-md px-2 ${i() === props.active ? "bg-selected" : "hover:bg-hover"}`}
              >
                <Icon name="file" size={12} tone="muted" />
                <Text class="shrink-0 font-mono text-xs text-ink">{item().name}</Text>
                <Text class="min-w-0 flex-1 truncate font-mono text-2xs text-faint">{item().path}</Text>
              </View>
            )}
          </Each>
        </Scroll>
      </If>
    </View>
  );
}
