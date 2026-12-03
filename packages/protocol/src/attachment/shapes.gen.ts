// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

/**
 * A file kept by the farm: id is the sha256 of its bytes, served at attachmentPath. A message says it as an attachment,
 * a media job's result is one, a library item is one with where it came from.
 */
export type Attachment = { id: string, name: string,
/**
 * A media type: image/png, application/pdf…
 */
type: string, size: number,
/**
 * Pixel width when the attachment is a decoded image.
 */
width?: number,
/**
 * Pixel height when the attachment is a decoded image.
 */
height?: number, };

/**
 * At most attachmentMax bytes, as base64.
 */
export type AttachmentUpload = { name: string, type: string, data: string, };

/**
 * Local regular file imported directly into CAS without base64 framing (`Caller::User` only).
 */
export type AttachmentImportPathInput = { path: string, name?: string, mime?: string, };

/**
 * The attachment's id (the sha256 of its bytes).
 */
export type AttachmentFileInput = { id: string, };

/**
 * Where a kept attachment's bytes are on this machine, and its media type:
 * the views show it from the path; the HTTP adapter serves it.
 */
export type AttachmentFile = {
/**
 * Absolute.
 */
path: string, type: string, name: string, };
