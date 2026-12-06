import { computed, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { McpHostId, McpHostInfo, McpInstallStatus } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Checkbox } from "../../design/Checkbox";
import { ConfirmDialog } from "../../design/ConfirmButton";
import { useCopy } from "../../design/copy";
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
import { defineEndpointQuery, mutateEndpoint, ready, resourceTag, retryRead, useQuery, useQueryClient, useRepos } from "../../infra/query";
import { useRouter } from "../../infra/router";

function normalizeRepoArg(arg: string | undefined): string {
  if (!arg || arg === "stdio" || arg === "streamableHttp") return "";
  return arg;
}

const mcpHostsEndpoint = defineEndpointQuery("runtime.mcp.list", retryRead);
const mcpHostsQuery = (arg?: string) => {
  const repoPath = normalizeRepoArg(arg);
  return mcpHostsEndpoint(repoPath ? { repoPath } : {});
};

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

function McpHostRow(props: {
  host: McpHostInfo;
  hasRepo: boolean;
  busy: boolean;
  last?: boolean;
  onInstall: (id: McpHostId) => void;
  onUninstall: (id: McpHostId) => void;
}) {
  const detailsOpen = signal(false);
  const { copy: copySnippet } = useCopy({ toast: t("web.setting.mcp.copiedSnippet") });
  const badge = computed(() => statusTagMeta(props.host.status));
  const snippet = computed(() => props.host.httpSnippet ?? "");
  const isInstalled = computed(() => props.host.status.kind === "installed");
  const canInstall = computed(() => props.host.status.kind !== "unsupported" && props.host.supportsHttp && props.hasRepo);
  const canUninstall = computed(() => props.hasRepo && (props.host.status.kind === "installed" || props.host.status.kind === "outdated"));
  const configPath = computed(() => props.host.configPath ?? props.host.projectRelPath);
  const statusReason = computed(() =>
    props.host.status.kind === "outdated" || props.host.status.kind === "unsupported" ? props.host.status.reason : undefined,
  );

  return (
    <View testID={`mcp-host-${props.host.id}`} class={props.last === true ? "" : "border-b border-line"}>
      <View class="min-h-13 flex-row items-center justify-between gap-3 px-4 py-3">
        <View class="min-w-0 flex-1 flex-row items-center gap-3">
          <RuntimeIcon runtime={props.host.id} size={20} />
          <Text class="min-w-0 truncate text-sm font-medium text-ink">{props.host.label}</Text>
          <View testID={`mcp-status-${props.host.id}`} class="shrink-0">
            <Tag tone={badge().tone} label={badge().label} />
          </View>
        </View>
        <View class="shrink-0 flex-row items-center gap-1.5">
          <If
            when={!isInstalled() && canInstall()}
            else={
              <If when={isInstalled() && canUninstall()}>
                <Button
                  tone="plain"
                  size="compact"
                  icon="delete"
                  testID={`mcp-uninstall-${props.host.id}`}
                  disabled={props.busy}
                  onPress={() => props.onUninstall(props.host.id)}
                >
                  {t("web.setting.mcp.uninstall")}
                </Button>
              </If>
            }
          >
            <Button
              tone="plain"
              size="compact"
              icon="plug"
              testID={`mcp-install-${props.host.id}`}
              disabled={props.busy}
              onPress={() => props.onInstall(props.host.id)}
            >
              {actionLabel(props.host.status)}
            </Button>
          </If>
          <IconButton
            icon={detailsOpen() ? "collapse" : "expand"}
            size={14}
            testid={`mcp-snippet-toggle-${props.host.id}`}
            label={detailsOpen() ? t("web.setting.mcp.hideSnippet") : t("web.setting.mcp.showSnippet")}
            pressed={detailsOpen()}
            onClick={() => detailsOpen.set(!detailsOpen())}
          />
        </View>
      </View>
      <If when={detailsOpen()}>
        <View testID={`mcp-details-${props.host.id}`} class="gap-2.5 border-t border-line bg-side px-4 py-3">
          <If when={statusReason()}>{(reason) => <Text class="text-xs leading-snug text-muted">{reason()}</Text>}</If>
          <If when={!props.host.installed}>
            <Text class="text-xs text-muted">{t("web.setting.mcp.notDetected")}</Text>
          </If>
          <If when={configPath()}>
            {(path) => (
              <View class="flex-row items-center gap-2">
                <Text class="shrink-0 text-xs text-muted">{t("web.setting.mcp.configPath")}</Text>
                <View class="min-w-0 flex-1 rounded-md border border-line bg-page px-2 py-0.5">
                  <Text testID={`mcp-path-${props.host.id}`} class="min-w-0 select-text truncate font-mono text-xs text-muted">
                    {path()}
                  </Text>
                </View>
              </View>
            )}
          </If>
          <View class="gap-1.5">
            <View class="flex-row items-center justify-between gap-2">
              <Text class="text-xs text-muted">{t("web.setting.mcp.snippet")}</Text>
              <View class="flex-row items-center gap-1.5">
                <If when={isInstalled() && canInstall()}>
                  <Button
                    tone="plain"
                    size="compact"
                    icon="plug"
                    testID={`mcp-reinstall-${props.host.id}`}
                    disabled={props.busy}
                    onPress={() => props.onInstall(props.host.id)}
                  >
                    {actionLabel(props.host.status)}
                  </Button>
                </If>
                <IconButton
                  icon="copy"
                  size={14}
                  testid={`mcp-copy-${props.host.id}`}
                  label={t("web.setting.mcp.copySnippet")}
                  onClick={() => copySnippet(snippet())}
                />
              </View>
            </View>
            <View class="w-full rounded-md border border-line bg-page p-2.5">
              <Text testID={`mcp-snippet-${props.host.id}`} class="min-w-0 select-text font-mono text-xs leading-relaxed text-ink">
                {snippet()}
              </Text>
            </View>
          </View>
        </View>
      </If>
    </View>
  );
}

export function McpSettingsPage(props: { embedded?: boolean }) {
  const client = useQueryClient();
  const router = useRouter();
  const reposQuery = useRepos();
  const selectedRepo = signal<string>("");
  const gitExclude = signal<boolean>(true);
  const error = signal<string | undefined>(undefined);
  const busyHost = signal<McpHostId | undefined>(undefined);
  const pendingUninstall = signal<{ readonly id: McpHostId; readonly label: string } | undefined>(undefined);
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
    return client.invalidateTags([resourceTag.runtimeMcp()]);
  };

  const installHost = (hostId: McpHostId) => {
    if (act.busy()) return;
    const repoPath = activeRepoPath();
    error.set(undefined);
    busyHost.set(hostId);
    void act
      .run(async () => {
        const updated = await mutateEndpoint(client, "runtime.mcp.install", {
          host: hostId,
          ...(repoPath ? { repoPath } : {}),
          gitExclude: gitExclude(),
        });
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
        const updated = await mutateEndpoint(client, "runtime.mcp.uninstall", {
          host: hostId,
          ...(repoPath ? { repoPath } : {}),
        });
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
      await client.invalidateTags([resourceTag.runtimes(), resourceTag.runtimeMcp()]);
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
            <SettingsGroup title={t("web.setting.mcp.hostsTitle")} testid="mcp-hosts-group">
              <Each of={result().hosts} key={(h) => h.id}>
                {(host, index) => (
                  <McpHostRow
                    host={host()}
                    hasRepo={Boolean(activeRepoPath())}
                    busy={busyHost() === host().id}
                    last={index() === result().hosts.length - 1}
                    onInstall={installHost}
                    onUninstall={(id) => pendingUninstall.set({ id, label: host().label })}
                  />
                )}
              </Each>
            </SettingsGroup>
            <Banner tone="info" testID="mcp-related-links">
              <View class="gap-2">
                <Text class="text-xs leading-relaxed text-muted">{t("web.setting.mcp.relatedLinks")}</Text>
                <View class="flex-row flex-wrap items-center gap-2">
                  <Button size="compact" tone="plain" icon="runtimes" testID="mcp-link-runtimes" onPress={() => router.navigate("/runtimes")}>
                    {t("web.setting.mcp.openRuntimes")}
                  </Button>
                  <Button size="compact" tone="plain" icon="agents" testID="mcp-link-team" onPress={() => router.navigate("/agents")}>
                    {t("web.setting.mcp.openTeam")}
                  </Button>
                </View>
              </View>
            </Banner>
          </View>
        )}
      </If>
      <ConfirmDialog
        open={pendingUninstall() !== undefined}
        onClose={() => pendingUninstall.set(undefined)}
        question={t("web.setting.mcp.uninstallAsk", { label: pendingUninstall()?.label ?? "" })}
        confirm={t("web.setting.mcp.uninstall")}
        testid="mcp-uninstall-confirm"
        onConfirm={() => {
          const target = untracked(pendingUninstall);
          pendingUninstall.set(undefined);
          if (target) uninstallHost(target.id);
        }}
      />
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
