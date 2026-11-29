import { t } from "@vibevalley/i18n";

/**
 * The words on confirm and cancel buttons, one per act so a hand learns them once:
 * create makes a new thing, save keeps edits, delete removes, cancel backs out of a form or confirm,
 * dismiss passes on a suggestion (only suggestions). A button that does something else says that act.
 */
export type Verb = "create" | "save" | "delete" | "cancel" | "dismiss";

export const verb = (v: Verb): string => t(`web.base.verb.${v}`);
