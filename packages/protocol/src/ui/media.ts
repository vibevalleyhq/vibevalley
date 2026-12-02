export interface NoteMediaFileLike {
  readonly mime: string;
  readonly encoding: "utf8" | "base64";
  readonly content: string;
  readonly path: string;
}

export type ResourceHostMode =
  | {
      readonly kind: "local";
      readonly attachmentPath?: string | undefined;
      readonly noteFile?: NoteMediaFileLike | undefined;
    }
  | {
      readonly kind: "remote";
      readonly baseUrl: string;
      /** Pre-signed, short-lived relative or absolute resource URL (`remote.media.sign`); never a long-lived device token. */
      readonly signedUrl?: string | undefined;
      readonly noteFile?: NoteMediaFileLike | undefined;
    };

const ATTACHMENT_SRC_RE = /^(?:https?:\/\/[^/?#]+)?\/api\/v1\/attachment\/([^/?#\s]+)(?:[?#][^\s]*)?$/iu;
const ATTACHMENT_SCHEME_RE = /^attachment:([^\s]+)$/iu;
const DIRECT_URI_RE = /^(?:data:|blob:|https?:\/\/)/iu;
const FILE_URI_RE = /^file:\/\//iu;
const SVG_EXT_RE = /\.svg(?:[?#].*)?$/iu;

/** Encodes a POSIX file path as a `file://` URI matching the desktop host's file URL encoding. */
function filePathToFileUri(localPath: string): string {
  return `file://${encodeURI(localPath)}`;
}

/** Extracts an attachment ID from `/api/v1/attachment/<id>`, `http(s)://.../api/v1/attachment/<id>`, or `attachment:<id>`. */
export function extractAttachmentIdFromSrc(rawSrc: string): string | undefined {
  let trimmed = rawSrc.trim();
  if (trimmed === "") return undefined;
  if (trimmed.startsWith("<") && trimmed.endsWith(">") && trimmed.length >= 2) {
    trimmed = trimmed.slice(1, -1).trim();
  }
  const schemeMatch = ATTACHMENT_SCHEME_RE.exec(trimmed);
  if (schemeMatch?.[1]) {
    try {
      const decoded = decodeURIComponent(schemeMatch[1]).trim();
      return decoded === "" ? undefined : decoded;
    } catch {
      return schemeMatch[1].trim();
    }
  }
  const match = ATTACHMENT_SRC_RE.exec(trimmed);
  if (!match) return undefined;
  const rawId = match[1] ?? "";
  if (rawId === "") return undefined;
  try {
    const decoded = decodeURIComponent(rawId).trim();
    return decoded === "" ? undefined : decoded;
  } catch {
    return rawId;
  }
}

/** Normalizes a note-relative asset/structure path (e.g. `./asset/shot.png` -> `asset/shot.png`). */
export function normalizeNoteAssetPath(rawSrc: string): string | undefined {
  const trimmed = rawSrc.trim();
  if (trimmed === "") return undefined;
  if (DIRECT_URI_RE.test(trimmed) || FILE_URI_RE.test(trimmed) || trimmed.startsWith("/") || extractAttachmentIdFromSrc(trimmed) !== undefined) {
    return undefined;
  }
  const clean = trimmed.replace(/^(?:\.\/)+/u, "");
  return clean === "" ? undefined : clean;
}

function inferImageMimeFromPath(path: string): string {
  const lower = path.toLowerCase();
  if (lower.endsWith(".jpg") || lower.endsWith(".jpeg")) return "image/jpeg";
  if (lower.endsWith(".webp")) return "image/webp";
  if (lower.endsWith(".gif")) return "image/gif";
  if (lower.endsWith(".svg")) return "image/svg+xml";
  if (lower.endsWith(".bmp")) return "image/bmp";
  return "image/png";
}

/** Converts a `NoteFileContent` payload into a renderable `data:` URI when it contains image bytes or SVG markup. */
export function noteFileContentToDataUri(file: NoteMediaFileLike): string | undefined {
  if (file.content === "") return undefined;
  if (file.encoding === "base64") {
    const mime = file.mime && file.mime !== "application/octet-stream" ? file.mime : inferImageMimeFromPath(file.path);
    return `data:${mime};base64,${file.content}`;
  }
  if (file.mime === "image/svg+xml" || SVG_EXT_RE.test(file.path)) {
    return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(file.content)}`;
  }
  return undefined;
}

/**
 * Resolves any attachment, note-relative asset, local path, or direct URI consistently across
 * desktop local hosts (`file://`) and authenticated remote clients (`/api/v1/...`).
 */
export function resolveResourceUri(rawSrc: string, mode: ResourceHostMode): string | undefined {
  const trimmed = rawSrc.trim();
  if (trimmed === "") return undefined;

  const attachmentId = extractAttachmentIdFromSrc(trimmed);
  switch (mode.kind) {
    case "local": {
      if (attachmentId !== undefined) {
        if (mode.attachmentPath) return filePathToFileUri(mode.attachmentPath);
        if (/^https?:\/\//iu.test(trimmed)) return trimmed;
        return undefined;
      }
      if (DIRECT_URI_RE.test(trimmed) || FILE_URI_RE.test(trimmed)) return trimmed;
      if (trimmed.startsWith("/")) return filePathToFileUri(trimmed);
      if (mode.noteFile) return noteFileContentToDataUri(mode.noteFile);
      return undefined;
    }
    case "remote": {
      const baseUrl = mode.baseUrl.trim().replace(/\/+$/u, "");
      if (attachmentId !== undefined) {
        const signed = mode.signedUrl?.trim();
        if (signed) {
          if (/^https?:\/\//iu.test(signed)) return signed;
          return baseUrl !== "" ? `${baseUrl}${signed.startsWith("/") ? signed : `/${signed}`}` : signed;
        }
        if (baseUrl !== "") {
          return `${baseUrl}/api/v1/attachment/${encodeURIComponent(attachmentId)}`;
        }
        if (/^https?:\/\//iu.test(trimmed)) return trimmed;
        return undefined;
      }
      if (DIRECT_URI_RE.test(trimmed)) return trimmed;
      if (FILE_URI_RE.test(trimmed) || trimmed.startsWith("/")) {
        if (mode.noteFile) return noteFileContentToDataUri(mode.noteFile);
        return undefined;
      }
      if (mode.noteFile) return noteFileContentToDataUri(mode.noteFile);
      return undefined;
    }
  }
}
