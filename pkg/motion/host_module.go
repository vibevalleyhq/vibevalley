package motion

import (
	"os"
	"path/filepath"
)

// vvMotionModuleTS is the built-in virtual ES module exposed to user scripts under
// `import { ... } from "vv:motion"` (or `"@vv/motion"`). It compiles once per process
// via moejs.CompileTS and constructs a pure JSON-serializable scene/timeline blueprint.
const vvMotionModuleTS = `
let __seq = 0;

export const __Fragment = Symbol("vv.Fragment");

function flattenKids(raw: any[], out: any[]) {
  for (let i = 0; i < raw.length; i++) {
    const c = raw[i];
    if (c == null || c === false || c === true) continue;
    if (Array.isArray(c)) {
      flattenKids(c, out);
    } else if (typeof c === "string" || typeof c === "number") {
      out.push({ __vvNode: true, id: "txt-" + (++__seq), kind: "txt", props: { text: String(c) }, children: [] });
    } else if (c && c.__vvFragment) {
      flattenKids(c.children || [], out);
    } else if (c && (c.__vvNode || c.__vvSceneNode)) {
      out.push(c);
    }
  }
}

export function __jsx(tag: any, props: any, ...children: any[]) {
  const flat: any[] = [];
  flattenKids(children, flat);
  if (tag === __Fragment) {
    return { __vvFragment: true, children: flat };
  }
  if (typeof tag === "function") {
    if ((tag as any).__vvBuilder) {
      return tag(props || {}, ...flat);
    }
    const merged = Object.assign({}, props || {});
    if (flat.length > 0 && merged.children === undefined) {
      merged.children = flat.length === 1 ? flat[0] : flat;
    }
    const desc = Object.getOwnPropertyDescriptor(tag, "prototype");
    if ((desc && desc.writable === false) || (tag as any).__vvClass) {
      const deferredRef = merged.ref;
      if (deferredRef !== undefined) delete merged.ref;
      const inst = new (tag as any)(merged);
      if (typeof deferredRef === "function") deferredRef(inst);
      else if (deferredRef && typeof deferredRef === "object") {
        if (deferredRef.__isRefArray) deferredRef(inst);
        else deferredRef.current = inst;
      }
      return inst;
    }
    return tag(merged, ...flat);
  }
  return makeNode(String(tag), props || {}, flat);
}

function makeNode(kind: string, props: any, children: any[]) {
  const p = Object.assign({}, props || {});
  const id = p.id ? String(p.id) : (kind + "-" + (++__seq));
  delete p.id;
  if (p.children !== undefined) {
    if (children.length === 0) {
      const extra: any[] = [];
      flattenKids(Array.isArray(p.children) ? p.children : [p.children], extra);
      children = extra;
    }
    delete p.children;
  }
  const node: any = {
    __vvNode: true,
    id,
    kind,
    props: p,
    children: children || [],
    add(child: any) {
      if (Array.isArray(child)) {
        flattenKids(child, this.children);
      } else if (child && child.__vvFragment) {
        flattenKids(child.children || [], this.children);
      } else if (child && child.__vvNode) {
        this.children.push(child);
      }
      return child;
    },
  };
  if (typeof p.ref === "function") {
    p.ref(node);
    delete p.ref;
  } else if (p.ref && typeof p.ref === "object") {
    p.ref.current = node;
    delete p.ref;
  }
  return node;
}

function mkBuilder(kind: string) {
  const fn: any = function(props?: any, ...children: any[]) {
    const flat: any[] = [];
    flattenKids(children, flat);
    return makeNode(kind, props || {}, flat);
  };
  fn.__vvBuilder = true;
  return fn;
}

export const Box = mkBuilder("box");
export const Row = mkBuilder("row");
export const Col = mkBuilder("col");
export const Group = mkBuilder("group");
export const Rect = mkBuilder("rect");
export const Circle = mkBuilder("circle");
export const Line = mkBuilder("line");
export const Path = mkBuilder("path");
export const Txt = mkBuilder("txt");
export const Code = mkBuilder("code");
export const Svg = mkBuilder("svg");
export const Img = mkBuilder("img");
export const Shader = mkBuilder("shader");

export function createRef<T = any>() {
  const fn: any = function(v?: T) {
    if (arguments.length > 0) fn.current = v;
    return fn.current;
  };
  fn.current = null;
  return fn;
}

function resolveNodeID(target: any): string {
  if (!target) return "";
  if (typeof target === "string") return target;
  if (typeof target === "function") {
    const v = target();
    return v && v.id ? String(v.id) : "";
  }
  if (target.current && target.current.id) return String(target.current.id);
  if (target.id) return String(target.id);
  return "";
}

function createTimeline(startCursor: number, outTracks: any[], outCues: any[]) {
  let cursor = startCursor;
  const tl: any = {
    get cursor() { return cursor; },
    at(sec: number) { cursor = Math.max(0, Number(sec) || 0); return tl; },
    wait(sec: number) { cursor += Math.max(0, Number(sec) || 0); return tl; },
    cue(name: string, atSec?: number) {
      if (atSec !== undefined) cursor = Math.max(0, Number(atSec) || 0);
      outCues.push({ name: String(name), atSecs: cursor });
      return tl;
    },
    until(name: string, atSec: number) {
      const target = Math.max(cursor, Number(atSec) || 0);
      cursor = target;
      outCues.push({ name: String(name), atSecs: cursor });
      return tl;
    },
    set(target: any, props: Record<string, any>) {
      const id = resolveNodeID(target);
      if (id && props) {
        outTracks.push({ op: "set", nodeId: id, start: cursor, end: cursor, props });
      }
      return tl;
    },
    to(target: any, props: Record<string, any>, opts?: { dur?: number; delay?: number; ease?: string }) {
      const id = resolveNodeID(target);
      const delay = Number(opts && opts.delay) || 0;
      const dur = Math.max(0, opts && opts.dur !== undefined ? Number(opts.dur) : 0.5);
      const start = cursor + delay;
      const end = start + dur;
      if (id && props) {
        outTracks.push({ op: "to", nodeId: id, start, end, ease: (opts && opts.ease) || "inOutCubic", props });
      }
      cursor = end;
      return tl;
    },
    fromTo(target: any, from: Record<string, any>, to: Record<string, any>, opts?: { dur?: number; delay?: number; ease?: string }) {
      const id = resolveNodeID(target);
      const delay = Number(opts && opts.delay) || 0;
      const dur = Math.max(0, opts && opts.dur !== undefined ? Number(opts.dur) : 0.5);
      const start = cursor + delay;
      const end = start + dur;
      if (id && to) {
        outTracks.push({ op: "fromTo", nodeId: id, start, end, ease: (opts && opts.ease) || "inOutCubic", from: from || {}, props: to });
      }
      cursor = end;
      return tl;
    },
    spring(target: any, props: Record<string, any>, opts?: { dur?: number; delay?: number; stiffness?: number; damping?: number; mass?: number }) {
      const id = resolveNodeID(target);
      const delay = Number(opts && opts.delay) || 0;
      const dur = Math.max(0.05, opts && opts.dur !== undefined ? Number(opts.dur) : 0.8);
      const start = cursor + delay;
      const end = start + dur;
      if (id && props) {
        outTracks.push({
          op: "spring",
          nodeId: id,
          start,
          end,
          props,
          stiffness: (opts && opts.stiffness) || 220,
          damping: (opts && opts.damping) || 22,
          mass: (opts && opts.mass) || 1,
        });
      }
      cursor = end;
      return tl;
    },
    selectCode(target: any, queries: string | string[], opts?: { dur?: number; ease?: string }) {
      const id = resolveNodeID(target);
      const dur = Math.max(0, opts && opts.dur !== undefined ? Number(opts.dur) : 0.35);
      const list = Array.isArray(queries) ? queries.map(String) : [String(queries)];
      if (id) {
        outTracks.push({ op: "selectCode", nodeId: id, start: cursor, end: cursor + dur, ease: (opts && opts.ease) || "outCubic", queries: list });
      }
      cursor += dur;
      return tl;
    },
    clearSelection(target: any, opts?: { dur?: number; ease?: string }) {
      const id = resolveNodeID(target);
      const dur = Math.max(0, opts && opts.dur !== undefined ? Number(opts.dur) : 0.35);
      if (id) {
        outTracks.push({ op: "selectCode", nodeId: id, start: cursor, end: cursor + dur, ease: (opts && opts.ease) || "outCubic", clear: true });
      }
      cursor += dur;
      return tl;
    },
    morphCode(target: any, next: { code: string; lang?: string }, opts?: { dur?: number; ease?: string }) {
      const id = resolveNodeID(target);
      const dur = Math.max(0, opts && opts.dur !== undefined ? Number(opts.dur) : 0.6);
      if (id && next) {
        outTracks.push({
          op: "morphCode",
          nodeId: id,
          start: cursor,
          end: cursor + dur,
          ease: (opts && opts.ease) || "inOutCubic",
          code: String(next.code || ""),
          lang: next.lang ? String(next.lang) : "",
        });
      }
      cursor += dur;
      return tl;
    },
    parallel(...branches: ((sub: any) => any)[]) {
      const base = cursor;
      let maxEnd = base;
      for (let i = 0; i < branches.length; i++) {
        const b = branches[i];
        if (typeof b !== "function") continue;
        const sub = createTimeline(base, outTracks, outCues);
        b(sub);
        if (sub.cursor > maxEnd) maxEnd = sub.cursor;
      }
      cursor = maxEnd;
      return tl;
    },
    stagger(stepSecs: number, items: any[], fn: (sub: any, item: any, idx: number) => any) {
      const base = cursor;
      const step = Math.max(0, Number(stepSecs) || 0);
      let maxEnd = base;
      for (let i = 0; i < items.length; i++) {
        const sub = createTimeline(base + step * i, outTracks, outCues);
        fn(sub, items[i], i);
        if (sub.cursor > maxEnd) maxEnd = sub.cursor;
      }
      cursor = maxEnd;
      return tl;
    },
  };
  return tl;
}

export function scene(nameOrOpts: any, setup: (ctx: { stage: any; tl: any }) => void) {
  const opts = typeof nameOrOpts === "string" ? { name: nameOrOpts } : (nameOrOpts || {});
  return {
    __vvScene: true,
    name: String(opts.name || ("scene-" + (++__seq))),
    background: opts.background ? String(opts.background) : "",
    duration: Number(opts.duration) || 0,
    transition: opts.transition || null,
    setup,
  };
}

export function defineProject(cfg: any) {
  const scenesOut: any[] = [];
  const rawScenes = Array.isArray(cfg.scenes) ? cfg.scenes : [];
  let cursorStart = 0;
  for (let i = 0; i < rawScenes.length; i++) {
    const sc = rawScenes[i];
    if (!sc || typeof sc.setup !== "function") continue;
    const stage = makeNode("stage", { id: "stage-" + i }, []);
    const tracks: any[] = [];
    const cues: any[] = [];
    const tl = createTimeline(0, tracks, cues);
    sc.setup({ stage, tl });
    let dur = Number(sc.duration) || 0;
    if (dur <= 0) dur = Math.max(0.5, tl.cursor);
    const trans = sc.transition || null;
    const overlap = trans && Number(trans.dur) > 0 && i > 0 ? Math.min(Number(trans.dur), dur * 0.5) : 0;
    const start = Math.max(0, cursorStart - overlap);
    scenesOut.push({
      id: "sc-" + i + "-" + sc.name,
      name: sc.name,
      start,
      duration: dur,
      background: sc.background || "",
      transition: trans ? { kind: String(trans.kind || "fade"), duration: Number(trans.dur) || 0.4 } : null,
      root: stage,
      tracks,
      cues,
    });
    cursorStart = start + dur;
  }
  return {
    title: String(cfg.title || "Untitled Motion"),
    blurb: String(cfg.blurb || ""),
    canvas: String(cfg.canvas || "1080p"),
    width: Number(cfg.width) || 0,
    height: Number(cfg.height) || 0,
    fps: Number(cfg.fps) || 60,
    posterTime: cfg.posterTime !== undefined ? Number(cfg.posterTime) : 1.0,
    background: String(cfg.background || "#0e1015"),
    fonts: Array.isArray(cfg.fonts) ? cfg.fonts : [],
    audio: Array.isArray(cfg.audio) ? cfg.audio : [],
    duration: Math.max(Number(cfg.duration) || 0, cursorStart, 1.0),
    scenes: scenesOut,
  };
}
`

const envDTSContent = `declare module "vv:motion" {
  export interface NodeProps {
    id?: string;
    ref?: { current: MotionNode | null } | ((node: MotionNode) => void);
    x?: number;
    y?: number;
    width?: number;
    height?: number;
    grow?: number;
    opacity?: number;
    scale?: number;
    scaleX?: number;
    scaleY?: number;
    rotation?: number;
    radius?: number;
    direction?: "row" | "column";
    gap?: number;
    padding?: number | [number, number] | [number, number, number, number];
    align?: "start" | "center" | "end" | "stretch";
    justify?: "start" | "center" | "end" | "between" | "around";
    clip?: boolean;
    fill?: string;
    stroke?: string;
    strokeWidth?: number;
    shadowBlur?: number;
    shadowY?: number;
    shadowColor?: string;
    lineDash?: number[];
    dashOffset?: number;
    trimStart?: number;
    trimEnd?: number;
    startArrow?: boolean;
    endArrow?: boolean;
    d?: string;
    points?: [number, number][];
    text?: string;
    font?: string;
    fontSize?: number;
    fontWeight?: number;
    color?: string;
    textAlign?: "left" | "center" | "right";
    lineHeight?: number;
    lang?: string;
    theme?: string;
    code?: string;
    scrollY?: number;
    src?: string;
    fit?: "contain" | "cover";
    shader?: string;
    uniforms?: Record<string, number>;
    children?: any;
  }
  export interface MotionNode {
    readonly id: string;
    readonly kind: string;
    add<T extends MotionNode>(child: T): T;
  }
  export interface TweenOpts { dur?: number; delay?: number; ease?: string; }
  export interface SpringOpts { dur?: number; delay?: number; stiffness?: number; damping?: number; mass?: number; }
  export interface Timeline {
    readonly cursor: number;
    at(sec: number): Timeline;
    wait(sec: number): Timeline;
    cue(name: string, atSec?: number): Timeline;
    until(name: string, atSec: number): Timeline;
    set(target: any, props: Partial<NodeProps>): Timeline;
    to(target: any, props: Partial<NodeProps>, opts?: TweenOpts): Timeline;
    fromTo(target: any, from: Partial<NodeProps>, to: Partial<NodeProps>, opts?: TweenOpts): Timeline;
    spring(target: any, props: Partial<NodeProps>, opts?: SpringOpts): Timeline;
    selectCode(target: any, queries: string | string[], opts?: TweenOpts): Timeline;
    clearSelection(target: any, opts?: TweenOpts): Timeline;
    morphCode(target: any, next: { code: string; lang?: string }, opts?: TweenOpts): Timeline;
    parallel(...branches: ((tl: Timeline) => any)[]): Timeline;
    stagger<T>(stepSecs: number, items: T[], fn: (tl: Timeline, item: T, index: number) => any): Timeline;
  }
  export function createRef<T = MotionNode>(): { (v?: T): T | null; current: T | null };
  export function Box(props?: NodeProps, ...children: any[]): MotionNode;
  export function Row(props?: NodeProps, ...children: any[]): MotionNode;
  export function Col(props?: NodeProps, ...children: any[]): MotionNode;
  export function Group(props?: NodeProps, ...children: any[]): MotionNode;
  export function Rect(props?: NodeProps, ...children: any[]): MotionNode;
  export function Circle(props?: NodeProps, ...children: any[]): MotionNode;
  export function Line(props?: NodeProps, ...children: any[]): MotionNode;
  export function Path(props?: NodeProps, ...children: any[]): MotionNode;
  export function Txt(props?: NodeProps, ...children: any[]): MotionNode;
  export function Code(props?: NodeProps, ...children: any[]): MotionNode;
  export function Svg(props?: NodeProps, ...children: any[]): MotionNode;
  export function Img(props?: NodeProps, ...children: any[]): MotionNode;
  export function Shader(props?: NodeProps, ...children: any[]): MotionNode;
  export function scene(
    nameOrOpts: string | { name: string; background?: string; duration?: number; transition?: { kind: "fade" | "slideLeft" | "slideUp" | "wipe"; dur?: number } },
    setup: (ctx: { stage: MotionNode; tl: Timeline }) => void,
  ): any;
  export function defineProject(cfg: {
    title: string;
    blurb?: string;
    canvas?: "1080p" | "1080p-vertical" | "9:16" | "4:5" | "1:1";
    width?: number;
    height?: number;
    fps?: number;
    posterTime?: number;
    background?: string;
    fonts?: { family: string; src: string; weight?: number }[];
    audio?: { id?: string; label?: string; src: string; start?: number; duration?: number; gainDb?: number }[];
    scenes: any[];
  }): any;
  export function __jsx(tag: any, props: any, ...children: any[]): any;
  export const __Fragment: unique symbol;
}
`

// WriteEnvDTS writes env.d.ts and tsconfig.json into dir for IDE / AI Agent TSX autocomplete.
func WriteEnvDTS(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "env.d.ts"), []byte(envDTSContent), 0o644); err != nil {
		return err
	}
	const tsconfig = "{\n  \"compilerOptions\": {\n    \"target\": \"ES2022\",\n    \"module\": \"ESNext\",\n    \"jsx\": \"preserve\",\n    \"strict\": true,\n    \"noEmit\": true\n  },\n  \"include\": [\"**/*.ts\", \"**/*.tsx\", \"env.d.ts\"]\n}\n"
	return os.WriteFile(filepath.Join(dir, "tsconfig.json"), []byte(tsconfig), 0o644)
}
