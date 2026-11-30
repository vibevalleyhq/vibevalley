import { t } from "@vibevalley/i18n";
import type { Note, NoteExportPreset } from "@vibevalley/protocol";

import { toast } from "../../design/toasts";
import { api } from "../../infra/api";
import { saveFile } from "../../infra/attachmentFile";
import { currentHost } from "../../infra/host";
import { saveBase64File } from "./views/noteFiles";

function safeExportStem(title: string): string {
  return (title.trim() || "note").replace(/[\\/:*?"<>|]/gu, "-");
}

type ExportOptions = { readonly version?: number | undefined; readonly includeSpeakerNotes?: boolean | undefined };

function exportHtml(note: Note, preset: NoteExportPreset, print: boolean, opts?: ExportOptions) {
  return api.note.export.html({
    id: note.id,
    preset,
    print,
    ...(opts?.version !== undefined && opts.version > 0 ? { version: opts.version } : {}),
    ...(opts?.includeSpeakerNotes !== undefined ? { includeSpeakerNotes: opts.includeSpeakerNotes } : {}),
  });
}

/** Writes a `doc` note as a print-ready page and opens it in the browser, whose print dialog saves it as PDF. */
export async function exportNotePdf(note: Note, preset: NoteExportPreset, opts?: ExportOptions): Promise<void> {
  const res = await exportHtml(note, preset, true, opts);
  await api.host.openFile({ path: res.path });
  toast(t("web.note.export.printReady"));
}

/** Writes a `doc` note as one self-contained HTML file and prompts the host Save dialog. */
export async function exportNoteHtml(note: Note, opts?: ExportOptions): Promise<boolean> {
  const res = await exportHtml(note, "doc", false, opts);
  const saved = await saveFile(res.path, `${safeExportStem(note.title)}.html`);
  if (saved.saved) {
    toast(t("web.note.export.htmlReady"));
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
