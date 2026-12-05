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
  const days = Math.floor(s / 86400);
  if (days < 7) return t("web.base.time.daysAgo", { d: days });
  const d = new Date(Math.round(at));
  const ref = new Date(Math.round(now));
  return d.getFullYear() === ref.getFullYear() ? `${d.getMonth() + 1}/${d.getDate()}` : `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`;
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

/**
 * Human-readable duration for conversational UI: hides sub-second timings that people
 * cannot perceive and rounds to whole seconds (`4s`, `1m`, `1m 12s`) without decimals.
 */
export function formatHumanDuration(ms: number | undefined): string | undefined {
  if (ms === undefined || !Number.isFinite(ms) || ms < 1_000) return undefined;
  const totalSeconds = Math.round(ms / 1_000);
  if (totalSeconds < 60) return `${totalSeconds}s`;
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return seconds === 0 ? `${minutes}m` : `${minutes}m ${seconds}s`;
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

/** A moment's hour and minute, 24-hour (`09:05`). */
export function clockText(at: number) {
  const d = new Date(Math.round(at));
  return `${two(d.getHours())}:${two(d.getMinutes())}`;
}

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

const sameDay = (a: Date, b: Date) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();

/** The local calendar day of a moment, as a bucket key (`YYYY-M-D`). */
export const dayKeyOf = (at: number) => {
  const d = new Date(Math.round(at));
  return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`;
};

/** A day line's words: today, yesterday, or month and day. */
export function dayLabel(at: number, now = new Date()) {
  const d = new Date(Math.round(at));
  if (sameDay(d, now)) return t("web.base.time.today");
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  if (sameDay(d, yesterday)) return t("web.base.time.yesterday");
  return t("web.base.time.monthDay", { month: d.getMonth() + 1, day: d.getDate() });
}

/** A 12-hour clock with its morning or afternoon word. */
export function workbenchClock(at: number) {
  const d = new Date(Math.round(at));
  const h12 = d.getHours() % 12 === 0 ? 12 : d.getHours() % 12;
  return t("web.base.time.clock", { am: d.getHours() < 12, hh: two(h12), mm: two(d.getMinutes()) });
}

/** A list row's time: the clock today, yesterday, month/day this year, the full date before. */
export function channelTime(at: number | undefined, now = Date.now()): string {
  if (at === undefined || at <= 0) return "";
  const d = new Date(Math.round(at));
  const ref = new Date(Math.round(now));
  if (sameDay(d, ref)) return `${two(d.getHours())}:${two(d.getMinutes())}`;
  const yesterday = new Date(ref);
  yesterday.setDate(ref.getDate() - 1);
  if (sameDay(d, yesterday)) return t("web.base.time.yesterday");
  return d.getFullYear() === ref.getFullYear() ? `${d.getMonth() + 1}/${d.getDate()}` : `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`;
}
