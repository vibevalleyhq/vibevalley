let __nodeSeq = 0;

function toEdges(v: any): [number, number, number, number] {
  if (v == null) return [0, 0, 0, 0];
  if (typeof v === "number") return [v, v, v, v];
  if (Array.isArray(v)) {
    if (v.length === 1) return [v[0], v[0], v[0], v[0]];
    if (v.length === 2) return [v[0], v[1], v[0], v[1]];
    if (v.length === 3) return [v[0], v[1], v[2], v[1]];
    if (v.length >= 4) return [v[0], v[1], v[2], v[3]];
  }
  return [0, 0, 0, 0];
}

function toRadii(v: any): [number, number, number, number] {
  if (v == null) return [0, 0, 0, 0];
  if (typeof v === "number") return [v, v, v, v];
  if (Array.isArray(v)) {
    if (v.length === 1) return [v[0], v[0], v[0], v[0]];
    if (v.length === 2) return [v[0], v[1], v[0], v[1]];
    if (v.length >= 4) return [v[0], v[1], v[2], v[3]];
  }
  return [0, 0, 0, 0];
}

function extractTextFromChildren(children: any): string {
  if (children == null) return "";
  if (typeof children === "string" || typeof children === "number") return String(children);
  if (Array.isArray(children)) return children.map(extractTextFromChildren).join("");
  if (children.__vvNode && children.kind === "txt" && children.props) return String(children.props.text ?? "");
  return "";
}

function measureMonoText(text: string, fontSize: number, lineHeight: number): [number, number] {
  if (!text) return [0, lineHeight];
  const lines = text.split("\n");
  let maxUnits = 0;
  for (let i = 0; i < lines.length; i++) {
    const ln = lines[i];
    let units = 0;
    for (let j = 0; j < ln.length; j++) {
      const code = ln.charCodeAt(j);
      units += code >= 0x2e80 ? 1.02 : 0.602;
    }
    if (units > maxUnits) maxUnits = units;
  }
  return [maxUnits * fontSize, Math.max(1, lines.length) * lineHeight];
}

// ---- Base Scene Node ----
export class Node {
  static __vvClass = true;
  __vvSceneNode = true;
  id: string;
  kind: string;
  parent: Node | null = null;
  _parentTrack: Track<Node | null>;
  children: Node[] = [];
  _tracks: Record<string, Track<any>> = {};

  x: any; y: any; position: any;
  width: any; height: any; size: any;
  opacity: any; scale: any; rotation: any;
  rotateX: any; rotateY: any; perspective: any;
  offset: any; zIndex: any; visible: any;
  layout: any; direction: any; gap: any;
  padding: any; margin: any; grow: any; shrink: any;
  alignItems: any; justifyContent: any; alignSelf: any;
  minWidth: any; minHeight: any;
  fill: any; stroke: any; lineWidth: any; strokeFirst: any;
  radius: any; clip: any; compositeOperation: any; saturate: any;
  lineDash: any; lineDashOffset: any; paperFlip: any; shadow: any;
  fontSize: any; fontWeight: any; fontFamily: any; lineHeight: any; textAlign: any; textWrap: any;
  filters: any;

  // Computed layout cache for current timestamp
  _lx = 0; _ly = 0; _lw = 0; _lh = 0;
  _isFlexPlaced = false;

  constructor(props: any = {}, kind = "node") {
    if ((globalThis as any).__vvInFrameEval) throw new Error("cannot create a node after the scenes were baked");
    this.id = props.key || props.name || props.id || (kind + "-" + (++__nodeSeq));
    this.kind = kind;
    this._parentTrack = new Track<Node | null>(null, (a, b, t) => (t < 1 ? a : b));

    this._mkProp("x", props.x ?? 0);
    this._mkProp("y", props.y ?? 0);
    if (props.position !== undefined) {
      if (typeof props.position === "function") {
        const fn = props.position;
        this.x(() => new Vector2(fn()).x);
        this.y(() => new Vector2(fn()).y);
      } else {
        const v = new Vector2(props.position);
        if (props.x === undefined) this.x(v.x);
        if (props.y === undefined) this.y(v.y);
      }
    }
    this.position = (v?: any, dur?: number, ease?: any) => {
      if (v === undefined) return new Vector2(this.x(), this.y());
      if (dur !== undefined) return (tl: any) => tl.to(this, { position: v }, { dur, ease });
      if (typeof v === "function") {
        this.x(() => new Vector2(v()).x);
        this.y(() => new Vector2(v()).y);
      } else {
        const pv = new Vector2(v);
        this.x(pv.x); this.y(pv.y);
      }
      return this;
    };
    this.position.save = () => { this.x.save(); this.y.save(); return this.position; };

    let initW = props.width !== undefined ? props.width : null;
    let initH = props.height !== undefined ? props.height : null;
    if (props.size !== undefined) {
      if (typeof props.size === "function") {
        const fn = props.size;
        initW = () => new Vector2(fn()).x;
        initH = () => new Vector2(fn()).y;
      } else if (typeof props.size === "string") {
        initW = props.size; initH = props.size;
      } else {
        const sv = new Vector2(props.size);
        initW = sv.x; initH = sv.y;
      }
    }
    this._mkDimProp("width", initW, true);
    this._mkDimProp("height", initH, false);
    this.size = (v?: any) => {
      if (v === undefined) return new Vector2(this._resolvedW(), this._resolvedH());
      if (typeof v === "function") {
        this.width(() => new Vector2(v()).x);
        this.height(() => new Vector2(v()).y);
      } else if (typeof v === "string") {
        this.width(v); this.height(v);
      } else {
        const sv = new Vector2(v);
        this.width(sv.x); this.height(sv.y);
      }
      return this;
    };
    this.size.save = () => { this.width(this._resolvedW()); this.height(this._resolvedH()); return this.size; };

    this._mkProp("opacity", props.opacity ?? 1);
    this._mkProp("scale", props.scale !== undefined ? props.scale : 1);
    this._mkProp("rotation", props.rotation ?? 0);
    this._mkProp("rotateX", props.rotateX ?? 0);
    this._mkProp("rotateY", props.rotateY ?? 0);
    this._mkProp("perspective", props.perspective ?? 1100);
    const ox = props.offsetX !== undefined ? props.offsetX : (props.offset !== undefined ? new Vector2(props.offset).x : 0);
    const oy = props.offsetY !== undefined ? props.offsetY : (props.offset !== undefined ? new Vector2(props.offset).y : 0);
    this._mkProp("offset", [ox, oy]);
    this._mkProp("zIndex", props.zIndex ?? 0);
    this._mkProp("visible", true);

    this._mkProp("layout", props.layout !== undefined ? props.layout : null);
    this._mkProp("direction", props.direction ?? "row");
    this._mkProp("gap", props.gap ?? 0);
    this._mkProp("padding", props.padding !== undefined ? props.padding : [
      props.paddingTop ?? 0, props.paddingRight ?? 0, props.paddingBottom ?? 0, props.paddingLeft ?? 0,
    ]);
    this._mkProp("margin", props.margin !== undefined ? props.margin : [
      props.marginTop ?? 0, props.marginRight ?? 0, props.marginBottom ?? 0, props.marginLeft ?? 0,
    ]);
    this._mkProp("grow", props.grow ?? 0);
    this._mkProp("shrink", props.shrink ?? 1);
    this._mkProp("alignItems", props.alignItems ?? "stretch");
    this._mkProp("justifyContent", props.justifyContent ?? "start");
    this._mkProp("alignSelf", props.alignSelf ?? null);
    this._mkProp("minWidth", props.minWidth ?? 0);
    this._mkProp("minHeight", props.minHeight ?? 0);

    this._mkProp("fill", props.fill !== undefined ? props.fill : null);
    this._mkProp("stroke", props.stroke !== undefined ? props.stroke : null);
    this._mkProp("lineWidth", props.lineWidth ?? 0);
    this._mkProp("strokeFirst", !!props.strokeFirst);
    this._mkProp("radius", props.radius ?? 0);
    this._mkProp("clip", !!props.clip);
    this._mkProp("compositeOperation", props.compositeOperation ?? props.blend ?? "source-over");
    this._mkProp("effect", props.effect ?? null);
    this._mkProp("mask", props.mask ?? null);
    this._mkProp("maskMode", props.maskMode ?? "alpha");
    this._mkProp("saturate", 1);
    this._mkProp("lineDash", props.lineDash ?? null);
    this._mkProp("lineDashOffset", props.lineDashOffset ?? 0);
    this._mkProp("paperFlip", props.paperFlip ?? null);
    this._mkProp("shadow", props.shadow ?? null);
    this._mkProp("fontSize", props.fontSize ?? 28);
    this._mkProp("fontWeight", props.fontWeight ?? 700);
    const rawFam = props.fontFamily ?? "JetBrains Mono";
    this._mkProp("fontFamily", Array.isArray(rawFam) ? String(rawFam[0] || "Inter") : String(rawFam));
    this._mkProp("lineHeight", props.lineHeight ?? Math.round((Number(props.fontSize) || 28) * 1.45));
    this._mkProp("textAlign", props.textAlign ?? "left");
    this._mkProp("textWrap", props.textWrap ?? false);
    const self = this;
    const mkFilter = (k: string) => (v?: any, dur?: number, ease?: any) => {
      if (v === undefined) return self._tracks[k] ? self._tracks[k].get() : 0;
      if (dur !== undefined) return (tl: any) => tl.wait(dur);
      if (k === "saturate") self.saturate(v);
      return self;
    };
    this.filters = {
      blur: mkFilter("blur"),
      brightness: mkFilter("brightness"),
      contrast: mkFilter("contrast"),
      saturate: mkFilter("saturate"),
      hue: mkFilter("hue"),
    };

    if (props.children !== undefined) {
      this._addRaw(props.children);
    }
    if (typeof props.ref === "function") {
      props.ref(this);
    } else if (props.ref && typeof props.ref === "object") {
      if (props.ref.__isRefArray) props.ref(this);
      else props.ref.current = this;
    }
  }

  _mkProp(name: string, initial: any) {
    const tr = new Track<any>(initial);
    const self = this;
    const sig: any = function(v?: any, dur?: number, ease?: any) {
      if (arguments.length === 0) return tr.get();
      if (dur !== undefined) return (tl: any) => tr.to(tl, v, dur, ease);
      tr.set(v);
      return self;
    };
    sig.__track = tr;
    sig.save = () => { tr.save(); return self; };
    sig.get = () => tr.get();
    sig.set = (v: any) => { tr.set(v); return self; };
    sig.to = (tl: any, v: any, d: number, e?: any, l?: any, o?: any) => tr.to(tl, v, d, e, l, o);
    this._tracks[name] = tr;
    Object.defineProperty(this, name, { value: sig, writable: true, configurable: true, enumerable: true });
  }

  _mkDimProp(name: string, initial: any, isW: boolean) {
    const tr = new Track<any>(initial);
    const self = this;
    const sig: any = function(v?: any, dur?: number, ease?: any) {
      if (arguments.length === 0) return isW ? self._resolvedW() : self._resolvedH();
      if (dur !== undefined) return (tl: any) => tr.to(tl, v, dur, ease);
      tr.set(v);
      return self;
    };
    sig.__track = tr;
    sig.save = () => { tr.set(isW ? self._resolvedW() : self._resolvedH()); return self; };
    sig.get = () => (isW ? self._resolvedW() : self._resolvedH());
    sig.set = (v: any) => { tr.set(v); return self; };
    sig.to = (tl: any, v: any, d: number, e?: any, l?: any, o?: any) => tr.to(tl, v, d, e, l, o);
    this._tracks[name] = tr;
    Object.defineProperty(this, name, { value: sig, writable: true, configurable: true, enumerable: true });
  }

  _rawWidth(): any { return this._tracks.width.get(); }
  _rawHeight(): any { return this._tracks.height.get(); }

  _addRaw(c: any) {
    if (c == null || c === false || c === true) return;
    if (Array.isArray(c)) { for (let i = 0; i < c.length; i++) this._addRaw(c[i]); return; }
    if (c.__vvFragment) { this._addRaw(c.children); return; }
    if (c.__vvSceneNode) {
      c.parent = this;
      if (c._parentTrack) c._parentTrack.set(this);
      if (this.children.indexOf(c) < 0) this.children.push(c);
    }
  }

  add(...items: any[]): this {
    for (let i = 0; i < items.length; i++) this._addRaw(items[i]);
    return this;
  }

  remove(): this { this.visible(false); return this; }
  dispose(): void {}

  reparent(newParent: Node): this {
    const abs = this.absolutePosition();
    this.parent = newParent;
    this._parentTrack.set(newParent);
    if (newParent.children.indexOf(this) < 0) newParent.children.push(this);
    const localPt = newParent.worldToLocal().transformPoint(abs);
    this.x(localPt.x);
    this.y(localPt.y);
    return this;
  }

  moveToTop(): this {
    let maxZ = 0;
    if (this.parent) {
      for (const s of this.parent.children) {
        const z = Number(s.zIndex()) || 0;
        if (z > maxZ) maxZ = z;
      }
    }
    this.zIndex(maxZ + 0.1);
    return this;
  }
  moveToBottom(): this {
    this.zIndex(-50 - (++__nodeSeq) * 0.001);
    if (this.parent) {
      const idx = this.parent.children.indexOf(this);
      if (idx > 0) {
        this.parent.children.splice(idx, 1);
        this.parent.children.unshift(this);
      }
    }
    return this;
  }
  moveBelow(other: Node): this { this.zIndex((Number(other.zIndex()) || 0) - 1); return this; }
  moveUp(): this { this.zIndex((Number(this.zIndex()) || 0) + 1); return this; }
  moveDown(): this { this.zIndex((Number(this.zIndex()) || 0) - 1); return this; }

  childAs<T = Node>(i: number): T | undefined { return this.children[i] as any; }
  childrenAs<T = Node>(): T[] { return this.children as any; }
  shown(): boolean { return !!this.visible() && (Number(this.opacity()) || 0) > 0.002; }

  _resolvedW(): number {
    const raw = this._tracks.width.get();
    if (typeof raw === "number") return raw;
    if (!__baking && this._lw > 0) return this._lw;
    if (typeof raw === "string" && raw.endsWith("%")) {
      const pct = parseFloat(raw) / 100;
      const pw = this.parent ? this.parent._resolvedW() : __stageW;
      return pw * pct;
    }
    return measureIntrinsic(this, this.parent ? this.parent._resolvedW() : __stageW, this.parent ? this.parent._resolvedH() : __stageH)[0];
  }
  _resolvedH(): number {
    const raw = this._tracks.height.get();
    if (typeof raw === "number") return raw;
    if (!__baking && this._lh > 0) return this._lh;
    if (typeof raw === "string" && raw.endsWith("%")) {
      const pct = parseFloat(raw) / 100;
      const ph = this.parent ? this.parent._resolvedH() : __stageH;
      return ph * pct;
    }
    return measureIntrinsic(this, this.parent ? this.parent._resolvedW() : __stageW, this.parent ? this.parent._resolvedH() : __stageH)[1];
  }
  frame(): { x: number; y: number; width: number; height: number } {
    const w = Math.max(1, this._resolvedW());
    const h = Math.max(1, this._resolvedH());
    return { x: (Number(this.x()) || 0) - w * 0.5, y: (Number(this.y()) || 0) - h * 0.5, width: w, height: h };
  }

  moveOffset(nextOff: any): this {
    const w = this._resolvedW(), h = this._resolvedH();
    const cur = new Vector2(this.offset());
    const nxt = new Vector2(nextOff);
    this.offset([nxt.x, nxt.y]);
    this.x(this.x() + ((nxt.x - cur.x) * w) / 2);
    this.y(this.y() + ((nxt.y - cur.y) * h) / 2);
    return this;
  }

  _syncBakePos() {
    if (!__baking) return;
    if (this.parent) this.parent._syncBakePos();
    if (!this._isFlexPlaced) {
      const mw = this._resolvedW();
      const mh = this._resolvedH();
      const off = new Vector2(this.offset());
      this._lx = (Number(this.x()) || 0) - (off.x * mw) / 2;
      this._ly = (Number(this.y()) || 0) - (off.y * mh) / 2;
    }
  }

  absolutePosition(v?: any): any {
    if (v !== undefined) {
      const setPos = (pt: any) => {
        const localPt = this.parent ? this.parent.worldToLocal().transformPoint(new Vector2(pt)) : new Vector2(pt);
        this.x(localPt.x); this.y(localPt.y);
      };
      if (typeof v === "function") {
        this.x(() => (this.parent ? this.parent.worldToLocal().transformPoint(new Vector2(v())).x : new Vector2(v()).x));
        this.y(() => (this.parent ? this.parent.worldToLocal().transformPoint(new Vector2(v())).y : new Vector2(v()).y));
      } else setPos(v);
      return this;
    }
    if (__baking) this._syncBakePos();
    let ax = this._lx, ay = this._ly;
    let p = this.parent;
    while (p) {
      const r = (Number(p.rotation()) || 0) * Math.PI / 180;
      const sc = new Vector2(p.scale());
      const cos = Math.cos(r), sin = Math.sin(r);
      const nx = (ax * cos - ay * sin) * sc.x + p._lx;
      const ny = (ax * sin + ay * cos) * sc.y + p._ly;
      ax = nx; ay = ny;
      p = p.parent;
    }
    return new Vector2(ax, ay);
  }

  localToWorld() {
    const abs = this.absolutePosition();
    const sc = new Vector2(this.scale());
    const r = (Number(this.rotation()) || 0) * Math.PI / 180;
    const cos = Math.cos(r), sin = Math.sin(r);
    return {
      transformPoint(pt: any): Vector2 {
        const v = new Vector2(pt);
        return new Vector2(abs.x + (v.x * cos - v.y * sin) * sc.x, abs.y + (v.x * sin + v.y * cos) * sc.y);
      },
    };
  }

  worldToLocal() {
    const abs = this.absolutePosition();
    const sc = new Vector2(this.scale());
    const r = -(Number(this.rotation()) || 0) * Math.PI / 180;
    const cos = Math.cos(r), sin = Math.sin(r);
    const sx = sc.x || 1, sy = sc.y || 1;
    return {
      transformPoint(pt: any): Vector2 {
        const v = new Vector2(pt);
        const dx = v.x - abs.x, dy = v.y - abs.y;
        return new Vector2((dx * cos - dy * sin) / sx, (dx * sin + dy * cos) / sy);
      },
    };
  }

  localToParent() {
    const lx = this._lx, ly = this._ly;
    return { transformPoint(pt: any): Vector2 { const v = new Vector2(pt); return new Vector2(lx + v.x, ly + v.y); } };
  }

  top = () => new Vector2(this._lx, this._ly - this._lh / 2);
  bottom = () => new Vector2(this._lx, this._ly + this._lh / 2);
  left = () => new Vector2(this._lx - this._lw / 2, this._ly);
  right = () => new Vector2(this._lx + this._lw / 2, this._ly);
  topLeft = () => new Vector2(this._lx - this._lw / 2, this._ly - this._lh / 2);
  topRight = () => new Vector2(this._lx + this._lw / 2, this._ly - this._lh / 2);
  bottomLeft = () => new Vector2(this._lx - this._lw / 2, this._ly + this._lh / 2);
  bottomRight = () => new Vector2(this._lx + this._lw / 2, this._ly + this._lh / 2);

  cardinalPoint(origin: number) {
    return () => {
      let cx = this._lx, cy = this._ly;
      if (origin & Origin.Left) cx -= this._lw / 2;
      if (origin & Origin.Right) cx += this._lw / 2;
      if (origin & Origin.Top) cy -= this._lh / 2;
      if (origin & Origin.Bottom) cy += this._lh / 2;
      return new Vector2(cx, cy);
    };
  }

  arcLength(): number {
    return 2 * (Math.max(1, this._lw) + Math.max(1, this._lh));
  }

  clone(overrides: any = {}): any {
    const Cls = this.constructor as any;
    const props: any = {};
    for (const k of Object.keys(this._tracks)) props[k] = this._tracks[k].get();
    Object.assign(props, overrides);
    const c = new Cls(props);
    for (const ch of this.children) {
      c.add(ch.clone());
    }
    return c;
  }

  reactiveClone(overrides: any = {}): any {
    const Cls = this.constructor as any;
    const props: any = {};
    for (const k of Object.keys(this._tracks)) {
      if (k in overrides) props[k] = overrides[k];
      else props[k] = () => this._tracks[k].get();
    }
    return new Cls(props);
  }
}

export class Layout extends Node {
  constructor(props: any = {}, kind = "layout") { super(props, kind); }
}

export class Rect extends Layout {
  constructor(props: any = {}, kind = "rect") { super(props, kind); }
}

export class Circle extends Rect {
  start: any; end: any; startAngle: any; endAngle: any; closed: any;
  constructor(props: any = {}) {
    super(props, "circle");
    this._mkProp("start", props.start ?? 0);
    this._mkProp("end", props.end ?? 1);
    this._mkProp("startAngle", props.startAngle ?? 0);
    this._mkProp("endAngle", props.endAngle ?? 360);
    this._mkProp("closed", props.closed !== undefined ? !!props.closed : true);
  }
}

export class Polygon extends Rect {
  sides: any;
  constructor(props: any = {}) {
    super(props, "polygon");
    this._mkProp("sides", props.sides ?? 6);
  }
}

export class Grid extends Rect {
  spacing: any;
  constructor(props: any = {}) {
    super(props, "grid");
    this._mkProp("spacing", props.spacing ?? 80);
  }
}

export class Curve extends Rect {
  start: any; end: any; startOffset: any; endOffset: any;
  startArrow: any; endArrow: any; closed: any; lineCap: any; lineJoin: any;
  constructor(props: any = {}, kind = "curve") {
    super(props, kind);
    this._mkProp("start", props.start ?? 0);
    this._mkProp("end", props.end ?? 1);
    this._mkProp("startOffset", props.startOffset ?? 0);
    this._mkProp("endOffset", props.endOffset ?? 0);
    this._mkProp("startArrow", !!props.startArrow);
    this._mkProp("endArrow", !!props.endArrow);
    this._mkProp("closed", !!props.closed);
    this._mkProp("lineCap", props.lineCap ?? "butt");
    this._mkProp("lineJoin", props.lineJoin ?? "miter");
  }
}

export class Line extends Curve {
  points: any;
  constructor(props: any = {}) {
    super(props, "line");
    this._mkProp("points", props.points ?? []);
  }
  parsedPoints(): [number, number][] {
    const raw = this.points();
    if (!Array.isArray(raw)) return [];
    return raw.map((pt: any) => {
      const v = typeof pt === "function" ? pt() : pt;
      const pv = new Vector2(v);
      return [pv.x, pv.y] as [number, number];
    });
  }
}

export class Ray extends Curve {
  from: any; to: any;
  constructor(props: any = {}) {
    super(props, "ray");
    const fx = props.fromX !== undefined ? [props.fromX, props.fromY ?? 0] : (props.from ?? [0, 0]);
    const tx = props.toX !== undefined ? [props.toX, props.toY ?? 0] : (props.to ?? [0, 0]);
    this._mkProp("from", fx);
    this._mkProp("to", tx);
  }
}

export class CubicBezier extends Curve {
  p0: any; p1: any; p2: any; p3: any;
  constructor(props: any = {}) {
    super(props, "cubicBezier");
    this._mkProp("p0", props.p0 ?? [0, 0]);
    this._mkProp("p1", props.p1 ?? [0, 0]);
    this._mkProp("p2", props.p2 ?? [0, 0]);
    this._mkProp("p3", props.p3 ?? [0, 0]);
  }
}

export class Path extends Curve {
  data: any;
  constructor(props: any = {}) {
    super(props, "path");
    this._mkProp("data", props.data ?? props.d ?? "");
  }
}

export class Txt extends Layout {
  text: any; fontSize: any; fontWeight: any; fontFamily: any; lineHeight: any; textAlign: any;
  constructor(props: any = {}) {
    const childTxt = extractTextFromChildren(props.children);
    const cleaned = Object.assign({}, props, { children: undefined });
    super(cleaned, "txt");
    this._mkProp("text", props.text !== undefined ? props.text : childTxt);
    this._mkProp("fontSize", props.fontSize ?? 28);
    this._mkProp("fontWeight", props.fontWeight ?? 700);
    const rawFam = props.fontFamily ?? "JetBrains Mono";
    const fam = Array.isArray(rawFam) ? String(rawFam[0] || "Inter") : String(rawFam);
    this._mkProp("fontFamily", fam);
    this._mkProp("lineHeight", props.lineHeight ?? Math.round((Number(props.fontSize) || 28) * 1.45));
    this._mkProp("textAlign", props.textAlign ?? "left");
  }
}

export class Img extends Rect {
  src: any; smoothing: any; objectFit: any;
  constructor(props: any = {}) {
    super(props, "img");
    this._mkProp("src", props.src ?? "");
    this._mkProp("smoothing", props.smoothing !== undefined ? props.smoothing : true);
    this._mkProp("objectFit", props.objectFit ?? props.fit ?? "contain");
  }
}

export class Canvas extends Rect {
  drawFn: any;
  canvasDrawFn: any;
  source: any;
  sourceDrawFn: any;
  shaderKind: any;
  shaderUniforms: any;
  atlasProps: any;
  codeProps: any;
  constructor(props: any = {}) {
    super(props, "canvas");
    this.source = props.source || null;
    this.sourceDrawFn = props.source && typeof props.draw === "function" ? props.draw : null;
    this.drawFn = !props.source ? (props.draw || null) : null;
    this.canvasDrawFn = props.canvasDraw || null;
    this.shaderKind = props.shaderKind || "";
    this.shaderUniforms = props.shaderUniforms || null;
    this.atlasProps = props.atlasProps || null;
    this.codeProps = props.codeProps || null;
  }
  show(_layer: any) {}
}
