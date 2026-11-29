import { t } from "@vibevalley/i18n";

import { toast } from "../../../design/toasts";

/** A change made in one click says what it became and offers the way back for five seconds (⌘Z while it is up). */
export function changedToast(field: string, value: string, undo: () => unknown) {
  toast(t("web.issue.changedTo", { field, value }), "info", { undo });
}
