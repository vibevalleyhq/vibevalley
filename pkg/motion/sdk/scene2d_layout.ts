// ---- TimelineBuilder ----
export class TimelineBuilder {
  cursor: number;
  cues: Record<string, number>;
  repeaters: { start: number; fn: (i: number, tl: TimelineBuilder) => void }[];
  rootView: Node | null;
  handoff: number;
  transitionIn: { kind: string; dur: number; previousOnTop: boolean } | null = null;
  maxCursor = 0;
  sfxEvents: { kind: string; atSecs: number; gain?: number; pitch?: number; pan?: number }[] = [];

  constructor(startCursor: number, cues: Record<string, number>, repeaters: any[], rootView: Node | null = null, sfxEvents?: any[]) {
    this.cursor = startCursor;
    this.cues = cues;
    this.repeaters = repeaters;
    this.rootView = rootView;
    this.handoff = -1;
    if (sfxEvents) this.sfxEvents = sfxEvents;
  }

  _syncNow() {
    __setClock(true, this.cursor, this.cursor, this.cursor);
    if (this.cursor > this.maxCursor) this.maxCursor = this.cursor;
  }

  _refreshLayout() {
    if (this.rootView) {
      layoutNode(this.rootView, __stageW, __stageH, true, 0, 0, __stageW, __stageH);
    }
  }

  at(sec: number): this { this.cursor = Math.max(0, Number(sec) || 0); this._syncNow(); return this; }
  wait(sec: number): this { this.cursor += Math.max(0, Number(sec) || 0); this._syncNow(); return this; }
  until(name: string): this {
    if (name in this.cues) {
      this.cursor = Math.max(this.cursor, this.cues[name]);
    }
    this._syncNow();
    return this;
  }
  untilDuration(name: string): number {
    if (name in this.cues) return Math.max(0, this.cues[name] - this.cursor);
    return 0.5;
  }
  transition(opts: { kind: string; dur?: number; previousOnTop?: boolean }, atOpts?: { at?: number }): this {
    if (atOpts && atOpts.at !== undefined) this.at(atOpts.at);
    this.transitionIn = {
      kind: opts.kind || "wait",
      dur: Number(opts.dur) || 0,
      previousOnTop: !!opts.previousOnTop,
    };
    if (opts.kind === "wait" && opts.dur) this.wait(opts.dur);
    return this;
  }
  transitionOut(): this {
    this.handoff = this.cursor;
    return this;
  }
  call(fn: () => void, opts?: { at?: number }): this {
    const saved = this.cursor;
    if (opts && opts.at !== undefined) this.cursor = opts.at;
    this._syncNow();
    this._refreshLayout();
    fn();
    if (opts && opts.at !== undefined) { this.cursor = saved; this._syncNow(); }
    return this;
  }
  enter(node: Node, parent: Node, opts?: { at?: number }): this {
    return this.call(() => {
      let maxZ = 0;
      for (const s of parent.children) {
        if (s === node) continue;
        const z = Number(s.zIndex()) || 0;
        if (z > maxZ) maxZ = z;
      }
      if (!node.parent) parent.add(node);
      if (maxZ > 0 && (Number(node.zIndex()) || 0) === 0) {
        node.zIndex(maxZ + 0.01);
      }
      if (node._tracks.visible) {
        if (node._tracks.visible.segments.length === 1) {
          node._tracks.visible.segments[0] = { at: -Infinity, kind: "set", value: false };
        }
        node.visible(true);
      }
    }, opts);
  }
  exit(node: Node, opts?: { at?: number }): this {
    return this.call(() => { node.visible(false); }, opts);
  }
  set(target: any, props: Record<string, any>, opts?: { at?: number }): this {
    if (typeof target === "function") return this.call(() => { target(props); }, opts);
    return this.call(() => {
      const list = Array.isArray(target) ? target : [target];
      for (const item of list) {
        if (!item) continue;
        for (const k of Object.keys(props)) {
          this._applyNodeProp(item, k, props[k]);
        }
      }
    }, opts);
  }
  _applyNodeProp(item: any, k: string, val: any) {
    if (k === "marginTop" || k === "marginRight" || k === "marginBottom" || k === "marginLeft") {
      const cur = toEdges(item.margin());
      const idx = k === "marginTop" ? 0 : k === "marginRight" ? 1 : k === "marginBottom" ? 2 : 3;
      cur[idx] = val;
      item.margin(cur);
      return;
    }
    if (k === "paddingTop" || k === "paddingRight" || k === "paddingBottom" || k === "paddingLeft") {
      const cur = toEdges(item.padding());
      const idx = k === "paddingTop" ? 0 : k === "paddingRight" ? 1 : k === "paddingBottom" ? 2 : 3;
      cur[idx] = val;
      item.padding(cur);
      return;
    }
    if (k === "radiusLeft") {
      const cur = toRadii(item.radius());
      cur[0] = val; cur[3] = val;
      item.radius(cur);
      return;
    }
    if (typeof item[k] === "function") item[k](val);
  }
  to(target: any, propsOrVal: any, opts?: { dur?: number; ease?: any; lerp?: any; at?: number }): this {
    const dur = Math.max(0, Number(opts && opts.dur !== undefined ? opts.dur : 0.5));
    const ease = opts && opts.ease;
    const lerpFn = opts && opts.lerp;
    const saved = this.cursor;
    const hasAt = opts && opts.at !== undefined;
    if (hasAt) this.cursor = opts!.at!;
    this._syncNow();
    this._refreshLayout();

    if (typeof target === "function" && target.__track) {
      target.__track.to(this, propsOrVal, dur, ease, lerpFn);
      if (hasAt) { this.cursor = saved; this._syncNow(); }
      return this;
    }
    const list = Array.isArray(target) ? target : [target];
    const resolved = typeof propsOrVal === "function" ? propsOrVal() : propsOrVal;
    const startAt = this.cursor;
    for (const item of list) {
      if (!item || !resolved) continue;
      for (const k of Object.keys(resolved)) {
        const v = resolved[k];
        if (k === "position") {
          const fromV = new Vector2(item.x(), item.y());
          const toV = new Vector2(v);
          const customLerp = lerpFn || Vector2.lerp;
          const pTrack = new Track(0, (a, b, u) => a + (b - a) * u);
          pTrack._push({ at: startAt, kind: "tween", from: 0, to: 1, seconds: dur, ease: resolveEase(ease), lerp: (a: number, b: number, u: number) => a + (b - a) * u });
          item._tracks.x._push({ at: startAt, kind: "derive", fn: () => new Vector2(customLerp(fromV, toV, pTrack.get())).x });
          item._tracks.y._push({ at: startAt, kind: "derive", fn: () => new Vector2(customLerp(fromV, toV, pTrack.get())).y });
        } else if (k === "size") {
          const fromV = new Vector2(item._resolvedW(), item._resolvedH());
          const toV = new Vector2(v);
          item._tracks.width._push({ at: startAt, kind: "tween", from: fromV.x, to: toV.x, seconds: dur, ease: resolveEase(ease), lerp: defaultLerp });
          item._tracks.height._push({ at: startAt, kind: "tween", from: fromV.y, to: toV.y, seconds: dur, ease: resolveEase(ease), lerp: defaultLerp });
        } else if (k === "marginTop" || k === "marginRight" || k === "marginBottom" || k === "marginLeft") {
          const cur = toEdges(item.margin());
          const next = cur.slice();
          const idx = k === "marginTop" ? 0 : k === "marginRight" ? 1 : k === "marginBottom" ? 2 : 3;
          next[idx] = v;
          item._tracks.margin._push({ at: startAt, kind: "tween", from: cur, to: next, seconds: dur, ease: resolveEase(ease), lerp: defaultLerp });
        } else if (k === "padding") {
          const cur = toEdges(item.padding());
          const next = toEdges(v);
          item._tracks.padding._push({ at: startAt, kind: "tween", from: cur, to: next, seconds: dur, ease: resolveEase(ease), lerp: defaultLerp });
        } else if (k === "radiusLeft") {
          const cur = toRadii(item.radius());
          const next = [v, cur[1], cur[2], v];
          item._tracks.radius._push({ at: startAt, kind: "tween", from: cur, to: next, seconds: dur, ease: resolveEase(ease), lerp: defaultLerp });
        } else if (item._tracks && item._tracks[k]) {
          const tr = item._tracks[k];
          let fromV = tr.at(startAt);
          if (k === "width" && typeof fromV !== "number") fromV = item._resolvedW();
          if (k === "height" && typeof fromV !== "number") fromV = item._resolvedH();
          let targetV = v;
          if ((k === "width" || k === "height") && v === null) {
            if (item.parent) {
              const pp = toEdges(item.parent.padding());
              targetV = k === "width" ? Math.max(0, item.parent._resolvedW() - pp[1] - pp[3]) : Math.max(0, item.parent._resolvedH() - pp[0] - pp[2]);
            } else {
              targetV = k === "width" ? __stageW : __stageH;
            }
          }
          tr._push({ at: startAt, kind: "tween", from: fromV, to: targetV, seconds: dur, ease: resolveEase(ease), lerp: lerpFn || defaultLerp });
        }
      }
    }
    this.cursor = hasAt ? saved : startAt + dur;
    this._syncNow();
    return this;
  }
  filter(node: any, name: string, val: any, opts?: any): this {
    if (name === "saturate") return this.to(node, { saturate: val }, opts);
    if (node && typeof node.filters === "function") this.to(node, { filters: [{ name, value: val, [name]: val }] }, opts);
    return this.wait(opts && opts.dur && opts.at === undefined ? opts.dur : 0);
  }
  setFilter(node: any, name: string, val: any, opts?: any): this { return this.filter(node, name, val, { dur: 0, at: opts?.at }); }
  sample(dur: number, fn: (u: number) => void, opts?: any): this {
    const d = Math.max(0, Number(dur) || 0), steps = Math.max(1, Math.min(60, Math.ceil(d * 30)));
    const ease = resolveEase(opts?.ease || "linear"), t0 = this.cursor;
    for (let i = 0; i <= steps; i++) { this.cursor = t0 + (d * i) / steps; this._syncNow(); if (typeof fn === "function") fn(ease(i / steps)); }
    return this;
  }
  sub(fn: (t: TimelineBuilder) => void, opts?: { at?: number }): this {
    if (typeof fn !== "function") return this;
    const saved = this.cursor;
    const hasAt = opts && opts.at !== undefined;
    const subTl = new TimelineBuilder(hasAt ? opts!.at! : this.cursor, this.cues, this.repeaters, this.rootView, this.sfxEvents);
    subTl._syncNow();
    fn(subTl);
    if (subTl.maxCursor > this.maxCursor) this.maxCursor = subTl.maxCursor;
    if (subTl.handoff >= 0) this.handoff = subTl.handoff;
    if (!hasAt) this.cursor = subTl.cursor;
    else this.cursor = saved;
    this._syncNow();
    return this;
  }
  parallel(branches: ((t: TimelineBuilder) => void)[], opts?: { at?: number }): this {
    const saved = this.cursor;
    const hasAt = opts && opts.at !== undefined;
    const base = hasAt ? opts!.at! : this.cursor;
    let maxEnd = base;
    for (let i = 0; i < branches.length; i++) {
      const b = branches[i];
      if (typeof b !== "function") continue;
      const subTl = new TimelineBuilder(base, this.cues, this.repeaters, this.rootView, this.sfxEvents);
      subTl._syncNow();
      b(subTl);
      if (subTl.cursor > maxEnd) maxEnd = subTl.cursor;
      if (subTl.maxCursor > this.maxCursor) this.maxCursor = subTl.maxCursor;
    }
    this.cursor = hasAt ? saved : maxEnd;
    this._syncNow();
    return this;
  }
  stagger<T>(items: T[], fn: (item: T, i: number, t: TimelineBuilder) => void, opts?: { each?: number }): this {
    const base = this.cursor;
    const step = Number(opts && opts.each !== undefined ? opts.each : 0.05);
    let maxEnd = base;
    for (let i = 0; i < items.length; i++) {
      const subTl = new TimelineBuilder(base + step * i, this.cues, this.repeaters, this.rootView, this.sfxEvents);
      subTl._syncNow();
      fn(items[i], i, subTl);
      if (subTl.cursor > maxEnd) maxEnd = subTl.cursor;
      if (subTl.maxCursor > this.maxCursor) this.maxCursor = subTl.maxCursor;
    }
    this.cursor = maxEnd;
    this._syncNow();
    return this;
  }
  repeatUntilEnd(fn: (i: number, t: TimelineBuilder) => void, opts?: { at?: number }): this {
    const start = opts && opts.at !== undefined ? opts.at : this.cursor;
    this.repeaters.push({ start, fn });
    return this;
  }
  ramp(target: any, from: number, to: number, value: any = 1): this {
    return this.to(target, value, { dur: Math.max(0, to - from), ease: "linear", at: from });
  }
  rise(target: any, from: number, to: number, edge: number, value: any = 1): this {
    const e = Math.min(Math.max(0, edge), Math.max(0, to - from) / 2);
    this.ramp(target, from, from + e, value);
    this.ramp(target, to - e, to, 0);
    return this;
  }
  fromTo(target: any, fromProps: Record<string, any>, toProps: Record<string, any>, opts?: { dur?: number; ease?: any; lerp?: any; at?: number }): this {
    this.set(target, fromProps, opts && opts.at !== undefined ? { at: opts.at } : undefined);
    return this.to(target, toProps, opts);
  }
  repeat(count: number, fn: (i: number, t: TimelineBuilder) => void): this {
    const n = Math.max(0, Math.floor(Number(count) || 0));
    for (let i = 0; i < n; i++) fn(i, this);
    return this;
  }
  sfx(kind: string, opts?: { gain?: number; pitch?: number; pan?: number; at?: number }): this {
    const atSecs = Math.max(0, Number(opts && opts.at !== undefined ? opts.at : this.cursor) || 0);
    this.sfxEvents.push({
      kind: String(kind || "click"),
      atSecs,
      gain: opts?.gain,
      pitch: opts?.pitch,
      pan: opts?.pan,
    });
    return this;
  }
  sound(kind: any, opts?: any): this {
    if (typeof kind === "string") return this.sfx(kind, opts);
    return this;
  }
}

// ---- Synchronous 1080p Centered-Origin + Flexbox Layout ----
function isLayoutBox(n: Node): boolean {
  const k = n.kind;
  if (
    k === "layout" ||
    k === "rect" ||
    k === "circle" ||
    k === "polygon" ||
    k === "grid" ||
    k === "txt" ||
    k === "img" ||
    k === "canvas"
  ) {
    return true;
  }
  if (k === "node") {
    for (let i = 0; i < n.children.length; i++) {
      const ch = n.children[i];
      if (ch && ch.visible() && ch._parentTrack.get() === n && isLayoutBox(ch)) {
        return true;
      }
    }
  }
  return false;
}

function resolveDim(raw: any, parentSize: number): number | null {
  if (typeof raw === "number") return raw;
  if (typeof raw === "string" && raw.endsWith("%")) return parentSize >= 0 ? (parseFloat(raw) / 100) * parentSize : null;
  return null;
}

function measureIntrinsic(n: Node, parentW: number, parentH: number): [number, number] {
  const ew = resolveDim(n._rawWidth(), parentW);
  const eh = resolveDim(n._rawHeight(), parentH);
  if (ew !== null && eh !== null) return [ew, eh];
  if (n.kind === "txt") {
    const t = String((n as any).text() ?? "");
    const fs = Number((n as any).fontSize()) || 28;
    const lh = Number((n as any).lineHeight()) || fs * 1.4;
    const [tw, th] = measureMonoText(t, fs, lh);
    return [ew ?? Math.max(Number(n.minWidth()) || 0, tw), eh ?? Math.max(Number(n.minHeight()) || 0, th)];
  }
  const pad = toEdges(n.padding());
  const dir = String(n.direction() || "row");
  const isRow = dir === "row" || dir === "row-reverse";
  const gap = Number(n.gap()) || 0;
  const childParentW = ew !== null ? Math.max(0, ew - pad[1] - pad[3]) : -1;
  const childParentH = eh !== null ? Math.max(0, eh - pad[0] - pad[2]) : -1;
  let mainSum = 0, crossMax = 0, count = 0;
  for (const ch of n.children) {
    if (!ch.visible() || !isLayoutBox(ch) || ch.layout() === false || ch._parentTrack.get() !== n) continue;
    const m = toEdges(ch.margin());
    const [cw, chh] = measureIntrinsic(ch, childParentW, childParentH);
    if (isRow) {
      mainSum += cw + m[1] + m[3];
      if (chh + m[0] + m[2] > crossMax) crossMax = chh + m[0] + m[2];
    } else {
      mainSum += chh + m[0] + m[2];
      if (cw + m[1] + m[3] > crossMax) crossMax = cw + m[1] + m[3];
    }
    count++;
  }
  if (count > 1) mainSum += gap * (count - 1);
  const autoW = (isRow ? mainSum : crossMax) + pad[1] + pad[3];
  const autoH = (isRow ? crossMax : mainSum) + pad[0] + pad[2];
  return [
    ew ?? Math.max(Number(n.minWidth()) || 0, autoW),
    eh ?? Math.max(Number(n.minHeight()) || 0, autoH),
  ];
}

function layoutNode(n: Node, parentW: number, parentH: number, isFlexChild: boolean, fx = 0, fy = 0, fw = 0, fh = 0, inFlexContext = false) {
  if (!n.visible()) return;
  n._isFlexPlaced = isFlexChild;
  if (isFlexChild) {
    n._lx = fx; n._ly = fy; n._lw = fw; n._lh = fh;
  } else {
    const [mw, mh] = measureIntrinsic(n, parentW, parentH);
    n._lw = mw; n._lh = mh;
    const off = new Vector2(n.offset());
    n._lx = (Number(n.x()) || 0) - (off.x * mw) / 2;
    n._ly = (Number(n.y()) || 0) - (off.y * mh) / 2;
  }

  const hasFlex = isLayoutBox(n) && (n.layout() === true || (inFlexContext && n.layout() !== false && (n.kind === "layout" || n.kind === "rect")));
  const pad = toEdges(n.padding());
  const innerW = Math.max(0, n._lw - pad[1] - pad[3]);
  const innerH = Math.max(0, n._lh - pad[0] - pad[2]);
  const innerLeft = -n._lw / 2 + pad[3];
  const innerTop = -n._lh / 2 + pad[0];

  if (!hasFlex) {
    for (const ch of n.children) {
      if (ch._parentTrack.get() !== n) continue;
      layoutNode(ch, innerW, innerH, false, 0, 0, 0, 0, false);
    }
    return;
  }

  const flexKids: Node[] = [];
  for (const ch of n.children) {
    if (!ch.visible() || ch._parentTrack.get() !== n) continue;
    if (!isLayoutBox(ch) || ch.layout() === false) layoutNode(ch, n._lw, n._lh, false, 0, 0, 0, 0, false);
    else flexKids.push(ch);
  }
  if (flexKids.length === 0) return;

  const dir = String(n.direction() || "row");
  const isRow = dir === "row" || dir === "row-reverse";
  const reverse = dir === "row-reverse";
  const gap = Number(n.gap()) || 0;
  const mainAvail = isRow ? innerW : innerH;
  const crossAvail = isRow ? innerH : innerW;

  const items = flexKids.map((ch) => {
    const m = toEdges(ch.margin());
    const [mw, mh] = measureIntrinsic(ch, innerW, innerH);
    const grow = Number(ch.grow()) || 0;
    const mainDim = isRow ? resolveDim(ch._rawWidth(), innerW) : resolveDim(ch._rawHeight(), innerH);
    const crossDim = isRow ? resolveDim(ch._rawHeight(), innerH) : resolveDim(ch._rawWidth(), innerW);
    return {
      ch, m, grow,
      main: mainDim !== null ? mainDim : (grow > 0 ? 0 : (isRow ? mw : mh)),
      cross: crossDim !== null ? crossDim : (isRow ? mh : mw),
      hasCross: crossDim !== null,
    };
  });

  let totalFixed = gap * Math.max(0, items.length - 1);
  let totalGrow = 0;
  for (const it of items) {
    totalFixed += it.main + (isRow ? it.m[1] + it.m[3] : it.m[0] + it.m[2]);
    totalGrow += it.grow;
  }
  const overflow = totalFixed - mainAvail;
  if (overflow > 0 && mainAvail > 0) {
    let totalShrinkWeight = 0;
    for (const it of items) {
      const sh = it.ch.shrink();
      const sf = sh === null || sh === undefined ? 1 : Number(sh);
      if (sf > 0 && it.main > 0) totalShrinkWeight += sf * it.main;
    }
    if (totalShrinkWeight > 0) {
      for (const it of items) {
        const sh = it.ch.shrink();
        const sf = sh === null || sh === undefined ? 1 : Number(sh);
        if (sf > 0 && it.main > 0) {
          it.main = Math.max(0, it.main - overflow * ((sf * it.main) / totalShrinkWeight));
        }
      }
    }
  }
  const rem = Math.max(0, mainAvail - totalFixed);
  if (totalGrow > 0 && rem > 0) {
    for (const it of items) {
      if (it.grow > 0) it.main += rem * (it.grow / totalGrow);
    }
  }
  const leftover = totalGrow > 0 ? 0 : rem;
  const just = String(n.justifyContent() || "start");
  let cursor = 0;
  let stepGap = gap;
  if (just === "center") cursor = leftover / 2;
  else if (just === "end") cursor = leftover;
  else if (just === "space-between" || just === "between") {
    if (items.length > 1) stepGap = gap + leftover / (items.length - 1);
  }

  const ordered = reverse ? items.slice().reverse() : items;
  for (const it of ordered) {
    const align = String(it.ch.alignSelf() || n.alignItems() || "stretch");
    let cSize = it.cross;
    if (!it.hasCross && align === "stretch" && crossAvail > 0) {
      cSize = Math.max(0, crossAvail - (isRow ? it.m[0] + it.m[2] : it.m[1] + it.m[3]));
    }
    let cOff = 0;
    const cMarginStart = isRow ? it.m[0] : it.m[3];
    const cMarginEnd = isRow ? it.m[2] : it.m[1];
    if (align === "center") cOff = (crossAvail - cSize) / 2;
    else if (align === "end") cOff = crossAvail - cSize - cMarginEnd;
    else cOff = cMarginStart;

    const mStart = isRow ? it.m[3] : it.m[0];
    const mEnd = isRow ? it.m[1] : it.m[2];
    const cx = isRow ? innerLeft + cursor + mStart + it.main / 2 : innerLeft + cOff + cSize / 2;
    const cy = isRow ? innerTop + cOff + cSize / 2 : innerTop + cursor + mStart + it.main / 2;
    const w = isRow ? it.main : cSize;
    const h = isRow ? cSize : it.main;
    layoutNode(it.ch, n._lw, n._lh, true, cx, cy, w, h, true);
    cursor += mStart + it.main + mEnd + stepGap;
  }
}

// ---- Frame Serialization for Go Painter ----
function serializeNode(n: Node, depth: number, outOutline: any[] | null): any | null {
  if (!n.visible()) return null;
  const opacity = clamp(0, 1, Number(n.opacity()));
  if (opacity <= 0.002) return null;

  const sc = new Vector2(n.scale());
  if (Math.abs(sc.x) < 1e-4 || Math.abs(sc.y) < 1e-4) return null;
  const fillRaw = n.fill();
  let fillCss = "", radialGrad: any = null, linearGrad: any = null;
  if (fillRaw) {
    if (fillRaw.__vvLinear) { linearGrad = { angle: fillRaw.angle, stops: fillRaw.stops }; fillCss = fillRaw.css(); }
    else if (typeof fillRaw.css === "function") fillCss = fillRaw.css();
    else if (fillRaw.__vvRadial) radialGrad = { cx: fillRaw.cx, cy: fillRaw.cy, rx: fillRaw.rx, stops: fillRaw.stops };
    else if (Array.isArray(fillRaw)) {
      for (let i = 0; i < fillRaw.length; i++) {
        const entry = fillRaw[i];
        if (entry && entry.__vvRadial) radialGrad = { cx: entry.cx, cy: entry.cy, rx: entry.rx, stops: entry.stops };
        else if (entry && entry.__vvLinear) linearGrad = { angle: entry.angle, stops: entry.stops };
      }
    } else if (typeof fillRaw === "string") fillCss = fillRaw;
  }
  const strokeRaw = n.stroke();
  const strokeCss = strokeRaw && typeof strokeRaw.css === "function" ? strokeRaw.css() : (strokeRaw ? String(strokeRaw) : "");
  const rot = Number(n.rotation()) || 0;

  const dto: any = {
    kind: n.kind,
    x: n._lx, y: n._ly, w: n._lw, h: n._lh,
  };
  if (outOutline !== null) dto.id = n.id;
  if (opacity < 0.999) dto.opacity = opacity;
  if (Math.abs(sc.x - 1) > 1e-4) dto.scaleX = sc.x;
  if (Math.abs(sc.y - 1) > 1e-4) dto.scaleY = sc.y;
  if (Math.abs(rot) > 1e-4) dto.rotation = rot;
  const rotX = Number((n as any).rotateX ? (n as any).rotateX() : 0) || 0;
  const rotY = Number((n as any).rotateY ? (n as any).rotateY() : 0) || 0;
  if (Math.abs(rotX) > 1e-4) dto.rotateX = rotX;
  if (Math.abs(rotY) > 1e-4) dto.rotateY = rotY;
  if (Math.abs(rotX) > 1e-4 || Math.abs(rotY) > 1e-4) {
    dto.perspective = Number((n as any).perspective ? (n as any).perspective() : 1100) || 1100;
  }
  if (fillCss) dto.fill = fillCss;
  if (radialGrad) dto.radialGrad = radialGrad;
  if (linearGrad) dto.linearGrad = linearGrad;
  if (strokeCss) dto.stroke = strokeCss;
  const shRaw = n.shadow();
  if (shRaw) {
    const shArr = Array.isArray(shRaw) ? shRaw : [shRaw];
    const shadows: any[] = [];
    for (let i = 0; i < shArr.length; i++) {
      const s = shArr[i];
      if (!s || !s.color) continue;
      const off = Array.isArray(s.offset) ? s.offset : [0, 0];
      shadows.push({
        color: typeof s.color.css === "function" ? s.color.css() : String(s.color),
        blur: Number(s.blur) || 0,
        ox: Number(off[0]) || 0,
        oy: Number(off[1]) || 0,
      });
    }
    if (shadows.length > 0) dto.shadows = shadows;
  }
  const lw = Number(n.lineWidth()) || 0;
  if (lw > 0) dto.lineWidth = lw;
  if (n.strokeFirst()) dto.strokeFirst = true;
  const rad = toRadii(n.radius());
  if (rad[0] !== 0 || rad[1] !== 0 || rad[2] !== 0 || rad[3] !== 0) dto.radii = rad;
  if (n.clip()) dto.clip = true;
  const compOp = String(n.compositeOperation() || "source-over");
  if (compOp !== "source-over") dto.compOp = compOp;
  const rawFx = typeof (n as any).effect === "function" ? (n as any).effect() : null;
  if (rawFx) {
    const arr = Array.isArray(rawFx) ? rawFx : [rawFx];
    const fxList: any[] = [];
    for (let i = 0; i < arr.length; i++) {
      const item = typeof arr[i] === "function" ? arr[i]() : arr[i];
      if (!item || !item.kind) continue;
      if (item.kind === "shadow") {
        const off = Array.isArray(item.offset) ? item.offset : [0, 8];
        if (!dto.shadows) dto.shadows = [];
        dto.shadows.push({
          color: String(item.color || "rgba(0,0,0,0.28)"),
          blur: Number(item.blur) || 16,
          ox: Number(off[0]) || 0,
          oy: Number(off[1]) || 0,
        });
        continue;
      }
      const u: Record<string, any> = {};
      if (item.uniforms && typeof item.uniforms === "object") {
        for (const k of Object.keys(item.uniforms)) {
          const v = item.uniforms[k];
          u[k] = typeof v === "function" ? v() : v;
        }
      }
      fxList.push({
        kind: String(item.kind),
        amount: typeof item.amount === "function" ? Number(item.amount()) : Number(item.amount) || 0,
        radius: typeof item.radius === "function" ? Number(item.radius()) : Number(item.radius) || 0,
        threshold: typeof item.threshold === "function" ? Number(item.threshold()) : Number(item.threshold) || 0,
        angle: typeof item.angle === "function" ? Number(item.angle()) : Number(item.angle) || 0,
        color: item.color ? String(typeof item.color === "function" ? item.color() : item.color) : "",
        preset: item.preset ? String(item.preset) : "",
        msl: item.msl ? String(item.msl) : "",
        uniforms: Object.keys(u).length > 0 ? u : undefined,
      });
    }
    if (fxList.length > 0) dto.effects = fxList;
  }
  const rawMask = typeof (n as any).mask === "function" ? (n as any).mask() : null;
  if (rawMask && rawMask.__vvSceneNode) {
    layoutNode(rawMask, n._lw || __stageW, n._lh || __stageH);
    dto.mask = serializeNode(rawMask, depth + 1, null);
    dto.maskMode = String((n as any).maskMode ? (n as any).maskMode() : "alpha") || "alpha";
  }
  const sat = Number(n.saturate());
  if (Number.isFinite(sat) && sat < 0.999) dto.saturate = sat;

  const ld = n.lineDash();
  if (Array.isArray(ld) && ld.length >= 2) {
    dto.lineDash = ld;
    const doff = Number(n.lineDashOffset()) || 0;
    if (doff !== 0) dto.dashOffset = doff;
  }
  if (n.paperFlip() !== null) dto.paperFlip = n.paperFlip();

  if (n.kind === "polygon") dto.sides = Number((n as any).sides()) || 6;
  if (n.kind === "grid") dto.spacing = Number((n as any).spacing()) || 80;
  if (n.kind === "line") {
    dto.points = (n as Line).parsedPoints();
    dto.start = clamp(0, 1, Number((n as Curve).start()));
    dto.end = clamp(0, 1, Number((n as Curve).end()));
    dto.startOffset = Number((n as Curve).startOffset()) || 0;
    dto.endOffset = Number((n as Curve).endOffset()) || 0;
    dto.startArrow = !!(n as Curve).startArrow();
    dto.endArrow = !!(n as Curve).endArrow();
    dto.closed = !!(n as Curve).closed();
    dto.lineCap = String((n as Curve).lineCap() || "butt");
    dto.lineJoin = String((n as Curve).lineJoin() || "miter");
  } else if (n.kind === "ray") {
    const f = new Vector2(typeof (n as Ray).from() === "function" ? (n as Ray).from()() : (n as Ray).from());
    const t = new Vector2(typeof (n as Ray).to() === "function" ? (n as Ray).to()() : (n as Ray).to());
    dto.kind = "line";
    dto.points = [[f.x, f.y], [t.x, t.y]];
    dto.start = clamp(0, 1, Number((n as Curve).start()));
    dto.end = clamp(0, 1, Number((n as Curve).end()));
    dto.startOffset = Number((n as Curve).startOffset()) || 0;
    dto.endOffset = Number((n as Curve).endOffset()) || 0;
    dto.startArrow = !!(n as Curve).startArrow();
    dto.endArrow = !!(n as Curve).endArrow();
  } else if (n.kind === "cubicBezier") {
    const p0 = new Vector2((n as CubicBezier).p0()), p1 = new Vector2((n as CubicBezier).p1());
    const p2 = new Vector2((n as CubicBezier).p2()), p3 = new Vector2((n as CubicBezier).p3());
    dto.bezier = [p0.x, p0.y, p1.x, p1.y, p2.x, p2.y, p3.x, p3.y];
    dto.start = clamp(0, 1, Number((n as Curve).start()));
    dto.end = clamp(0, 1, Number((n as Curve).end()));
  } else if (n.kind === "path") {
    dto.d = String((n as Path).data() || "");
    dto.start = clamp(0, 1, Number((n as Curve).start()));
    dto.end = clamp(0, 1, Number((n as Curve).end()));
    dto.lineJoin = String((n as Curve).lineJoin() || "miter");
  } else if (n.kind === "txt") {
    dto.text = String((n as Txt).text() ?? "");
    dto.fontSize = Number((n as Txt).fontSize()) || 28;
    dto.fontWeight = Number((n as Txt).fontWeight()) || 700;
    dto.fontFamily = String((n as Txt).fontFamily() || "JetBrains Mono");
    dto.lineHeight = Number((n as Txt).lineHeight()) || 48;
    dto.textAlign = String((n as Txt).textAlign() || "left");
    const tw = n.textWrap();
    if (tw) dto.textWrap = String(tw);
  } else if (n.kind === "img") {
    dto.src = String((n as Img).src() || "");
    dto.smoothing = !!(n as Img).smoothing();
    const fit = String((n as Img).objectFit() || "contain");
    if (fit !== "contain") dto.fit = fit;
  } else if (n.kind === "canvas") {
    const cn = n as Canvas;
    if (cn.shaderKind) {
      dto.kind = "shader";
      dto.shaderKind = cn.shaderKind;
      dto.shaderData = typeof cn.shaderUniforms === "function" ? cn.shaderUniforms() : cn.shaderUniforms;
    } else if (cn.atlasProps) {
      dto.kind = "atlas";
      dto.atlas = typeof cn.atlasProps === "function" ? cn.atlasProps() : cn.atlasProps;
    } else if (cn.codeProps) {
      dto.kind = "codeFrags";
      dto.codeFrags = typeof cn.codeProps === "function" ? cn.codeProps() : cn.codeProps;
    } else if (cn.source) {
      if (typeof cn.sourceDrawFn === "function") cn.sourceDrawFn(useTime());
      const src = cn.source;
      const cw = n._lw || src.width || __stageW;
      const ch = n._lh || src.height || __stageH;
      dto.kind = "canvas2d";
      if (typeof src.src === "string" && typeof src._t === "number" && typeof src.seek === "function") {
        dto.drawCmds = [{ op: "video", imgSrc: src.src, videoTime: Number(src._t ?? 0), dx: 0, dy: 0, dw: cw, dh: ch }];
      } else if (typeof src._toSpec === "function") {
        dto.drawCmds = [{ op: "scene3d", scene3d: src._toSpec(cw, ch), dx: 0, dy: 0, dw: cw, dh: ch }];
      } else if (typeof src._id === "number" && src._id > 0 && !Array.isArray(src.cmds)) {
        dto.drawCmds = [{ op: "gpuTarget", gpuTargetId: src._id, dx: 0, dy: 0, dw: cw, dh: ch }];
      } else if (Array.isArray(src.cmds)) {
        const enc = (globalThis as any).__vvEncodeLayerDrawCmd;
        if (typeof enc === "function") {
          dto.drawCmds = [enc(src, 0, 0, cw, ch, 1, undefined, false)];
        } else {
          const sx = src.width > 0 ? cw / src.width : 1;
          const sy = src.height > 0 ? ch / src.height : 1;
          dto.drawCmds = [{ op: "group", group: { sx, sy, hasScale: sx !== 1 || sy !== 1 }, children: src.cmds }];
        }
      }
    } else if (typeof cn.canvasDrawFn === "function") {
      dto.kind = "canvas2d";
      dto.drawCmds = cn.canvasDrawFn(n._lw || __stageW, n._lh || __stageH);
    } else if (typeof cn.drawFn === "function") {
      dto.drawOps = cn.drawFn(n._lw, n._lh);
    }
  }

  if (outOutline !== null && depth > 0 && outOutline.length < 180) {
    outOutline.push({
      id: n.id, kind: dto.kind, depth: depth - 1,
      x: n._lx + __stageW / 2 - n._lw / 2,
      y: n._ly + __stageH / 2 - n._lh / 2,
      w: n._lw, h: n._lh, opacity, rotation: rot,
      fillHex: fillCss, summary: dto.text || "",
    });
  }

  if (n.children.length > 0) {
    const activeKids = n.children.filter((ch) => ch._parentTrack.get() === n);
    const sorted = activeKids.sort((a, b) => (Number(a.zIndex()) || 0) - (Number(b.zIndex()) || 0));
    const kids: any[] = [];
    for (const ch of sorted) {
      const ser = serializeNode(ch, depth + 1, outOutline);
      if (ser) kids.push(ser);
    }
    if (kids.length > 0) dto.children = kids;
  }
  return dto;
}

// ---- Scene & Reactive Project Builder ----
export function scene2d(
  opts: { name: string; meta?: string; cues?: Record<string, number>; seed?: number },
  setup: (ctx: { view: Rect; timeline: TimelineBuilder; random: Random }) => void,
) {
  return { __vvReactiveScene: true, opts, setup };
}

export function makeReactiveProject(cfg: {
  title: string;
  blurb?: string;
  canvas?: string;
  width?: number;
  height?: number;
  fps?: number;
  posterTime?: number;
  background?: string;
  fonts?: any[];
  audio?: any[];
  sfx?: any[];
  scenes: any[];
}) {
  const g = globalThis as any;
  const fpsVal = Number(cfg.fps) || (typeof g.__vvStageFPS === "number" && g.__vvStageFPS > 0 ? g.__vvStageFPS : 60);
  const stageW = Number(cfg.width) || (typeof g.__vvStageW === "number" && g.__vvStageW > 0 ? g.__vvStageW : 1920);
  const stageH = Number(cfg.height) || (typeof g.__vvStageH === "number" && g.__vvStageH > 0 ? g.__vvStageH : 1080);
  __setStageSize(stageW, stageH);

  const compiledScenes: any[] = [];
  const allSfx: any[] = Array.isArray(cfg.sfx) ? cfg.sfx.slice() : [];
  let cursorStart = 0;

  for (let i = 0; i < cfg.scenes.length; i++) {
    const def = cfg.scenes[i];
    if (!def || typeof def.setup !== "function") continue;
    let cues: Record<string, number> = Object.assign({}, def.opts.cues || {});
    let seed = def.opts.seed || 1;
    if (def.opts.meta) {
      const loaded = loadCues(def.opts.meta);
      cues = Object.assign(loaded.cues, cues);
      if (!def.opts.seed) seed = loaded.seed;
    }

    const view = new Rect({ id: "view-" + i, width: __stageW, height: __stageH, fill: "#000000" });
    const repeaters: { start: number; fn: (idx: number, t: TimelineBuilder) => void }[] = [];
    const tl = new TimelineBuilder(0, cues, repeaters, view);
    const random = new Random(seed);

    __setClock(true, 0, 0, 0, fpsVal);
    layoutNode(view, __stageW, __stageH, true, 0, 0, __stageW, __stageH);
    def.setup({ view, timeline: tl, random, cues });

    const dur = Math.max(0.01, tl.cursor, tl.maxCursor);
    const handoff = tl.handoff >= 0 ? tl.handoff : dur;

    for (const rep of repeaters) {
      let iter = 0;
      let cur = rep.start;
      while (cur < dur + 0.05 && iter < 400) {
        const sub = new TimelineBuilder(cur, cues, [], view, tl.sfxEvents);
        sub._syncNow();
        rep.fn(iter, sub);
        if (sub.cursor <= cur + 1e-4) break;
        cur = sub.cursor;
        iter++;
      }
    }
    __setClock(false, 0, 0, 0, fpsVal);

    const scName = def.name || def.opts?.name || ("scene-" + i);
    const start = cursorStart;
    for (let si = 0; si < tl.sfxEvents.length; si++) {
      const ev = tl.sfxEvents[si];
      allSfx.push({
        kind: ev.kind,
        atSecs: start + Math.max(0, Number(ev.atSecs) || 0),
        gain: ev.gain,
        pitch: ev.pitch,
        pan: ev.pan,
      });
    }
    const cuesArr = Object.keys(cues).map((k) => ({ name: k, atSecs: cues[k] }));
    compiledScenes.push({
      id: "sc-" + i + "-" + scName,
      name: scName,
      start,
      duration: dur,
      handoff,
      previousOnTop: !!(tl.transitionIn && tl.transitionIn.previousOnTop),
      view,
      cues: cuesArr,
      _raw: def,
    });
    const handoffQuantized = Math.ceil(handoff * fpsVal - 1e-9) / fpsVal;
    cursorStart = start + handoffQuantized;
  }

  let totalDur = 0.01;
  for (const sc of compiledScenes) if (sc.start + sc.duration > totalDur) totalDur = sc.start + sc.duration;
  (globalThis as any).__vvEvalFrame = function(tSecs: number, wantOutline = false) {
    const active: any[] = [];
    for (let i = 0; i < compiledScenes.length; i++) {
      const sc = compiledScenes[i];
      if (tSecs >= sc.start - 1e-4 && tSecs <= sc.start + sc.duration + 1e-4) active.push(sc);
    }
    if (active.length === 2 && active[1].previousOnTop) { const tmp = active[0]; active[0] = active[1]; active[1] = tmp; }
    const layers: any[] = [];
    const outline: any[] | null = wantOutline ? [] : null;
    (globalThis as any).__vvInFrameEval = true;
    try {
      for (const sc of active) {
        const localT = clamp(0, sc.duration, tSecs - sc.start);
        __setClock(false, localT, localT, localT, fpsVal);
        layoutNode(sc.view, __stageW, __stageH, true, 0, 0, __stageW, __stageH);
        const root = serializeNode(sc.view, 0, outline);
        if (root) layers.push({ sceneId: sc.id, localT, root });
      }
    } finally { (globalThis as any).__vvInFrameEval = false; }
    return wantOutline
      ? { tSecs, width: __stageW, height: __stageH, layers, outline }
      : { tSecs, width: __stageW, height: __stageH, layers };
  };

  return {
    reactive: true,
    title: cfg.title || "Untitled Motion",
    blurb: cfg.blurb || "",
    canvas: cfg.canvas || "",
    width: __stageW,
    height: __stageH,
    fps: fpsVal,
    posterTime: cfg.posterTime !== undefined ? cfg.posterTime : (typeof g.__vvStagePoster === "number" && g.__vvStagePoster > 0 ? g.__vvStagePoster : 1.0),
    background: cfg.background || "#050404",
    duration: totalDur,
    fonts: cfg.fonts || [],
    audio: cfg.audio || [],
    sfx: allSfx,
    scenes: compiledScenes.map((sc) => ({
      id: sc.id, name: sc.name, start: sc.start, duration: sc.duration, cues: sc.cues,
      setup: sc._raw.setup, opts: sc._raw.opts, width: sc._raw.width, height: sc._raw.height, seconds: sc._raw.seconds,
    })),
  };
}
