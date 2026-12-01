import { currentLocale, t } from "@vibevalley/i18n";
import type { Spent } from "@vibevalley/protocol";

/** Runs of white space are one space. */
export const singleLine = (s: string) => s.replace(/\s+/gu, " ");

export function ago(at: number, now: number) {
  const s = Math.max(0, Math.round((now - at) / 1000));
  if (s < 5) return t("web.base.time.justNow");
  if (s < 60) return t("web.base.time.secondsAgo", { s });
  if (s < 3600) return t("web.base.time.minutesAgo", { m: Math.round(s / 60) });
  if (s < 86400) return t("web.base.time.hoursAgo", { h: Math.floor(s / 3600) });
  return t("web.base.time.daysAgo", { d: Math.floor(s / 86400) });
}

export function since(at: number, now: number) {
  const minutes = Math.max(0, (now - at) / 60_000);
  if (minutes < 2) return t("web.base.time.justNow");
  if (minutes < 60) return t("web.base.time.minutesAgo", { m: Math.round(minutes) });
  const hours = minutes / 60;
  if (hours < 24) return t("web.base.time.hoursAgo", { h: Math.round(hours) });
  const days = hours / 24;
  if (days < 45) return t("web.base.time.daysAgo", { d: Math.round(days) });
  if (days < 365) return t("web.base.time.monthsAgo", { m: Math.round(days / 30) });
  return t("web.base.time.yearsAgo", { y: (days / 365).toFixed(1) });
}

export function formatDurationMs(ms: number | undefined): string | undefined {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) return undefined;
  if (ms < 1_000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1_000).toFixed(1)}s`;
  const totalSeconds = Math.floor(ms / 1_000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}m ${seconds}s`;
}

export function tookText(ms: number) {
  const s = Math.round(ms / 1000);
  if (s < 60) return t("web.base.time.seconds", { s });
  const m = Math.floor(s / 60);
  if (m < 60) return t("web.base.time.minutes", { m, s: s % 60 });
  return t("web.base.time.hours", { h: Math.floor(m / 60), m: m % 60 });
}

const two = (n: number) => String(n).padStart(2, "0");

/** Formats a duration in seconds as `mm:ss` (or `h:mm:ss` when >= 1 hour). */
export const durationText = (seconds: number): string => {
  const s = Math.max(0, Math.round(seconds));
  return s >= 3600 ? `${Math.floor(s / 3600)}:${two(Math.floor((s % 3600) / 60))}:${two(s % 60)}` : `${two(Math.floor(s / 60))}:${two(s % 60)}`;
};

export function wallClockText(at: number) {
  const d = new Date(Math.round(at));
  return `${d.getHours()}:${two(d.getMinutes())}:${two(d.getSeconds())}`;
}

/** A whole number without its .0, as the server writes ids and counts. */
export const numberText = (v: number) => String(v);

/** A moment as a date and a time of day. */
export function momentText(at: number) {
  const d = new Date(Math.round(at));
  return `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()} ${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`;
}

/** A compact timestamp: HH:MM today, M/D HH:MM earlier this year, YYYY/M/D HH:MM before that. */
export function shortMomentText(at: number, now = Date.now()) {
  const d = new Date(Math.round(at));
  const ref = new Date(Math.round(now));
  const clock = `${two(d.getHours())}:${two(d.getMinutes())}`;
  if (d.getFullYear() === ref.getFullYear() && d.getMonth() === ref.getMonth() && d.getDate() === ref.getDate()) return clock;
  const date = d.getFullYear() === ref.getFullYear() ? `${d.getMonth() + 1}/${d.getDate()}` : `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`;
  return `${date} ${clock}`;
}

/** A date + clock timestamp that always includes month/day (M/D HH:MM this year, YYYY/M/D HH:MM otherwise). */
export function dateClockText(at: number, now = Date.now()) {
  const d = new Date(Math.round(at));
  const ref = new Date(Math.round(now));
  const clock = `${two(d.getHours())}:${two(d.getMinutes())}`;
  const date = d.getFullYear() === ref.getFullYear() ? `${d.getMonth() + 1}/${d.getDate()}` : `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`;
  return `${date} ${clock}`;
}

// The server says money the same way (protocol.Yuan, SpentText) in what it writes to the chat.
export const yuan = (cny: number) => (cny > 0 && cny < 0.01 ? t("web.base.money.underCent") : `¥${cny.toFixed(2)}`);

const wan = (n: number) => (n >= 10000 ? big(n, n >= 100000 ? 0 : 1) : `${Math.round(n)}`);

/** A large count: ten thousands in Chinese (10k units), thousands in English (12k). */
export const big = (n: number, digits: number) => t("web.base.big", { n: currentLocale() === "zh" ? (n / 10000).toFixed(digits) : Math.round(n / 1000) });

export const spentText = (spent: Spent) =>
  [...(spent.cny !== undefined ? [t("web.base.money.about", { yuan: yuan(spent.cny) })] : []), `${wan(spent.tokens)} token`].join(" · ");

/** How long, in rough words: floored to under a minute, minutes, hours or days. Not the short span of a presence line. */
export function roughSpanText(ms: number) {
  const m = Math.floor(Math.max(0, ms) / 60_000);
  if (m < 1) return t("web.base.time.round.underMinute");
  if (m < 60) return t("web.base.time.round.minutes", { m });
  if (m < 60 * 24) return t("web.base.time.round.hours", { h: Math.floor(m / 60) });
  return t("web.base.time.round.days", { d: Math.floor(m / 60 / 24) });
}

/** Formats a token count compactly (e.g. `62.4k`, `1M`). */
export function formatTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1).replace(/\.0$/u, "")}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1).replace(/\.0$/u, "")}k`;
  return String(Math.round(n));
}
