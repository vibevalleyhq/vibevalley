// The global VibeValley workbench (`view: "vibevalley"` in
// ui/App.tsx): the ported apps/web App on the bridge to the Rust server.
// Params: `route` (where it opens, default "/"), `locale` ("zh" default, "en").
import "../infra/polyfill";
import { cleanup } from "nsh";

import { act, onHostEvent } from "../infra/bridge";
import { readHostParams } from "../infra/hostParams";
import { appHistory } from "../infra/router";
import { SOUNDS, playSound, type SoundName } from "../infra/sound";
import { App } from "./Workbench";

const isSoundName = (name: string): name is SoundName => Object.hasOwn(SOUNDS, name);

export function VibeValley() {
  const params = readHostParams();
  const route = params.route;
  if (route !== undefined && route !== "/") appHistory.navigate(route, { replace: true });
  let applyingHostRoute = false;
  cleanup(
    onHostEvent("route", (to) => {
      if (typeof to !== "string") return;
      applyingHostRoute = true;
      try {
        appHistory.navigate(to);
      } finally {
        applyingHostRoute = false;
      }
    }),
  );
  if (params.globalShell) {
    cleanup(
      onHostEvent("farm-sound", (name) => {
        if (typeof name === "string" && isSoundName(name)) playSound(name);
      }),
    );
    const changed = () => {
      if (applyingHostRoute) return;
      act({ type: "global_route", path: appHistory.read().pathname });
    };
    cleanup(appHistory.subscribe(changed));
    changed();
  }
  return <App />;
}
