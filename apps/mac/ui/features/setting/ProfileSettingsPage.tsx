import { computed, host, Image, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { SettingsStatus, UserProfile } from "@vibevalley/protocol";

import { ownerPortraitUrl, roleAvatarUrl, useAssetsDir } from "../../design/art";
import { Button } from "../../design/Button";
import { USER_AVATAR_PRESETS, UserAvatar } from "../../design/domain/Face";
import { SettingRow, SettingsGroup } from "../../design/domain/settings";
import { TextInput } from "../../design/Field";
import { Banner, Quiet } from "../../design/layout";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { reasonOf } from "../../infra/api";
import { importLocalAttachment } from "../../infra/attachmentFile";
import { hostApi } from "../../infra/bridge";
import { ready, useSettings } from "../../infra/query";
import { useSaveSettings } from "../../infra/settings";

function presetImageUrl(dir: string | undefined, preset: string): string | undefined {
  if (!dir) return undefined;
  if (preset === "user") return ownerPortraitUrl(dir);
  return roleAvatarUrl(dir, preset);
}

/** One avatar tile's footprint: 44pt square plus an 8pt gap. */
const AVATAR_TILE = 44;
const AVATAR_GAP = 8;

/** Columns that split `count` tiles into rows as even as the width allows, so the grid never ends in a lone short row. */
export function avatarGridColumns(width: number, count: number): number {
  const fit = Math.max(1, Math.floor((width + AVATAR_GAP) / (AVATAR_TILE + AVATAR_GAP)));
  const rows = Math.ceil(count / fit);
  return Math.ceil(count / rows);
}

interface ProfileValues {
  readonly displayName: string;
  readonly tagline: string;
  readonly avatarAttachmentId: string;
  readonly avatarPreset: string;
}

function ProfileForm(props: { status: SettingsStatus }) {
  const saveSettings = useSaveSettings();
  const assetsDir = useAssetsDir();
  const initial = untracked(() => props.status.profile);

  // What the server holds; every change is saved as soon as it is made (a picked tile, an upload, a field left).
  const saved = signal<ProfileValues>({
    displayName: initial?.displayName ?? "",
    tagline: initial?.tagline ?? "",
    avatarAttachmentId: initial?.avatarAttachmentId ?? "",
    avatarPreset: initial?.avatarPreset ?? "user",
  });
  const displayName = signal(untracked(saved).displayName);
  const tagline = signal(untracked(saved).tagline);
  const avatarAttachmentId = signal(untracked(saved).avatarAttachmentId);
  const avatarPreset = signal(untracked(saved).avatarPreset);
  const uploading = signal(false);
  const gridWidth = signal(0);
  const error = signal<string | undefined>(undefined);
  const act = createAct((reason) => error.set(reason));

  const previewProfile = computed<UserProfile>(() => {
    const out: UserProfile = {};
    const name = displayName().trim();
    const line = tagline().trim();
    const attachment = avatarAttachmentId().trim();
    const preset = avatarPreset().trim();
    if (name !== "") out.displayName = name;
    if (line !== "") out.tagline = line;
    if (attachment !== "") out.avatarAttachmentId = attachment;
    if (preset !== "") out.avatarPreset = preset;
    return out;
  });

  const tileCount = USER_AVATAR_PRESETS.length + 1;
  const gridStyle = computed(() => {
    const w = gridWidth();
    if (w <= 0) return undefined;
    const cols = avatarGridColumns(w, tileCount);
    return { width: cols * (AVATAR_TILE + AVATAR_GAP) - AVATAR_GAP };
  });

  const commit = () => {
    const next: ProfileValues = {
      displayName: untracked(displayName).trim(),
      tagline: untracked(tagline).trim(),
      avatarAttachmentId: untracked(avatarAttachmentId).trim(),
      avatarPreset: untracked(avatarPreset).trim(),
    };
    const was = untracked(saved);
    if (
      next.displayName === was.displayName &&
      next.tagline === was.tagline &&
      next.avatarAttachmentId === was.avatarAttachmentId &&
      next.avatarPreset === was.avatarPreset
    ) {
      return;
    }
    error.set(undefined);
    void act.run(async () => {
      await saveSettings({ profile: next });
      saved.set(next);
      toast(t("web.setting.profile.saved"));
    });
  };

  const pick = (attachment: string, preset: string) => {
    avatarAttachmentId.set(attachment);
    avatarPreset.set(preset);
    commit();
  };

  const uploadAvatar = async () => {
    if (!host.available() || uploading() || act.busy()) return;
    error.set(undefined);
    uploading.set(true);
    try {
      const picked = await hostApi.pickFile();
      if (picked.bizCode !== 0 || !picked.data) return;
      const uploaded = await importLocalAttachment(picked.data.path, {
        name: picked.data.name,
        mime: picked.data.type,
      });
      avatarAttachmentId.set(uploaded.id);
    } catch (err) {
      error.set(reasonOf(err));
    } finally {
      uploading.set(false);
    }
    commit();
  };

  return (
    <View testID="profile-settings-page" class="gap-5">
      <If when={error()}>
        {(err) => (
          <Banner tone="bad" role="alert" testID="profile-error">
            {err()}
          </Banner>
        )}
      </If>

      <SettingsGroup title={t("web.setting.profile.preview")} testid="profile-preview">
        <View class="flex-row items-center gap-3.5 px-4 py-3.5">
          <UserAvatar size={44} profile={previewProfile()} />
          <View class="min-w-0 flex-1 gap-0.5">
            <Text testID="profile-preview-name" class="truncate text-base font-semibold text-ink">
              {displayName().trim() || t("web.base.dashboard.profile.defaultName")}
            </Text>
            <Text testID="profile-preview-tagline" class="truncate text-xs text-muted">
              {tagline().trim() || t("web.base.dashboard.profile.defaultTagline")}
            </Text>
          </View>
        </View>
      </SettingsGroup>

      <SettingsGroup title={t("web.setting.profile.identity")}>
        <SettingRow label={t("web.setting.profile.displayName")} hint={t("web.setting.profile.displayNameHint")}>
          <View class="w-64 max-w-full">
            <TextInput
              testID="profile-display-name"
              accessibilityLabel={t("web.setting.profile.displayName")}
              placeholder={t("web.setting.profile.displayNamePlaceholder")}
              value={displayName()}
              onInput={(v) => displayName.set(v)}
              onBlur={commit}
              onSubmit={commit}
            />
          </View>
        </SettingRow>
        <SettingRow label={t("web.setting.profile.tagline")} hint={t("web.setting.profile.taglineHint")} last>
          <View class="w-72 max-w-full">
            <TextInput
              testID="profile-tagline"
              accessibilityLabel={t("web.setting.profile.tagline")}
              placeholder={t("web.setting.profile.taglinePlaceholder")}
              value={tagline()}
              onInput={(v) => tagline.set(v)}
              onBlur={commit}
              onSubmit={commit}
            />
          </View>
        </SettingRow>
      </SettingsGroup>

      <SettingsGroup title={t("web.setting.profile.avatar")}>
        <SettingRow label={t("web.setting.profile.avatar")} hint={t("web.setting.profile.avatarHint")}>
          <View class="flex-row items-center gap-2">
            <If when={host.available()}>
              <Button
                tone="plain"
                size="compact"
                icon="upload"
                testID="profile-avatar-upload"
                disabled={uploading() || act.busy()}
                onPress={() => void uploadAvatar()}
              >
                {uploading() ? t("web.setting.profile.uploading") : t("web.setting.profile.upload")}
              </Button>
            </If>
            <If when={avatarAttachmentId() !== ""}>
              <Button tone="danger" size="compact" icon="delete" testID="profile-avatar-clear" disabled={act.busy()} onPress={() => pick("", avatarPreset())}>
                {t("web.setting.profile.clearCustom")}
              </Button>
            </If>
          </View>
        </SettingRow>
        <SettingRow label={t("web.setting.profile.presets")} wide last>
          <View class="min-w-0 w-full" onLayout={(e) => gridWidth.set(e.bounds.size.width)}>
            <View testID="profile-preset-grid" class="max-w-full flex-row flex-wrap items-center gap-2" style={gridStyle()}>
              <View
                role="button"
                testID="profile-preset-monogram"
                accessibilityLabel={t("web.setting.profile.monogram")}
                tooltip={<Bubble text={t("web.setting.profile.monogram")} />}
                onPress={() => pick("", "monogram")}
                class={`size-11 items-center justify-center overflow-hidden rounded-md border ${
                  avatarAttachmentId() === "" && avatarPreset() === "monogram" ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"
                }`}
              >
                <UserAvatar size={36} profile={{ displayName: displayName().trim(), avatarPreset: "monogram" }} />
              </View>
              <Each of={USER_AVATAR_PRESETS} key={(p) => p}>
                {(preset) => {
                  const active = () => avatarAttachmentId() === "" && avatarPreset() === preset();
                  const url = () => presetImageUrl(assetsDir(), preset());
                  return (
                    <View
                      role="button"
                      testID={`profile-preset-${preset()}`}
                      accessibilityLabel={preset()}
                      onPress={() => pick("", preset())}
                      class={`size-11 items-center justify-center overflow-hidden rounded-md border ${
                        active() ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"
                      }`}
                    >
                      <If when={url()} else={<Text class="text-xs font-medium text-muted">{preset().slice(0, 2)}</Text>}>
                        {(src) => <Image src={src()} class="size-9 object-cover" />}
                      </If>
                    </View>
                  );
                }}
              </Each>
            </View>
          </View>
        </SettingRow>
      </SettingsGroup>
    </View>
  );
}

export function ProfileSettingsContent() {
  const settings = useSettings();
  return (
    <If
      when={ready(settings, undefined)}
      else={<Quiet>{settings.error() ? t("web.base.form.unreachable", { why: reasonOf(settings.error()) }) : t("web.base.form.asking")}</Quiet>}
    >
      {/* Mounted once: the form saves as it goes and keeps its own baseline, so a refreshed profile must not remount it mid-typing. */}
      {(s) => <ProfileForm status={untracked(s)} />}
    </If>
  );
}
