import { existsSync, readFileSync } from "node:fs";
import { dirname, relative, resolve } from "node:path";

import { definePlugin, defineRule, type ESTree, type Context, type Scope } from "vite-plus/lint/plugins";

/** Diagnostics include a replacement rather than only a prohibition; the named See path is checked by tests. */
export const says = (wrong: string, fix: string, see: string) => `${wrong}. Fix: ${fix}. See ${see}`;

const repo = resolve(import.meta.dirname, "../..");

const clockCall = (node: ESTree.Node, context: Context): string | undefined => {
  if (node.type === "MemberExpression") {
    const owner = clockCall(node.object, context);
    const key = !node.computed && node.property.type === "Identifier" ? node.property.name : node.property.type === "Literal" ? node.property.value : undefined;
    return owner !== undefined && typeof key === "string" ? [owner, key].filter(Boolean).join(".") : undefined;
  }
  if (node.type !== "Identifier") return undefined;
  for (let scope: Scope | null = context.sourceCode.getScope(node); scope; scope = scope.upper) {
    const definition = scope.set.get(node.name)?.defs[0];
    if (!definition) continue;
    if (definition.type !== "ImportBinding" || definition.parent?.type !== "ImportDeclaration") return undefined;
    const source = definition.parent.source.value;
    if (!["node:timers", "timers", "node:timers/promises", "timers/promises"].includes(source)) return undefined;
    const imported = definition.node;
    const name = imported.type === "ImportSpecifier" ? (imported.imported.type === "Identifier" ? imported.imported.name : imported.imported.value) : "";
    return name;
  }
  return node.name === "globalThis" ? "" : node.name;
};
const timerCalls = new Set(["setTimeout", "setInterval"]);

const noTestSleep = defineRule({
  meta: {
    messages: {
      sleep: says(
        "a test that waits a set time guesses how long the work takes: slow when it is quick, flaky when it is slow",
        "wait for a condition with `vi.waitFor` or the native app's `waitUntil`; advance fake timers with `vi.advanceTimersByTimeAsync(ms)`",
        "apps/mac/ui/app/scenarios.test.tsx",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        const c = node.callee;
        const name = clockCall(c, context);
        if (timerCalls.has(name ?? "") || (c.type === "MemberExpression" && c.property.type === "Identifier" && c.property.name === "waitForTimeout"))
          context.report({ node, messageId: "sleep" });
      },
    };
  },
});

const noCommentDivider = defineRule({
  meta: {
    messages: {
      divider: says(
        "a divider titles or fences off code, which says nothing the code does not",
        "delete it; a stretch that needs a name becomes a function with that name, and a comment stays only to say why",
        "docs/style/code.md",
      ),
    },
  },
  create(context) {
    return {
      Program() {
        for (const comment of context.sourceCode.getAllComments()) {
          const trimmed = comment.value.trim();
          if (/[─━═]{2}/u.test(comment.value) || /^[-=*#~_/\s]{4,}$/u.test(trimmed) || /^[-=]{3,}\s|\s[-=]{3,}$/u.test(trimmed))
            context.report({ loc: comment.loc, messageId: "divider" });
        }
      },
    };
  },
});

/** A style object every value of which is written out: nothing in it is worked out at run time. */
function fixedStyle(node: ESTree.Node): boolean {
  if (node.type === "Literal") return typeof node.value === "string";
  if (node.type !== "ObjectExpression" || node.properties.length === 0) return false;
  return node.properties.every(
    (entry) =>
      entry.type === "Property" &&
      !entry.computed &&
      ((entry.value.type === "Literal" && (typeof entry.value.value === "string" || typeof entry.value.value === "number")) ||
        (entry.value.type === "TemplateLiteral" && entry.value.expressions.length === 0)),
  );
}

/** nsh built-in host elements take `class` (Tailwind utilities, vv-tailwind), just like HTML tags on the site. */
const nshElements = new Set(["View", "Text", "Scroll", "Image", "Input", "Canvas", "WebView", "List"]);

const styleAttrs = defineRule({
  meta: {
    messages: {
      classAttr: says(
        "`{{attr}}` is not how Solid 2 takes classes, so the element gets none",
        "write `class`: a string, or an array whose false entries are left out (Tailwind utilities, vv-tailwind)",
        "apps/site/src/ui/ui.tsx",
      ),
      fixedStyle: says(
        "a `style` with only written-out values is a class that skips the tokens and the lint on them",
        "write the Tailwind utilities in `class` (vv-tailwind); `style` is for a value worked out at run time, such as a width in percent",
        "apps/site/src/ui/ui.tsx",
      ),
    },
  },
  create(context) {
    return {
      JSXAttribute(node) {
        if (node.name.type !== "JSXIdentifier") return;
        const attr = node.name.name;
        if (attr === "className" || attr === "classList") context.report({ node, messageId: "classAttr", data: { attr } });
        // A component's `style` is a prop it hands on (a story showing that it does); the element's own looks are what count.
        const tag = node.parent.type === "JSXOpeningElement" && node.parent.name.type === "JSXIdentifier" ? node.parent.name.name : "";
        const element = /^[a-z]/u.test(tag) || nshElements.has(tag);
        if (attr !== "style" || node.value === null || !element) return;
        const value = node.value.type === "JSXExpressionContainer" ? node.value.expression : node.value;
        if (fixedStyle(value)) context.report({ node, messageId: "fixedStyle" });
      },
    };
  },
});

// Chinese punctuation too: a word joined to its neighbor with 「：」 or 「、」 in code reads as Chinese in an English farm.
const han = /[\p{Script=Han}、，。：；（）！？「」【】〔〕]/u;

/** The catalog a file's words belong in: the native app's pages have one per feature, everything else shares one. */
export function catalogOf(filename: string): string {
  const normalized = filename.replaceAll("\\", "/");
  if (/\/apps\/mac\/ui\/workspace\//u.test(normalized)) return "web.shell";
  const rest = /\/apps\/mac\/ui\/(.*)$/u.exec(normalized)?.[1];
  if (rest === undefined) return "shared";
  const parts = rest.split("/");
  const top = parts[0];
  const sub = parts.slice(1, -1);
  let folders: string[];
  if (top === "design") folders = ["ui", ...sub];
  else if (top === "features" || top === "infra") folders = sub;
  else if (top === "farm") folders = ["farm", ...sub];
  else folders = [];
  for (let n = folders.length; n > 0; n--) {
    const name = ["web", ...folders.slice(0, n)].join(".");
    if (existsSync(resolve(repo, "crates/i18n/locales/zh", `${name}.json`))) return name;
  }
  return "web";
}

const noCjkLiteral = defineRule({
  meta: {
    messages: {
      cjk: says(
        "words written in code are not translated: an English farm would show them in Chinese",
        'add a key to crates/i18n/locales/zh/{{catalog}}.json and en/{{catalog}}.json, run `just gen-i18n`, and write `t("{{catalog}}.<key>")`',
        "packages/i18n/README.md",
      ),
    },
  },
  create(context) {
    const data = { catalog: catalogOf(context.filename) };
    return {
      // Read as written: a character spelled as a \u escape is a code point on purpose (a keystroke an input method
      // types), not words.
      Literal(node) {
        if (typeof node.value === "string" && han.test(node.raw ?? node.value)) context.report({ node, messageId: "cjk", data });
      },
      TemplateLiteral(node) {
        if (node.quasis.some((q) => han.test(q.value.raw))) context.report({ node, messageId: "cjk", data });
      },
      JSXText(node) {
        if (han.test(node.value)) context.report({ node, messageId: "cjk", data });
      },
    };
  },
});

/** Both paths are relative to the package's src. */
function joinPath(from: string, spec: string) {
  const out = from.split("/").slice(0, -1);
  for (const part of spec.split("/")) {
    if (part === "..") out.pop();
    else if (part !== ".") out.push(part);
  }
  return out.join("/");
}

const oneAbsent = defineRule({
  meta: {
    messages: {
      both: says(
        "a type with both null and undefined has two words for one thing, and every reader must check for both",
        "inside the program `T | undefined` (or an optional field); where null comes in from outside (JSON, a library), turn it into undefined right there (`x ?? undefined`)",
        "docs/style/code.md",
      ),
    },
  },
  create(context) {
    return {
      TSUnionType(node) {
        const kinds = new Set(node.types.map((t) => t.type));
        if (kinds.has("TSNullKeyword") && kinds.has("TSUndefinedKeyword")) context.report({ node, messageId: "both" });
      },
    };
  },
});

const globals = new Set(["window", "globalThis", "self"]);
const isGlobal = (node: { type: string } | undefined) =>
  node?.type === "Identifier" && "name" in node && typeof node.name === "string" && globals.has(node.name);

const globalDoors = defineRule({
  meta: {
    messages: {
      cast: says(
        "a cast of the global object reads a global nobody declared, so the two sides that share it can drift apart",
        "declare it once in its door (`declare global { interface Window { … } }`) and read `window.x` with that type",
        "docs/style/code.md",
      ),
      assign: says(
        "Object.assign or defineProperty onto the global object sets a global nobody declared",
        "declare it in its door and set it by its name (`window.x = …`)",
        "docs/style/code.md",
      ),
      declare: says(
        "a global is a contract between two worlds (a page and its shell, a test and the program it drives), declared in one place",
        "move this declaration into the door that owns it, or list a new door in vite.config.ts with `{ door: true }`",
        "docs/style/code.md",
      ),
    },
    // { door: true } in a door file: it may declare globals.
    schema: [{ type: "object", properties: { door: { type: "boolean" } }, additionalProperties: false }],
  },
  create(context) {
    const options: unknown = context.options[0];
    const door = typeof options === "object" && options !== null && "door" in options && options.door === true;
    return {
      TSAsExpression(node) {
        if (isGlobal(node.expression)) context.report({ node, messageId: "cast" });
      },
      CallExpression(node) {
        const c = node.callee;
        if (
          c.type === "MemberExpression" &&
          c.object.type === "Identifier" &&
          c.object.name === "Object" &&
          c.property.type === "Identifier" &&
          (c.property.name === "assign" || c.property.name === "defineProperty") &&
          isGlobal(node.arguments[0])
        )
          context.report({ node, messageId: "assign" });
      },
      TSModuleDeclaration(node) {
        if (!door && node.id.type === "Identifier" && node.id.name === "global") context.report({ node, messageId: "declare" });
      },
    };
  },
});

const childProcessDoor = defineRule({
  meta: {
    messages: {
      spawn: says(
        "a process started here is one more place that must kill its whole group on a timeout and keep what it printed, which the doors already do",
        "start it from a script (scripts/, or the package's own scripts/); a process shipped code must start gets one door file, excluded by name from this rule in vite.config.ts",
        "docs/subsystems/foundation.md",
      ),
    },
  },
  create(context) {
    return {
      ImportDeclaration(node) {
        if ((node.source.value === "node:child_process" || node.source.value === "child_process") && node.importKind !== "type")
          context.report({ node, messageId: "spawn" });
      },
    };
  },
});

const processCalls = new Set(["spawn", "spawnSync", "execFile", "execFileSync", "exec", "execSync", "runChecked", "runAsync", "run"]);

/** The program a process call starts, when it is written out: `spawnSync("cargo", …)` or `execSync("cargo build …")`. */
function startedProgram(arg: unknown): string | undefined {
  if (typeof arg !== "object" || arg === null || !("type" in arg)) return undefined;
  if (arg.type === "Literal" && "value" in arg && typeof arg.value === "string") return arg.value.trim().split(/\s+/u)[0];
  if (arg.type === "TemplateLiteral" && "quasis" in arg && Array.isArray(arg.quasis)) {
    const head: unknown = arg.quasis[0];
    if (typeof head === "object" && head !== null && "value" in head && typeof head.value === "object" && head.value !== null && "cooked" in head.value)
      return String(head.value.cooked).trim().split(/\s+/u)[0];
  }
  return undefined;
}

const noCargoSpawn = defineRule({
  meta: {
    messages: {
      cargo: says(
        "a script or test that starts Cargo waits on the lock the flow's Rust steps hold, and its build is one nobody sees or orders (#258 F1)",
        "build what it needs in a justfile atom (like build-server-fake), make the flow step depend on it, and take the binary's path from target/debug or an env var",
        "justfile",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        const c = node.callee;
        const name = c.type === "Identifier" ? c.name : c.type === "MemberExpression" && c.property.type === "Identifier" ? c.property.name : undefined;
        if (name !== undefined && processCalls.has(name) && startedProgram(node.arguments[0]) === "cargo") context.report({ node, messageId: "cargo" });
      },
    };
  },
});

/** The folder of the package a path is in (the nearest package.json above it), and that package's name. */
const packages = new Map<string, { dir: string; name: string } | undefined>();
function packageOf(path: string): { dir: string; name: string } | undefined {
  const dir = dirname(path);
  if (packages.has(dir)) return packages.get(dir);
  const manifest = resolve(dir, "package.json");
  const found = existsSync(manifest)
    ? { dir, name: /"name":\s*"([^"]+)"/u.exec(readFileSync(manifest, "utf8"))?.[1] ?? dir }
    : dir === dirname(dir)
      ? undefined
      : packageOf(dir);
  packages.set(dir, found);
  return found;
}

const noCrossPackagePath = defineRule({
  meta: {
    messages: {
      cross: says(
        "`{{spec}}` reaches into {{to}}'s files by a path: it breaks when either moves, and skips what {{to}} says it gives (its package.json exports)",
        "import it by its name (`{{to}}/…`), adding an exports entry to {{to}}'s package.json and {{to}} to this package's dependencies if they are missing",
        "docs/subsystems/foundation.md",
      ),
    },
  },
  create(context) {
    const from = packageOf(context.filename);
    if (from === undefined) return {};
    const check = (source: { type: string; value?: unknown; range: [number, number] } | null | undefined) => {
      if (source?.type !== "Literal" || typeof source.value !== "string" || !source.value.startsWith(".")) return;
      const target = resolve(dirname(context.filename), source.value);
      // Shared static assets (`assets/*.json`) live at the repository root, not in another workspace package.
      if (target.startsWith(`${resolve(repo, "assets")}/`)) return;
      const to = packageOf(target);
      if (to !== undefined && to.dir !== from.dir) context.report({ node: source, messageId: "cross", data: { spec: source.value, to: to.name } });
    };
    return {
      ImportDeclaration: (node) => check(node.source),
      ImportExpression: (node) => check(node.source),
      ExportNamedDeclaration: (node) => check(node.source),
      ExportAllDeclaration: (node) => check(node.source),
    };
  },
});

const hostIoModules = new Set(["node:fs", "node:fs/promises", "node:child_process", "node:net", "node:http", "node:https"]);
const nonBaseFolders = new Set(["infra", "ui", "state", "features", "sections"]);

const subpackageLayersRule = defineRule({
  meta: {
    messages: {
      baseIo: says(
        "src/base holds pure computation and data definitions, never host I/O ({{source}})",
        "move I/O and host adapters into src/infra (or the owning slice) and pass plain values into base",
        "docs/style/module-design.md",
      ),
      baseUpward: says(
        "src/base is the lowest layer of its package and cannot import upward into {{target}}",
        "move the shared pure definition down into src/base, or move this caller up into {{target}}",
        "docs/style/module-design.md",
      ),
    },
  },
  create(context) {
    const normalized = context.filename.replaceAll("\\", "/");
    if (/\.(?:test|spec|stories)\.tsx?$/u.test(normalized)) return {};
    const match = /\/(?:apps|packages)\/[^/]+\/src\/(.+)$/u.exec(normalized);
    if (!match) return {};
    const at = match[1];
    if (at?.split("/")[0] !== "base") return {};

    const checkSpec = (node: NonNullable<Parameters<typeof context.report>[0]["node"]>, spec: unknown) => {
      if (typeof spec !== "string" || at === undefined) return;
      if (hostIoModules.has(spec)) {
        context.report({ node, messageId: "baseIo", data: { source: spec } });
        return;
      }
      if (spec.startsWith(".") || spec.startsWith("#/")) {
        const target = spec.startsWith("#/") ? spec.slice(2) : joinPath(at, spec);
        const targetTop = target.split("/")[0] ?? "";
        if (nonBaseFolders.has(targetTop)) context.report({ node, messageId: "baseUpward", data: { target: `src/${targetTop}` } });
      }
    };

    return {
      ImportDeclaration: (node) => checkSpec(node.source, node.source.value),
      ExportNamedDeclaration: (node) => (node.source ? checkSpec(node.source, node.source.value) : undefined),
      ExportAllDeclaration: (node) => checkSpec(node.source, node.source.value),
      ImportExpression: (node) => (node.source.type === "Literal" ? checkSpec(node.source, node.source.value) : undefined),
    };
  },
});

const uiLayers = new Set(["infra", "design", "features", "app", "farm", "workspace"]);
const allowedUiImports: Readonly<Record<string, ReadonlySet<string>>> = {
  infra: new Set(["infra"]),
  design: new Set(["infra", "design"]),
  features: new Set(["infra", "design", "features"]),
  app: new Set(["infra", "design", "features", "app"]),
  farm: new Set(["infra", "design", "features", "farm"]),
  workspace: new Set(["infra", "design", "features", "workspace"]),
};

const uiLayerBoundaries = defineRule({
  meta: {
    messages: {
      layer: says(
        "apps/mac/ui/{{from}} cannot import from apps/mac/ui/{{to}}: UI layers flow one way (infra -> design -> features -> app | farm | workspace)",
        "move the shared code down to a lower layer (infra or design), or lift the caller to the composition layer",
        "docs/subsystems/app.md",
      ),
    },
  },
  create(context) {
    const normalized = context.filename.replaceAll("\\", "/");
    if (
      /\.(?:test|spec|story)\.tsx?$/u.test(normalized) ||
      /(?:^|\/)story\.tsx$/u.test(normalized) ||
      /\/(?:stories|fixtures)\//u.test(normalized) ||
      normalized.endsWith("/fakeHost.ts")
    ) {
      return {};
    }
    const match = /\/apps\/mac\/ui\/([^/]+)\/(.+)$/u.exec(normalized);
    if (!match) return {};
    const fromLayer = match[1];
    const rest = match[2];
    if (fromLayer === undefined || rest === undefined || !uiLayers.has(fromLayer)) return {};
    const allowed = allowedUiImports[fromLayer];
    if (!allowed) return {};

    const checkSpec = (node: NonNullable<Parameters<typeof context.report>[0]["node"]>, spec: unknown) => {
      if (typeof spec !== "string" || !spec.startsWith(".")) return;
      const out = `${fromLayer}/${rest}`.split("/").slice(0, -1);
      for (const part of spec.split("/")) {
        if (part === "..") {
          if (out.length === 0) return;
          out.pop();
        } else if (part !== ".") {
          out.push(part);
        }
      }
      const targetLayer = out[0] ?? "";
      if (uiLayers.has(targetLayer) && !allowed.has(targetLayer)) {
        context.report({ node, messageId: "layer", data: { from: fromLayer, to: targetLayer } });
      }
    };

    return {
      ImportDeclaration: (node) => checkSpec(node.source, node.source.value),
      ExportNamedDeclaration: (node) => (node.source ? checkSpec(node.source, node.source.value) : undefined),
      ExportAllDeclaration: (node) => checkSpec(node.source, node.source.value),
      ImportExpression: (node) => (node.source.type === "Literal" ? checkSpec(node.source, node.source.value) : undefined),
    };
  },
});

const noComponentInterval = defineRule({
  meta: {
    messages: {
      interval: says(
        "calling `setInterval` directly inside a component creates an unpooled timer per mounted instance",
        "pool shared clocks through `useNow(ms)` (`apps/mac/ui/infra/base/dom.tsx`) or `useInterval` (`apps/mac/ui/infra/base/timer.ts`)",
        "apps/mac/ui/infra/base/dom.tsx",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        if (clockCall(node.callee, context) === "setInterval") context.report({ node, messageId: "interval" });
      },
    };
  },
});

type AstNode = ESTree.Node;
type FnNode = ESTree.Function | ESTree.ArrowFunctionExpression;

const isFunctionNode = (node: AstNode): node is FnNode =>
  node.type === "FunctionDeclaration" || node.type === "FunctionExpression" || node.type === "ArrowFunctionExpression";

function isAstNode(value: unknown): value is AstNode {
  return typeof value === "object" && value !== null && "type" in value && typeof value.type === "string";
}

function unwrapTypeExpr(node: AstNode | null | undefined): AstNode | null | undefined {
  let cur = node;
  while (cur && (cur.type === "TSAsExpression" || cur.type === "TSSatisfiesExpression" || cur.type === "TSNonNullExpression")) {
    cur = cur.expression;
  }
  return cur;
}

/** True when an expression directly evaluates to JSX (including through nested conditionals or logical chains). */
function producesJsx(node: AstNode | null | undefined): boolean {
  const cur = unwrapTypeExpr(node);
  if (!cur) return false;
  if (cur.type === "JSXElement" || cur.type === "JSXFragment") return true;
  if (cur.type === "ConditionalExpression") return producesJsx(cur.consequent) || producesJsx(cur.alternate);
  if (cur.type === "LogicalExpression") return producesJsx(cur.left) || producesJsx(cur.right);
  return false;
}

const astSkipKeys = new Set(["parent", "loc", "range", "tokens", "comments", "typeAnnotation", "returnType", "typeParameters"]);

/** Walks AST descendants inside the current function scope without descending into nested functions. Return false to skip children. */
function visitSameFunction(root: AstNode | null | undefined, visitor: (node: AstNode) => boolean): void {
  if (!root) return;
  const walk = (node: AstNode): void => {
    if (!visitor(node)) return;
    const entries: [string, unknown][] = Object.entries(node);
    for (const [key, value] of entries) {
      if (astSkipKeys.has(key) || value === null || value === undefined) continue;
      if (Array.isArray(value)) {
        for (const item of value) {
          if (isAstNode(item) && !isFunctionNode(item)) walk(item);
        }
      } else if (isAstNode(value) && !isFunctionNode(value)) {
        walk(value);
      }
    }
  };
  walk(root);
}

function functionReturnsJsx(fn: FnNode): boolean {
  if (!fn.body) return false;
  if (fn.body.type !== "BlockStatement") return producesJsx(fn.body);
  let found = false;
  visitSameFunction(fn.body, (node) => {
    if (found) return false;
    if (node.type === "ReturnStatement" && producesJsx(node.argument)) {
      found = true;
      return false;
    }
    return true;
  });
  return found;
}

function isPascalCase(name: string): boolean {
  return /^[A-Z][A-Za-z0-9_]*$/u.test(name);
}

function componentNameOf(fn: FnNode): string | undefined {
  if (fn.type === "FunctionDeclaration") return fn.id?.name;
  const parent = fn.parent;
  if (parent.type === "VariableDeclarator" && parent.init === fn && parent.id.type === "Identifier") {
    return parent.id.name;
  }
  return undefined;
}

function isJsxComponentFn(fn: FnNode): boolean {
  const name = componentNameOf(fn);
  return name !== undefined && isPascalCase(name) && functionReturnsJsx(fn);
}

function isUntrackedCall(node: AstNode): boolean {
  return node.type === "CallExpression" && node.callee.type === "Identifier" && node.callee.name === "untracked";
}

const nshNoJsxConditional = defineRule({
  meta: {
    messages: {
      conditional: says(
        "raw JS ternaries and logical expressions producing JSX compile to dynamic `insert` slots in nsh and remount subtrees on every reactive update (and break inside `<If else={...}>`)",
        "use `<If when={...} else={...}>...</If>` instead (nesting `<If>` inside `else` for multi-branch UI)",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    const check = (node: ESTree.ConditionalExpression | ESTree.LogicalExpression) => {
      if (!producesJsx(node)) return;
      const parent = node.parent;
      if ((parent.type === "ConditionalExpression" || parent.type === "LogicalExpression") && producesJsx(parent)) {
        return;
      }
      context.report({ node, messageId: "conditional" });
    };
    return {
      ConditionalExpression: check,
      LogicalExpression: check,
    };
  },
});

const nshNoJsxMap = defineRule({
  meta: {
    messages: {
      map: says(
        "`.map()` / `.flatMap()` returning JSX rebuilds every item's component tree whenever the list updates instead of reconciling by key",
        "use `<Each of={list} key={(item) => item.id}>{(item) => ...}</Each>` or `<List each={list} keyExtractor={(item) => item.id}>`",
        "docs/style/nsh-tsx.md",
      ),
      iife: says(
        "an IIFE returning JSX inside `{...}` compiles to a dynamic `insert` slot that recreates its subtree on every reactive tick",
        "extract a small component or use `<If>` / `<Each>`",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        if (
          node.callee.type === "MemberExpression" &&
          !node.callee.computed &&
          node.callee.property.type === "Identifier" &&
          (node.callee.property.name === "map" || node.callee.property.name === "flatMap")
        ) {
          const cb = node.arguments[0];
          if (cb && isFunctionNode(cb) && functionReturnsJsx(cb)) {
            context.report({ node, messageId: "map" });
          }
          return;
        }
        if (isFunctionNode(node.callee) && node.parent.type === "JSXExpressionContainer" && functionReturnsJsx(node.callee)) {
          context.report({ node, messageId: "iife" });
        }
      },
    };
  },
});

const nshEachKey = defineRule({
  meta: {
    messages: {
      missingKey: says(
        "`<Each>` without an explicit `key` defaults to JS object pointer identity, unmounting and remounting every row whenever a new slice or array arrives",
        'pass a stable `key={(item) => item.id}` (or `key="index"` only for static positional lists)',
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        if (node.name.type !== "JSXIdentifier" || node.name.name !== "Each") return;
        const keyAttr = node.attributes.find((attr) => attr.type === "JSXAttribute" && attr.name.type === "JSXIdentifier" && attr.name.name === "key");
        if (!keyAttr) {
          context.report({ node, messageId: "missingKey" });
          return;
        }
        if (
          keyAttr.type === "JSXAttribute" &&
          keyAttr.value?.type === "JSXExpressionContainer" &&
          keyAttr.value.expression.type === "Identifier" &&
          keyAttr.value.expression.name === "undefined"
        ) {
          context.report({ node: keyAttr, messageId: "missingKey" });
        }
      },
    };
  },
});

const nshNoPropsDestructure = defineRule({
  meta: {
    messages: {
      param: says(
        "destructuring `props` in a component parameter reads every property eagerly once and breaks nsh getter reactivity",
        "accept `props` as a single parameter and read `props.x` inside JSX or closures (or use `split(props, [...])` from `nsh`)",
        "docs/style/nsh-tsx.md",
      ),
      body: says(
        "destructuring `props` at the top level of a component reads every property eagerly once and breaks nsh getter reactivity",
        "read `props.x` inside JSX, `computed()`, or closures (or use `split(props, [...])` from `nsh`; wrap one-time snapshots in `untracked(() => props.x)`)",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    const checkFn = (fn: FnNode) => {
      if (!isJsxComponentFn(fn)) return;
      const first = fn.params[0];
      if (first === undefined) return;
      const param = first.type === "AssignmentPattern" ? first.left : first;
      if (param.type === "ObjectPattern") {
        context.report({ node: param, messageId: "param" });
        return;
      }
      if (param.type !== "Identifier" || fn.body?.type !== "BlockStatement") return;
      const propsName = param.name;
      visitSameFunction(fn.body, (node) => {
        if (isUntrackedCall(node) || node.type === "JSXElement" || node.type === "JSXFragment") return false;
        if (node.type === "VariableDeclarator" && node.id.type === "ObjectPattern" && node.init) {
          const init = unwrapTypeExpr(node.init);
          if (init?.type === "Identifier" && init.name === propsName) {
            context.report({ node, messageId: "body" });
          }
        }
        return true;
      });
    };
    return {
      FunctionDeclaration: checkFn,
      FunctionExpression: checkFn,
      ArrowFunctionExpression: checkFn,
    };
  },
});

const reactiveCreatorNames = new Set(["signal", "computed", "createSignal", "createMemo", "frame"]);

function isReactiveCreatorName(name: string): boolean {
  return reactiveCreatorNames.has(name) || /^use[A-Z]/u.test(name);
}

function isOpaqueReactiveWrapperCallee(callee: AstNode | null | undefined): boolean {
  const cur = unwrapTypeExpr(callee);
  return cur?.type === "Identifier" && (cur.name === "untracked" || cur.name === "untrack" || cur.name === "split" || cur.name === "splitProps");
}

function collectLocalReactiveAccessors(body: ESTree.BlockStatement): Set<string> {
  const names = new Set<string>();
  for (const stmt of body.body) {
    if (stmt.type !== "VariableDeclaration") continue;
    for (const decl of stmt.declarations) {
      const init = unwrapTypeExpr(decl.init);
      if (!init || init.type !== "CallExpression" || init.callee.type !== "Identifier") continue;
      const callee = init.callee.name;
      if (!isReactiveCreatorName(callee)) continue;
      if (callee === "createSignal" && decl.id.type === "ArrayPattern" && decl.id.elements[0]?.type === "Identifier") {
        names.add(decl.id.elements[0].name);
      } else if (decl.id.type === "Identifier") {
        names.add(decl.id.name);
      }
    }
  }
  return names;
}

function readsPropsDirectly(node: AstNode | null | undefined, propsName: string): boolean {
  const cur = unwrapTypeExpr(node);
  if (!cur || isFunctionNode(cur)) return false;
  if (cur.type === "ChainExpression") return readsPropsDirectly(cur.expression, propsName);
  if (cur.type === "CallExpression") {
    if (isOpaqueReactiveWrapperCallee(cur.callee)) return false;
    if (readsPropsDirectly(cur.callee, propsName)) return true;
    return cur.arguments.some((arg) => !isFunctionNode(arg) && readsPropsDirectly(arg, propsName));
  }
  if (cur.type === "ObjectExpression") {
    return cur.properties.some((prop) =>
      prop.type === "Property" ? !isFunctionNode(prop.value) && readsPropsDirectly(prop.value, propsName) : readsPropsDirectly(prop.argument, propsName),
    );
  }
  if (cur.type === "ArrayExpression") {
    return cur.elements.some((el) => el !== null && !isFunctionNode(el) && readsPropsDirectly(el, propsName));
  }
  if (cur.type === "SpreadElement") return readsPropsDirectly(cur.argument, propsName);
  if (cur.type === "MemberExpression") {
    if (cur.object.type === "Identifier" && cur.object.name === propsName) return true;
    return readsPropsDirectly(cur.object, propsName);
  }
  if (cur.type === "UnaryExpression") return readsPropsDirectly(cur.argument, propsName);
  if (cur.type === "BinaryExpression" || cur.type === "LogicalExpression") {
    return readsPropsDirectly(cur.left, propsName) || readsPropsDirectly(cur.right, propsName);
  }
  if (cur.type === "ConditionalExpression") {
    return readsPropsDirectly(cur.test, propsName) || readsPropsDirectly(cur.consequent, propsName) || readsPropsDirectly(cur.alternate, propsName);
  }
  if (cur.type === "TemplateLiteral") return cur.expressions.some((expr) => readsPropsDirectly(expr, propsName));
  return false;
}

function readsAccessorDirectly(node: AstNode | null | undefined, accessors: ReadonlySet<string>): boolean {
  const cur = unwrapTypeExpr(node);
  if (!cur || isFunctionNode(cur)) return false;
  if (cur.type === "ChainExpression") return readsAccessorDirectly(cur.expression, accessors);
  if (cur.type === "CallExpression") {
    if (cur.callee.type === "Identifier" && accessors.has(cur.callee.name) && cur.arguments.length === 0) return true;
    if (isOpaqueReactiveWrapperCallee(cur.callee)) return false;
    if (readsAccessorDirectly(cur.callee, accessors)) return true;
    return cur.arguments.some((arg) => !isFunctionNode(arg) && readsAccessorDirectly(arg, accessors));
  }
  if (cur.type === "ObjectExpression") {
    return cur.properties.some((prop) =>
      prop.type === "Property" ? !isFunctionNode(prop.value) && readsAccessorDirectly(prop.value, accessors) : readsAccessorDirectly(prop.argument, accessors),
    );
  }
  if (cur.type === "ArrayExpression") {
    return cur.elements.some((el) => el !== null && !isFunctionNode(el) && readsAccessorDirectly(el, accessors));
  }
  if (cur.type === "SpreadElement") return readsAccessorDirectly(cur.argument, accessors);
  if (cur.type === "MemberExpression") return readsAccessorDirectly(cur.object, accessors);
  if (cur.type === "UnaryExpression") return readsAccessorDirectly(cur.argument, accessors);
  if (cur.type === "BinaryExpression" || cur.type === "LogicalExpression") {
    return readsAccessorDirectly(cur.left, accessors) || readsAccessorDirectly(cur.right, accessors);
  }
  if (cur.type === "ConditionalExpression") {
    return readsAccessorDirectly(cur.test, accessors) || readsAccessorDirectly(cur.consequent, accessors) || readsAccessorDirectly(cur.alternate, accessors);
  }
  if (cur.type === "TemplateLiteral") return cur.expressions.some((expr) => readsAccessorDirectly(expr, accessors));
  return false;
}

const nshNoEagerAccessor = defineRule({
  meta: {
    messages: {
      callbackAccessor: says(
        "calling `<If>`/`<Each>` accessor `{{name}}()` at the top level of its render callback reads it once and freezes subsequent updates",
        "read `{{name}}()` inside JSX, a `computed()`, or a helper arrow function (or pass `{{name}}` as an accessor `() => T`)",
        "docs/style/nsh-tsx.md",
      ),
      componentRead: says(
        "reading reactive `props` or signals eagerly at component top level runs once during mount and will not update when inputs change",
        "wrap derived values in `() => ...` or `computed(() => ...)`, use `<If>` for conditional UI, or wrap intentional one-time snapshots in `untracked(() => ...)`",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    const checkComponent = (fn: FnNode) => {
      if (!isJsxComponentFn(fn) || fn.body?.type !== "BlockStatement") return;
      const first = fn.params[0];
      const propsName = first?.type === "Identifier" ? first.name : undefined;
      const accessors = collectLocalReactiveAccessors(fn.body);
      if (propsName === undefined && accessors.size === 0) return;

      visitSameFunction(fn.body, (node) => {
        if (isUntrackedCall(node) || node.type === "JSXElement" || node.type === "JSXFragment") return false;
        if (node.type === "VariableDeclarator" && node.init) {
          if ((propsName !== undefined && readsPropsDirectly(node.init, propsName)) || (accessors.size > 0 && readsAccessorDirectly(node.init, accessors))) {
            context.report({ node, messageId: "componentRead" });
            return false;
          }
        }
        if (node.type === "IfStatement" || node.type === "SwitchStatement") {
          const test = node.type === "IfStatement" ? node.test : node.discriminant;
          if ((propsName !== undefined && readsPropsDirectly(test, propsName)) || (accessors.size > 0 && readsAccessorDirectly(test, accessors))) {
            context.report({ node: test, messageId: "componentRead" });
          }
        }
        return true;
      });
    };

    const checkControlFlowChild = (node: ESTree.JSXElement) => {
      if (node.openingElement.name.type !== "JSXIdentifier") return;
      const tag = node.openingElement.name.name;
      if (tag !== "If" && tag !== "Each" && tag !== "List") return;
      const callbacks: FnNode[] = [];
      for (const child of node.children) {
        if (child.type === "JSXExpressionContainer" && isFunctionNode(child.expression)) {
          callbacks.push(child.expression);
        }
      }
      if (tag === "List") {
        for (const attr of node.openingElement.attributes) {
          if (
            attr.type === "JSXAttribute" &&
            attr.name.type === "JSXIdentifier" &&
            attr.name.name === "renderItem" &&
            attr.value?.type === "JSXExpressionContainer" &&
            isFunctionNode(attr.value.expression)
          ) {
            callbacks.push(attr.value.expression);
          }
        }
      }
      for (const expr of callbacks) {
        if (!expr.body) continue;
        const paramNames = new Set<string>();
        for (const p of expr.params) {
          if (p.type === "Identifier") paramNames.add(p.name);
        }
        if (paramNames.size === 0) continue;
        visitSameFunction(expr.body, (inner) => {
          if (isUntrackedCall(inner) || inner.type === "JSXElement" || inner.type === "JSXFragment") return false;
          if (inner.type === "CallExpression" && inner.callee.type === "Identifier" && paramNames.has(inner.callee.name) && inner.arguments.length === 0) {
            context.report({ node: inner, messageId: "callbackAccessor", data: { name: inner.callee.name } });
            return false;
          }
          return true;
        });
      }
    };

    return {
      FunctionDeclaration: checkComponent,
      FunctionExpression: checkComponent,
      ArrowFunctionExpression: checkComponent,
      JSXElement: checkControlFlowChild,
    };
  },
});

const highFreqEventProps = new Set(["onChange", "onInput", "onSelectionChange", "onPanResponderMove", "onScroll", "onScrollBeginDrag"]);

function memberPropertyName(node: ESTree.MemberExpression): string | undefined {
  if (!node.computed && node.property.type === "Identifier") return node.property.name;
  if (node.computed && node.property.type === "Literal" && typeof node.property.value === "string") return node.property.value;
  return undefined;
}

function storageWriteTarget(calleeNode: AstNode): "localStorage" | "Storage" | undefined {
  const cur = unwrapTypeExpr(calleeNode);
  const callee = cur?.type === "ChainExpression" ? unwrapTypeExpr(cur.expression) : cur;
  if (!callee || callee.type !== "MemberExpression") return undefined;
  if (memberPropertyName(callee) !== "setItem") return undefined;
  const obj = unwrapTypeExpr(callee.object);
  if (!obj) return undefined;
  if (obj.type === "Identifier") {
    if (obj.name === "localStorage" || obj.name === "Storage") return obj.name;
    return undefined;
  }
  if (obj.type === "MemberExpression" && memberPropertyName(obj) === "localStorage" && obj.object.type === "Identifier" && globals.has(obj.object.name)) {
    return "localStorage";
  }
  return undefined;
}

function collectHandlerFns(expr: AstNode | null | undefined, out: FnNode[]): void {
  const cur = unwrapTypeExpr(expr);
  if (!cur) return;
  if (isFunctionNode(cur)) {
    out.push(cur);
    return;
  }
  if (cur.type === "ConditionalExpression") {
    collectHandlerFns(cur.consequent, out);
    collectHandlerFns(cur.alternate, out);
  } else if (cur.type === "LogicalExpression") {
    collectHandlerFns(cur.left, out);
    collectHandlerFns(cur.right, out);
  }
}

const nshNoDirectStorageInEvent = defineRule({
  meta: {
    messages: {
      directWrite: says(
        "calling `{{target}}.setItem()` directly inside high-frequency `{{event}}` handlers causes per-frame JSON serialization and synchronous storage I/O jank",
        "route writes through a debounced buffer or `defineStored` with an equality guard",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      JSXAttribute(node) {
        if (node.name.type !== "JSXIdentifier") return;
        const event = node.name.name;
        if (!highFreqEventProps.has(event) || node.value?.type !== "JSXExpressionContainer") return;
        const handlers: FnNode[] = [];
        collectHandlerFns(node.value.expression, handlers);
        for (const fn of handlers) {
          visitSameFunction(fn.body, (inner) => {
            if (inner.type === "CallExpression") {
              const target = storageWriteTarget(inner.callee);
              if (target !== undefined) context.report({ node: inner, messageId: "directWrite", data: { target, event } });
            }
            return true;
          });
        }
      },
    };
  },
});

function isKeymapBindCall(node: AstNode): boolean {
  if (node.type !== "CallExpression") return false;
  const callee = unwrapTypeExpr(node.callee);
  if (!callee || callee.type !== "MemberExpression") return false;
  const obj = unwrapTypeExpr(callee.object);
  return obj?.type === "Identifier" && obj.name === "keymap" && memberPropertyName(callee) === "bind";
}

function isStringLiteralNode(node: AstNode | null | undefined): boolean {
  const cur = unwrapTypeExpr(node);
  if (!cur) return false;
  if (cur.type === "Literal") return typeof cur.value === "string";
  return cur.type === "TemplateLiteral" && cur.expressions.length === 0;
}

function isZeroArgCall(node: AstNode | null | undefined): boolean {
  const cur = unwrapTypeExpr(node);
  if (!cur) return false;
  if (cur.type === "ChainExpression") return isZeroArgCall(cur.expression);
  return cur.type === "CallExpression" && cur.arguments.length === 0;
}

const nshKeymapNoTextSignal = defineRule({
  meta: {
    messages: {
      textSignal: says(
        "reading a live text signal directly inside a keymap `effect` tears down and re-registers native GPUI keymaps on every keystroke",
        "lift the predicate into `const isEmpty = computed(() => ...)` outside `effect()`",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        if (node.callee.type !== "Identifier" || node.callee.name !== "effect") return;
        const cb = node.arguments[0];
        if (!cb || !isFunctionNode(cb) || !cb.body) return;
        let hasKeymapBind = false;
        const comparisons: ESTree.BinaryExpression[] = [];
        visitSameFunction(cb.body, (inner) => {
          if (isKeymapBindCall(inner)) hasKeymapBind = true;
          if (
            inner.type === "BinaryExpression" &&
            (inner.operator === "===" || inner.operator === "!==") &&
            ((isZeroArgCall(inner.left) && isStringLiteralNode(inner.right)) || (isStringLiteralNode(inner.left) && isZeroArgCall(inner.right)))
          ) {
            comparisons.push(inner);
          }
          return true;
        });
        if (!hasKeymapBind) return;
        for (const cmp of comparisons) {
          context.report({ node: cmp, messageId: "textSignal" });
        }
      },
    };
  },
});

const jsxAttrNameOf = (attr: ESTree.JSXAttribute): string | undefined => (attr.name.type === "JSXIdentifier" ? attr.name.name : undefined);

const jsxOpeningTagName = (el: ESTree.JSXOpeningElement): string | undefined => (el.name.type === "JSXIdentifier" ? el.name.name : undefined);

function collectStringPartsFromExpr(node: AstNode | null | undefined, out: string[]): boolean {
  const cur = unwrapTypeExpr(node);
  if (!cur) return false;
  if (cur.type === "Literal" && typeof cur.value === "string") {
    out.push(cur.value);
    return true;
  }
  if (cur.type === "TemplateLiteral") {
    for (const q of cur.quasis) out.push(q.value.raw);
    for (const expr of cur.expressions) collectStringPartsFromExpr(expr, out);
    return true;
  }
  if (cur.type === "ConditionalExpression") {
    const a = collectStringPartsFromExpr(cur.consequent, out);
    const b = collectStringPartsFromExpr(cur.alternate, out);
    return a || b;
  }
  if (cur.type === "LogicalExpression") {
    const a = collectStringPartsFromExpr(cur.left, out);
    const b = collectStringPartsFromExpr(cur.right, out);
    return a || b;
  }
  if (cur.type === "JSXExpressionContainer") return collectStringPartsFromExpr(cur.expression, out);
  return false;
}

const nshNoPropsSpread = defineRule({
  meta: {
    messages: {
      spread: says(
        "spreading `props` (`{ ...props }` or `Object.assign(..., props)`) reads every reactive getter eagerly and freezes downstream updates",
        "split owned keys with `split(props, [...])` or read `props.x` inside JSX, `computed()`, or closures",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    const checkFn = (fn: FnNode) => {
      if (!isJsxComponentFn(fn) || fn.body?.type !== "BlockStatement") return;
      const first = fn.params[0];
      if (first?.type !== "Identifier") return;
      const propsName = first.name;
      visitSameFunction(fn.body, (node) => {
        if (isUntrackedCall(node)) return false;
        if (node.type === "SpreadElement" && node.parent.type === "ObjectExpression") {
          const arg = unwrapTypeExpr(node.argument);
          if (arg?.type === "Identifier" && arg.name === propsName) {
            context.report({ node, messageId: "spread" });
          }
        } else if (
          node.type === "CallExpression" &&
          node.callee.type === "MemberExpression" &&
          node.callee.object.type === "Identifier" &&
          node.callee.object.name === "Object" &&
          memberPropertyName(node.callee) === "assign" &&
          node.arguments.slice(1).some((a) => {
            const arg = unwrapTypeExpr(a);
            return arg?.type === "Identifier" && arg.name === propsName;
          })
        ) {
          context.report({ node, messageId: "spread" });
        }
        return true;
      });
    };
    return {
      FunctionDeclaration: checkFn,
      FunctionExpression: checkFn,
      ArrowFunctionExpression: checkFn,
    };
  },
});

const reactiveEffectOrMemoNames = new Set(["effect", "computed", "createEffect", "createMemo"]);

const nshNoAsyncReactive = defineRule({
  meta: {
    messages: {
      asyncComponent: says(
        "`async` component functions run once and break fine-grained JSX owner mounting in nsh",
        "keep the component synchronous and load async data via signals, `effect`, or an action helper",
        "docs/style/nsh-tsx.md",
      ),
      asyncReactive: says(
        "`async` callbacks inside `effect` / `computed` stop tracking signals after the first `await` and swallow cleanup functions in a Promise",
        "kick off an async helper from a synchronous `effect` / `onCleanup` wrapper without returning a Promise to the reactive owner",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    const checkFn = (fn: FnNode) => {
      if (fn.async && isJsxComponentFn(fn)) context.report({ node: fn, messageId: "asyncComponent" });
    };
    return {
      FunctionDeclaration: checkFn,
      FunctionExpression: checkFn,
      ArrowFunctionExpression: checkFn,
      CallExpression(node) {
        if (node.callee.type !== "Identifier" || !reactiveEffectOrMemoNames.has(node.callee.name)) return;
        const cb = node.arguments[0];
        if (cb && isFunctionNode(cb) && cb.async) context.report({ node: cb, messageId: "asyncReactive" });
      },
    };
  },
});

const inlineReactiveFns = new Set(["signal", "computed", "effect", "createSignal", "createMemo", "createEffect"]);

function isControlFlowRenderFn(fn: FnNode): boolean {
  const parent = fn.parent;
  if (parent.type !== "JSXExpressionContainer") return false;
  if (parent.parent.type === "JSXElement") {
    const tag = jsxOpeningTagName(parent.parent.openingElement);
    return tag === "If" || tag === "Each" || tag === "List";
  }
  if (parent.parent.type === "JSXAttribute" && jsxAttrNameOf(parent.parent) === "renderItem" && parent.parent.parent.type === "JSXOpeningElement") {
    return jsxOpeningTagName(parent.parent.parent) === "List";
  }
  return false;
}

const nshNoJsxInlineReactive = defineRule({
  meta: {
    messages: {
      inline: says(
        "creating `{{name}}()` inline inside a JSX slot or non-component callback leaks reactive owners or recreates state on every render tick",
        "hoist `{{name}}()` to component setup, `<If>`/`<Each>` render callback top level, or module/hook scope",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        if (node.callee.type !== "Identifier" || !inlineReactiveFns.has(node.callee.name)) return;
        const name = node.callee.name;
        let sawJsxBetween = false;
        let nearestFn: FnNode | undefined;
        let cur: AstNode | null | undefined = node.parent;
        while (cur) {
          if (isFunctionNode(cur)) {
            nearestFn = cur;
            break;
          }
          if (cur.type === "JSXExpressionContainer" || cur.type === "JSXAttribute" || cur.type === "JSXElement" || cur.type === "JSXFragment") {
            sawJsxBetween = true;
          }
          cur = cur.parent;
        }
        if (sawJsxBetween) {
          context.report({ node, messageId: "inline", data: { name } });
          return;
        }
        if (!nearestFn) return;
        if (isJsxComponentFn(nearestFn) || isControlFlowRenderFn(nearestFn) || (functionReturnsJsx(nearestFn) && nearestFn.parent.type !== "JSXAttribute")) {
          return;
        }
        let outer: AstNode | null | undefined = nearestFn.parent;
        while (outer) {
          if (
            outer.type === "JSXAttribute" ||
            outer.type === "JSXExpressionContainer" ||
            outer.type === "JSXElement" ||
            outer.type === "JSXFragment" ||
            (isFunctionNode(outer) && (isJsxComponentFn(outer) || isControlFlowRenderFn(outer)))
          ) {
            context.report({ node, messageId: "inline", data: { name } });
            return;
          }
          outer = outer.parent;
        }
      },
    };
  },
});

const nshHostElements = new Set([
  "View",
  "Text",
  "Button",
  "Link",
  "A",
  "Input",
  "Textarea",
  "Scroll",
  "ScrollView",
  "Image",
  "Press",
  "Canvas",
  "Switch",
  "Toggle",
]);
const reactOnlyHostAttrs = new Set(["onClick", "onChangeText", "htmlFor"]);

const nshNoReactIsms = defineRule({
  meta: {
    messages: {
      reactImport: says(
        "this file runs on `nsh` fine-grained signals and JSX, not React",
        "import reactive primitives (`signal`, `computed`, `effect`) and JSX helpers (`<If>`, `<Each>`) from `nsh`",
        "docs/style/nsh-tsx.md",
      ),
      depArray: says(
        "`effect` and `computed` track signal reads automatically and do not accept React dependency arrays",
        "remove the second array argument and read signals directly inside the callback",
        "docs/style/nsh-tsx.md",
      ),
      reactAttr: says(
        "`{{attr}}` on `<{{tag}}>` is a React/DOM prop name ignored by `nsh`",
        "use `onPress` (for press handlers), `onChange` (for inputs), or explicit layout grouping in `nsh`",
        "docs/style/nsh-tsx.md",
      ),
      reactKey: says(
        "React's `key` reconciliation prop on `<{{tag}}>` is not used by `nsh`",
        "move keying onto `<Each of={...} key={(item) => item.id}>` or `<List keyExtractor={...}>`",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      ImportDeclaration(node) {
        if (node.source.value === "react" || node.source.value === "react-dom") {
          context.report({ node, messageId: "reactImport" });
        }
      },
      CallExpression(node) {
        if (node.callee.type === "Identifier" && reactiveEffectOrMemoNames.has(node.callee.name) && node.arguments[1]?.type === "ArrayExpression") {
          context.report({ node: node.arguments[1], messageId: "depArray" });
        }
      },
      JSXAttribute(node) {
        const attr = jsxAttrNameOf(node);
        if (attr === undefined || node.parent.type !== "JSXOpeningElement") return;
        const tag = jsxOpeningTagName(node.parent);
        if (tag === undefined) return;
        if (reactOnlyHostAttrs.has(attr) && nshHostElements.has(tag)) {
          context.report({ node, messageId: "reactAttr", data: { attr, tag } });
        } else if (attr === "key" && tag !== "Each" && tag !== "Keyed") {
          context.report({ node, messageId: "reactKey", data: { tag } });
        }
      },
    };
  },
});

const selectionElements = new Set(["Input", "RichInlineField"]);

function hasSelectionStartEndCheck(root: AstNode): boolean {
  let found = false;
  visitSameFunction(root, (inner) => {
    if (found) return false;
    if (inner.type !== "BinaryExpression" || (inner.operator !== "===" && inner.operator !== "!==")) return true;
    const isStartEnd = (side: AstNode) => {
      const s = unwrapTypeExpr(side);
      const unwrapped = s?.type === "ChainExpression" ? unwrapTypeExpr(s.expression) : s;
      if (unwrapped?.type !== "MemberExpression") return false;
      const name = memberPropertyName(unwrapped);
      return name === "start" || name === "end";
    };
    if (isStartEnd(inner.left) || isStartEnd(inner.right)) {
      found = true;
      return false;
    }
    return true;
  });
  return found;
}

const nshSelectionChangeGuard = defineRule({
  meta: {
    messages: {
      unguarded: says(
        "calling `.set()` directly inside `onSelectionChange` without comparing `untracked(selection)` (`.start`/`.end`) creates feedback selection loops on every cursor move",
        "read `const prev = untracked(selection)` and return early when `prev.start === next.start && prev.end === next.end` before calling `.set(...)`",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      JSXAttribute(node) {
        if (jsxAttrNameOf(node) !== "onSelectionChange" || node.parent.type !== "JSXOpeningElement") return;
        const tag = jsxOpeningTagName(node.parent);
        if (tag === undefined || !selectionElements.has(tag) || node.value?.type !== "JSXExpressionContainer") return;
        const handlers: FnNode[] = [];
        collectHandlerFns(node.value.expression, handlers);
        for (const fn of handlers) {
          if (!fn.body) continue;
          let hasUntracked = false;
          const setCalls: ESTree.CallExpression[] = [];
          visitSameFunction(fn.body, (inner) => {
            if (isUntrackedCall(inner) || (inner.type === "CallExpression" && inner.callee.type === "Identifier" && inner.callee.name === "untrack")) {
              hasUntracked = true;
            }
            if (inner.type === "CallExpression" && inner.callee.type === "MemberExpression" && memberPropertyName(inner.callee) === "set") {
              setCalls.push(inner);
            }
            return true;
          });
          if (setCalls.length === 0) continue;
          if (!hasUntracked && !hasSelectionStartEndCheck(fn.body)) {
            for (const call of setCalls) {
              context.report({ node: call, messageId: "unguarded" });
            }
          }
        }
      },
    };
  },
});

function staticRefKey(node: AstNode | null | undefined): string | undefined {
  const cur = unwrapTypeExpr(node);
  if (!cur) return undefined;
  if (cur.type === "ChainExpression") return staticRefKey(cur.expression);
  if (cur.type === "Identifier") return cur.name;
  if (cur.type === "MemberExpression") {
    const obj = staticRefKey(cur.object);
    const prop = memberPropertyName(cur);
    return obj !== undefined && prop !== undefined ? `${obj}.${prop}` : undefined;
  }
  return undefined;
}

const nshNoSelfCancelingEffect = defineRule({
  meta: {
    messages: {
      selfCancel: says(
        "reading `{{name}}()` and synchronously calling `{{name}}.set(...)` in an `effect` that returns a `clearTimeout` cleanup re-triggers the effect immediately and cancels its own timer",
        "write `{{name}}.set(...)` inside the event or timer callback instead, or move cleanup ownership outside the tracked state cycle",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        if (node.callee.type !== "Identifier" || (node.callee.name !== "effect" && node.callee.name !== "createEffect")) return;
        const cb = node.arguments[0];
        if (!cb || !isFunctionNode(cb) || !cb.body) return;
        const readSignals = new Set<string>();
        const writeCalls: Array<{ name: string; node: ESTree.CallExpression }> = [];
        let hasClearTimeoutCleanup = false;
        visitSameFunction(cb.body, (inner) => {
          if (isUntrackedCall(inner)) return false;
          if (inner.type === "CallExpression") {
            if (inner.arguments.length === 0) {
              const key = staticRefKey(inner.callee);
              if (key !== undefined) readSignals.add(key);
            }
            if (inner.callee.type === "MemberExpression" && memberPropertyName(inner.callee) === "set") {
              const target = staticRefKey(inner.callee.object);
              if (target !== undefined) writeCalls.push({ name: target, node: inner });
            }
          } else if (inner.type === "ReturnStatement" && inner.argument && isFunctionNode(inner.argument) && inner.argument.body) {
            visitSameFunction(inner.argument.body, (cleanupInner) => {
              if (cleanupInner.type === "CallExpression" && staticRefKey(cleanupInner.callee)?.endsWith("clearTimeout") === true) {
                hasClearTimeoutCleanup = true;
              }
              return true;
            });
          }
          return true;
        });
        if (!hasClearTimeoutCleanup || readSignals.size === 0) return;
        for (const { name, node: writeNode } of writeCalls) {
          if (readSignals.has(name)) {
            context.report({ node: writeNode, messageId: "selfCancel", data: { name } });
          }
        }
      },
    };
  },
});

const viewDisallowedTextClassRe =
  /^(?:text-(?:2xs|xs|sm|base|lg|xl|2xl|3xl|ink|muted|faint|accent|berry|leaf|wheat|water|warn-ink|ok-ink)|font-(?:normal|medium|semibold|bold|mono)|truncate|line-through|italic|underline|tabular-nums|leading-.+)$/u;

const nshNoViewTextClass = defineRule({
  meta: {
    messages: {
      viewTextClass: says(
        "`<View>` ignores non-inherited typography/text color class `{{cls}}` in nsh GPUI containers",
        "move `{{cls}}` onto the inner `<Text>` element where GPUI renders typography",
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        if (jsxOpeningTagName(node) !== "View") return;
        for (const attr of node.attributes) {
          if (attr.type !== "JSXAttribute" || jsxAttrNameOf(attr) !== "class" || !attr.value) continue;
          const parts: string[] = [];
          if (attr.value.type === "Literal" && typeof attr.value.value === "string") {
            parts.push(attr.value.value);
          } else {
            collectStringPartsFromExpr(attr.value, parts);
          }
          for (const part of parts) {
            for (const rawToken of part.trim().split(/\s+/u)) {
              if (!rawToken) continue;
              const bare = rawToken.split(":").pop() ?? "";
              if (viewDisallowedTextClassRe.test(bare)) {
                context.report({ node: attr, messageId: "viewTextClass", data: { cls: rawToken } });
                return;
              }
            }
          }
        }
      },
    };
  },
});

/** The `t("…")` key a `<Bubble text={t("…")} />` tooltip shows, if that is all it shows. */
function bubbleKeyOf(attr: ESTree.JSXAttribute): string | undefined {
  const v = attr.value;
  if (v?.type !== "JSXExpressionContainer" || v.expression.type !== "JSXElement") return undefined;
  const bubble = v.expression.openingElement;
  if (jsxOpeningTagName(bubble) !== "Bubble") return undefined;
  for (const a of bubble.attributes) {
    if (a.type !== "JSXAttribute" || jsxAttrNameOf(a) !== "text" || a.value?.type !== "JSXExpressionContainer") continue;
    const e = a.value.expression;
    if (e.type === "CallExpression" && e.callee.type === "Identifier" && e.callee.name === "t" && e.arguments[0]?.type === "Literal") {
      const key = e.arguments[0].value;
      return typeof key === "string" ? key : undefined;
    }
  }
  return undefined;
}

/** True when the element's own children print `{t(key)}` (through nested elements, not into other attributes). */
function childrenPrintKey(children: readonly ESTree.JSXElement["children"][number][], key: string): boolean {
  for (const c of children) {
    if (c.type === "JSXExpressionContainer") {
      const e = c.expression;
      if (
        e.type === "CallExpression" &&
        e.callee.type === "Identifier" &&
        e.callee.name === "t" &&
        e.arguments[0]?.type === "Literal" &&
        e.arguments[0].value === key
      ) {
        return true;
      }
    } else if (c.type === "JSXElement" && childrenPrintKey(c.children, key)) {
      return true;
    }
  }
  return false;
}

const tooltipRepeatsLabel = defineRule({
  meta: {
    messages: {
      repeats: says(
        "the tooltip repeats `{{key}}`, which the control already shows as its label",
        "drop the tooltip; keep tooltips for icon-only controls or for information the label lacks (a shortcut, a full value)",
        "docs/design/08-agent-ui-guide.md",
      ),
    },
  },
  create(context) {
    return {
      JSXElement(node) {
        for (const attr of node.openingElement.attributes) {
          if (attr.type !== "JSXAttribute" || jsxAttrNameOf(attr) !== "tooltip") continue;
          const key = bubbleKeyOf(attr);
          if (key !== undefined && childrenPrintKey(node.children, key)) context.report({ node: attr, messageId: "repeats", data: { key } });
        }
      },
    };
  },
});

function onlyIcons(children: readonly ESTree.JSXElement["children"][number][]): boolean {
  let icons = 0;
  for (const c of children) {
    if (c.type === "JSXText" && c.value.trim() === "") continue;
    if (c.type !== "JSXElement" || jsxOpeningTagName(c.openingElement) !== "Icon") return false;
    icons++;
  }
  return icons > 0;
}

const iconButtonNeedsTooltip = defineRule({
  meta: {
    messages: {
      missing: says(
        "a button that is only an icon is missing its `{{attr}}`: the pointer cannot tell what it does and a screen reader says nothing",
        "use `<IconButton icon label>` from design/IconButton (it carries both), or give the View `accessibilityLabel` and `tooltip={<Bubble text=… />}` naming it and its shortcut",
        "docs/design/08-agent-ui-guide.md",
      ),
    },
  },
  create(context) {
    return {
      JSXElement(node) {
        const open = node.openingElement;
        if (jsxOpeningTagName(open) !== "View" || !onlyIcons(node.children)) return;
        const names = new Set<string>();
        for (const attr of open.attributes) {
          if (attr.type !== "JSXAttribute") return;
          const name = jsxAttrNameOf(attr);
          if (name) names.add(name);
        }
        const role = open.attributes.find((a): a is ESTree.JSXAttribute => a.type === "JSXAttribute" && jsxAttrNameOf(a) === "role");
        const isButton = names.has("onPress") || (role?.value?.type === "Literal" && role.value.value === "button");
        if (!isButton) return;
        for (const attr of ["accessibilityLabel", "tooltip"]) if (!names.has(attr)) context.report({ node: open, messageId: "missing", data: { attr } });
      },
    };
  },
});

const nshScrollHorizontalFlexRow = defineRule({
  meta: {
    messages: {
      missingFlexRow: says(
        "`<Scroll horizontal>` defaults its content axis to column unless `flex-row` is present, causing horizontal content to stack or clip vertically",
        'pass `contentClass="flex-row ..."` (or add `flex-row` to `class`/`contentClass`) on `<Scroll horizontal>`',
        "docs/style/nsh-tsx.md",
      ),
    },
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        if (jsxOpeningTagName(node) !== "Scroll") return;
        const horizAttr = node.attributes.find((attr): attr is ESTree.JSXAttribute => attr.type === "JSXAttribute" && jsxAttrNameOf(attr) === "horizontal");
        if (!horizAttr) return;
        if (horizAttr.value?.type === "JSXExpressionContainer" && horizAttr.value.expression.type === "Literal" && horizAttr.value.expression.value === false) {
          return;
        }
        const classStrings: string[] = [];
        let hasDynamicOnlyAttr = false;
        for (const attr of node.attributes) {
          if (attr.type !== "JSXAttribute") continue;
          const attrName = jsxAttrNameOf(attr);
          if (attrName !== "class" && attrName !== "contentClass") continue;
          if (attr.value?.type === "Literal" && typeof attr.value.value === "string") {
            classStrings.push(attr.value.value);
          } else if (attr.value) {
            const parts: string[] = [];
            collectStringPartsFromExpr(attr.value, parts);
            if (parts.length === 0) hasDynamicOnlyAttr = true;
            classStrings.push(...parts);
          }
        }
        if (classStrings.some((s) => /\bflex-row\b/u.test(s))) return;
        if (hasDynamicOnlyAttr) return;
        context.report({ node: horizAttr, messageId: "missingFlexRow" });
      },
    };
  },
});

const unwrapChain = (node: AstNode | null | undefined): AstNode | null | undefined => {
  let cur = unwrapTypeExpr(node);
  while (cur?.type === "ChainExpression") cur = unwrapTypeExpr(cur.expression);
  return cur;
};

const isStringifyCall = (node: AstNode | null | undefined): boolean => {
  const cur = unwrapChain(node);
  if (cur?.type !== "CallExpression") return false;
  const callee = unwrapChain(cur.callee);
  return (
    callee?.type === "MemberExpression" &&
    !callee.computed &&
    callee.object.type === "Identifier" &&
    callee.object.name === "JSON" &&
    callee.property.type === "Identifier" &&
    callee.property.name === "stringify"
  );
};

/** What a `const` name is bound to, when it is bound exactly once; a `let` or a parameter has no one value. */
function constInit(name: string, at: AstNode, context: Context): AstNode | null | undefined {
  for (let scope: Scope | null = context.sourceCode.getScope(at); scope; scope = scope.upper) {
    const variable = scope.set.get(name);
    if (!variable) continue;
    const def = variable.defs[0];
    if (variable.defs.length !== 1 || def?.type !== "Variable") return undefined;
    const { node, parent } = def;
    if (parent?.type !== "VariableDeclaration" || parent.kind !== "const" || node.type !== "VariableDeclarator") return undefined;
    return node.init;
  }
  return undefined;
}

/** `() => JSON.stringify(x)`, or a function whose last statement returns one: the body of a `computed`. */
function returnsStringify(node: AstNode | undefined): boolean {
  const fn = unwrapChain(node);
  if (fn?.type !== "ArrowFunctionExpression" && fn?.type !== "FunctionExpression") return false;
  const body = fn.body;
  if (body?.type !== "BlockStatement") return isStringifyCall(body);
  const last = body.body.at(-1);
  return last?.type === "ReturnStatement" && isStringifyCall(last.argument);
}

/**
 * The value is a JSON string made right here: `JSON.stringify(x)` (through `?:` and `&&`/`||`), or one hop through a
 * `const` bound to one, either directly (`const json = JSON.stringify(x)`) or as a derivation read by calling it
 * (`const json = computed(() => JSON.stringify(x))`, then `json()`).
 */
function stringified(node: AstNode | null | undefined, context: Context, hop = false): boolean {
  const cur = unwrapChain(node);
  if (!cur) return false;
  if (isStringifyCall(cur)) return true;
  if (cur.type === "ConditionalExpression") return stringified(cur.consequent, context, hop) || stringified(cur.alternate, context, hop);
  if (cur.type === "LogicalExpression") return stringified(cur.left, context, hop) || stringified(cur.right, context, hop);
  if (hop) return false;
  if (cur.type === "Identifier") return stringified(constInit(cur.name, cur, context), context, true);
  if (cur.type !== "CallExpression" || cur.arguments.length > 0) return false;
  const callee = unwrapChain(cur.callee);
  if (callee?.type !== "Identifier") return false;
  const init = unwrapChain(constInit(callee.name, callee, context));
  return init?.type === "CallExpression" && returnsStringify(init.arguments[0]);
}

const bridgeGetter = /^(?:coreBridge|richNative|get\w*CoreBridge)$/u;

/** `coreBridge()`, `richNative()`, `getXCoreBridge()`, `host.rich()`, or a `const` holding what it returned. */
function isBridgeHandle(node: AstNode | null | undefined, context: Context, hop = false): boolean {
  const cur = unwrapChain(node);
  if (cur?.type === "CallExpression") {
    const callee = unwrapChain(cur.callee);
    if (callee?.type === "Identifier" && bridgeGetter.test(callee.name)) return true;
    if (callee?.type === "MemberExpression" && !callee.computed && callee.property.type === "Identifier" && callee.property.name === "rich") return true;
    return false;
  }
  return !hop && cur?.type === "Identifier" && isBridgeHandle(constInit(cur.name, cur, context), context, true);
}

/** `const fn = richNative()?.translate` (or `coreBridge()?.foo`): a `const` bound to a method on a bridge handle. */
function isBridgeMethodHandle(node: AstNode, context: Context): boolean {
  if (node.type !== "Identifier") return false;
  const init = unwrapChain(constInit(node.name, node, context));
  return init?.type === "MemberExpression" && isBridgeHandle(init.object, context);
}

// ratchet: permanently emptied in Issue #253; never add entries back (verified empty in oxlint-plugin.test.ts).
export const stringifyBoomerangAllowed = new Set<string>();

const noBridgeStringifyBoomerang = defineRule({
  meta: {
    messages: {
      bridge: says(
        "a `JSON.stringify` handed to the native core/rich bridge is a boomerang: the page serializes what Rust already had, only for Rust to parse it straight back, on the UI thread on every call",
        "read the field already projected onto the slice (crates/core/src/projection.rs) or pass structured props / Wire<T> / JsonObject; a derivation over whole lists belongs in the Rust projection, not in a per-render bridge call",
        "docs/architecture.md",
      ),
      attr: says(
        "a `JSON.stringify` handed to a native `<{{tag}}>` is a boomerang: the page serializes the value, the native view parses it straight back, on every change",
        "give the native view the typed slice field, structured JsObject/JsonObject prop, or the few values it draws, or let Rust project the payload once; never rebuild a JSON string per render",
        "docs/architecture.md",
      ),
      jsonAttr: says(
        "a `JSON.stringify` handed to `<{{tag}} {{attr}}={...}>` is a boomerang: rebuilding a `*Json` prop string per render serializes structured data only to re-parse it downstream",
        "pass the typed object or slice field directly (for example `state={...}` or `presences={...}`) instead of a stringified `*Json` prop",
        "docs/architecture.md",
      ),
    },
  },
  create(context) {
    if (stringifyBoomerangAllowed.has(relative(repo, context.filename).replaceAll("\\", "/"))) return {};
    return {
      CallExpression(node) {
        const callee = unwrapChain(node.callee);
        const isBridgeCall =
          (callee?.type === "MemberExpression" && isBridgeHandle(callee.object, context)) ||
          (callee?.type === "Identifier" && isBridgeMethodHandle(callee, context));
        if (!isBridgeCall) return;
        for (const arg of node.arguments) if (stringified(arg, context)) context.report({ node: arg, messageId: "bridge" });
      },
      JSXAttribute(node) {
        if (node.parent.type !== "JSXOpeningElement" || node.value?.type !== "JSXExpressionContainer") return;
        const tag = jsxOpeningTagName(node.parent);
        if (tag === undefined) return;
        const attr = node.name.type === "JSXIdentifier" ? node.name.name : undefined;
        const isNativeVv = /^Vv[A-Z]/u.test(tag);
        const isJsonProp = attr !== undefined && /^[a-z]\w*Json$/u.test(attr);
        if (!isNativeVv && !isJsonProp) return;
        if (stringified(node.value.expression, context)) {
          context.report({ node, messageId: isNativeVv ? "attr" : "jsonAttr", data: { tag, attr: attr ?? "" } });
        }
      },
    };
  },
});

const canceledWords = ["canceled", "cancelled"];

const noHardcodedClosedStatuses = defineRule({
  meta: {
    messages: {
      closed: says(
        'naming both "done" and "canceled" (in a list or a chain of comparisons) restates which issue statuses are closed, a rule Rust owns, and drifts the day a status is added',
        "call isClosedIssueStatus, or use ISSUE_STATUS_ORDER / ISSUE_STATUS_SPECS, from @vibevalley/protocol (generated from the Rust contract) instead of writing the statuses out",
        "packages/protocol/src/issue/status.test.ts",
      ),
    },
  },
  create(context) {
    return {
      ArrayExpression(node) {
        const words = new Set<string>();
        for (const element of node.elements) {
          const value = unwrapTypeExpr(element);
          if (value?.type === "Literal" && typeof value.value === "string") words.add(value.value);
        }
        if (words.has("done") && canceledWords.some((w) => words.has(w))) context.report({ node, messageId: "closed" });
      },
      LogicalExpression(node) {
        // `s === "done" || s === "canceled"` and `s !== "done" && s !== "canceled"` restate the same set, anywhere in a chain.
        const op = node.operator === "||" ? "===" : node.operator === "&&" ? "!==" : undefined;
        if (op === undefined || (node.parent.type === "LogicalExpression" && node.parent.operator === node.operator)) return;
        const wordsBySubject = new Map<string, Set<string>>();
        for (const operand of logicalChain(node, node.operator)) {
          const cmp = statusComparison(operand, op, context);
          if (cmp === undefined) continue;
          const words = wordsBySubject.get(cmp.subject) ?? new Set<string>();
          words.add(cmp.word);
          wordsBySubject.set(cmp.subject, words);
        }
        for (const words of wordsBySubject.values()) {
          if (words.has("done") && canceledWords.some((w) => words.has(w))) {
            context.report({ node, messageId: "closed" });
            return;
          }
        }
      },
    };
  },
});

function logicalChain(node: AstNode, operator: string): AstNode[] {
  if (node.type !== "LogicalExpression" || node.operator !== operator) return [node];
  return [...logicalChain(node.left, operator), ...logicalChain(node.right, operator)];
}

/** `subject op "word"` (either side), as source text; `*.state` is the stage kind, a different enum from the issue status. */
function statusComparison(node: AstNode, op: string, context: Context): { subject: string; word: string } | undefined {
  if (node.type !== "BinaryExpression" || node.operator !== op) return undefined;
  const [lit, other] = node.right.type === "Literal" ? [node.right, node.left] : [node.left, node.right];
  if (lit.type !== "Literal" || typeof lit.value !== "string") return undefined;
  if (other.type === "MemberExpression" && other.property.type === "Identifier" && other.property.name === "state") return undefined;
  return { subject: context.sourceCode.getText(other), word: lit.value };
}

function jsxAttrValueKey(attr: ESTree.JSXAttribute, context: Context): string | undefined {
  if (!attr.value) return undefined;
  if (attr.value.type === "Literal" && typeof attr.value.value === "string") return JSON.stringify(attr.value.value);
  if (attr.value.type === "JSXExpressionContainer") {
    const expr = attr.value.expression;
    if (expr.type === "Literal" && typeof expr.value === "string") return JSON.stringify(expr.value);
    return context.sourceCode.getText(expr).replaceAll(/\s+/gu, " ").trim();
  }
  return undefined;
}

function findJsxAttr(el: ESTree.JSXOpeningElement, names: readonly string[]): ESTree.JSXAttribute | undefined {
  for (const attr of el.attributes) {
    if (attr.type === "JSXAttribute" && attr.name.type === "JSXIdentifier" && names.includes(attr.name.name)) return attr;
  }
  return undefined;
}

const vdpAnchorNoOnPress = defineRule({
  meta: {
    messages: {
      noOnPress: says(
        "`<VdpAnchor>` must not carry its own `onPress` handler (it duplicates and can drift from the real control's `onPress`)",
        "use an interactive design primitive (`<Button>`, `<Pressable>`, `<IconButton>`, etc.) with `testID` so VDP invokes the component's own `onPress`",
        "apps/mac/ui/design/layout.tsx",
      ),
    },
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        if (jsxOpeningTagName(node) !== "VdpAnchor") return;
        const onPressAttr = findJsxAttr(node, ["onPress"]);
        if (onPressAttr) context.report({ node: onPressAttr, messageId: "noOnPress" });
      },
    };
  },
});

const vdpAnchorNoDuplicateTestId = defineRule({
  meta: {
    messages: {
      duplicate: says(
        "`<VdpAnchor testId={{id}}>` duplicates a parent or sibling element's `testID`",
        "remove the redundant `<VdpAnchor>` and rely on the interactive/region primitive (`<Button>`, `<Pressable>`, `<Scroll>`, `<Slider>`, etc.) to register its `testID`",
        "apps/mac/ui/design/layout.tsx",
      ),
    },
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        if (jsxOpeningTagName(node) !== "VdpAnchor") return;
        const anchorAttr = findJsxAttr(node, ["testId", "testID"]);
        const anchorKey = anchorAttr ? jsxAttrValueKey(anchorAttr, context) : undefined;
        if (!anchorAttr || !anchorKey) return;

        const jsxEl = node.parent;
        const container = jsxEl.type === "JSXElement" ? jsxEl.parent : undefined;
        if (container?.type === "JSXElement") {
          const parentAttr = findJsxAttr(container.openingElement, ["testID", "testid", "triggerTestId", "toggleTestID"]);
          if (parentAttr && jsxAttrValueKey(parentAttr, context) === anchorKey) {
            context.report({ node: anchorAttr, messageId: "duplicate", data: { id: anchorKey } });
            return;
          }
        }
        const siblings = container?.type === "JSXElement" || container?.type === "JSXFragment" ? container.children : [];
        for (const child of siblings) {
          if (child === jsxEl || child.type !== "JSXElement") continue;
          const sibAttr = findJsxAttr(child.openingElement, ["testID", "testid", "triggerTestId", "toggleTestID"]);
          if (sibAttr && jsxAttrValueKey(sibAttr, context) === anchorKey) {
            context.report({ node: anchorAttr, messageId: "duplicate", data: { id: anchorKey } });
            return;
          }
        }
      },
    };
  },
});

/** The popups whose dismissal the workbench's layer stack owns (apps/mac/ui/design/Layer.tsx). */
const layeredPopups = new Set(["Popover", "Menu", "ContextMenu", "Select", "Combobox", "DatePicker"]);

const noBasePopup = defineRule({
  meta: {
    messages: {
      basePopup: says(
        "`{{name}}` from nsh/base closes on a press outside and also presses what is under the pointer, and it is not on the layer stack",
        "import the design wrapper (design/Popover.tsx; design/Menu.tsx for Menu and ContextMenu; design/Field.tsx Select, design/Combobox.tsx, design/DatePicker.tsx), which registers it as a layer that swallows the dismissing press",
        "apps/mac/ui/design/Layer.tsx",
      ),
    },
  },
  create(context) {
    return {
      ImportDeclaration(node) {
        if (node.source.value !== "nsh/base") return;
        for (const spec of node.specifiers) {
          if (spec.type !== "ImportSpecifier") continue;
          const name = spec.imported.type === "Identifier" ? spec.imported.name : spec.imported.value;
          if (layeredPopups.has(name)) context.report({ node: spec, messageId: "basePopup", data: { name } });
        }
      },
    };
  },
});

/** Names that say a handler ends an edit or closes something: an `onBlur` calling one commits or closes on blur. */
const dismissWords = /^(?:on)?(?:commit|save|finish|submit|close|dismiss|done|cancel|apply|rename)|^(?:set)?editing$/iu;

/** The first name under `node` that says it ends an edit; a name about the focus (`onCommitFocusChange`) follows it instead. */
const blurDismissName = (node: unknown): string | undefined => {
  if (node === null || typeof node !== "object") return undefined;
  if (Array.isArray(node)) {
    for (const item of node) {
      const found = blurDismissName(item);
      if (found !== undefined) return found;
    }
    return undefined;
  }
  if ("type" in node && node.type === "Identifier" && "name" in node && typeof node.name === "string") {
    return dismissWords.test(node.name) && !/focus/iu.test(node.name) ? node.name : undefined;
  }
  for (const [key, child] of Object.entries(node)) {
    if (key === "parent") continue;
    const found = blurDismissName(child);
    if (found !== undefined) return found;
  }
  return undefined;
};

const noBlurDismiss = defineRule({
  meta: {
    messages: {
      blur: says(
        "`onBlur` calls `{{name}}`: an input keeps the focus when a press lands on a view that takes none, so the edit stays open, and several can be open at once",
        "end the edit with `<EditSession>` (a press outside commits, Escape cancels), or a design `TextInput` with `onCommit`; keep `onBlur` for following the focus",
        "apps/mac/ui/design/Layer.tsx",
      ),
    },
  },
  create(context) {
    return {
      JSXAttribute(node) {
        if (node.name.type !== "JSXIdentifier" || node.name.name !== "onBlur") return;
        if (node.value?.type !== "JSXExpressionContainer") return;
        const name = blurDismissName(node.value.expression);
        if (name !== undefined) context.report({ node, messageId: "blur", data: { name } });
      },
    };
  },
});

const noEmptyCatchCallback = defineRule({
  meta: {
    type: "problem",
    docs: {
      description: "Forbid silent `.catch(() => {})` / `.catch(() => undefined)` / `.catch(() => null)` callbacks; log via `reportIgnored(reason, err)`.",
    },
    messages: {
      emptyCatch: says(
        "silent `.catch(...)` swallows errors without logging",
        "log via `.catch((err) => reportIgnored(reason, err))`",
        "apps/mac/ui/infra/uiLogger.ts",
      ),
    },
  },
  create(context) {
    return {
      CallExpression(node: ESTree.CallExpression) {
        const callee = node.callee;
        if (callee.type !== "MemberExpression" || callee.computed || callee.property.type !== "Identifier" || callee.property.name !== "catch") {
          return;
        }
        const arg = node.arguments[0];
        if (!arg || arg.type !== "ArrowFunctionExpression" || arg.params.length > 0) {
          return;
        }
        const body = arg.body;
        const isSilent =
          (body.type === "BlockStatement" && body.body.length === 0) ||
          (body.type === "Identifier" && body.name === "undefined") ||
          (body.type === "Literal" && body.value === null);
        if (isSilent) {
          context.report({ node: arg, messageId: "emptyCatch" });
        }
      },
    };
  },
});

const TONE_LITERALS = new Set(["water", "wheat", "leaf", "berry", "muted", "faint", "ok", "bad", "wait", "info", "neutral"]);

const noEnumToneSwitch = defineRule({
  meta: {
    messages: {
      toneSwitch: says(
        "switching on a wire status or phase tag outside design/ to return tone literals duplicates ISSUE_STATUS_TONES / PHASE_TONES and drifts across desktop and mobile (#283)",
        "read ISSUE_STATUS_TONES / PHASE_TONES / PHASE_SPECS from @vibevalley/protocol and map tones with a typed Record lookup",
        "packages/protocol/src/session/shapes.gen.ts",
      ),
    },
  },
  create(context) {
    const filename = context.filename.replaceAll("\\", "/");
    if (filename.includes("/design/")) return {};
    return {
      SwitchStatement(node) {
        const disc = node.discriminant;
        const isTagOrStatus =
          (disc.type === "MemberExpression" && disc.property.type === "Identifier" && disc.property.name === "_tag") ||
          (disc.type === "Identifier" && (disc.name === "status" || disc.name === "phase"));
        if (!isTagOrStatus) return;
        let returnCount = 0;
        for (const c of node.cases) {
          if (c.consequent.length === 0) continue;
          const first = c.consequent[0];
          if (
            first?.type === "ReturnStatement" &&
            first.argument?.type === "Literal" &&
            typeof first.argument.value === "string" &&
            TONE_LITERALS.has(first.argument.value)
          ) {
            returnCount += 1;
          } else {
            return;
          }
        }
        if (returnCount >= 3) {
          context.report({ node, messageId: "toneSwitch" });
        }
      },
    };
  },
});

export default definePlugin({
  meta: { name: "vibevalley" },
  rules: {
    "no-enum-tone-switch": noEnumToneSwitch,
    "no-empty-catch-callback": noEmptyCatchCallback,
    "no-test-sleep": noTestSleep,
    "no-component-interval": noComponentInterval,
    "no-comment-divider": noCommentDivider,
    "no-cjk-literal": noCjkLiteral,
    "style-attrs": styleAttrs,
    "subpackage-layers": subpackageLayersRule,
    "ui-layer-boundaries": uiLayerBoundaries,
    "no-cross-package-path": noCrossPackagePath,
    "no-base-popup": noBasePopup,
    "no-blur-dismiss": noBlurDismiss,
    "child-process-door": childProcessDoor,
    "no-cargo-spawn": noCargoSpawn,
    "one-absent": oneAbsent,
    "global-doors": globalDoors,
    "nsh-no-jsx-conditional": nshNoJsxConditional,
    "nsh-no-jsx-map": nshNoJsxMap,
    "nsh-each-key": nshEachKey,
    "nsh-no-props-destructure": nshNoPropsDestructure,
    "nsh-no-eager-accessor": nshNoEagerAccessor,
    "nsh-no-props-spread": nshNoPropsSpread,
    "nsh-no-async-reactive": nshNoAsyncReactive,
    "nsh-no-jsx-inline-reactive": nshNoJsxInlineReactive,
    "nsh-no-react-isms": nshNoReactIsms,
    "nsh-selection-change-guard": nshSelectionChangeGuard,
    "nsh-no-self-canceling-effect": nshNoSelfCancelingEffect,
    "nsh-no-view-text-class": nshNoViewTextClass,
    "nsh-scroll-horizontal-flex-row": nshScrollHorizontalFlexRow,
    "nsh-no-direct-storage-in-event": nshNoDirectStorageInEvent,
    "nsh-keymap-no-text-signal": nshKeymapNoTextSignal,
    "tooltip-repeats-label": tooltipRepeatsLabel,
    "icon-button-needs-tooltip": iconButtonNeedsTooltip,
    "no-bridge-stringify-boomerang": noBridgeStringifyBoomerang,
    "no-hardcoded-closed-statuses": noHardcodedClosedStatuses,
    "vdp-anchor-no-onpress": vdpAnchorNoOnPress,
    "vdp-anchor-no-duplicate-testid": vdpAnchorNoDuplicateTestId,
  },
});
