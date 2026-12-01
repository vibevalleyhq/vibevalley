// Sandboxed HTML/CSS/JS assembly for `preview` blocks inside `doc` notes.
// Strict incognito WebView isolation (never shares host origin); injects strict CSP meta with `connect-src 'none'`.

const limits = [
  "default-src 'none'",
  "script-src 'unsafe-inline'",
  "style-src 'unsafe-inline'",
  "img-src data: blob:",
  "font-src data:",
  "media-src data: blob:",
  "connect-src 'none'",
  "form-action 'none'",
  "base-uri 'none'",
].join("; ");

const policy = `<meta http-equiv="Content-Security-Policy" content="${limits}">`;

/** The policy as early in the page as it can go: after <head>, else after the doctype (a meta before it would put the
 * page in quirks mode), else first. */
export function withPolicy(page: string): string {
  const head = /<head(\s[^>]*)?>/iu.exec(page);
  if (head) return page.slice(0, head.index + head[0].length) + policy + page.slice(head.index + head[0].length);
  const doctype = /^\s*<!doctype[^>]*>/iu.exec(page);
  if (doctype) return doctype[0] + policy + page.slice(doctype[0].length);
  return policy + page;
}
