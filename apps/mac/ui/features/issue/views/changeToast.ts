import { t } from "@vibevalley/i18n";

import { toast } from "../../../design/toasts";

/** Five seconds, ⌘Z while it is up. */
export function changedToast(field: string, value: string, undo: () => unknown) {
  toast(t("web.issue.changedTo", { field, value }), "info", { undo });
}
