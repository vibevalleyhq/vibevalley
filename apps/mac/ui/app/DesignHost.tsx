import type { JSX } from "nsh";

import { setModalOverlayReporter } from "../design/Dialog";
import { DesignHostProvider, registerDesignCoreBridge, type DesignHost, type QrMatrix } from "../design/host";
import { setMotionReporter } from "../design/motion";
import { toast } from "../design/toasts";
import { setDefaultActReporter } from "../infra/act";
import { api, reasonOf } from "../infra/api";
import { attachmentData } from "../infra/attachment";
import { importLocalAttachment, openAttachment, saveFile, useAttachmentFile } from "../infra/attachmentFile";
import { useActive } from "../infra/base/activity";
import { matches } from "../infra/base/search";
import { act } from "../infra/bridge";
import { currentHost } from "../infra/host";
import { readHostParams } from "../infra/hostParams";
import { defineQuery, ready, useAgents, useQuery, useRuntimes, useSettings } from "../infra/query";
import { fixOf } from "../infra/readiness";
import { coreBridge, richNative } from "../infra/rich";
import { useRouter } from "../infra/router";
import { prefsNow, setWidth } from "../infra/state/prefs";
import { reportIgnored } from "../infra/uiLogger";
import { isVdpEnabled, useVdpNode } from "../infra/vdpProbe";

// Wire module-level bridges once when the desktop composition root loads.
setDefaultActReporter((reason) => toast(reason, "bad"));
registerDesignCoreBridge(coreBridge);

const assetsDirQuery = defineQuery({
  key: () => ["assets-dir"],
  fetch: (_: void, context) => api.host.assetsDir(context),
  staleTime: Infinity,
  retry: 0,
});

function useHostAssetsDir(): () => string | undefined {
  const paramDir = readHostParams().assetsDir;
  if (paramDir) return () => paramDir;
  const query = useQuery(assetsDirQuery);
  return () => ready(query, undefined)?.path;
}

export function installMotionReporter(): void {
  setMotionReporter((choice) => currentHost().motion?.(choice));
}

function installModalOverlayReporter(): void {
  setModalOverlayReporter((active) => {
    if (readHostParams().globalShell) act({ type: "global_modal", active });
  });
}

export function createAppDesignHost(navigate: DesignHost["navigate"]): DesignHost {
  return {
    openExternal: (url) => api.host.openUrl({ url: url }),
    openFile: (path) => api.host.openFile({ path: path }),
    navigate,
    saveFile: (path, name) => saveFile(path, name),
    renderQr: (text, border): Promise<QrMatrix | undefined> => api.host.qr({ text, border }).catch((err) => reportIgnored("designHost.renderQr", err)),
    toast,
    motion: (choice) => currentHost().motion?.(choice),
    getPrefWidth: (pane) => prefsNow().widths[pane],
    setPrefWidth: (pane, width) => setWidth(pane, width),
    formatError: reasonOf,
    rich: richNative,
    useActive,
    useAttachmentFile,
    openAttachment,
    uploadAttachmentBlob: async (file, fallbackName) => {
      const data = await attachmentData(file);
      const name = "name" in file && typeof file.name === "string" && file.name !== "" ? file.name : fallbackName;
      return api.attachment.create({
        name,
        type: file.type || "image/png",
        data,
      });
    },
    importLocalAttachment,
    useAssetsDir: useHostAssetsDir,
    openTerminal: (req) => api.host.openTerminal(req),
    isProbeEnabled: isVdpEnabled,
    useProbe: useVdpNode,
    useAgents: () => {
      const agents = useAgents();
      return () => ready(agents, []);
    },
    useRuntimes: () => {
      const runtimes = useRuntimes();
      return () => ready(runtimes, []);
    },
    useSettings: () => {
      const settings = useSettings();
      return () => ready(settings, undefined);
    },
    readinessFix: fixOf,
    matchesSearch: matches,
  };
}

export function WorkbenchDesignHost(props: { children: JSX.Element }) {
  installMotionReporter();
  installModalOverlayReporter();
  const router = useRouter();
  const assetsDir = useHostAssetsDir();
  const agentsQuery = useAgents();
  const agents = () => ready(agentsQuery, []);
  const runtimesQuery = useRuntimes();
  const runtimes = () => ready(runtimesQuery, []);
  const settingsQuery = useSettings();
  const settings = () => ready(settingsQuery, undefined);
  const designHost: DesignHost = {
    ...createAppDesignHost((path, options) => router.navigate(path, options)),
    useAssetsDir: () => assetsDir,
    useAgents: () => agents,
    useRuntimes: () => runtimes,
    useSettings: () => settings,
  };
  return <DesignHostProvider host={designHost}>{props.children}</DesignHostProvider>;
}

export function HostDesignProvider(props: { navigate?: DesignHost["navigate"]; children: JSX.Element }) {
  installMotionReporter();
  const designHost = createAppDesignHost((path, options) => {
    if (props.navigate) props.navigate(path, options);
    else act({ type: "open_route", path });
  });
  return <DesignHostProvider host={designHost}>{props.children}</DesignHostProvider>;
}
