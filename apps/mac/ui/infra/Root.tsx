import { cleanup, host, type JSX } from "nsh";

import { createSlices, slices, SlicesContext, subscribeLive } from "./frame";
import { QueryProvider, refetchOnRelink, resourceTag, useQueryClient } from "./query";
import { Router } from "./router";
import type { RouterHistory } from "./router/history";
import { pageRegistry, RegistryContext } from "./state/atom";

export function Root(props: { history?: RouterHistory; children: JSX.Element }) {
  return (
    <Router history={props.history}>
      <SlicesContext.Provider value={createSlices()}>
        <RegistryContext.Provider value={pageRegistry}>
          <QueryProvider>
            <Opened />
            {props.children}
          </QueryProvider>
        </RegistryContext.Provider>
      </SlicesContext.Provider>
    </Router>
  );
}

function Opened() {
  const queries = useQueryClient();
  cleanup(refetchOnRelink(slices, queries));
  cleanup(host.on("repos-changed", () => void queries.invalidateTags([resourceTag.repos()])));
  cleanup(
    subscribeLive((ev) => {
      if (ev.type === "runtime") {
        void queries.invalidateTags([resourceTag.runtimes(), resourceTag.machines()]);
      }
    }),
  );
  return null;
}
