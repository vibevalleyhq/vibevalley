// A brilliant cut projected onto a transparent canvas. All angles are in degrees.
import { Canvas, svgPath } from "vv:motion";

type RubyValue = number | (() => number);
export interface RubyProps {
  size?: number;
  sides?: number;
  color?: string | (() => string);
  speed?: number;
  angle?: RubyValue;
  tilt?: RubyValue;
  rotate?: RubyValue;
  x?: RubyValue;
  y?: RubyValue;
  scale?: RubyValue;
  opacity?: RubyValue;
}

type RubyPoint = { x: number; y: number; z: number };

function rubyValue(v: RubyValue | undefined, fallback: number) {
  return typeof v === "function" ? v() : (v ?? fallback);
}

// A negative return darkens the body colour. Positive values mix in reflected light.
function rubyPalette(hex: string) {
  const base = /^#[0-9a-f]{6}$/i.test(hex) ? parseInt(hex.slice(1), 16) : 0xe50946;
  return (light: number) => {
    const l = Math.max(-0.89, Math.min(1, light));
    const channel = (v: number) => Math.round(l < 0 ? v * (1 + l) : v + (255 - v) * l);
    return "rgb(" + channel(base >> 16) + "," + channel((base >> 8) & 255) + "," + channel(base & 255) + ")";
  };
}

export function Ruby(props: RubyProps = {}) {
  const size = Math.max(1, props.size ?? 400);
  const sides = Math.max(5, Math.min(16, Math.round(props.sides ?? 8)));
  const rad = Math.PI / 180;
  return Canvas({
    w: size, h: size, pos: "absolute", x: props.x, y: props.y,
    rotate: props.rotate, scale: props.scale, opacity: props.opacity,
    draw(g: any, t: number) {
      const shade = rubyPalette((typeof props.color === "function" ? props.color() : props.color) ?? "#E50946");
      const spin = (rubyValue(props.angle, 0) + t * (props.speed ?? 24)) * rad;
      const pitch = rubyValue(props.tilt, 23) * rad;
      const co = Math.cos(pitch), si = Math.sin(pitch);
      const r = size * 0.485;
      function vertex(i: number, radius: number, height: number): RubyPoint {
        const a = spin + Math.PI * 2 * i / sides;
        const z = radius * Math.cos(a);
        return {
          x: radius * Math.sin(a),
          y: height * co + z * si,
          z: z * co - height * si,
        };
      }
      function screen(p: RubyPoint) {
        return (size / 2 + p.x * r).toFixed(2) + " " + (size / 2 + p.y * r).toFixed(2);
      }
      // The convex hull needs only a winding test. Normals drive a softbox highlight
      // and the alternating dark/light returns from the pavilion.
      function facet(a: RubyPoint, b: RubyPoint, c: RubyPoint, tone: number) {
        const ux = b.x - a.x, uy = b.y - a.y, uz = b.z - a.z;
        const vx = c.x - a.x, vy = c.y - a.y, vz = c.z - a.z;
        const nz = ux * vy - uy * vx;
        if (nz <= 0) return;
        const nx = uy * vz - uz * vy, ny = uz * vx - ux * vz;
        const len = Math.hypot(nx, ny, nz);
        const x = nx / len, y = ny / len, z = nz / len;
        const spec = Math.pow(Math.max(0, -0.46*x - 0.59*y + 0.66*z), 22);
        const bounce = Math.sin(12*x + 8*y + 4*z);
        const light = tone + 0.3*bounce - 0.14*x + 0.83*spec;
        const path = svgPath("M" + screen(a) + "L" + screen(b) + "L" + screen(c) + "Z");
        const fill = shade(light);
        g.stroke(path, fill, { width: 1, join: "round" });
        g.fill(path, fill);
      }
      const top = vertex(0, 0, -0.51), tip = vertex(0, 0, 0.91);
      for (let i = 0; i < sides; i++) {
        const a = vertex(i, 0.55, -0.51), b = vertex(i + 1, 0.55, -0.51);
        const star = vertex(i + 0.5, 0.8, -0.34);
        const left = vertex(i, 1, -0.09), mid = vertex(i + 0.5, 1, -0.09), right = vertex(i + 1, 1, -0.09);
        const low = vertex(i, 1, -0.035), edge = vertex(i + 0.5, 1, -0.035), end = vertex(i + 1, 1, -0.035);
        const keel = vertex(i + 0.5, 0.59, 0.40);
        facet(top, b, a, -0.08 + 0.19*Math.sin(spin + i*2*Math.PI/sides));
        facet(a, b, star, 0.13);
        facet(a, star, left, -0.16);
        facet(star, mid, left, 0.09);
        facet(star, right, mid, -0.27);
        facet(star, b, right, 0.02);
        facet(left, mid, low, 0.36);
        facet(low, mid, edge, 0.17);
        facet(mid, right, edge, 0.22);
        facet(edge, right, end, 0.36);
        facet(low, edge, keel, -0.15);
        facet(edge, end, keel, -0.54);
        facet(low, keel, tip, -0.59);
        facet(keel, end, tip, -0.05);
      }
    },
  });
}
