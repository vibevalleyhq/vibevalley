import { Clipboard, Text, type JSX } from "nsh";
import { MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { ContextMenu } from "../../design/Menu";
import { api, background } from "../../infra/api";
import { act } from "../../infra/bridge";
import { menuDangerItemClass, menuItemClass, menuPopupClass, menuSeparatorClass } from "../chrome";
import { repoFoldKey, type RepoNode, type SidebarTreeCtx } from "./model";

export function RepoContextMenu(props: { repo: RepoNode; ctx: SidebarTreeCtx; trigger: JSX.Element }) {
  return (
    <ContextMenu trigger={props.trigger} popupClass={menuPopupClass}>
      <MenuItem
        onSelect={() => {
          props.ctx.setFold(repoFoldKey(props.repo), true);
          act({ type: "new_chat_at", path: props.repo.path });
        }}
        class={menuItemClass}
      >
        <Text class="text-sm text-ink">{t("web.shell.sidebar.newChatHere")}</Text>
      </MenuItem>
      <MenuItem
        onSelect={() => {
          act({ type: "new_terminal_at", path: props.repo.path });
        }}
        class={menuItemClass}
      >
        <Text class="text-sm text-ink">{t("web.shell.sidebar.newTerminalHere")}</Text>
      </MenuItem>
      <MenuSeparator class={menuSeparatorClass} />
      <MenuItem testID={`sidebar-repo-menu-details-${props.repo.name}`} onSelect={() => props.ctx.openRepoDetail(props.repo.path)} class={menuItemClass}>
        <Text class="text-sm text-ink">{t("web.shell.sidebar.repoDetails")}</Text>
      </MenuItem>
      <MenuItem onSelect={() => background(api.host.reveal(props.repo.path))} class={menuItemClass}>
        <Text class="text-sm text-ink">{t("web.shell.sidebar.revealInFinder")}</Text>
      </MenuItem>
      <MenuItem onSelect={() => void Clipboard.writeText(props.repo.path)} class={menuItemClass}>
        <Text class="text-sm text-ink">{t("web.shell.sidebar.copyPath")}</Text>
      </MenuItem>
      <If when={props.repo.projectId !== undefined && !props.repo.vibevalley}>
        <MenuSeparator class={menuSeparatorClass} />
        <MenuItem
          onSelect={() => {
            if (props.ctx.hoveredKey() === repoFoldKey(props.repo)) props.ctx.setHoveredKey(null);
            act({ type: "close_project", id: props.repo.projectId! });
          }}
          class={menuDangerItemClass}
        >
          <Text class="text-sm text-berry">{t("web.shell.sidebar.closeFolderMenu")}</Text>
        </MenuItem>
      </If>
    </ContextMenu>
  );
}
