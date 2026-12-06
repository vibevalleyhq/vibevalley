// Test and story entry of the whole workbench (vv/VibeValley.tsx), as the
// app hosts it: tests play the host (fixtures/fakeHost.ts).
import "../infra/polyfill";
import { host, mount } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { applyMotion } from "../design/motion";
import { useBridge } from "../infra/bridged";
import { readHostParams } from "../infra/hostParams";
import { VibeValley } from "./VibeValley";

const params = readHostParams();
setLocale(params.locale);
applyMotion(params.motion);
host.on("locale", (loc) => {
  if (loc === "en" || loc === "zh") setLocale(loc);
});
host.on("motion", applyMotion);
useBridge();
mount(VibeValley);
