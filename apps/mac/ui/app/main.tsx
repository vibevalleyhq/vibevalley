// Test and story entry of the whole workbench (vv/VibeValley.tsx), as the
// app hosts it: tests play the host (fixtures/fakeHost.ts).
import "../infra/polyfill";
import { mount } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { applyMotion } from "../design/motion";
import { onHostEvent } from "../infra/bridge";
import { useBridge } from "../infra/bridged";
import { readHostParams } from "../infra/hostParams";
import { VibeValley } from "./VibeValley";

const params = readHostParams();
setLocale(params.locale);
applyMotion(params.motion);
onHostEvent("locale", (loc) => {
  if (loc === "en" || loc === "zh") setLocale(loc);
});
onHostEvent("motion", applyMotion);
useBridge();
mount(VibeValley);
