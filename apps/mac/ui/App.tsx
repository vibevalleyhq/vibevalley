// Entry of workbench views (`is_workbench_view` in apps/mac/src/hosted/bundle.rs).
// Shell surfaces and farm overlays load `ShellApp.tsx` instead.
import "./infra/polyfill";
import "./infra/i18nBoot";
import { host, mount, Text, View, type Component } from "nsh";

import { setLocale } from "@vibevalley/i18n";

import { HostDesignProvider, installMotionReporter } from "./app/DesignHost";
import { VibeValley } from "./app/VibeValley";
import { applyMotion } from "./design/motion";
import { viewName } from "./infra/bridge";
import { useBridge } from "./infra/bridged";
import { readHostMotion } from "./infra/hostParams";
import { installUiErrorLogging } from "./infra/uiLogger";
import { installVdpProbe } from "./infra/vdpProbe";

function Unknown() {
  return (
    <View class="flex-1 items-center justify-center bg-side">
      <Text class="text-sm text-muted">No hosted view named “{viewName()}”.</Text>
    </View>
  );
}

const views: Record<string, Component> = {
  // The shell opens it as `vv`; `vibevalley` is the name the views use.
  vv: VibeValley,
  vibevalley: VibeValley,
};

host.on("locale", (loc) => {
  if (loc === "en" || loc === "zh") setLocale(loc);
});
installMotionReporter();
applyMotion(readHostMotion());
host.on("motion", applyMotion);
if (host.available()) {
  installUiErrorLogging(viewName());
  useBridge();
  installVdpProbe();
}

const Surface = views[viewName()] ?? Unknown;
mount(() => (
  <HostDesignProvider>
    <Surface />
  </HostDesignProvider>
));
if (host.available()) host.post("action", { type: "ready" });
