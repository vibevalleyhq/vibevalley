import { computed, Image, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { MediaImageJob, MediaImageRequest } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Checkbox } from "../../design/Checkbox";
import { ConfirmButton } from "../../design/ConfirmButton";
import { Readiness } from "../../design/domain/Readiness";
import { Field, Select, TextArea, TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { Card, Quiet } from "../../design/layout";
import { motionClass } from "../../design/motion";
import { createAction, createForm } from "../../infra/action";
import { api } from "../../infra/api";
import { openAttachment, useAttachmentUrl } from "../../infra/attachmentFile";
import { useCollabSlice, useOpsSlice } from "../../infra/frame";
import { FactGrid, FactRow, JobActions, NoticeBanner, PhasePill, Refusal, SectionHeading, SourceLine } from "./JobFacts";
import { publicationKey } from "./publication";

// The browser's number inputs took nothing else; a text input takes what these let through.
const digits = (typed: string) => typed.replace(/\D/gu, "");
const decimal = (typed: string) => typed.replace(/[^\d.]/gu, "").replace(/(\..*)\./gu, "$1");

const sizePresets: readonly { readonly ratio: string; readonly width: number; readonly height: number }[] = [
  { ratio: "1:1", width: 1024, height: 1024 },
  { ratio: "4:3", width: 1152, height: 864 },
  { ratio: "16:9", width: 1280, height: 720 },
  { ratio: "3:4", width: 864, height: 1152 },
];

export function ImagePanel() {
  const ops = useOpsSlice();
  const images = computed(() => ops()?.media?.filter((job): job is MediaImageJob => job.kind === "image") ?? []);
  const advanced = signal(false);
  const submitted = signal<MediaImageRequest | undefined>(undefined);
  const initialDraft: {
    readonly prompt: string;
    readonly format: "text" | "layout";
    readonly width: number;
    readonly height: number;
    readonly enhance: boolean;
    readonly watermark: boolean;
    readonly seed: string;
    readonly steps: string;
    readonly guidance: string;
    readonly negative: string;
  } = {
    prompt: "",
    format: "text",
    width: 1024,
    height: 1024,
    enhance: false,
    watermark: true,
    seed: "",
    steps: "",
    guidance: "",
    negative: "",
  };
  const form = createForm({
    initialValues: initialDraft,
    submit: async (draft, abortSignal) => {
      const input: MediaImageRequest = submitted() ?? {
        id: crypto.randomUUID(),
        prompt: draft.prompt,
        format: draft.format,
        width: draft.width,
        height: draft.height,
        enhance: draft.enhance,
        watermark: draft.watermark,
        ...(draft.seed !== "" ? { seed: Number(draft.seed) } : {}),
        ...(draft.steps !== "" ? { steps: Number(draft.steps) } : {}),
        ...(draft.guidance !== "" ? { guidance: Number(draft.guidance) } : {}),
        ...(draft.negative !== "" ? { negativePrompt: draft.negative } : {}),
      };
      submitted.set(input);
      return api.media.image.create(input, { signal: abortSignal });
    },
  });
  const hasAdvanced = computed(() => {
    const d = form.data();
    return Boolean(d.seed || d.steps || d.guidance || d.negative.trim());
  });

  return (
    <View testID="image-panel" class="max-w-3xl min-w-0 gap-4">
      <Readiness features={["image"]} />
      <Card title={t("web.media.generate")}>
        <NoticeBanner tone="info">{t("web.media.notice")}</NoticeBanner>
        <View class="min-w-0 gap-3.5">
          <Field label={t("web.media.format")}>
            <Select
              label={t("web.media.format")}
              testid="media-format"
              value={form.data().format}
              onChange={(v) => form.setField("format", v)}
              options={[
                { value: "text", label: t("web.media.text") },
                { value: "layout", label: t("web.media.layout") },
              ]}
            />
          </Field>
          <Field label={t("web.media.prompt")}>
            <TextArea
              testID="media-prompt"
              accessibilityLabel={t("web.media.prompt")}
              rows={4}
              value={form.data().prompt}
              onInput={(v) => form.setField("prompt", v)}
            />
          </Field>
          <View class="min-w-0 gap-2">
            <View class="flex-row flex-wrap items-center gap-1.5">
              <Each of={sizePresets} key={(preset) => `${preset.width}x${preset.height}`}>
                {(preset) => {
                  const active = () => form.data().width === preset().width && form.data().height === preset().height;
                  return (
                    <View
                      role="button"
                      accessibilityState={{ selected: active() }}
                      onPress={() => {
                        form.setField("width", preset().width);
                        form.setField("height", preset().height);
                      }}
                      class={`h-6 flex-row items-center gap-1 rounded-sm border px-2 ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px ${
                        active() ? "border-accent bg-ok-soft" : "border-line bg-page hover:bg-hover"
                      }`}
                    >
                      <Text class={`text-2xs font-medium tabular-nums ${active() ? "text-ok-ink" : "text-ink"}`}>{preset().ratio}</Text>
                      <Text class={`text-2xs tabular-nums ${active() ? "text-ok-ink" : "text-faint"}`}>{`${preset().width}×${preset().height}`}</Text>
                    </View>
                  );
                }}
              </Each>
            </View>
            <View class="flex-row gap-3">
              <View class="min-w-0 flex-1">
                <Field label={t("web.media.width")}>
                  <TextInput
                    testID="media-width"
                    accessibilityLabel={t("web.media.width")}
                    class="tabular-nums"
                    value={String(form.data().width)}
                    onInput={(v) => {
                      const n = Number(v);
                      form.setField("width", Number.isFinite(n) && n > 0 ? n : 1024);
                    }}
                  />
                </Field>
              </View>
              <View class="min-w-0 flex-1">
                <Field label={t("web.media.height")}>
                  <TextInput
                    testID="media-height"
                    accessibilityLabel={t("web.media.height")}
                    class="tabular-nums"
                    value={String(form.data().height)}
                    onInput={(v) => {
                      const n = Number(v);
                      form.setField("height", Number.isFinite(n) && n > 0 ? n : 1024);
                    }}
                  />
                </Field>
              </View>
            </View>
          </View>
          <View class="flex-row flex-wrap items-center gap-x-5 gap-y-2">
            <View class="flex-row items-center gap-2 py-0.5">
              <Checkbox label={t("web.media.enhance")} checked={form.data().enhance} onChange={(v) => form.setField("enhance", v)} />
              <View role="button" onPress={() => form.setField("enhance", !form.data().enhance)}>
                <Text class="text-sm text-ink">{t("web.media.enhance")}</Text>
              </View>
            </View>
            <View class="flex-row items-center gap-2 py-0.5">
              <Checkbox label={t("web.media.watermark")} checked={form.data().watermark} onChange={(v) => form.setField("watermark", v)} />
              <View role="button" onPress={() => form.setField("watermark", !form.data().watermark)}>
                <Text class="text-sm text-ink">{t("web.media.watermark")}</Text>
              </View>
            </View>
          </View>
        </View>
        <View class="min-w-0 gap-2.5">
          <View
            role="button"
            testID="media-advanced"
            accessibilityState={{ expanded: advanced() }}
            onPress={() => advanced.set(!advanced())}
            class="h-7 flex-row items-center gap-1.5 self-start rounded-md px-2 hover:bg-hover"
          >
            <View
              class={`h-3.5 w-3.5 shrink-0 items-center justify-center ${motionClass("transition-transform duration-120 ease-out")}`}
              style={{ transform: [{ rotate: advanced() ? "90deg" : "0deg" }] }}
            >
              <Icon name="expand" size={10} tone="muted" />
            </View>
            <Text class="text-xs font-medium text-muted">{t("web.media.advanced")}</Text>
            <If when={hasAdvanced()}>
              <View class="size-1.5 rounded-full bg-accent" />
            </If>
          </View>
          <If when={advanced()}>
            <View class="min-w-0 gap-3 rounded-md bg-side p-3">
              <View class="flex-row gap-3">
                <View class="min-w-0 flex-1">
                  <Field label={t("web.media.seed")}>
                    <TextInput
                      testID="media-seed"
                      accessibilityLabel={t("web.media.seed")}
                      class="tabular-nums"
                      value={form.data().seed}
                      onInput={(v) => form.setField("seed", digits(v))}
                    />
                  </Field>
                </View>
                <View class="min-w-0 flex-1">
                  <Field label={t("web.media.steps")}>
                    <TextInput
                      testID="media-steps"
                      accessibilityLabel={t("web.media.steps")}
                      class="tabular-nums"
                      value={form.data().steps}
                      onInput={(v) => form.setField("steps", digits(v))}
                    />
                  </Field>
                </View>
                <View class="min-w-0 flex-1">
                  <Field label={t("web.media.guidance")}>
                    <TextInput
                      testID="media-guidance"
                      accessibilityLabel={t("web.media.guidance")}
                      class="tabular-nums"
                      value={form.data().guidance}
                      onInput={(v) => form.setField("guidance", decimal(v))}
                    />
                  </Field>
                </View>
              </View>
              <Field label={t("web.media.negative")}>
                <TextArea
                  testID="media-negative"
                  accessibilityLabel={t("web.media.negative")}
                  rows={2}
                  value={form.data().negative}
                  onInput={(v) => form.setField("negative", v)}
                />
              </Field>
            </View>
          </If>
        </View>
        <If when={submitted()}>
          <NoticeBanner tone="warn">{t("web.media.pending")}</NoticeBanner>
        </If>
        <View class="flex-row flex-wrap items-center gap-2 border-t border-line pt-3">
          <Button
            testID="media-generate"
            tone="primary"
            icon="generate"
            disabled={form.pending() || !form.data().prompt.trim()}
            onPress={() => void form.run()}
          >
            {submitted() ? t("web.media.resubmit") : t("web.media.generate")}
          </Button>
          <If when={submitted()}>
            <ConfirmButton
              testid="media-new"
              label={t("web.media.new")}
              question={t("web.media.newAsk")}
              disabled={form.pending()}
              onConfirm={() => {
                submitted.set(undefined);
                form.clearError();
              }}
            />
          </If>
        </View>
        <Refusal error={form.error()} testid="media-error" />
      </Card>
      <SectionHeading title={t("web.media.history")} count={images().length} />
      <If when={images().length > 0} else={<Quiet>{t("web.media.empty")}</Quiet>}>
        <Each of={images()} key={(job) => job.id}>
          {(job) => <JobCard job={job()} />}
        </Each>
      </If>
    </View>
  );
}

function JobCard(props: { job: MediaImageJob }) {
  const collab = useCollabSlice();
  const channel = signal("");
  const posted = signal(false);
  const act = createAction();
  const attId = () => props.job.attachment?.id ?? "";
  const url = useAttachmentUrl(attId);
  const failed = () => props.job.phase === "failed" || props.job.phase === "download_failed";

  const publish = (attachment: string) => {
    const id = channel();
    const text = props.job.prompt;
    const job = props.job.id;
    return act.run(async (abortSignal) => {
      const sendKey = await publicationKey(job, id);
      await api.channel.message.send({ id, text, attachments: [attachment], sendKey }, { signal: abortSignal });
      posted.set(true);
    });
  };

  return (
    <Card title={props.job.model} action={<PhasePill phase={props.job.phase} text={props.job.phaseText} />}>
      <View testID="media-job" class="min-w-0 gap-3">
        <FactGrid>
          <FactRow label="ID">{props.job.id}</FactRow>
          <SourceLine source={props.job.source} testid="media-source" />
          <Text testID="media-usage" class="text-2xs text-muted tabular-nums">
            {props.job.usage ? t("web.media.usage", props.job.usage) : t("web.media.usageUnknown")}
          </Text>
        </FactGrid>
        <Text class="text-sm leading-relaxed text-ink">{props.job.prompt}</Text>
        <If when={props.job.problem}>{(prob) => <NoticeBanner tone={failed() ? "error" : "warn"}>{prob()}</NoticeBanner>}</If>
        <If when={props.job.attachment}>
          {(file) => (
            <View class="min-w-0 gap-3">
              <If when={url()}>
                {(src) => (
                  <View class="self-start overflow-hidden rounded-md border border-line bg-side">
                    <Image testID="media-image" src={src()} class="h-55 w-70 object-contain" />
                  </View>
                )}
              </If>
              <View class="flex-row flex-wrap items-center gap-2">
                <Button testID="media-save" icon="download" onPress={() => void openAttachment(file().id)}>
                  {t("web.media.save")}
                </Button>
                <Select
                  label={t("web.media.channel")}
                  testid="media-channel"
                  size="control"
                  class="w-44"
                  disabled={act.pending()}
                  placeholder={t("web.media.chooseChannel")}
                  value={channel()}
                  onChange={(value) => {
                    channel.set(value);
                    posted.set(false);
                  }}
                  options={(collab()?.chat?.channels ?? []).map((item) => ({ value: item.id, label: item.name ?? item.id }))}
                />
                <Button testID="media-publish" icon="send" disabled={act.pending() || !channel() || posted()} onPress={() => void publish(file().id)}>
                  {posted() ? t("web.media.published") : t("web.media.publish")}
                </Button>
              </View>
            </View>
          )}
        </If>
        <JobActions job={props.job} act={act} prefix="media" />
        <Refusal error={act.error()} />
      </View>
    </Card>
  );
}
