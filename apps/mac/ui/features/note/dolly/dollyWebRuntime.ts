import { z } from "zod";

import { tone } from "../../../design/tone";
import { withPolicy } from "../frame";

export interface DollyTimelineMarker {
  readonly timeSecs: number;
  readonly label: string;
}

export interface DollyRuntimeBuildOptions {
  readonly source: string;
  readonly title?: string | undefined;
  readonly durationSecs?: number | undefined;
  readonly initialTimeSecs?: number | undefined;
  readonly autoplay?: boolean | undefined;
  readonly loop?: boolean | undefined;
  readonly dark: boolean;
}

export interface DollyRuntimeBuildResult {
  readonly html: string;
  readonly valid: boolean;
  readonly error?: string | undefined;
  readonly durationSecs: number;
  readonly markers: readonly DollyTimelineMarker[];
}

export interface DollyTemplateDef {
  readonly key: "flow" | "spring" | "svgDraw";
  readonly labelKey: "web.note.dolly.templateFlow" | "web.note.dolly.templateSpring" | "web.note.dolly.templateSvgDraw";
  readonly durationSecs: number;
  readonly source: string;
}

export const DOLLY_TEMPLATES: readonly DollyTemplateDef[] = [
  {
    key: "flow",
    labelKey: "web.note.dolly.templateFlow",
    durationSecs: 3,
    source: JSON.stringify(
      {
        version: 1,
        width: 640,
        height: 220,
        duration: 3,
        root: {
          kind: "layout",
          direction: "row",
          gap: 20,
          padding: 28,
          align: "center",
          justify: "center",
          children: [
            {
              id: "ingress",
              kind: "rect",
              width: 148,
              height: 68,
              radius: 10,
              fill: "var(--vv-surface)",
              stroke: "var(--vv-line)",
              label: "Ingress",
              opacity: {
                keyframes: [
                  { t: 0, value: 0.4, ease: "easeOutBack" },
                  { t: 0.7, value: 1 },
                ],
              },
            },
            {
              id: "wire1",
              kind: "line",
              x1: 0,
              y1: 0,
              x2: 44,
              y2: 0,
              stroke: "var(--vv-accent)",
              strokeWidth: 2.5,
              start: 0,
              end: {
                keyframes: [
                  { t: 0.3, value: 0 },
                  { t: 1.3, value: 1, ease: "easeInOutCubic" },
                ],
              },
            },
            {
              id: "core",
              kind: "rect",
              width: 152,
              height: 68,
              radius: 10,
              fill: "var(--vv-ok-soft)",
              stroke: "var(--vv-accent)",
              label: "Dolly 2D",
              scale: { spring: { mass: 1, stiffness: 190, damping: 16, from: 0.84, to: 1, delay: 0.4 } },
            },
            {
              id: "wire2",
              kind: "line",
              x1: 0,
              y1: 0,
              x2: 44,
              y2: 0,
              stroke: "var(--vv-accent)",
              strokeWidth: 2.5,
              start: 0,
              end: {
                keyframes: [
                  { t: 1.2, value: 0 },
                  { t: 2.2, value: 1, ease: "easeInOutCubic" },
                ],
              },
            },
            {
              id: "svgOut",
              kind: "rect",
              width: 140,
              height: 68,
              radius: 10,
              fill: "var(--vv-warn-soft)",
              stroke: "var(--vv-wheat)",
              label: "SVG Frame",
              opacity: {
                keyframes: [
                  { t: 1.6, value: 0.35 },
                  { t: 2.4, value: 1 },
                ],
              },
            },
          ],
        },
      },
      null,
      2,
    ),
  },
  {
    key: "spring",
    labelKey: "web.note.dolly.templateSpring",
    durationSecs: 2.5,
    source: `scene(({ Layout, Rect, Txt, useTime, spring }) => {
  const t = useTime();
  const s1 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.05 }, t);
  const s2 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.25 }, t);
  const s3 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.45 }, t);
  return Layout({
    direction: "row",
    gap: 18,
    padding: 28,
    align: "center",
    justify: "center",
    children: [
      Rect({ width: 150, height: 84, radius: 12, scale: s1, fill: "var(--vv-surface)", stroke: "var(--vv-line)", label: "Spring A" }),
      Rect({ width: 150, height: 84, radius: 12, scale: s2, fill: "var(--vv-warn-soft)", stroke: "var(--vv-wheat)", label: "Spring B" }),
      Rect({ width: 150, height: 84, radius: 12, scale: s3, fill: "var(--vv-ok-soft)", stroke: "var(--vv-accent)", label: "Spring C" }),
    ],
  });
});`,
  },
  {
    key: "svgDraw",
    labelKey: "web.note.dolly.templateSvgDraw",
    durationSecs: 3,
    source: JSON.stringify(
      {
        version: 1,
        width: 640,
        height: 220,
        duration: 3,
        root: {
          kind: "node",
          children: [
            {
              id: "badge",
              kind: "txt",
              x: 32,
              y: 26,
              fontSize: 13,
              fontWeight: "600",
              text: "Vector Stroke Drawing (pathLength=1000)",
            },
            {
              id: "diagram",
              kind: "svg",
              x: 40,
              y: 44,
              width: 320,
              height: 140,
              start: 0,
              end: {
                keyframes: [
                  { t: 0.1, value: 0 },
                  { t: 2.2, value: 1, ease: "easeInOutCubic" },
                ],
              },
              markup:
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 140"><rect x="10" y="34" width="92" height="58" rx="10" fill="none" stroke="var(--vv-line)" stroke-width="2.5"/><circle cx="164" cy="63" r="24" fill="none" stroke="var(--vv-accent)" stroke-width="2.5"/><path d="M 102 63 L 140 63 M 188 63 L 228 63" fill="none" stroke="var(--vv-water)" stroke-width="2.5"/><rect x="228" y="34" width="80" height="58" rx="10" fill="none" stroke="var(--vv-leaf)" stroke-width="2.5"/></svg>',
            },
            {
              id: "bezier",
              kind: "cubicBezier",
              p0: [385, 160],
              p1: [440, 48],
              p2: [520, 196],
              p3: [596, 86],
              stroke: "var(--vv-wheat)",
              strokeWidth: 3,
              start: 0,
              end: {
                keyframes: [
                  { t: 0.4, value: 0 },
                  { t: 2.6, value: 1, ease: "easeOutBack" },
                ],
              },
            },
          ],
        },
      },
      null,
      2,
    ),
  },
];

const FORBIDDEN_SUBSTRINGS: readonly string[] = [
  "node3d",
  "camera3d",
  "dolly3d",
  "dolly-3d",
  "dolly-raster",
  "metalshader",
  "metal_shader",
  "postprocess",
  "post_process",
  "videotoolbox",
  "video_toolbox",
  ".metal",
];

const FORBIDDEN_WORD_PATTERNS: readonly { readonly token: string; readonly regex: RegExp }[] = [
  { token: "mesh", regex: /(?:^|[^a-z0-9_])mesh(?:$|[^a-z0-9_])/iu },
  { token: "metal", regex: /(?:^|[^a-z0-9_])metal(?:$|[^a-z0-9_])/iu },
  { token: "3d", regex: /(?:^|[^a-z0-9_#])3d(?:$|[^a-z0-9_])/iu },
];

/** Rejects 3D and Metal constructs that fall outside the 2D + SVG Dolly subset. */
export function detectUnsupportedDollyConstruct(source: string): string | undefined {
  const lower = source.toLowerCase();
  for (const pat of FORBIDDEN_SUBSTRINGS) {
    if (lower.includes(pat)) return pat;
  }
  for (const item of FORBIDDEN_WORD_PATTERNS) {
    if (item.regex.test(source)) return item.token;
  }
  return undefined;
}

const KeyframeMetadataSchema = z.object({
  t: z.number(),
});

const SceneMetadataSchema = z.looseObject({
  duration: z.number().positive().optional(),
});

function collectMarkersFromUnknown(val: unknown, markers: DollyTimelineMarker[]): void {
  if (val === null || val === undefined || typeof val !== "object") return;
  if (Array.isArray(val)) {
    for (const item of val) collectMarkersFromUnknown(item, markers);
    return;
  }
  const kf = KeyframeMetadataSchema.safeParse(val);
  if (kf.success) {
    const t = Math.max(0, Math.round(kf.data.t * 100) / 100);
    if (!markers.some((m) => Math.abs(m.timeSecs - t) < 0.01)) {
      markers.push({ timeSecs: t, label: `${t}s` });
    }
  }
  for (const child of Object.values(val)) {
    collectMarkersFromUnknown(child, markers);
  }
}

function escapeHtml(raw: string): string {
  return raw.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
}

function safeJsonEmbed(data: unknown): string {
  return JSON.stringify(data).replaceAll("<", "\\u003c").replaceAll("\u2028", "\\u2028").replaceAll("\u2029", "\\u2029");
}

interface DollyPalette {
  readonly bg: string;
  readonly surface: string;
  readonly ink: string;
  readonly line: string;
  readonly accent: string;
  readonly leaf: string;
  readonly wheat: string;
  readonly berry: string;
  readonly water: string;
  readonly okSoft: string;
  readonly warnSoft: string;
  readonly badSoft: string;
}

function resolvePalette(dark: boolean): DollyPalette {
  return {
    bg: tone(dark ? "bark-950" : "page"),
    surface: tone(dark ? "bark-900" : "side"),
    ink: tone(dark ? "paper" : "ink"),
    line: tone(dark ? "bark-400" : "bark-500"),
    accent: tone(dark ? "leaf-500" : "accent"),
    leaf: tone(dark ? "leaf-300" : "leaf"),
    wheat: tone("wheat"),
    berry: tone("berry"),
    water: tone("water"),
    okSoft: tone(dark ? "bark-800" : "ok-soft"),
    warnSoft: tone(dark ? "bark-800" : "warn-soft"),
    badSoft: tone(dark ? "bark-800" : "bad-soft"),
  };
}

function buildCssVarsBlock(pal: DollyPalette, dark: boolean): string {
  return `:root{color-scheme:${dark ? "dark" : "light"};--vv-page:${pal.bg};--vv-surface:${pal.surface};--vv-ink:${pal.ink};--vv-line:${pal.line};--vv-accent:${pal.accent};--vv-leaf:${pal.leaf};--vv-wheat:${pal.wheat};--vv-berry:${pal.berry};--vv-water:${pal.water};--vv-ok-soft:${pal.okSoft};--vv-warn-soft:${pal.warnSoft};--vv-bad-soft:${pal.badSoft};}`;
}

function buildErrorHtml(message: string, dark: boolean): string {
  const pal = resolvePalette(dark);
  return withPolicy(
    `<!doctype html><html><head><meta charset="utf-8"/></head><body style="margin:0;padding:16px;background:${pal.bg};color:${pal.ink};font-family:'PingFang SC','SF Pro Text',sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;box-sizing:border-box;"><div style="border:1px solid ${pal.berry};border-radius:8px;padding:12px 14px;max-width:520px;font-size:12px;line-height:1.5;"><strong style="color:${pal.berry};display:block;margin-bottom:4px;">Dolly 2D Guard</strong>${escapeHtml(message)}</div></body></html>`,
  );
}

// Compact self-contained 2D + SVG browser runtime (< 7 KB) for incognito WebView.
const EMBEDDED_RUNTIME_JS = `(()=>{const C=JSON.parse(document.getElementById("dolly-cfg").textContent);const NS="http://www.w3.org/2000/svg";const rootEl=document.getElementById("stage");
const cl=(v,a,b)=>Math.min(b,Math.max(a,v));
const ease=(k,u)=>{u=cl(u,0,1);if(k==="easeInOutCubic")return u<.5?4*u*u*u:1-Math.pow(-2*u+2,3)/2;if(k==="easeOutBack"){const c=1.70158;return 1+(c+1)*Math.pow(u-1,3)+c*Math.pow(u-1,2)}return u};
const spring=(p,t)=>{const T=t===undefined?st.t:Math.max(0,t),d=Math.max(0,p.delay||0);if(T<=d)return p.from;const dt=T-d,m=Math.max(.001,p.mass||1),k=Math.max(.001,p.stiffness||180),c=Math.max(0,p.damping||18),x0=p.from-p.to;if(Math.abs(x0)<1e-9)return p.to;const w0=Math.sqrt(k/m),z=c/(2*Math.sqrt(k*m));let dx=0;if(z<1-1e-6){const wd=w0*Math.sqrt(1-z*z);dx=Math.exp(-z*w0*dt)*x0*(Math.cos(wd*dt)+(z*w0/wd)*Math.sin(wd*dt))}else if(Math.abs(z-1)<=1e-6){dx=Math.exp(-w0*dt)*x0*(1+w0*dt)}else{const s=w0*Math.sqrt(z*z-1),r1=-w0*z+s,r2=-w0*z-s;dx=(r2*x0/(r2-r1))*Math.exp(r1*dt)+(-r1*x0/(r2-r1))*Math.exp(r2*dt)}return p.to+dx};
const kf=(list,t)=>{if(!list||!list.length)return 0;const s=list.slice().sort((a,b)=>a.t-b.t);if(t<=s[0].t)return s[0].value;if(t>=s[s.length-1].t)return s[s.length-1].value;for(let i=0;i<s.length-1;i++){const a=s[i],b=s[i+1];if(t>=a.t&&t<=b.t){const d=b.t-a.t;return d<=1e-9?b.value:a.value+(b.value-a.value)*ease(a.ease,((t-a.t)/d))}}return s[s.length-1].value};
const ev=(v,t)=>typeof v==="number"?v:v&&typeof v==="object"?(v.spring?spring(v.spring,t):Array.isArray(v.keyframes)?kf(v.keyframes,t):Array.isArray(v)?kf(v,t):0):0;
const pad=(p)=>typeof p==="number"?[p,p,p,p]:Array.isArray(p)?(p.length===2?[p[0],p[1],p[0],p[1]]:[p[0]||0,p[1]||0,p[2]||0,p[3]||0]):p&&typeof p==="object"?[p.top||0,p.right||0,p.bottom||0,p.left||0]:[0,0,0,0];
const meas=(n,t)=>{if(!n)return[0,0];if(n.kind==="rect"||n.kind==="img")return[n.width||120,n.height||64];if(n.kind==="circle"){const r=Math.max(0,ev(n.radius??n.r??24,t));return[r*2,r*2]}if(n.kind==="line")return[Math.max(1,Math.abs(ev(n.x2??120,t)-ev(n.x1??0,t))),Math.max(1,Math.abs(ev(n.y2??0,t)-ev(n.y1??0,t)))];if(n.kind==="txt"){const fs=ev(n.fontSize??14,t);return[Math.max(fs,(n.text||"").length*fs*.6),fs*1.35]}if(n.kind==="svg")return[n.width||160,n.height||100];if(n.kind==="layout"){const[pt,pr,pb,pl]=pad(n.padding),g=n.gap||0,row=(n.direction||"row")==="row";let sm=0,mc=0;(n.children||[]).forEach((c,i)=>{const[cw,ch]=meas(c,t);sm+=(row?cw:ch)+(i?g:0);mc=Math.max(mc,row?ch:cw)});return[n.width||(row?sm+pl+pr:mc+pl+pr),n.height||(row?mc+pt+pb:sm+pt+pb)]}return[n.width||120,n.height||64]};
const flex=(n,aw,ah,t)=>{const[pt,pr,pb,pl]=pad(n.padding),iw=Math.max(0,(n.width||aw)-pl-pr),ih=Math.max(0,(n.height||ah)-pt-pb),ch=n.children||[],row=(n.direction||"row")==="row",g=n.gap||0,sz=ch.map(c=>meas(c,t));const ma=row?iw:ih,ca=row?ih:iw,cm=sz.reduce((a,s,i)=>a+(row?s[0]:s[1])+(i?g:0),0),ex=Math.max(0,ma-cm);let cur=0,sg=g;if(n.justify==="center")cur=ex*.5;else if(n.justify==="end")cur=ex;else if(n.justify==="space-between"||n.justify==="spaceBetween"){sg=ch.length>1?g+ex/(ch.length-1):g}else if(n.justify==="space-around"||n.justify==="spaceAround"){const sl=ex/Math.max(1,ch.length);cur=sl*.5;sg=g+sl}return sz.map(([cw,chh])=>{const ms=row?cw:chh,cs=n.align==="stretch"?Math.max(ca,row?chh:cw):(row?chh:cw);const cp=n.align==="center"?(ca-cs)*.5:n.align==="end"?ca-cs:0;const b=row?{x:pl+cur,y:pt+cp,w:ms,h:cs}:{x:pl+cp,y:pt+cur,w:cs,h:ms};cur+=ms+sg;return b})};
const el=(tag,attrs)=>{const e=document.createElementNS(NS,tag);for(const k in attrs)if(attrs[k]!==undefined&&attrs[k]!==null)e.setAttribute(k,String(attrs[k]));return e};
const prog=(a,s,e)=>{s=cl(s,0,1);e=cl(e,s,1);if(s<=1e-6&&e>=1-1e-6)return;a.pathLength=1000;if(s<=1e-6){a["stroke-dasharray"]="1000 1000";a["stroke-dashoffset"]=((1-e)*1000).toFixed(2)}else{a["stroke-dasharray"]=((e-s)*1000).toFixed(2)+" 1000";a["stroke-dashoffset"]=(-s*1000).toFixed(2)}};
const th=C.theme;
const st={t:cl(C.initialTimeSecs,0,C.durationSecs),playing:C.autoplay,rate:1,loop:C.loop,dur:C.durationSecs,raf:0,last:0,sent:0};
const useTime=(v)=>v===undefined?st.t:Math.max(0,v);
const mk=(kind)=>(p={})=>Object.assign({kind},p);
const api={Layout:mk("layout"),Node:mk("node"),Rect:mk("rect"),Circle:mk("circle"),Line:mk("line"),Path:mk("path"),CubicBezier:mk("cubicBezier"),Txt:mk("txt"),Img:mk("img"),svg:(markup,p={})=>Object.assign({kind:"svg",markup},p),useTime,spring,linear:(u)=>ease("linear",u),easeInOutCubic:(u)=>ease("easeInOutCubic",u),easeOutBack:(u)=>ease("easeOutBack",u)};
let scriptFn=null;if(C.kind==="script"){let captured=null;const scene=(fn)=>{captured=fn};try{new Function("scene",C.source)(scene);scriptFn=captured}catch(err){rootEl.textContent=String(err)}}
const render=(t)=>{const spec=C.kind==="json"?C.spec:{width:640,height:220,root:scriptFn?scriptFn(api):{kind:"txt",x:24,y:40,text:"Empty scene"}};const W=spec.width||640,H=spec.height||220;const svg=el("svg",{viewBox:"0 0 "+W+" "+H,width:"100%",height:"100%"});const defs=el("defs",{});svg.appendChild(defs);let seq=0;
const paint=(p,fb)=>{if(!p)return fb;if(typeof p==="string")return p;const gid=p.id||("g"+(++seq)),g=el(p.kind==="radialGradient"?"radialGradient":"linearGradient",p.kind==="radialGradient"?{id:gid,cx:p.cx??.5,cy:p.cy??.5,r:p.r??.5}:{id:gid,x1:p.x1??0,y1:p.y1??0,x2:p.x2??1,y2:p.y2??0});(p.stops||[]).forEach(s=>g.appendChild(el("stop",{offset:(s.offset*100)+"%","stop-color":s.color,"stop-opacity":s.opacity??1})));defs.appendChild(g);return"url(#"+gid+")"};
const draw=(n,aw,ah,px,py,ow,oh)=>{if(!n)return el("g",{});const x=(px||0)+ev(n.x??0,t),y=(py||0)+ev(n.y??0,t),sc=ev(n.scale??1,t),sx=ev(n.scaleX??sc,t),sy=ev(n.scaleY??sc,t),rot=ev(n.rotation??0,t),op=cl(ev(n.opacity??1,t),0,1);const[mw,mh]=ow!==undefined?[ow,oh]:meas(n,t);const tf=[];if(x||y)tf.push("translate("+x.toFixed(2)+","+y.toFixed(2)+")");if(rot)tf.push("rotate("+rot.toFixed(2)+","+(mw/2).toFixed(2)+","+(mh/2).toFixed(2)+")");if(sx!==1||sy!==1)tf.push("scale("+sx.toFixed(4)+","+sy.toFixed(4)+")");const ga={};if(tf.length)ga.transform=tf.join(" ");if(op<1)ga.opacity=op.toFixed(3);if(n.mask)ga.mask="url(#"+n.mask+")";if(n.shadows&&n.shadows.length){const fid="sh"+(++seq),f=el("filter",{id:fid,x:"-35%",y:"-35%",width:"170%",height:"170%"});n.shadows.forEach((s)=>{f.appendChild(el("feDropShadow",{dx:s.dx||0,dy:s.dy??4,stdDeviation:((s.blur??8)*.5).toFixed(2),"flood-color":s.color||th.ink,"flood-opacity":s.opacity??.2}))});defs.appendChild(f);ga.filter="url(#"+fid+")"}
const g=el("g",ga);
if(n.kind==="node"){(n.children||[]).forEach(c=>g.appendChild(draw(c,mw,mh,0,0)));return g}
if(n.kind==="layout"){const bx=flex(n,aw,ah,t);(n.children||[]).forEach((c,i)=>g.appendChild(draw(c,bx[i].w,bx[i].h,bx[i].x,bx[i].y,bx[i].w,bx[i].h)));return g}
if(n.kind==="rect"){const w=ow??n.width??120,h=oh??n.height??64;g.appendChild(el("rect",{x:0,y:0,width:w,height:h,rx:ev(n.radius??0,t),fill:paint(n.fill,th.surface),stroke:paint(n.stroke,th.line),"stroke-width":ev(n.strokeWidth??1.5,t)}));if(n.label){const tx=el("text",{x:w/2,y:h/2,"text-anchor":"middle","dominant-baseline":"central","font-family":"'PingFang SC','SF Pro Text',sans-serif","font-size":13,"font-weight":600,fill:th.ink});tx.textContent=n.label;g.appendChild(tx)}return g}
if(n.kind==="circle"){const r=Math.max(0,ev(n.radius??n.r??24,t));g.appendChild(el("circle",{cx:ev(n.cx??r,t),cy:ev(n.cy??r,t),r,fill:paint(n.fill,th.surface),stroke:paint(n.stroke,th.line),"stroke-width":ev(n.strokeWidth??1.5,t)}));return g}
if(n.kind==="line"){const a={x1:ev(n.x1??0,t),y1:ev(n.y1??0,t),x2:ev(n.x2??120,t),y2:ev(n.y2??0,t),stroke:paint(n.stroke,th.accent),"stroke-width":ev(n.strokeWidth??2,t),"stroke-linecap":"round"};prog(a,ev(n.start??0,t),ev(n.end??1,t));g.appendChild(el("line",a));return g}
if(n.kind==="path"||n.kind==="cubicBezier"){const d=n.kind==="path"?(n.d||""):("M "+n.p0[0]+" "+n.p0[1]+" C "+n.p1[0]+" "+n.p1[1]+", "+n.p2[0]+" "+n.p2[1]+", "+n.p3[0]+" "+n.p3[1]);const a={d,fill:paint(n.fill,"none"),stroke:paint(n.stroke,th.accent),"stroke-width":ev(n.strokeWidth??2,t),"stroke-linecap":"round"};prog(a,ev(n.start??0,t),ev(n.end??1,t));g.appendChild(el("path",a));return g}
if(n.kind==="txt"){const fs=ev(n.fontSize??14,t),tx=el("text",{x:0,y:fs,"font-family":"'PingFang SC','SF Pro Text',sans-serif","font-size":fs,"font-weight":n.fontWeight||500,fill:paint(n.fill,th.ink)});tx.textContent=n.text||"";g.appendChild(tx);return g}
if(n.kind==="svg"){try{const doc=new DOMParser().parseFromString(n.markup||"","image/svg+xml"),se=doc.documentElement,vb=(se.getAttribute("viewBox")||"0 0 160 100").trim().split(/[\\s,]+/).map(Number),vw=vb[2]||160,vh=vb[3]||100,tw=n.width||vw,thh=n.height||vh,ig=el("g",{transform:"scale("+(tw/vw).toFixed(4)+","+(thh/vh).toFixed(4)+")"});const ds=ev(n.start??0,t),de=ev(n.end??1,t);const walk=(node,p)=>{for(const ch of node.children){const tag=ch.tagName.toLowerCase();if(tag==="g"){const cg=el("g",{transform:ch.getAttribute("transform")||undefined});p.appendChild(cg);walk(ch,cg)}else if(tag==="path"||tag==="rect"||tag==="circle"||tag==="line"){const a={};for(const at of ch.attributes)a[at.name]=at.value;prog(a,ds,de);p.appendChild(el(tag,a))}}};walk(se,ig);g.appendChild(ig)}catch{}return g}
return g};
(spec.gradients||[]).forEach(gr=>paint(gr,th.surface));svg.appendChild(el("rect",{x:0,y:0,width:W,height:H,fill:spec.background||th.bg}));svg.appendChild(draw(spec.root,W,H,0,0));rootEl.replaceChildren(svg)};
const notify=(force)=>{const now=performance.now();if(!force&&now-st.sent<65)return;st.sent=now;try{if(window.nsh&&window.nsh.postMessage)window.nsh.postMessage(JSON.stringify({type:"dolly:time",time:st.t,playing:st.playing,duration:st.dur}))}catch{}};
const tick=(now)=>{if(!st.playing)return;if(!st.last)st.last=now;const dt=(now-st.last)/1000*st.rate;st.last=now;st.t+=dt;if(st.t>=st.dur){if(st.loop)st.t=st.t%st.dur;else{st.t=st.dur;st.playing=false}}render(st.t);notify(false);if(st.playing)st.raf=requestAnimationFrame(tick);else notify(true)};
const ctl={seek:(t)=>{st.t=cl(Number(t)||0,0,st.dur);render(st.t);notify(true)},setPlaying:(b)=>{st.playing=Boolean(b);st.last=0;cancelAnimationFrame(st.raf);if(st.playing){if(st.t>=st.dur)st.t=0;st.raf=requestAnimationFrame(tick)}else{render(st.t);notify(true)}},setRate:(r)=>{st.rate=cl(Number(r)||1,.25,4)},setLoop:(b)=>{st.loop=Boolean(b)},replay:()=>{st.t=0;ctl.setPlaying(true)},getState:()=>({time:st.t,playing:st.playing,rate:st.rate,loop:st.loop,duration:st.dur})};
window.__dollyControl=ctl;window.addEventListener("message",(e)=>{try{const d=typeof e.data==="string"?JSON.parse(e.data):e.data;if(!d||d.type!=="dolly:control")return;if(d.action==="seek")ctl.seek(d.time);else if(d.action==="setPlaying")ctl.setPlaying(d.playing);else if(d.action==="setRate")ctl.setRate(d.rate);else if(d.action==="setLoop")ctl.setLoop(d.loop);else if(d.action==="replay")ctl.replay()}catch{}});
render(st.t);notify(true);if(st.playing)st.raf=requestAnimationFrame(tick);})();`;

/** Builds the strict-CSP incognito HTML runtime document for a Dolly 2D + SVG scene. */
export function buildDollyWebViewHtml(options: DollyRuntimeBuildOptions): DollyRuntimeBuildResult {
  const trimmed = options.source.trim();
  const fallbackDuration = options.durationSecs !== undefined && options.durationSecs > 0 ? options.durationSecs : 3;
  if (!trimmed) {
    return {
      html: buildErrorHtml("Scene source is empty.", options.dark),
      valid: false,
      error: "Scene source is empty.",
      durationSecs: fallbackDuration,
      markers: [],
    };
  }

  const blocked = detectUnsupportedDollyConstruct(trimmed);
  if (blocked !== undefined) {
    const err = `Unsupported 3D/Metal construct "${blocked}" blocked by 2D + SVG subset guard.`;
    return {
      html: buildErrorHtml(err, options.dark),
      valid: false,
      error: err,
      durationSecs: fallbackDuration,
      markers: [],
    };
  }

  const palette = resolvePalette(options.dark);
  const markers: DollyTimelineMarker[] = [];
  let durationSecs = fallbackDuration;
  let configPayload:
    | {
        readonly kind: "json";
        readonly spec: unknown;
        readonly theme: DollyPalette;
        readonly durationSecs: number;
        readonly initialTimeSecs: number;
        readonly autoplay: boolean;
        readonly loop: boolean;
      }
    | {
        readonly kind: "script";
        readonly source: string;
        readonly theme: DollyPalette;
        readonly durationSecs: number;
        readonly initialTimeSecs: number;
        readonly autoplay: boolean;
        readonly loop: boolean;
      };

  if (trimmed.startsWith("{")) {
    let parsedJson: unknown;
    try {
      parsedJson = JSON.parse(trimmed);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Invalid JSON syntax";
      return {
        html: buildErrorHtml(msg, options.dark),
        valid: false,
        error: msg,
        durationSecs: fallbackDuration,
        markers: [],
      };
    }
    const meta = SceneMetadataSchema.safeParse(parsedJson);
    if (!meta.success) {
      const msg = "Invalid Dolly 2D JSON scene object.";
      return {
        html: buildErrorHtml(msg, options.dark),
        valid: false,
        error: msg,
        durationSecs: fallbackDuration,
        markers: [],
      };
    }
    if (options.durationSecs === undefined && meta.data.duration !== undefined) {
      durationSecs = meta.data.duration;
    }
    collectMarkersFromUnknown(parsedJson, markers);
    const sortedMarkers = markers.toSorted((a, b) => a.timeSecs - b.timeSecs);
    markers.splice(0, markers.length, ...sortedMarkers);
    configPayload = {
      kind: "json",
      spec: parsedJson,
      theme: palette,
      durationSecs,
      initialTimeSecs: options.initialTimeSecs ?? 0,
      autoplay: options.autoplay ?? false,
      loop: options.loop ?? true,
    };
  } else {
    configPayload = {
      kind: "script",
      source: trimmed,
      theme: palette,
      durationSecs,
      initialTimeSecs: options.initialTimeSecs ?? 0,
      autoplay: options.autoplay ?? false,
      loop: options.loop ?? true,
    };
  }

  const pageTitle = escapeHtml(options.title?.trim() || "Dolly 2D Motion");
  const cssVars = buildCssVarsBlock(palette, options.dark);
  const html = withPolicy(
    `<!doctype html><html><head><meta charset="utf-8"/><title>${pageTitle}</title><style>${cssVars}html,body,#stage{margin:0;padding:0;width:100%;height:100%;overflow:hidden;background:${palette.bg};font-family:'PingFang SC','SF Pro Text',sans-serif;}</style></head><body><div id="stage"></div><script id="dolly-cfg" type="application/json">${safeJsonEmbed(configPayload)}</script><script>${EMBEDDED_RUNTIME_JS}</script></body></html>`,
  );

  return {
    html,
    valid: true,
    durationSecs,
    markers,
  };
}
