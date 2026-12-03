import { computed, context, type JSX } from "nsh";

import type { NoteFileContent, NoteId } from "@vibevalley/protocol";
import { noteId as toNoteId } from "@vibevalley/protocol/schema";
import { extractAttachmentIdFromSrc, extractNoteAssetFromSrc, normalizeNoteAssetPath, resolveResourceUri } from "@vibevalley/protocol/ui";

import { useDesignHost } from "../../../design/host";
import { api } from "../../../infra/api";
import { defineQuery, ready, useQuery } from "../../../infra/query";

export { extractAttachmentIdFromSrc, normalizeNoteAssetPath };

const ActiveNoteIdContext = context<() => NoteId | undefined>(() => undefined);

/** Provides the owning `NoteId` to nested Doc/Base media viewers so relative `asset/*` paths resolve cleanly. */
export function NoteMediaProvider(props: { readonly noteId: () => NoteId | undefined; readonly children: JSX.Element }) {
  return ActiveNoteIdContext.Provider({ value: props.noteId, children: props.children });
}

/** Pure synchronous resolution for unit tests and immediate direct/local URIs. */
export function resolveNoteMediaSrcSync(
  rawSrc: string,
  opts?: {
    readonly attachmentPath?: string | undefined;
    readonly noteFile?: Pick<NoteFileContent, "mime" | "encoding" | "content" | "path"> | undefined;
  },
): string | undefined {
  return resolveResourceUri(rawSrc, {
    kind: "local",
    attachmentPath: opts?.attachmentPath,
    noteFile: opts?.noteFile,
  });
}

const noteMediaFileQuery = defineQuery({
  key: (req: { readonly noteId: string; readonly path: string }) => ["note-media-file", req.noteId, req.path],
  fetch: (req, context) => api.note.file.get({ id: toNoteId(req.noteId), path: req.path }, context),
  staleTime: 60_000,
  retry: 0,
});

/**
 * Reactive media URI resolver for Doc `Media` / `Compare`, `BaseEmbed` media cells, and `VisualReviewLightbox`.
 * Resolves canonical `vv://attachment/<id>` and `vv://note/<id>/asset[s]/<path>` URIs alongside
 * `/api/v1/attachment/<id>` (via host attachment file), note-relative `asset/*` paths (via `note.file.get`),
 * absolute local paths, and direct `file://` / `data:` / `https://` URLs.
 */
export function useResolvedNoteMediaSrc(src: () => string, noteId?: () => NoteId | undefined): () => string | undefined {
  const designHost = useDesignHost();
  const contextNoteId = ActiveNoteIdContext();

  const attachmentId = computed(() => extractAttachmentIdFromSrc(src()) ?? "");
  const attachmentFile = designHost.useAttachmentFile(attachmentId);
  const vvNoteAsset = computed(() => extractNoteAssetFromSrc(src()));

  const effectiveNoteId = computed(() => {
    const fromUri = vvNoteAsset()?.noteId;
    if (fromUri !== undefined && fromUri !== "") return fromUri;
    const explicit = noteId?.();
    if (explicit !== undefined && explicit !== "") return String(explicit);
    const ctx = contextNoteId();
    return ctx !== undefined && ctx !== "" ? String(ctx) : "";
  });
  const relativePath = computed(() => vvNoteAsset()?.path ?? normalizeNoteAssetPath(src()) ?? "");

  const noteFileQuery = useQuery(() => noteMediaFileQuery({ noteId: effectiveNoteId(), path: relativePath() }), {
    enabled: () => effectiveNoteId() !== "" && relativePath() !== "",
  });

  return computed(() => {
    const raw = src();
    const att = attachmentFile();
    const noteFile = ready(noteFileQuery, undefined);
    return resolveNoteMediaSrcSync(raw, {
      attachmentPath: att?.path,
      noteFile,
    });
  });
}
