import "./infra/polyfill";
import "./infra/i18nBoot";
import { host, mount, Text, View, type Component } from "nsh";

import { setLocale } from "@vibevalley/i18n";

import { createAppDesignHost, installMotionReporter } from "./app/DesignHost";
import { DesignHostProvider } from "./design/host";
import { applyMotion } from "./design/motion";
import { FarmForm } from "./farm/FarmForm";
import { FarmPhone } from "./farm/FarmPhone";
import { DevToolsApp } from "./features/devtools/DevToolsApp";
import { dictateSlot } from "./features/voice";
import { act, viewName } from "./infra/bridge";
import { useBridge } from "./infra/bridged";
import { createSlices, SlicesContext } from "./infra/frame";
import { readHostMotion } from "./infra/hostParams";
import { installUiErrorLogging } from "./infra/uiLogger";
import { installVdpProbe } from "./infra/vdpProbe";
import { BridgeProbe } from "./workspace/BridgeProbe";
import { WorkspaceChatPane } from "./workspace/ChatPane";
import { WorkspaceFilesPane } from "./workspace/FilesCompanionPane";
import { Palette } from "./workspace/Palette";
import { Sidebar } from "./workspace/Sidebar";
import { WorkspaceTrajectoryPane } from "./workspace/TrajectoryPane";

const shellDesignHost = createAppDesignHost((path) => act({ type: "open_route", path }));

function Unknown() {
  return (
    <View class="flex-1 items-center justify-center bg-side">
      <Text class="text-sm text-muted">No hosted shell view named “{viewName()}”.</Text>
    </View>
  );
}

const views: Record<string, Component> = {
  devtools: DevToolsApp,
  "farm-form": FarmForm,
  "farm-phone": FarmPhone,
  sidebar: Sidebar,
  palette: Palette,
  "workspace-chat": () => <WorkspaceChatPane dictate={dictateSlot} />,
  "workspace-trajectory": WorkspaceTrajectoryPane,
  "workspace-files": WorkspaceFilesPane,
  probe: BridgeProbe,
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
mount(() => {
  const shellSlices = createSlices();
  return (
    <SlicesContext.Provider value={shellSlices}>
      <DesignHostProvider host={shellDesignHost}>
        <Surface />
      </DesignHostProvider>
    </SlicesContext.Provider>
  );
});
if (host.available()) host.post("action", { type: "ready" });
