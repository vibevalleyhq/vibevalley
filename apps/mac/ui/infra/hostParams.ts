import { host } from "nsh";
import { z } from "zod";

import type {
  DesktopConnectionMode,
  HostChatPaneParams,
  HostDevToolsParams,
  HostFarmCalls,
  HostFarmFormParams,
  HostFarmPhoneParams,
  HostViewParams,
  Locale,
} from "@vibevalley/protocol";
import { type MotionChoice as MotionChoiceType } from "@vibevalley/protocol/host";
import {
  DesktopConnectionMode as DesktopConnectionModeSchema,
  HostChatPaneParams as HostChatPaneParamsSchema,
  HostDevToolsParams as HostDevToolsParamsSchema,
  HostFarmCalls as HostFarmCallsSchema,
  HostFarmFormParams as HostFarmFormParamsSchema,
  HostFarmPhoneParams as HostFarmPhoneParamsSchema,
  HostMotionChoice as HostMotionChoiceSchema,
  HostPhoneCallLog as HostPhoneCallLogSchema,
  HostViewParams as HostViewParamsSchema,
  InboxItem,
  Locale as LocaleSchema,
} from "@vibevalley/protocol/schema";

export type HostLocale = Locale;
export type HostConnectionMode = DesktopConnectionMode;

export interface HostParams extends Omit<HostViewParams, "locale" | "globalShell"> {
  readonly locale: HostLocale;
  readonly globalShell: boolean;
}

export type ChatPaneParams = HostChatPaneParams;

export interface FarmFormParams extends Omit<HostFarmFormParams, "station"> {
  readonly station: number;
}

export type FarmCalls = HostFarmCalls;
export type FarmPhoneParams = HostFarmPhoneParams;
export type DevToolsParams = HostDevToolsParams;

const optString = z.string().optional().catch(undefined);
const localeSchema = LocaleSchema.catch("zh");
const motionSchema = HostMotionChoiceSchema.optional().catch(undefined);
const connectionModeSchema = DesktopConnectionModeSchema.optional().catch(undefined);

const hostParamsSchema = HostViewParamsSchema.extend({
  view: optString,
  locale: localeSchema,
  motion: motionSchema,
  route: optString,
  role: optString,
  assetsDir: optString,
  globalShell: z.boolean().catch(false),
  connectionMode: connectionModeSchema,
});

const chatPaneParamsSchema = HostChatPaneParamsSchema.extend({
  tabId: z.number().catch(0),
  cwd: z.string().catch(""),
  repo: optString,
  sessionId: z.string().catch(""),
  runtime: z.string().min(1).catch("antigravity"),
  title: z
    .string()
    .transform((s) => s.trim())
    .refine((s) => s.length > 0)
    .optional()
    .catch(undefined),
});

const farmFormParamsSchema = HostFarmFormParamsSchema.extend({
  repo: z.string().catch(""),
  station: z.union([z.number(), z.string()]).transform(Number).catch(Number.NaN),
  session: optString,
  issue: optString,
  kind: z.string().catch(""),
  helperId: optString,
  helperName: optString,
  helperRole: optString,
  agentId: optString,
});

const emptyCalls: FarmCalls = { open: false, narrow: false, ringing: null, missed: [], log: [] };

const resilientInboxItem = z
  .unknown()
  .transform((value) => {
    const parsed = InboxItem.safeParse(value);
    return parsed.success ? parsed.data : null;
  })
  .catch(null);

const resilientInboxArray = z
  .array(z.unknown())
  .catch([])
  .transform((items) =>
    items.flatMap((item) => {
      const parsed = InboxItem.safeParse(item);
      return parsed.success ? [parsed.data] : [];
    }),
  );

const resilientCallLogArray = z
  .array(z.unknown())
  .catch([])
  .transform((items) =>
    items.flatMap((item) => {
      const parsed = HostPhoneCallLogSchema.safeParse(item);
      return parsed.success ? [parsed.data] : [];
    }),
  );

export const farmCallsSchema = HostFarmCallsSchema.extend({
  open: z.boolean().catch(false),
  narrow: z.boolean().catch(false),
  ringing: resilientInboxItem,
  missed: resilientInboxArray,
  log: resilientCallLogArray,
});

const farmPhoneParamsSchema = HostFarmPhoneParamsSchema.extend({
  unfolded: z.boolean().catch(false),
  calls: farmCallsSchema.catch(emptyCalls),
});

const devToolsParamsSchema = HostDevToolsParamsSchema.extend({
  detached: z.boolean().catch(false),
});

function rawParams(): Record<string, unknown> {
  return typeof host.params === "object" && host.params !== null ? host.params : {};
}

export function readHostParams(): HostParams {
  return hostParamsSchema.parse(rawParams());
}

export function readHostLocale(): HostLocale {
  return localeSchema.parse(rawParams().locale);
}

export function readHostMotion(): MotionChoiceType | undefined {
  return motionSchema.parse(rawParams().motion);
}

export function readConnectionMode(): HostConnectionMode | undefined {
  return connectionModeSchema.parse(rawParams().connectionMode);
}

export function readHostViewName(): string {
  return z.string().catch("stories").parse(rawParams().view);
}

export function hasHostView(): boolean {
  return (
    host.available() &&
    z
      .unknown()
      .refine((v) => v !== undefined)
      .safeParse(rawParams().view).success
  );
}

export function readChatPaneParams(): ChatPaneParams {
  return chatPaneParamsSchema.parse(rawParams());
}

export function readFarmFormParams(): FarmFormParams {
  return farmFormParamsSchema.parse(rawParams());
}

export function readFarmPhoneParams(): FarmPhoneParams {
  return farmPhoneParamsSchema.parse(rawParams());
}

export function readDevToolsParams(): DevToolsParams {
  return devToolsParamsSchema.parse(rawParams());
}
