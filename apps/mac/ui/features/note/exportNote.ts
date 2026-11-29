import { t } from "@vibevalley/i18n";
import type { Note, NotePdfPreset } from "@vibevalley/protocol";

import { toast } from "../../design/toasts";
import { api } from "../../infra/api";
import { saveFile } from "../../infra/attachmentFile";
import { currentHost } from "../../infra/host";
import { saveBase64File } from "./views/noteFiles";

function safeExportStem(title: string): string {
  return (title.trim() || "note").replace(/[\\/:*?"<>|]/gu, "-");
}

/** Compiles a `doc` note to vector PDF via `note.export.pdf` and prompts the host Save dialog. */
export async function exportNotePdf(
  note: Note,
  preset: NotePdfPreset,
  opts?: { readonly version?: number | undefined; readonly includeSpeakerNotes?: boolean | undefined },
): Promise<boolean> {
  const res = await api.note.export.pdf({
    id: note.id,
    preset,
    ...(opts?.version !== undefined && opts.version > 0 ? { version: opts.version } : {}),
    ...(opts?.includeSpeakerNotes !== undefined ? { includeSpeakerNotes: opts.includeSpeakerNotes } : {}),
  });
  const saved = await saveFile(res.path, res.filename);
  if (saved.saved) {
    toast(t("web.note.export.pdfReady", { pages: res.pageCount }));
  }
  return saved.saved;
}

/** Captures the active document view as a PNG image and prompts the host Save dialog. */
export async function exportNoteLongPng(note: Note): Promise<boolean> {
  const capture = currentHost().captureWebView;
  if (!capture) return false;
  const img = await capture({ width: 1200, height: 1800 });
  if (!img || !img.data) return false;
  const filename = `${safeExportStem(note.title)}.png`;
  const saved = await saveBase64File(filename, img.mime || "image/png", img.data);
  if (saved) {
    toast(t("web.note.export.pngReady"));
  }
  return saved;
}
