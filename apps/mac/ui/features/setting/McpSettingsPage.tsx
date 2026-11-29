import { Clipboard, computed, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { McpHostId, McpHostInfo, McpInstallStatus } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Checkbox } from "../../design/Checkbox";
import { RuntimeIcon } from "../../design/domain/RuntimeIcon";
import { SettingRow, SettingsGroup, SettingsPage } from "../../design/domain/settings";
import { Select } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Banner, Quiet } from "../../design/layout";
import { Tag, type TagTone } from "../../design/Tag";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api, reasonOf } from "../../infra/api";
import { defineQuery, ready, retryRead, useQuery, useQueryClient, useRepos } from "../../infra/query";

function normalizeRepoArg(arg: string | undefined): string {
  if (!arg || arg === "stdio" || arg === "streamableHttp") return "";
  return arg;
}

export const mcpHostsQuery = defineQuery({
  key: (arg?: string) => ["runtime", "mcp", normalizeRepoArg(arg)],
  fetch: (arg: string | undefined, context) => {
    const repoPath = normalizeRepoArg(arg);
    return api.runtime.mcp.list(repoPath ? { repoPath } : {}, context);
  },
  ...retryRead,
});

function statusTagMeta(status: McpInstallStatus): { readonly label: string; readonly tone: TagTone } {
  switch (status.kind) {
    case "installed":
      return {
        label: t("web.setting.mcp.statusInstalled", { transport: status.transport }),
        tone: "ok",
      };
    case "outdated":
      return {
        label: t("web.setting.mcp.statusOutdated", { current: status.current }),
        tone: "wait",
      };
    case "notInstalled":
      return {
        label: t("web.setting.mcp.statusNotInstalled"),
        tone: "neutral",
      };
    case "unsupported":
      return {
        label: t("web.setting.mcp.statusUnsupported"),
        tone: "bad",
      };
  }
}

function actionLabel(status: McpInstallStatus): string {
  switch (status.kind) {
    case "installed":
      return t("web.setting.mcp.reinstall");
    case "outdated":
      return t("web.setting.mcp.update");
    case "notInstalled":
    case "unsupported":
      return t("web.setting.mcp.install");
  }
}

function McpHostCard(props: { host: McpHostInfo; hasRepo: boolean; busy: boolean; onInstall: (id: McpHostId) => void; onUninstall: (id: McpHostId) => void }) {
  const snippetOpen = signal(false);
  const badge = computed(() => statusTagMeta(props.host.status));
  const snippet = computed(() => props.host.httpSnippet ?? "");
  const canInstall = computed(() => props.host.status.kind !== "unsupported" && props.host.supportsHttp && props.hasRepo);
  const canUninstall = computed(() => props.hasRepo && (props.host.status.kind === "installed" || props.host.status.kind === "outdated"));

  return (
    <SettingsGroup
      testid={`mcp-host-${props.host.id}`}
      title={props.host.label}
      action={
        <View class="flex-row items-center gap-1.5">
          <Tag
            icon={props.host.installed ? "check" : "cross"}
            tone={props.host.installed ? "ok" : "neutral"}
            label={props.host.installed ? t("web.setting.mcp.detected") : t("web.setting.mcp.notDetected")}
          />
          <View testID={`mcp-status-${props.host.id}`}>
            <Tag tone={badge().tone} label={badge().label} />
          </View>
        </View>
      }
    >
      <SettingRow
        label={props.host.label}
        hint={
          props.host.status.kind === "outdated" || props.host.status.kind === "unsupported"
            ? props.host.status.reason
            : (props.host.configPath ?? props.host.projectRelPath)
        }
        last={!props.host.configPath && !snippetOpen()}
      >
        <View class="flex-row items-center gap-2">
          <RuntimeIcon runtime={props.host.id} size={20} />
          <If when={canInstall()}>
            <Button
              tone={props.host.status.kind === "installed" ? "plain" : "primary"}
              size="compact"
              icon="plug"
              testID={`mcp-install-${props.host.id}`}
              disabled={props.busy}
              onPress={() => props.onInstall(props.host.id)}
            >
              {actionLabel(props.host.status)}
            </Button>
          </If>
          <If when={canUninstall()}>
            <Button
              tone="danger"
              size="compact"
              icon="delete"
              testID={`mcp-uninstall-${props.host.id}`}
              disabled={props.busy}
              onPress={() => props.onUninstall(props.host.id)}
            >
              {t("web.setting.mcp.uninstall")}
            </Button>
          </If>
          <IconButton
            icon="copy"
            size={14}
            testid={`mcp-copy-${props.host.id}`}
            label={t("web.setting.mcp.copySnippet")}
            onClick={() =>
              void Clipboard.writeText(snippet()).then(
                () => toast(t("web.setting.mcp.copiedSnippet")),
                () => undefined,
              )
            }
          />
          <Button tone="plain" size="compact" testID={`mcp-snippet-toggle-${props.host.id}`} onPress={() => snippetOpen.set(!snippetOpen())}>
            {snippetOpen() ? t("web.setting.mcp.hideSnippet") : t("web.setting.mcp.showSnippet")}
          </Button>
        </View>
      </SettingRow>
      <If when={props.host.configPath}>
        {(path) => (
          <SettingRow label={t("web.setting.mcp.configPath")} last={!snippetOpen()}>
            <View class="min-w-0 max-w-full rounded-md border border-line bg-side px-2 py-0.5">
              <Text class="min-w-0 select-text truncate font-mono text-xs text-muted">{path()}</Text>
            </View>
          </SettingRow>
        )}
      </If>
      <If when={snippetOpen()}>
        <SettingRow label={t("web.setting.mcp.snippet")} wide last>
          <View class="w-full gap-2">
            <View class="w-full flex-row items-start justify-between gap-2 rounded-md border border-line bg-side p-2.5">
              <Text testID={`mcp-snippet-${props.host.id}`} class="min-w-0 flex-1 select-text font-mono text-xs leading-relaxed text-ink">
                {snippet()}
              </Text>
            </View>
          </View>
        </SettingRow>
      </If>
    </SettingsGroup>
  );
}

export function McpSettingsPage(props: { embedded?: boolean }) {
  const client = useQueryClient();
  const reposQuery = useRepos();
  const selectedRepo = signal<string>("");
  const gitExclude = signal<boolean>(true);
  const error = signal<string | undefined>(undefined);
  const busyHost = signal<McpHostId | undefined>(undefined);
  const act = createAct((reason) => error.set(reason));
  const query = useQuery(() => mcpHostsQuery(selectedRepo() || undefined));

  const repoOptions = computed(() =>
    (reposQuery.data() ?? []).map((r) => ({
      value: r.path,
      label: r.name,
    })),
  );

  const activeRepoPath = computed(() => selectedRepo() || query.data()?.repoPath || reposQuery.data()?.[0]?.path || "");

  const refresh = () => {
    error.set(undefined);
    return client.invalidate({ prefix: ["runtime", "mcp"] });
  };

  const installHost = (hostId: McpHostId) => {
    if (act.busy()) return;
    const repoPath = activeRepoPath();
    error.set(undefined);
    busyHost.set(hostId);
    void act
      .run(async () => {
        const updated = await api.runtime.mcp.install({
          host: hostId,
          ...(repoPath ? { repoPath } : {}),
          gitExclude: gitExclude(),
        });
        await client.invalidate({ prefix: ["runtime", "mcp"] });
        toast(t("web.setting.mcp.installedToast", { label: updated.label }));
      })
      .finally(() => {
        if (busyHost() === hostId) busyHost.set(undefined);
      });
  };

  const uninstallHost = (hostId: McpHostId) => {
    if (act.busy()) return;
    const repoPath = activeRepoPath();
    error.set(undefined);
    busyHost.set(hostId);
    void act
      .run(async () => {
        const updated = await api.runtime.mcp.uninstall({
          host: hostId,
          ...(repoPath ? { repoPath } : {}),
        });
        await client.invalidate({ prefix: ["runtime", "mcp"] });
        toast(t("web.setting.mcp.uninstalledToast", { label: updated.label }));
      })
      .finally(() => {
        if (busyHost() === hostId) busyHost.set(undefined);
      });
  };

  const cleanupLegacyGlobal = (hosts: readonly McpHostId[]) => {
    if (act.busy() || hosts.length === 0) return;
    const repoPath = activeRepoPath();
    error.set(undefined);
    void act.run(async () => {
      for (const host of hosts) {
        await api.runtime.mcp.uninstall({
          host,
          ...(repoPath ? { repoPath } : {}),
          cleanupLegacyGlobal: true,
        });
      }
      await client.invalidate({ prefix: ["runtime", "mcp"] });
      toast(t("web.setting.mcp.cleanedLegacyToast", { count: hosts.length }));
    });
  };

  const refreshButton = () => (
    <Button tone="plain" size="compact" icon="refresh" testID="mcp-refresh" disabled={act.busy()} onPress={() => void refresh()}>
      {t("web.setting.mcp.refresh")}
    </Button>
  );

  const body = () => (
    <View testID="mcp-settings-page" class="gap-5">
      <If when={error()}>
        {(err) => (
          <Banner tone="bad" role="alert" testID="mcp-error">
            {err()}
          </Banner>
        )}
      </If>

      <SettingsGroup title={props.embedded === true ? t("web.setting.mcp.params") : undefined} action={props.embedded === true ? refreshButton() : undefined}>
        <SettingRow label={t("web.setting.mcp.projectScopeTitle")} hint={t("web.setting.mcp.projectScopeHint")}>
          <Select
            label={t("web.setting.mcp.selectRepo")}
            placeholder={t("web.setting.mcp.selectRepo")}
            testid="mcp-repo-select"
            value={activeRepoPath()}
            options={repoOptions()}
            disabled={repoOptions().length === 0}
            onChange={(next) => selectedRepo.set(next)}
          />
        </SettingRow>
        <SettingRow label={t("web.setting.mcp.gitExcludeLabel")} hint={t("web.setting.mcp.gitExcludeHint")} last={!query.data()?.httpUrl}>
          <Checkbox testid="mcp-git-exclude" label={t("web.setting.mcp.gitExcludeLabel")} checked={gitExclude()} onChange={(next) => gitExclude.set(next)} />
        </SettingRow>
        <If when={query.data()?.httpUrl}>
          {(url) => (
            <SettingRow label={t("web.setting.mcp.httpEndpoint")} last>
              <View class="flex-row items-center gap-2 rounded-md border border-line bg-side px-2.5 py-1">
                <Icon name="link" size={13} tone="muted" />
                <Text testID="mcp-http-endpoint" class="select-text font-mono text-xs text-muted">
                  {url()}
                </Text>
              </View>
            </SettingRow>
          )}
        </If>
      </SettingsGroup>

      <If
        when={ready(query, undefined)}
        else={<Quiet>{query.error() ? t("web.base.form.unreachable", { why: reasonOf(query.error()) }) : t("web.base.form.asking")}</Quiet>}
      >
        {(result) => (
          <View class="gap-5">
            <If when={!activeRepoPath()}>
              <Banner tone="warn" testID="mcp-no-repo">
                {t("web.setting.mcp.noRepoSelected")}
              </Banner>
            </If>
            <If when={(result().legacyGlobalHosts?.length ?? 0) > 0}>
              <Banner tone="warn">
                <View testID="mcp-legacy-global" class="flex-row items-center justify-between gap-3">
                  <View class="min-w-0 flex-1 gap-0.5">
                    <Text class="text-sm font-medium text-warn-ink">{t("web.setting.mcp.legacyGlobalTitle")}</Text>
                    <Text class="text-xs text-warn-ink">{`${t("web.setting.mcp.legacyGlobalBody")} (${(result().legacyGlobalHosts ?? []).join(", ")})`}</Text>
                  </View>
                  <Button
                    tone="plain"
                    size="compact"
                    testID="mcp-cleanup-legacy"
                    disabled={act.busy()}
                    onPress={() => cleanupLegacyGlobal(result().legacyGlobalHosts ?? [])}
                  >
                    {t("web.setting.mcp.cleanupLegacyGlobal")}
                  </Button>
                </View>
              </Banner>
            </If>
            <Each of={result().hosts} key={(h) => h.id}>
              {(host) => (
                <McpHostCard
                  host={host()}
                  hasRepo={Boolean(activeRepoPath())}
                  busy={busyHost() === host().id}
                  onInstall={installHost}
                  onUninstall={uninstallHost}
                />
              )}
            </Each>
          </View>
        )}
      </If>
    </View>
  );

  return (
    <If
      when={props.embedded === true}
      else={
        <SettingsPage title={t("web.setting.nav.mcp")} description={t("web.setting.mcp.intro")} action={refreshButton()}>
          {body()}
        </SettingsPage>
      }
    >
      {body()}
    </If>
  );
}
