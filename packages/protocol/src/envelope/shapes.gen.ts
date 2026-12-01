// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { Missing } from "../setting/shapes.gen";

/**
 * Who may call an endpoint.
 */
export const CallerValues = ["user", "remote", "orchestrator", "session"] as const;
/**
 * Who may call an endpoint.
 */
export type Caller = (typeof CallerValues)[number];

export const ApiErrorKindValues = ["InvalidInput", "Unauthorized", "Forbidden", "Missing", "Refused", "VoiceUnavailable", "VoiceCallFailed", "InternalError", "BadGateway", "ServiceUnavailable"] as const;
export type ApiErrorKind = (typeof ApiErrorKindValues)[number];

/**
 * A Settings section a voice problem is fixed in (the page's `/settings/<section>`).
 */
export const VoiceFixValues = ["models", "moss"] as const;
/**
 * A Settings section a voice problem is fixed in (the page's `/settings/<section>`).
 */
export type VoiceFix = (typeof VoiceFixValues)[number];

/**
 * What to do about a failure: words to say and, when it is a command, the command line's words for it (without the
 * program's name), runnable as they are.
 */
export type Next = { say: string, run?: Array<string>, };

/**
 * Remediation a refusal carries in the envelope's `error`: next steps, and the Settings section to fix it in.
 */
export type ApiErrorDetail = { next?: Array<Next>, settings?: VoiceFix, fix?: Missing, };

/** Six-digit business error codes grouped by subsystem (100xxx..700xxx), with 0 reserved for success. */
export const BizCode = {
  "Ok": 0,
  "InvalidInput": 100001,
  "PayloadTooLarge": 100002,
  "UnsupportedMediaType": 100003,
  "MethodNotAllowed": 100004,
  "RouteNotFound": 100005,
  "RequestKeyTooLong": 100006,
  "InternalError": 100007,
  "BadGateway": 100008,
  "ServiceUnavailable": 100009,
  "NotFound": 100010,
  "Refused": 100011,
  "Unauthorized": 200001,
  "Forbidden": 200002,
  "AuthRefused": 200003,
  "UserNotFound": 200004,
  "LanForbidden": 200005,
  "LanUnavailable": 200006,
  "IssueNotFound": 300001,
  "IssueRefused": 300002,
  "RepoNotFound": 300003,
  "RepoRefused": 300004,
  "SessionNotFound": 400001,
  "SessionRefused": 400002,
  "AgentNotFound": 400003,
  "AgentRefused": 400004,
  "RuntimeNotFound": 400005,
  "RuntimeRefused": 400006,
  "OrchestratorRefused": 400007,
  "OrchestratorNotFound": 400008,
  "ChannelNotFound": 500001,
  "ChannelRefused": 500002,
  "ConnectorRefused": 500003,
  "CronNotFound": 500004,
  "CronRefused": 500005,
  "GameRefused": 500006,
  "NoteNotFound": 600001,
  "NoteRefused": 600002,
  "MemoryNotFound": 600005,
  "MemoryRefused": 600006,
  "LibraryNotFound": 600007,
  "LibraryRefused": 600008,
  "AttachmentRefused": 600009,
  "VoiceUnavailable": 700001,
  "VoiceCallFailed": 700002,
  "MediaNotFound": 700004,
  "MediaRefused": 700005,
  "ProviderRefused": 700006,
  "SettingRefused": 700007,
} as const;

/** A business error code (any but 0). */
export type BizErrorCode = 100001 | 100002 | 100003 | 100004 | 100005 | 100006 | 100007 | 100008 | 100009 | 100010 | 100011 | 200001 | 200002 | 200003 | 200004 | 200005 | 200006 | 300001 | 300002 | 300003 | 300004 | 400001 | 400002 | 400003 | 400004 | 400005 | 400006 | 400007 | 400008 | 500001 | 500002 | 500003 | 500004 | 500005 | 500006 | 600001 | 600002 | 600005 | 600006 | 600007 | 600008 | 600009 | 700001 | 700002 | 700004 | 700005 | 700006 | 700007;

/** HTTP status, semantic kind and retryability of every business error code. */
export const BIZ_CODE_META: Readonly<Record<BizErrorCode, { readonly status: number; readonly kind: ApiErrorKind; readonly retryable: boolean }>> = {
  100001: { status: 400, kind: "InvalidInput", retryable: false },
  100002: { status: 413, kind: "InvalidInput", retryable: false },
  100003: { status: 415, kind: "InvalidInput", retryable: false },
  100004: { status: 405, kind: "InvalidInput", retryable: false },
  100005: { status: 404, kind: "Missing", retryable: false },
  100006: { status: 409, kind: "Refused", retryable: false },
  100007: { status: 500, kind: "InternalError", retryable: true },
  100008: { status: 502, kind: "BadGateway", retryable: true },
  100009: { status: 503, kind: "ServiceUnavailable", retryable: true },
  100010: { status: 404, kind: "Missing", retryable: false },
  100011: { status: 409, kind: "Refused", retryable: false },
  200001: { status: 401, kind: "Unauthorized", retryable: false },
  200002: { status: 403, kind: "Forbidden", retryable: false },
  200003: { status: 403, kind: "Forbidden", retryable: false },
  200004: { status: 404, kind: "Missing", retryable: false },
  200005: { status: 403, kind: "Forbidden", retryable: false },
  200006: { status: 503, kind: "ServiceUnavailable", retryable: true },
  300001: { status: 404, kind: "Missing", retryable: false },
  300002: { status: 409, kind: "Refused", retryable: false },
  300003: { status: 404, kind: "Missing", retryable: false },
  300004: { status: 409, kind: "Refused", retryable: false },
  400001: { status: 404, kind: "Missing", retryable: false },
  400002: { status: 409, kind: "Refused", retryable: false },
  400003: { status: 404, kind: "Missing", retryable: false },
  400004: { status: 409, kind: "Refused", retryable: false },
  400005: { status: 404, kind: "Missing", retryable: false },
  400006: { status: 409, kind: "Refused", retryable: false },
  400007: { status: 409, kind: "Refused", retryable: false },
  400008: { status: 404, kind: "Missing", retryable: false },
  500001: { status: 404, kind: "Missing", retryable: false },
  500002: { status: 409, kind: "Refused", retryable: false },
  500003: { status: 409, kind: "Refused", retryable: false },
  500004: { status: 404, kind: "Missing", retryable: false },
  500005: { status: 409, kind: "Refused", retryable: false },
  500006: { status: 409, kind: "Refused", retryable: false },
  600001: { status: 404, kind: "Missing", retryable: false },
  600002: { status: 409, kind: "Refused", retryable: false },
  600005: { status: 404, kind: "Missing", retryable: false },
  600006: { status: 409, kind: "Refused", retryable: false },
  600007: { status: 404, kind: "Missing", retryable: false },
  600008: { status: 409, kind: "Refused", retryable: false },
  600009: { status: 409, kind: "Refused", retryable: false },
  700001: { status: 503, kind: "VoiceUnavailable", retryable: false },
  700002: { status: 502, kind: "VoiceCallFailed", retryable: true },
  700004: { status: 404, kind: "Missing", retryable: false },
  700005: { status: 409, kind: "Refused", retryable: false },
  700006: { status: 409, kind: "Refused", retryable: false },
  700007: { status: 409, kind: "Refused", retryable: false },
};
