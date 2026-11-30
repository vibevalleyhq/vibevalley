import { host } from "nsh";

import {
  type DesktopConnectionMode,
  DesktopConnectionModeValues,
  type HostChatPaneParams,
  type HostDevToolsParams,
  type HostFarmCalls,
  type HostFarmFormParams,
  type HostFarmPhoneParams,
  type HostMotionChoice,
  HostMotionChoiceValues,
  type HostPhoneCallLog,
  type HostViewParams,
  type InboxItem,
  InboxKindValues,
  type Locale,
  LocaleValues,
} from "@vibevalley/protocol";

import { asJsonObject, jsonArr, jsonBool, jsonNum, jsonStr, type JsonObject } from "./base/json";
import { isOneOf } from "./base/oneOf";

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

function parseLocale(obj: JsonObject): HostLocale {
  const v = jsonStr(obj, "locale");
  return v !== undefined && isOneOf(LocaleValues, v) ? v : "zh";
}

function parseMotion(obj: JsonObject): HostMotionChoice | undefined {
  const v = jsonStr(obj, "motion");
  return v !== undefined && isOneOf(HostMotionChoiceValues, v) ? v : undefined;
}

function parseConnectionMode(obj: JsonObject): HostConnectionMode | undefined {
  const v = jsonStr(obj, "connectionMode");
  return v !== undefined && isOneOf(DesktopConnectionModeValues, v) ? v : undefined;
}

function isInboxItem(value: JsonObject[string]): value is InboxItem {
  const obj = asJsonObject(value);
  if (!obj) return false;
  const kind = jsonStr(obj, "kind");
  return (
    jsonStr(obj, "id") !== undefined &&
    kind !== undefined &&
    isOneOf(InboxKindValues, kind) &&
    jsonStr(obj, "who") !== undefined &&
    jsonStr(obj, "text") !== undefined &&
    jsonNum(obj, "at") !== undefined &&
    asJsonObject(obj.from) !== undefined &&
    asJsonObject(obj.target) !== undefined &&
    asJsonObject(obj.words) !== undefined
  );
}

function parseInboxItem(value: JsonObject[string]): InboxItem | null {
  return isInboxItem(value) ? value : null;
}

function parseCallLogEntry(value: JsonObject[string]): HostPhoneCallLog | null {
  const obj = asJsonObject(value);
  if (!obj) return null;
  const answered = jsonBool(obj, "answered");
  if (answered === undefined) return null;
  const call = parseInboxItem(obj.call);
  return call ? { call, answered } : null;
}

const emptyCalls: FarmCalls = { open: false, narrow: false, ringing: null, missed: [], log: [] };

function parseFarmCalls(raw: JsonObject[string]): FarmCalls {
  const obj = asJsonObject(raw);
  if (!obj) return emptyCalls;
  const rawMissed = jsonArr(obj, "missed");
  const missed = rawMissed
    ? rawMissed.flatMap((item) => {
        const parsed = parseInboxItem(item);
        return parsed ? [parsed] : [];
      })
    : [];
  const rawLog = jsonArr(obj, "log");
  const log = rawLog
    ? rawLog.flatMap((item) => {
        const parsed = parseCallLogEntry(item);
        return parsed ? [parsed] : [];
      })
    : [];
  return {
    open: jsonBool(obj, "open") ?? false,
    narrow: jsonBool(obj, "narrow") ?? false,
    ringing: parseInboxItem(obj.ringing),
    missed,
    log,
  };
}

export const farmCallsSchema = {
  parse: parseFarmCalls,
};

function rawParams(): JsonObject {
  return asJsonObject(host.params) ?? {};
}

export function readHostParams(): HostParams {
  const p = rawParams();
  const view = jsonStr(p, "view");
  const motion = parseMotion(p);
  const route = jsonStr(p, "route");
  const role = jsonStr(p, "role");
  const assetsDir = jsonStr(p, "assetsDir");
  const connectionMode = parseConnectionMode(p);
  return {
    ...(view !== undefined ? { view } : {}),
    locale: parseLocale(p),
    ...(motion !== undefined ? { motion } : {}),
    ...(route !== undefined ? { route } : {}),
    ...(role !== undefined ? { role } : {}),
    ...(assetsDir !== undefined ? { assetsDir } : {}),
    globalShell: jsonBool(p, "globalShell") ?? false,
    ...(connectionMode !== undefined ? { connectionMode } : {}),
  };
}

export function readHostLocale(): HostLocale {
  return parseLocale(rawParams());
}

export function readHostMotion(): HostMotionChoice | undefined {
  return parseMotion(rawParams());
}

export function readConnectionMode(): HostConnectionMode | undefined {
  return parseConnectionMode(rawParams());
}

export function readHostViewName(): string {
  return jsonStr(rawParams(), "view") ?? "stories";
}

export function hasHostView(): boolean {
  return host.available() && rawParams().view !== undefined;
}

export function readChatPaneParams(): ChatPaneParams {
  const p = rawParams();
  const runtimeRaw = jsonStr(p, "runtime");
  const titleTrimmed = jsonStr(p, "title")?.trim();
  const repo = jsonStr(p, "repo");
  return {
    tabId: jsonNum(p, "tabId") ?? 0,
    cwd: jsonStr(p, "cwd") ?? "",
    ...(repo !== undefined ? { repo } : {}),
    sessionId: jsonStr(p, "sessionId") ?? "",
    runtime: runtimeRaw && runtimeRaw.length > 0 ? runtimeRaw : "antigravity",
    ...(titleTrimmed && titleTrimmed.length > 0 ? { title: titleTrimmed } : {}),
  };
}

export function readFarmFormParams(): FarmFormParams {
  const p = rawParams();
  const stationRaw = p.station;
  const station = typeof stationRaw === "number" ? stationRaw : typeof stationRaw === "string" ? Number(stationRaw) : Number.NaN;
  const session = jsonStr(p, "session");
  const issue = jsonStr(p, "issue");
  const helperId = jsonStr(p, "helperId");
  const helperName = jsonStr(p, "helperName");
  const helperRole = jsonStr(p, "helperRole");
  const agentId = jsonStr(p, "agentId");
  return {
    repo: jsonStr(p, "repo") ?? "",
    station,
    ...(session !== undefined ? { session } : {}),
    ...(issue !== undefined ? { issue } : {}),
    kind: jsonStr(p, "kind") ?? "",
    ...(helperId !== undefined ? { helperId } : {}),
    ...(helperName !== undefined ? { helperName } : {}),
    ...(helperRole !== undefined ? { helperRole } : {}),
    ...(agentId !== undefined ? { agentId } : {}),
  };
}

export function readFarmPhoneParams(): FarmPhoneParams {
  const p = rawParams();
  return {
    unfolded: jsonBool(p, "unfolded") ?? false,
    calls: parseFarmCalls(p.calls),
  };
}

export function readDevToolsParams(): DevToolsParams {
  const p = rawParams();
  return {
    detached: jsonBool(p, "detached") ?? false,
  };
}
