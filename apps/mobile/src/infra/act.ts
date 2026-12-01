import { signal, untracked } from "nsh";

import { t } from "@vibevalley/i18n";
import { type Act, createActCore } from "@vibevalley/protocol/ui";

export type { Act };

/** Mobile action runner with concurrent busy counter and unified refusal/unknown-delivery handling. */
export function createAct(options?: { readonly isOffline?: () => boolean; readonly say?: (reason: string) => void }): Act {
  const running = signal(0);
  const isOffline = options?.isOffline;
  const say = options?.say;
  return createActCore({
    trackRunning: (delta) => running.update((n) => n + delta),
    busy: () => running() > 0,
    ...(isOffline ? { isOffline: () => untracked(isOffline) } : {}),
    ...(say ? { say } : {}),
    offlineMessage: t("web.base.intent.offline"),
    unknownMessage: t("web.base.form.deliveryUnknown"),
  });
}
