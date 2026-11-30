import { t } from "@vibevalley/i18n";
import type { Missing } from "@vibevalley/protocol";

/** Where each thing a feature lacks is set up. */
const placeOf: Record<Missing, string> = {
  deepseekKey: "/settings/providers",
  mossAccount: "/settings/providers",
  mossKey: "/settings/providers",
  mossOff: "/settings/providers",
  binding: "/settings/models",
};

/** What a feature lacks, in words, and the settings page that fixes it (SettingsStatus.readiness says what lacks). */
export const fixOf = (missing: Missing) => ({ words: t(`web.setting.missing.${missing}`), href: placeOf[missing] });

/** Settings route for an optional typed remediation target, or undefined when none applies. */
export const fixHrefOf = (missing: Missing | undefined): string | undefined => (missing !== undefined ? placeOf[missing] : undefined);
