// Workbench icon names; vector geometry lives in crates/rich/src/icon.rs (VvIcon).
import type { SessionAction } from "@vibevalley/protocol";
import type { IconName } from "@vibevalley/protocol/ui";

export type { IconName };

/** What a helper is doing, as the workbench draws it. */
export const actionIcon: Record<SessionAction, IconName> = {
  run_command: "terminal",
  read_file: "file",
  edit_file: "edit",
  search: "search",
  web: "web",
  mcp: "plug",
  wait: "wait",
  other: "bolt",
  thinking: "idea",
  speaking_text: "chat",
  none: "bolt",
};
