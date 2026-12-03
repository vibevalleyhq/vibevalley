export interface NoteMediaFileLike {
  readonly mime: string;
  readonly encoding: "utf8" | "base64";
  readonly content: string;
  readonly path: string;
}

export interface NoteAssetRef {
  readonly noteId: string;
  /** Note-relative storage path under `asset/` (e.g. `asset/img/hero.png`). */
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

const VV_SCHEME_RE = /^vv:\/\//iu;
const VV_ATTACHMENT_URI_RE = /^vv:\/\/attachment\/([^/?#\s]+)$/iu;
const VV_NOTE_ASSET_URI_RE = /^vv:\/\/note\/([^/?#\s]+)\/assets?\/([^?#\s]+)$/iu;
const ATTACHMENT_SRC_RE = /^(?:https?:\/\/[^/?#]+)?\/api\/v1\/attachment\/([^/?#\s]+)(?:[?#][^\s]*)?$/iu;
const ATTACHMENT_SCHEME_RE = /^attachment:([^\s]+)$/iu;
const DIRECT_URI_RE = /^(?:data:|blob:|https?:\/\/)/iu;
const FILE_URI_RE = /^file:\/\//iu;
const SVG_EXT_RE = /\.svg(?:[?#].*)?$/iu;

function stripAngleBrackets(raw: string): string {
  let trimmed = raw.trim();
  if (trimmed.startsWith("<") && trimmed.endsWith(">") && trimmed.length >= 2) {
    trimmed = trimmed.slice(1, -1).trim();
  }
  return trimmed;
}

function decodeStrictSegment(raw: string): string | undefined {
  if (raw === "") return undefined;
  try {
    const decoded = decodeURIComponent(raw);
    return decoded === "" ? undefined : decoded;
  } catch {
    return undefined;
  }
}

/** Encodes a POSIX file path as a `file://` URI matching the desktop host's file URL encoding. */
function filePathToFileUri(localPath: string): string {
  return `file://${encodeURI(localPath)}`;
}

function resolveSignedUrl(signedUrl: string | undefined, baseUrl: string): string | undefined {
  const signed = signedUrl?.trim();
  if (!signed) return undefined;
  if (/^https?:\/\//iu.test(signed)) return signed;
  return baseUrl !== "" ? `${baseUrl}${signed.startsWith("/") ? signed : `/${signed}`}` : signed;
}

/** Formats an attachment ID as its canonical `vv://attachment/<id>` resource URI. */
export function attachmentResourceUri(id: string): string {
  return `vv://attachment/${encodeURIComponent(id.trim())}`;
}

/**
 * Extracts an attachment ID from canonical `vv://attachment/<id>`,
 * `/api/v1/attachment/<id>`, `http(s)://.../api/v1/attachment/<id>`, or `attachment:<id>`.
 */
export function extractAttachmentIdFromSrc(rawSrc: string): string | undefined {
  const trimmed = stripAngleBrackets(rawSrc);
  if (trimmed === "") return undefined;
  const vvMatch = VV_ATTACHMENT_URI_RE.exec(trimmed);
  if (vvMatch?.[1]) {
    const decoded = decodeStrictSegment(vvMatch[1])?.trim();
    return decoded && !decoded.includes("/") ? decoded : undefined;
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

/**
 * Extracts `{ noteId, path }` from canonical `vv://note/<id>/assets/<path>` or `vv://note/<id>/asset/<path>`.
 * Returned `path` is normalized under `asset/` for `note.file.get`.
 */
export function extractNoteAssetFromSrc(rawSrc: string): NoteAssetRef | undefined {
  const trimmed = stripAngleBrackets(rawSrc);
  if (trimmed === "") return undefined;
  const match = VV_NOTE_ASSET_URI_RE.exec(trimmed);
  if (!match?.[1] || !match[2]) return undefined;
  const noteId = decodeStrictSegment(match[1])?.trim();
  if (!noteId || noteId.includes("/")) return undefined;
  const rawSegments = match[2].split("/");
  const decodedSegments: string[] = [];
  for (const seg of rawSegments) {
    const decoded = decodeStrictSegment(seg);
    if (decoded === undefined || decoded === "." || decoded === ".." || decoded.includes("/")) {
      return undefined;
    }
    decodedSegments.push(decoded);
  }
  if (decodedSegments.length === 0) return undefined;
  return { noteId, path: `asset/${decodedSegments.join("/")}` };
}

/** Normalizes a note-relative asset/structure path (e.g. `./asset/shot.png` or `vv://note/<id>/asset/shot.png` -> `asset/shot.png`). */
export function normalizeNoteAssetPath(rawSrc: string): string | undefined {
  const trimmed = rawSrc.trim();
  if (trimmed === "") return undefined;
  const vvAsset = extractNoteAssetFromSrc(trimmed);
  if (vvAsset !== undefined) return vvAsset.path;
  const unwrapped = stripAngleBrackets(trimmed);
  if (
    DIRECT_URI_RE.test(unwrapped) ||
    FILE_URI_RE.test(unwrapped) ||
    VV_SCHEME_RE.test(unwrapped) ||
    unwrapped.startsWith("/") ||
    extractAttachmentIdFromSrc(trimmed) !== undefined
  ) {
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
 * Resolves canonical `vv://attachment/<id>` and `vv://note/<id>/asset[s]/<path>` URIs alongside
 * legacy attachment paths, note-relative assets, local paths, and direct URIs across desktop local
 * hosts (`file://`) and authenticated remote clients (`/api/v1/...`).
 */
export function resolveResourceUri(rawSrc: string, mode: ResourceHostMode): string | undefined {
  const trimmed = rawSrc.trim();
  if (trimmed === "") return undefined;

  const attachmentId = extractAttachmentIdFromSrc(trimmed);
  const noteAsset = attachmentId === undefined ? extractNoteAssetFromSrc(trimmed) : undefined;
  switch (mode.kind) {
    case "local": {
      if (attachmentId !== undefined) {
        if (mode.attachmentPath) return filePathToFileUri(mode.attachmentPath);
        if (/^https?:\/\//iu.test(trimmed)) return trimmed;
        return undefined;
      }
      if (noteAsset !== undefined) {
        return mode.noteFile ? noteFileContentToDataUri(mode.noteFile) : undefined;
      }
      if (VV_SCHEME_RE.test(stripAngleBrackets(trimmed))) return undefined;
      if (DIRECT_URI_RE.test(trimmed) || FILE_URI_RE.test(trimmed)) return trimmed;
      if (trimmed.startsWith("/")) return filePathToFileUri(trimmed);
      if (mode.noteFile) return noteFileContentToDataUri(mode.noteFile);
      return undefined;
    }
    case "remote": {
      const baseUrl = mode.baseUrl.trim().replace(/\/+$/u, "");
      if (attachmentId !== undefined) {
        const signed = resolveSignedUrl(mode.signedUrl, baseUrl);
        if (signed !== undefined) return signed;
        if (baseUrl !== "") {
          return `${baseUrl}/api/v1/attachment/${encodeURIComponent(attachmentId)}`;
        }
        if (/^https?:\/\//iu.test(trimmed)) return trimmed;
        return undefined;
      }
      if (noteAsset !== undefined) {
        const signed = resolveSignedUrl(mode.signedUrl, baseUrl);
        if (signed !== undefined) return signed;
        return mode.noteFile ? noteFileContentToDataUri(mode.noteFile) : undefined;
      }
      if (VV_SCHEME_RE.test(stripAngleBrackets(trimmed))) return undefined;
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
