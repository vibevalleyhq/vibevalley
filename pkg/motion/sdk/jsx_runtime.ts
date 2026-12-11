export const __Fragment = Symbol("vv.Fragment");

function flattenKids(raw: any[], out: any[]) {
  for (let i = 0; i < raw.length; i++) {
    const c = raw[i];
    if (c == null || c === false || c === true) continue;
    if (Array.isArray(c)) {
      flattenKids(c, out);
    } else if (typeof c === "string" || typeof c === "number") {
      out.push({ __vvText: true, text: String(c) });
    } else if (c && c.__vvFragment) {
      flattenKids(c.children || [], out);
    } else if (typeof c === "function" || (c && (c.__vvNode || c.__vvSceneNode || c.__vv3D || c.__vvAudio))) {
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
  return { __vvNode: true, kind: String(tag), props: props || {}, children: flat };
}
