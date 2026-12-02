import { computed, effect, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { Note, NoteAppletInfo } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Dialog } from "../../design/Dialog";
import { Field, TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { Banner, Toggle } from "../../design/layout";
import { Tag } from "../../design/Tag";
import { toast } from "../../design/toasts";
import { createAction, createForm } from "../../infra/action";
import { currentHost } from "../../infra/host";
import { defineQuery, ready, useQuery, useQueryClient } from "../../infra/query";
import { kindLabel, noteIcon } from "./NoteCard";

const appletsQuery = defineQuery({
  key: () => ["host", "applets"],
  fetch: () => {
    const applet = currentHost().applet;
    return applet ? applet.list() : Promise.resolve([]);
  },
});

export function useInstalledApplets() {
  const list = useQuery(() => appletsQuery(), { enabled: () => currentHost().applet !== undefined });
  return computed((): readonly NoteAppletInfo[] => ready(list, []));
}

export function useInstalledNoteApplet(noteId: () => string) {
  const list = useInstalledApplets();
  return computed((): NoteAppletInfo | undefined => list().find((item) => item.noteId === noteId() && item.installed));
}

interface InstallAppletModalProps {
  readonly open: boolean;
  readonly note: Note;
  readonly onClose: () => void;
}

/** Modal to install, update, launch, or uninstall a local macOS note applet. */
export function InstallAppletModal(props: InstallAppletModalProps) {
  return (
    <Dialog open={props.open} onClose={props.onClose} title={t("web.note.applet.modalTitle")} testid="install-applet-modal">
      <If when={props.open}>
        <InstallAppletModalBody note={props.note} />
      </If>
    </Dialog>
  );
}

function InstallAppletModalBody(props: { note: Note }) {
  const queries = useQueryClient();
  const installed = useInstalledNoteApplet(() => props.note.id);
  const editedName = signal(false);
  const editedTop = signal(false);

  const form = createForm({
    initialValues: untracked(() => ({
      appName: installed()?.appName ?? props.note.title,
      alwaysOnTop: installed()?.alwaysOnTop ?? false,
    })),
    validate: (values) => {
      if (!currentHost().applet) return t("web.note.applet.unavailable");
      if (!values.appName.trim()) return t("web.note.applet.nameRequired");
      return undefined;
    },
    submit: async (values) => {
      const applet = currentHost().applet!;
      const info = await applet.install({
        noteId: props.note.id,
        noteType: props.note.noteType,
        appName: values.appName.trim(),
        alwaysOnTop: values.alwaysOnTop,
      });
      editedName.set(false);
      editedTop.set(false);
      form.accept({ appName: info.appName, alwaysOnTop: info.alwaysOnTop });
      await queries.invalidate({ prefix: ["host", "applets"] });
      toast(t("web.note.applet.installedToast", { name: info.appName }));
    },
  });
  const act = createAction({ onError: () => form.clearError() });
  const busy = () => form.pending() || act.pending();
  const error = () => form.error() ?? act.error();

  effect(() => {
    const info = installed();
    if (!info) return;
    const cur = untracked(form.data);
    form.setData({
      appName: untracked(editedName) ? cur.appName : info.appName,
      alwaysOnTop: untracked(editedTop) ? cur.alwaysOnTop : info.alwaysOnTop,
    });
  });

  const handleInstall = () => {
    act.clearError();
    void form.run();
  };

  const handleOpen = () => {
    form.clearError();
    const label = installed()?.appName ?? (form.data().appName.trim() || props.note.title);
    void act.run(async () => {
      const applet = currentHost().applet;
      if (!applet) throw new Error(t("web.note.applet.unavailable"));
      await applet.open(props.note.id);
      toast(t("web.note.applet.openedToast", { name: label }));
    });
  };

  const handleUninstall = () => {
    form.clearError();
    const label = installed()?.appName ?? (form.data().appName.trim() || props.note.title);
    void act.run(async () => {
      const applet = currentHost().applet;
      if (!applet) throw new Error(t("web.note.applet.unavailable"));
      await applet.uninstall(props.note.id);
      editedName.set(false);
      editedTop.set(false);
      form.accept({ appName: props.note.title, alwaysOnTop: false });
      await queries.invalidate({ prefix: ["host", "applets"] });
      toast(t("web.note.applet.uninstalledToast", { name: label }));
    });
  };

  return (
    <View testID="install-applet-body" class="gap-4">
      <View class="flex-row items-center gap-2.5 rounded-md border border-line bg-side px-3 py-2.5">
        <View class="size-7 shrink-0 items-center justify-center rounded-md bg-page">
          <Icon name={noteIcon(props.note)} size={16} tone="muted" />
        </View>
        <View class="min-w-0 flex-1 gap-0.5">
          <Text class="truncate text-sm font-semibold text-ink">{props.note.title}</Text>
          <Text class="truncate text-xs text-muted">{kindLabel(props.note)}</Text>
        </View>
        <Tag
          tone={installed() ? "ok" : "neutral"}
          icon={installed() ? "check" : undefined}
          label={installed() ? t("web.note.applet.statusInstalled") : t("web.note.applet.statusNotInstalled")}
        />
      </View>

      <Text class="text-xs leading-relaxed text-muted">{t("web.note.applet.subtitle")}</Text>

      <If when={error()}>
        <Banner testID="install-applet-error">{error()}</Banner>
      </If>

      <Field label={t("web.note.applet.appNameLabel")}>
        <TextInput
          testID="install-applet-name"
          accessibilityLabel={t("web.note.applet.appNameLabel")}
          value={form.data().appName}
          placeholder={t("web.note.applet.appNamePlaceholder")}
          disabled={busy()}
          onInput={(v) => {
            editedName.set(true);
            act.clearError();
            form.setField("appName", v);
          }}
        />
      </Field>

      <Toggle
        testid="install-applet-always-on-top"
        label={t("web.note.applet.alwaysOnTopLabel")}
        hint={t("web.note.applet.alwaysOnTopHint")}
        checked={form.data().alwaysOnTop}
        disabled={busy()}
        onChange={(checked) => {
          editedTop.set(true);
          act.clearError();
          form.setField("alwaysOnTop", checked);
        }}
      />

      <If when={installed()}>
        {(info) => (
          <View testID="install-applet-meta" class="gap-1.5 rounded-md border border-line bg-side px-3 py-2.5">
            <View class="flex-row items-center justify-between gap-2">
              <Text class="text-xs text-muted">{t("web.note.applet.bundleIdLabel")}</Text>
              <Text testID="install-applet-bundle-id" class="truncate font-mono text-xs text-ink select-text">
                {info().bundleId}
              </Text>
            </View>
            <View class="gap-0.5">
              <Text class="text-xs text-muted">{t("web.note.applet.bundlePathLabel")}</Text>
              <Text testID="install-applet-bundle-path" class="font-mono text-xs text-muted select-text">
                {info().bundlePath}
              </Text>
            </View>
          </View>
        )}
      </If>

      <View class="flex-row flex-wrap items-center justify-between gap-2 pt-1">
        <View class="flex-row items-center gap-2">
          <If when={installed()}>
            <Button tone="danger" icon="delete" testID="install-applet-uninstall" disabled={busy()} onPress={handleUninstall}>
              {t("web.note.applet.uninstall")}
            </Button>
            <Button icon="open" testID="install-applet-open" disabled={busy()} onPress={handleOpen}>
              {t("web.note.applet.open")}
            </Button>
          </If>
        </View>
        <Button tone="primary" icon="devices" testID="install-applet-submit" disabled={busy()} onPress={handleInstall}>
          {busy() ? t("web.note.applet.installing") : installed() ? t("web.note.applet.reinstall") : t("web.note.applet.install")}
        </Button>
      </View>
    </View>
  );
}
