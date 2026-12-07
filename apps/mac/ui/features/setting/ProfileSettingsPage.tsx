import { computed, host, Image, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { SettingsStatus, UserProfile } from "@vibevalley/protocol";

import { ownerPortraitUrl, roleAvatarUrl, useAssetsDir } from "../../design/art";
import { Button } from "../../design/Button";
import { USER_AVATAR_PRESETS, UserAvatar } from "../../design/domain/Face";
import { SettingRow, SettingsGroup } from "../../design/domain/settings";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { Banner, Quiet } from "../../design/layout";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api, reasonOf } from "../../infra/api";
import { importLocalAttachment } from "../../infra/attachmentFile";
import { ready, useSettings } from "../../infra/query";
import { useSaveSettings } from "../../infra/settings";

function presetImageUrl(dir: string | undefined, preset: string): string | undefined {
  if (!dir) return undefined;
  // Use pre-scaled 2x rail avatars (~4-12KB each) instead of 15x full 256x256 PNGs (~1.65MB total).
  if (preset === "user") return ownerPortraitUrl(dir, 2);
  return roleAvatarUrl(dir, preset, 2);
}

// Points: a tile's smallest and largest side and the gap between tiles; tiles grow to fill the row.
const AVATAR_TILE = 44;
const AVATAR_TILE_MAX = 72;
const AVATAR_GAP = 8;

/** Row lengths as even as the width allows, so the last row is never a lone tile. */
function avatarGridColumns(width: number, count: number): number {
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

  // The state the server confirmed; the signals below are the draft on top of it.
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
  // Start with a realistic container width so initial `imageSide` lands in the final decode bucket
  // and `onLayout` does not re-decode and re-upload all 15 preset PNGs on mount.
  const gridWidth = signal(640);
  const error = signal<string | undefined>(undefined);
  const act = createAct((reason) => error.set(reason));
  const uploading = act.busy;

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

  // The monogram, every preset, and the upload tile at the end.
  const tileCount = USER_AVATAR_PRESETS.length + (host.available() ? 2 : 1);
  const tileSide = computed(() => {
    const w = gridWidth();
    if (w <= 0) return AVATAR_TILE;
    const cols = avatarGridColumns(w, tileCount);
    return Math.max(AVATAR_TILE, Math.min(AVATAR_TILE_MAX, Math.floor((w - (cols - 1) * AVATAR_GAP) / cols)));
  });
  const tileStyle = computed(() => ({ width: tileSide(), height: tileSide() }));
  const imageSide = computed(() => Math.round(tileSide() * 0.82));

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
    if (!host.available() || act.busy()) return;
    error.set(undefined);
    await act.run(async () => {
      const picked = await api.host.pickFile();
      if (picked === null) return;
      const uploaded = await importLocalAttachment(picked.path, {
        name: picked.name,
        mime: picked.type,
      });
      avatarAttachmentId.set(uploaded.id);
      commit();
    });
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
            <Text testID="profile-preview-name" class={`truncate text-base font-semibold ${displayName().trim() ? "text-ink" : "text-muted"}`}>
              {displayName().trim() || t("web.setting.profile.previewName")}
            </Text>
            <Text testID="profile-preview-tagline" class="truncate text-xs text-muted">
              {tagline().trim() || (displayName().trim() ? t("web.setting.profile.previewTaglineEmpty") : t("web.setting.profile.previewGuide"))}
            </Text>
          </View>
        </View>
      </SettingsGroup>

      <SettingsGroup title={t("web.setting.profile.identity")}>
        <SettingRow label={t("web.setting.profile.displayName")} hint={t("web.setting.profile.displayNameHint")}>
          <View class="w-72 max-w-full">
            <TextInput
              testID="profile-display-name"
              accessibilityLabel={t("web.setting.profile.displayName")}
              placeholder={t("web.setting.profile.displayNamePlaceholder")}
              value={displayName()}
              onInput={(v) => displayName.set(v)}
              onCommit={commit}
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
              onCommit={commit}
              onSubmit={commit}
            />
          </View>
        </SettingRow>
      </SettingsGroup>

      {/* One heading: the grid is the picker, and uploading is its last tile. */}
      <SettingsGroup title={t("web.setting.profile.avatar")} testid="profile-avatar">
        <View class="gap-3 px-4 py-3.5">
          <View class="flex-row items-center justify-between gap-3">
            <Text class="min-w-0 flex-1 text-xs leading-snug text-muted">{t("web.setting.profile.avatarHint")}</Text>
            <If when={avatarAttachmentId() !== ""}>
              <Button tone="quiet" size="compact" icon="delete" testID="profile-avatar-clear" disabled={act.busy()} onPress={() => pick("", avatarPreset())}>
                {t("web.setting.profile.clearCustom")}
              </Button>
            </If>
          </View>
          <View class="min-w-0 w-full" onLayout={(e) => gridWidth.set(e.bounds.size.width)}>
            <View testID="profile-preset-grid" class="max-w-full flex-row flex-wrap items-center gap-2">
              <View
                role="button"
                testID="profile-preset-monogram"
                accessibilityLabel={t("web.setting.profile.monogram")}
                tooltip={<Bubble text={t("web.setting.profile.monogram")} />}
                onPress={() => pick("", "monogram")}
                style={tileStyle()}
                class={`items-center justify-center overflow-hidden rounded-md border ${avatarAttachmentId() === "" && avatarPreset() === "monogram" ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
              >
                <UserAvatar size={imageSide()} profile={{ displayName: displayName().trim(), avatarPreset: "monogram" }} />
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
                      style={tileStyle()}
                      class={`items-center justify-center overflow-hidden rounded-md border ${active() ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
                    >
                      <If when={url()} else={<Text class="text-xs font-medium text-muted">{preset().slice(0, 2)}</Text>}>
                        {(src) => <Image src={src()} class="object-cover" style={{ width: imageSide(), height: imageSide() }} />}
                      </If>
                    </View>
                  );
                }}
              </Each>
              <If when={host.available()}>
                <View
                  role="button"
                  testID="profile-avatar-upload"
                  accessibilityLabel={t("web.setting.profile.upload")}
                  tooltip={<Bubble text={uploading() ? t("web.setting.profile.uploading") : t("web.setting.profile.upload")} />}
                  onPress={() => void uploadAvatar()}
                  style={tileStyle()}
                  class={`items-center justify-center overflow-hidden rounded-md border ${avatarAttachmentId() !== "" ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
                >
                  <Icon name="upload" size={16} tone="muted" />
                </View>
              </If>
            </View>
          </View>
        </View>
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
