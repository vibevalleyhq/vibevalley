import { computed, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { ProviderBinding, ProviderStatus, SettingsStatus, SettingsUpdate, VoiceSettings } from "@vibevalley/protocol";
import { same } from "@vibevalley/protocol/rules";

import { Button } from "../../../design/Button";
import { SettingRow, SettingsGroup } from "../../../design/domain/settings";
import { TextArea, TextInput } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { SaveBar } from "../../../design/KeyField";
import { Quiet } from "../../../design/layout";
import { Tag } from "../../../design/Tag";
import { TextLink } from "../../../design/TextLink";
import { toast } from "../../../design/toasts";
import { createAct } from "../../../infra/act";
import { api, reasonOf } from "../../../infra/api";
import { createSettled, Keyed } from "../../../infra/base/dom";
import { defineQuery, providerQuery, providerVoicesQuery, ready, useQuery, useSettings } from "../../../infra/query";
import { Link as A } from "../../../infra/router";
import { useSaveSettings } from "../../../infra/settings";
import { NativeCall } from "./NativeCall";

type VoicePart = "line" | "agent";

const sameVoice = (a: VoiceSettings, b: VoiceSettings) => same(a, b);

export function VoiceForm(props: { part: VoicePart }) {
  const settings = useSettings();
  return (
    <If
      when={props.part !== "line"}
      else={
        <View testID="voice-moss" class="min-h-0 gap-6">
          <NativeCall />
          <VoiceBindingSummary />
        </View>
      }
    >
      <If
        when={ready(settings, undefined)}
        else={<Quiet>{settings.error() ? t("web.voice.voice.noSettings", { why: reasonOf(settings.error()) }) : t("web.base.form.asking")}</Quiet>}
      >
        {(status) => <Keyed key={status().file}>{() => <AgentVoiceForm status={untracked(status)} />}</Keyed>}
      </If>
    </If>
  );
}

function VoiceBindingSummary() {
  const providers = useQuery(providerQuery);
  return (
    <View testID="voice-config" class="gap-5 pb-6">
      <If when={ready(providers, undefined)} else={<Quiet>{providers.error() ? reasonOf(providers.error()) : t("web.base.form.asking")}</Quiet>}>
        {(status) => <VoiceBindingCard status={status()} />}
      </If>
    </View>
  );
}

function VoiceBindingCard(props: { status: ProviderStatus }) {
  const savedSpeech = computed(() => props.status.speech);
  const voices = useQuery(
    () => {
      const s = savedSpeech();
      return providerVoicesQuery({ connection: s?.connection ?? "", revision: props.status.revision, limit: 24 });
    },
    { enabled: () => Boolean(savedSpeech()?.connection) },
  );
  const voiceList = computed(() => ready(voices, undefined)?.voices ?? []);

  const bindingLabel = (binding: ProviderBinding | null) => {
    if (!binding) return undefined;
    const conn = props.status.connections.find((c) => c.id === binding.connection);
    return `${conn?.name || binding.connection} · ${binding.model}`;
  };

  return (
    <SettingsGroup
      title={t("web.voice.moss.bindingSummaryTitle")}
      note={t("web.voice.moss.bindingSummaryNote")}
      action={
        <TextLink href="/settings/models" testid="voice-go-models">
          {t("web.voice.moss.manageAll")}
        </TextLink>
      }
      testid="voice-config-group"
    >
      <SettingRow icon="realtime" label={t("web.voice.moss.liveModel")} hint={t("web.voice.moss.liveModelHint")} testid="voice-binding-live">
        <If when={bindingLabel(props.status.live)} else={<Tag tone="neutral" label={t("web.voice.moss.unbound")} />}>
          {(label) => <Tag tone="info" label={label()} />}
        </If>
      </SettingRow>

      <SettingRow icon="audio" label={t("web.voice.moss.speechModel")} hint={t("web.voice.moss.speechModelHint")} testid="voice-binding-speech">
        <If when={bindingLabel(props.status.speech)} else={<Tag tone="neutral" label={t("web.voice.moss.unbound")} />}>
          {(label) => <Tag tone="info" label={label()} />}
        </If>
      </SettingRow>

      <SettingRow
        icon="record"
        label={t("web.voice.moss.transcriptionModel")}
        hint={t("web.voice.moss.transcriptionModelHint")}
        testid="voice-binding-transcription"
        last={savedSpeech() === null}
      >
        <If when={bindingLabel(props.status.transcription)} else={<Tag tone="neutral" label={t("web.voice.moss.unbound")} />}>
          {(label) => <Tag tone="info" label={label()} />}
        </If>
      </SettingRow>

      <If when={savedSpeech()}>
        <SettingRow icon="agents" label={t("web.voice.moss.voicesTitle")} hint={t("web.voice.moss.voicesHint")} testid="voice-catalog-row" wide last>
          <If when={!voices.fetching()} else={<Text class="text-xs text-muted">{t("web.base.form.asking")}</Text>}>
            <If when={voiceList().length > 0} else={<Text class="text-xs text-faint">{t("web.voice.moss.voicesEmpty")}</Text>}>
              <View class="flex-row flex-wrap items-center gap-1.5">
                <Each of={voiceList().slice(0, 8)} key={(v) => v.id}>
                  {(v) => (
                    <View class="rounded-md border border-line bg-side px-2 py-0.5">
                      <Text class="text-xs text-ink">{v().name || v().id}</Text>
                    </View>
                  )}
                </Each>
                <Text class="text-xs text-muted tabular-nums">{t("web.voice.moss.voicesCount", { n: voiceList().length })}</Text>
              </View>
            </If>
          </If>
        </SettingRow>
      </If>
    </SettingsGroup>
  );
}

/** What the server says is wrong with the draft, asked a moment after it last changed. */
const problemQuery = defineQuery({
  key: (a: { input: SettingsUpdate; token: string }) => ["settings-check", a.token],
  fetch: (a, context) => api.setting.validate(a.input, context),
  gcTime: 0,
});

function useProblem(update: () => SettingsUpdate) {
  const asked = createSettled(update);
  const check = useQuery(() => problemQuery({ input: asked(), token: crypto.randomUUID() }));
  return () => ready(check, undefined)?.problem;
}

function AgentVoiceForm(props: { status: SettingsStatus }) {
  const saveSettings = useSaveSettings();
  const start = untracked(() => props.status);
  const draft = signal<VoiceSettings>(start.voice);
  const error = signal<string | undefined>(undefined);
  const act = createAct((e) => error.set(e));
  const busy = act.busy;
  const base = signal(start);

  const dirty = () => !sameVoice(draft(), base().voice);
  const problem = useProblem(() => ({ voice: draft() }));
  const atDefaults = () => sameVoice(draft(), base().voiceDefaults);

  const submit = async () => {
    error.set(undefined);
    await act.run(async () => {
      const now = await saveSettings({ voice: draft() });
      base.set(now);
      draft.set(now.voice);
      toast(t("web.voice.voice.saved"));
    });
  };

  const undo = () => {
    draft.set(base().voice);
    error.set(undefined);
  };

  return (
    <View testID="voice-agent" class="max-w-180 gap-4 pb-6">
      <View class="flex-row flex-wrap items-center gap-x-1 rounded-lg border border-line bg-side px-3.5 py-2">
        <View class="mr-0.5 shrink-0">
          <Icon name="info" size={12} tone="faint" />
        </View>
        <Text class="text-xs leading-relaxed text-muted">{t("web.voice.voice.persona.intro")}</Text>
        <A href="/settings/models/voice" class="rounded-sm px-0.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus">
          <Text class="text-xs font-medium text-water underline">{t("web.voice.voice.section.label")}</Text>
        </A>
        <Text class="text-xs leading-relaxed text-muted">{t("web.voice.voice.persona.page")}</Text>
      </View>
      <SettingsGroup title={t("web.voice.voice.persona.open")} note={t("web.voice.voice.persona.openParts")}>
        <SettingRow label={t("web.voice.voice.persona.persona")} hint={t("web.voice.voice.persona.personaHint")} wide>
          <TextArea
            testID="persona"
            accessibilityLabel={t("web.voice.voice.persona.persona")}
            rows={7}
            value={draft().persona}
            onInput={(persona) => draft.set({ ...draft(), persona })}
          />
        </SettingRow>
        <SettingRow label={t("web.voice.voice.persona.greeting")} hint={t("web.voice.voice.persona.greetingHint")} wide last>
          <TextInput
            testID="greeting"
            accessibilityLabel={t("web.voice.voice.persona.greeting")}
            value={draft().greeting}
            onInput={(greeting) => draft.set({ ...draft(), greeting })}
          />
        </SettingRow>
      </SettingsGroup>
      <SaveBar
        dirty={dirty()}
        busy={busy() || !!problem()}
        onSave={() => void submit()}
        onUndo={undo}
        left={
          <If when={error() ?? problem()}>
            {(e) => (
              <View class="flex-row items-center gap-1.5 self-start rounded-md bg-bad-soft px-2.5 py-1">
                <Icon name="cross" size={12} />
                <Text testID="voice-problem" role="alert" class="min-w-0 text-xs font-medium text-berry">
                  {e()}
                </Text>
              </View>
            )}
          </If>
        }
        extra={
          <Button tone="quiet" testID="reset" disabled={atDefaults()} onPress={() => draft.set(base().voiceDefaults)}>
            {t("web.base.form.reset")}
          </Button>
        }
      />
    </View>
  );
}
