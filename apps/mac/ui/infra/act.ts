import { t } from "@vibevalley/i18n";
import { type Act, createActCore } from "@vibevalley/protocol/ui";

import { createSignal } from "./solid";
import { linkIn, useRegistry } from "./state/atom";

export type { Act };

let defaultReporter: (reason: string) => void = () => {};

/** Installs the default refusal reporter (wired to `design/toasts` by `app/DesignHost`). */
export function setDefaultActReporter(reporter: (reason: string) => void): void {
  defaultReporter = reporter;
}

/** Reports an action refusal through the installed host reporter. */
export function reportActRefusal(reason: string): void {
  defaultReporter(reason);
}

/** `say` tells a refusal; defaults to the installed host reporter unless a caller supplies its own. */
export function createAct(say: (reason: string) => void = reportActRefusal): Act {
  const registry = useRegistry();
  // A count, not a flag: of two runs at once, the first to end does not clear the other's busy.
  const [running, setRunning] = createSignal(0);
  return createActCore({
    trackRunning: (delta) => setRunning((n) => n + delta),
    busy: () => running() > 0,
    isOffline: () => linkIn(registry) === "lost",
    say,
    offlineMessage: t("web.base.intent.offline"),
    unknownMessage: t("web.base.form.deliveryUnknown"),
  });
}
