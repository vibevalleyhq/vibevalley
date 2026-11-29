import { cleanup, computed, effect, Image, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { MediaImageJob, MediaImageRequest, Note, NoteAssetImportResult } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Checkbox } from "../../../design/Checkbox";
import { TextArea } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { toast } from "../../../design/toasts";
import { api, reasonOf } from "../../../infra/api";
import { useAttachmentUrl } from "../../../infra/attachmentFile";
import { useOpsSlice } from "../../../infra/frame";
import { useQueryClient } from "../../../infra/query";
import { VdpAnchor } from "../../../infra/vdpProbe";

export interface AiImageCardProps {
  readonly note: Note;
  readonly afterBlockId?: string | undefined;
  readonly defaultSetAsCover?: boolean | undefined;
  readonly onImported?: ((res: NoteAssetImportResult) => void) | undefined;
  readonly onDismiss: () => void;
}

const ASPECT_PRESETS = [
  { label: "1:1", width: 1024, height: 1024 },
  { label: "16:9", width: 1280, height: 720 },
  { label: "4:3", width: 1152, height: 864 },
  { label: "3:4", width: 864, height: 1152 },
] as const;

const POLL_INTERVAL_MS = 1_500;

function makeJobId(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `ai-${Date.now()}`;
}

/**
 * Non-blocking inline staging card triggered by `/ai-image` or the Cover Picker.
 * Submits `media.image.create`, tracks job progress via `ops` slice + `media.job.get`
 * polling without stealing focus, and imports the finished image into `<note>/asset/`.
 */
export function AiImageCard(props: AiImageCardProps) {
  const ops = useOpsSlice();
  const queries = useQueryClient();

  const prompt = signal("");
  const width = signal(1024);
  const height = signal(1024);
  const autoImport = signal(false);
  const setAsCoverDefault = signal(untracked(() => props.defaultSetAsCover === true));
  const submitting = signal(false);
  const importing = signal(false);
  const importedDone = signal(false);
  const errorMsg = signal<string | undefined>(undefined);
  const activeJobId = signal<string | undefined>(undefined);
  const polledJob = signal<MediaImageJob | undefined>(undefined);

  let pollTimer: ReturnType<typeof setTimeout> | undefined;
  let lastAutoImportedId: string | undefined;

  const clearPoll = () => {
    if (pollTimer !== undefined) {
      clearTimeout(pollTimer);
      pollTimer = undefined;
    }
  };
  cleanup(clearPoll);

  const liveJob = computed((): MediaImageJob | undefined => {
    const jid = activeJobId();
    if (!jid) return undefined;
    const fromSlice = ops()?.media?.find((job): job is MediaImageJob => job.kind === "image" && job.id === jid);
    return fromSlice ?? polledJob();
  });

  const attachmentId = computed(() => liveJob()?.attachment?.id ?? "");
  const previewSrc = useAttachmentUrl(attachmentId);

  const isRunning = computed(() => {
    const ph = liveJob()?.phase;
    return ph === "queued" || ph === "generating" || ph === "downloading";
  });

  const statusText = computed(() => {
    const job = liveJob();
    if (!job) return undefined;
    switch (job.phase) {
      case "queued":
        return t("web.note.aiImage.queued");
      case "generating":
      case "downloading":
        return t("web.note.aiImage.generating");
      case "failed":
      case "unknown":
      case "canceled":
      case "download_failed":
        return job.problem ? `${t("web.note.aiImage.failed")}: ${job.problem}` : t("web.note.aiImage.failed");
      case "ready":
        return importedDone() ? t("web.note.aiImage.imported") : undefined;
    }
  });

  effect(() => {
    const jid = activeJobId();
    clearPoll();
    if (!jid) return;
    let cancelled = false;
    const schedule = () => {
      pollTimer = setTimeout(() => {
        if (cancelled) return;
        void api.media.job
          .get({ id: jid })
          .then((job) => {
            if (cancelled || job.kind !== "image") return;
            polledJob.set(job);
            if (job.phase === "queued" || job.phase === "generating" || job.phase === "downloading") {
              schedule();
            }
          })
          .catch(() => {
            if (!cancelled) schedule();
          });
      }, POLL_INTERVAL_MS);
    };
    const current = untracked(liveJob);
    if (!current || current.phase === "queued" || current.phase === "generating" || current.phase === "downloading") {
      schedule();
    }
    return () => {
      cancelled = true;
      clearPoll();
    };
  });

  const handleImport = async (opts: { readonly appendBlock: boolean; readonly setAsCover: boolean }) => {
    const job = untracked(liveJob);
    if (!job || job.phase !== "ready" || untracked(importing)) return;
    importing.set(true);
    errorMsg.set(undefined);
    try {
      const res = await api.note.asset.import({
        id: props.note.id,
        mediaJobId: job.id,
        appendMediaBlock: opts.appendBlock,
        ...(opts.appendBlock && props.afterBlockId !== undefined ? { afterBlockId: props.afterBlockId } : {}),
        setAsCover: opts.setAsCover,
        source: "ai",
        prompt: job.prompt,
        caption: job.prompt,
      });
      importedDone.set(true);
      void queries.invalidate({ prefix: ["note-doc", props.note.id] });
      void queries.invalidate({ prefix: ["notes"] });
      toast(opts.setAsCover && !opts.appendBlock ? t("web.note.cover.saved") : t("web.note.aiImage.imported"));
      props.onImported?.(res);
    } catch (err) {
      const msg = reasonOf(err);
      errorMsg.set(msg);
      toast(msg, "bad");
    } finally {
      importing.set(false);
    }
  };

  effect(() => {
    const job = liveJob();
    if (job?.phase === "ready" && autoImport() && lastAutoImportedId !== job.id && !untracked(importing)) {
      lastAutoImportedId = job.id;
      void handleImport({ appendBlock: !setAsCoverDefault(), setAsCover: setAsCoverDefault() });
    }
  });

  const submitGenerate = () => {
    const text = untracked(prompt).trim();
    if (!text || untracked(submitting)) return;
    submitting.set(true);
    importedDone.set(false);
    errorMsg.set(undefined);
    const req: MediaImageRequest = {
      id: makeJobId(),
      prompt: text,
      format: "text",
      width: untracked(width),
      height: untracked(height),
      enhance: false,
      watermark: true,
    };
    void api.media.image
      .create(req)
      .then((job) => {
        activeJobId.set(job.id);
        polledJob.set(job);
      })
      .catch((err) => {
        const msg = reasonOf(err);
        errorMsg.set(msg);
        toast(msg, "bad");
      })
      .finally(() => {
        submitting.set(false);
      });
  };

  const handleCancel = () => {
    const jid = untracked(activeJobId);
    if (!jid) return;
    void api.media.job
      .cancel({ id: jid })
      .then((job) => {
        if (job.kind === "image") polledJob.set(job);
      })
      .catch((err) => toast(reasonOf(err), "bad"));
  };

  const handleRetry = () => {
    activeJobId.set(undefined);
    polledJob.set(undefined);
    errorMsg.set(undefined);
    submitGenerate();
  };

  return (
    <>
      <VdpAnchor testId="doc-ai-image-card" role="region" />
      <View testID="doc-ai-image-card" class="mb-2 gap-2.5 rounded-xl border border-line bg-side p-3">
        <View class="flex-row items-center justify-between gap-2">
          <View class="flex-row items-center gap-1.5">
            <Icon name="generate" size={14} tone="accent" />
            <Text class="text-xs font-semibold text-ink">{t("web.note.aiImage.title")}</Text>
          </View>
          <View
            role="button"
            testID="ai-image-dismiss"
            accessibilityLabel={t("web.note.aiImage.dismiss")}
            onPress={props.onDismiss}
            class="flex-row items-center gap-1 rounded-md px-1.5 py-0.5 hover:bg-hover"
          >
            <Icon name="close" size={12} tone="muted" />
            <Text class="text-2xs text-muted">{t("web.note.aiImage.dismiss")}</Text>
          </View>
        </View>

        <TextArea
          testID="ai-image-prompt"
          accessibilityLabel={t("web.note.aiImage.title")}
          rows={2}
          submit
          value={prompt()}
          placeholder={t("web.note.aiImage.promptPlaceholder")}
          onInput={(v) => prompt.set(v)}
          onSubmit={submitGenerate}
        />

        <View class="flex-row flex-wrap items-center justify-between gap-2">
          <View class="flex-row flex-wrap items-center gap-1.5">
            <Each of={ASPECT_PRESETS} key={(p) => p.label}>
              {(p) => {
                const selected = () => width() === p().width && height() === p().height;
                return (
                  <View
                    role="button"
                    testID={`ai-image-size-${p().label}`}
                    onPress={() => {
                      width.set(p().width);
                      height.set(p().height);
                    }}
                    class={`rounded-sm border px-2 py-0.5 ${selected() ? "border-accent bg-ok-soft" : "border-line bg-page hover:bg-hover"}`}
                  >
                    <Text class={`font-mono text-2xs ${selected() ? "text-ok-ink" : "text-muted"}`}>{p().label}</Text>
                  </View>
                );
              }}
            </Each>
          </View>

          <View class="flex-row flex-wrap items-center gap-3">
            <View class="flex-row items-center gap-1.5">
              <Checkbox label={t("web.note.aiImage.autoImport")} testid="ai-image-auto-import" checked={autoImport()} onChange={(v) => autoImport.set(v)} />
              <Text class="text-xs text-muted">{t("web.note.aiImage.autoImport")}</Text>
            </View>
            <View class="flex-row items-center gap-1.5">
              <Checkbox
                label={t("web.note.aiImage.setAsCover")}
                testid="ai-image-set-as-cover-toggle"
                checked={setAsCoverDefault()}
                onChange={(v) => setAsCoverDefault.set(v)}
              />
              <Text class="text-xs text-muted">{t("web.note.aiImage.setAsCover")}</Text>
            </View>
            <Button
              size="compact"
              tone="primary"
              icon="generate"
              testID="ai-image-generate"
              disabled={submitting() || prompt().trim() === "" || isRunning()}
              onPress={submitGenerate}
            >
              {t("web.note.aiImage.generate")}
            </Button>
          </View>
        </View>

        <If when={statusText()}>
          {(status) => (
            <View testID="ai-image-status" class="flex-row items-center justify-between gap-2 rounded-md border border-line bg-page px-2.5 py-1.5">
              <Text class="min-w-0 flex-1 text-xs text-muted">{status()}</Text>
              <If when={isRunning()}>
                <Button size="compact" tone="quiet" testID="ai-image-cancel" onPress={handleCancel}>
                  {t("web.note.aiImage.cancel")}
                </Button>
              </If>
              <If
                when={
                  liveJob()?.phase === "failed" || liveJob()?.phase === "unknown" || liveJob()?.phase === "canceled" || liveJob()?.phase === "download_failed"
                }
              >
                <Button size="compact" tone="quiet" icon="retry" testID="ai-image-retry" onPress={handleRetry}>
                  {t("web.note.aiImage.retry")}
                </Button>
              </If>
            </View>
          )}
        </If>

        <If when={errorMsg()}>
          {(msg) => (
            <Text testID="ai-image-error" class="text-xs text-berry">
              {msg()}
            </Text>
          )}
        </If>

        <If when={liveJob()?.phase === "ready"}>
          <View testID="ai-image-ready-stage" class="gap-2 rounded-lg border border-line bg-page p-2">
            <If when={previewSrc()}>
              {(src) => (
                <View class="h-44 overflow-hidden rounded-md bg-side">
                  <Image src={src()} accessibilityLabel={liveJob()?.prompt ?? ""} class="h-44 w-full object-contain" />
                </View>
              )}
            </If>
            <View class="flex-row flex-wrap items-center justify-end gap-2">
              <Button
                size="compact"
                tone="primary"
                icon="add"
                testID="ai-image-import-block"
                disabled={importing()}
                onPress={() => void handleImport({ appendBlock: true, setAsCover: setAsCoverDefault() })}
              >
                {t("web.note.aiImage.importBlock")}
              </Button>
              <Button
                size="compact"
                icon="image"
                testID="ai-image-set-as-cover"
                disabled={importing()}
                onPress={() => void handleImport({ appendBlock: false, setAsCover: true })}
              >
                {t("web.note.aiImage.setAsCover")}
              </Button>
            </View>
          </View>
        </If>
      </View>
    </>
  );
}
