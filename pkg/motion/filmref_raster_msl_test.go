package motion_test

// rasterMetalSource is the exact Apple Metal compute kernel library for Motion IR 2D tile rasterization,
// clip masks, homography warps, CSS color filters, soft group masks, and analytic SDF disc batches.
const rasterMetalSource = `// Raster.metal: the GPU half of the rasterizer. One threadgroup per 16x16 tile, one thread per pixel. Each pixel runs
// its tile's commands in draw order: exact area coverage from the segment pieces, the tile's backdrop and its left-edge
// crossings; then paint, blend and clip in registers. The tile is written back once.
//
// Draw record, 32 floats: 0 paint (0 colour, 1 linear, 2 radial, 3 image, 4 box shadow) · 1 composite op (26 =
// clearRect) 2 rule (0 nonzero, 1 even-odd) · 3 globalAlpha · 4-7 premultiplied colour · 8-13 inverse transform a b c d
// tx ty (device -> user, or device -> source pixel for images) · 14-19 gradient x0 y0 r0 x1 y1 r1 · 20 ramp slot 21
// image slot · 22-25 source rect · 26 smoothing · 27-28 source size · 29 coverage factor (hairlines) 30 clipped (1) or
// not (0). A box shadow keeps its colour in 4-7 and its shape in 14-27: the rect x0 y0 x1 y1, sigma, inset (1) or not
// (0), then the corner radii x y of top-left, top-right, bottom-right, bottom-left. Clip masks live in one atlas of
// 16x16 tiles (256 across); a command's last field names the atlas tile of its clip's mask where the clip is partly
// open, and is -1 where the draw is not clipped or the clip fully open. Canvases store BGRA bytes in RGBA8 textures, so
// reads and writes swizzle. Compiled from source when the renderer starts (GPUContext.swift), one fine-kernel variant
// per feature set.
#include <metal_stdlib>
using namespace metal;

// Each flush runs a variant compiled for what its draws use; the branches for the rest are compiled out.
constant bool kGrad [[function_constant(0)]];    // linear or radial gradients
constant bool kImage [[function_constant(1)]];   // drawImage
constant bool kBlend [[function_constant(2)]];   // operators other than source-over and clearRect
constant bool kClip [[function_constant(3)]];    // clipped draws

inline float contrib(float4 s, float px, float py) {
  float ya = clamp(s.y, py, py + 1.0), yb = clamp(s.w, py, py + 1.0), dy = yb - ya;
  if (dy == 0.0) return 0.0;
  float k = (s.z - s.x) / (s.w - s.y);
  float xa = s.x + (ya - s.y) * k, xb = s.x + (yb - s.y) * k;
  float lo = min(xa, xb), hi = max(xa, xb), c = px + 1.0, avg;
  if (hi <= px) avg = 1.0;
  else if (lo >= c) avg = 0.0;
  else {
    float a1 = clamp(px, lo, hi), a2 = clamp(c, lo, hi);
    float area = (a1 - lo) + ((c - a1) * (c - a1) - (c - a2) * (c - a2)) * 0.5, w = hi - lo;
    avg = w > 1e-5 ? area / w : clamp(c - lo, 0.0, 1.0);
  }
  return dy * avg;
}
inline float cover(float acc, float rule) {
  float a = abs(acc);
  if (rule < 0.5) return min(1.0, a);
  a = a - 2.0 * floor(a * 0.5); return a > 1.0 ? 2.0 - a : a;
}
// c0: (draw, pieceStart, pieceCount, crossStart), c1: (crossCount/packedOrigin, backdrop, pixelBox, maskTile).
// crossStart < 0 marks a direct command whose edges are relative to tile (originX, originY) packed into c1.x
// as (originX | (originY << 16)), avoiding integer division per pixel.
inline float tileAcc(int4 c0, int4 c1, device const float4* pieces, device const float2* crosses, float px, float py, int2 tile) {
  int ps = c0.y, pn = c0.z, cs = c0.w;
  if (cs < 0) {
    int ox = int(uint(c1.x) & 0xFFFFu);
    int oy = int(uint(c1.x) >> 16u);
    float qx = px + float((tile.x - ox) * 16), qy = py + float((tile.y - oy) * 16), acc = 0.0;
    for (int i = 0; i < pn; i++) acc += contrib(pieces[ps + i], qx, qy);
    return acc;
  }
  float acc = float(c1.y);
  int cn = c1.x;
  for (int i = 0; i < cn; i++) {
    float2 e = crosses[cs + i];
    acc += e.y * clamp(py + 1.0 - e.x, 0.0, 1.0);
  }
  for (int i = 0; i < pn; i++) acc += contrib(pieces[ps + i], px, py);
  return acc;
}

inline float lum(float3 c) { return dot(c, float3(0.3, 0.59, 0.11)); }
inline float3 clipColor(float3 c) { float l = lum(c), n = min(c.r, min(c.g, c.b)), x = max(c.r, max(c.g, c.b)); if (n < 0.0 && l - n > 1e-6) c = l + (c - l) * l / (l - n); if (x > 1.0 && x - l > 1e-6) c = l + (c - l) * (1.0 - l) / (x - l); return c; }
inline float3 setLum(float3 c, float l) { return clipColor(c + (l - lum(c))); }
inline float satOf(float3 c) { return max(c.r, max(c.g, c.b)) - min(c.r, min(c.g, c.b)); }
inline float3 setSat(float3 c, float s) { float mx = max(c.r, max(c.g, c.b)), mn = min(c.r, min(c.g, c.b)); return mx > mn ? (c - mn) * s / (mx - mn) : float3(0.0); }
inline float3 hardLight(float3 s, float3 d) { return select(d * 2.0 * s, 1.0 - (1.0 - d) * (1.0 - (2.0 * s - 1.0)), s > 0.5); }
inline float3 blendSep(int m, float3 s, float3 d) {
  switch (m) {
    case 11: return s * d;
    case 12: return s + d - s * d;
    case 13: return hardLight(d, s);
    case 14: return min(s, d);
    case 15: return max(s, d);
    case 16: return select(select(min(1.0, d / max(1.0 - s, 1e-6)), float3(1.0), s >= 1.0), float3(0.0), d <= 0.0);
    case 17: return select(select(1.0 - min(1.0, (1.0 - d) / max(s, 1e-6)), float3(0.0), s <= 0.0), float3(1.0), d >= 1.0);
    case 18: return hardLight(s, d);
    case 19: { float3 D = select(sqrt(max(d, 0.0)), ((16.0 * d - 12.0) * d + 4.0) * d, d <= 0.25); return select(d + (2.0 * s - 1.0) * (D - d), d - (1.0 - 2.0 * s) * d * (1.0 - d), s <= 0.5); }
    case 20: return abs(s - d);
    case 21: return s + d - 2.0 * s * d;
    case 22: return setLum(setSat(s, satOf(d)), lum(d));
    case 23: return setLum(setSat(d, satOf(s)), lum(d));
    case 24: return setLum(s, lum(d));
    case 25: return setLum(d, lum(s));
    default: return s;
  }
}
inline float4 composite(float4 s, float4 d, int op, float cov) {
  switch (op) {
    case 0: return s + d * (1.0 - s.a);
    case 1: return s * d.a;
    case 2: return s * (1.0 - d.a);
    case 3: return s * d.a + d * (1.0 - s.a);
    case 4: return s * (1.0 - d.a) + d;
    case 5: return d * s.a;
    case 6: return d * (1.0 - s.a);
    case 7: return s * (1.0 - d.a) + d * s.a;
    case 8: return min(float4(1.0), s + d);
    case 9: return s;
    case 10: return s * (1.0 - d.a) + d * (1.0 - s.a);
    case 26: return d * (1.0 - cov);
    default: {
      float3 cs = s.a > 0.0 ? s.rgb / s.a : float3(0.0), cd = d.a > 0.0 ? d.rgb / d.a : float3(0.0);
      float3 rgb = s.rgb * (1.0 - d.a) + d.rgb * (1.0 - s.a) + s.a * d.a * blendSep(op, cs, cd);
      return float4(rgb, s.a + d.a - s.a * d.a);
    }
  }
}
// A box shadow's alpha at p, computed where it is drawn (Evan Wallace, "Fast rounded rectangle shadows"): the
// rounded rect blurred by a Gaussian, exact across each row with erf and integrated down the column in 16 samples
// over four deviations either side. Each corner is an ellipse of its own. An inset shadow is the blur of what lies
// outside the rect.
inline float erfA(float x) {   // Abramowitz and Stegun 7.1.27, within 5e-4
  float a = abs(x), q = 1.0 + a * (0.278393 + a * (0.230389 + a * (0.000972 + a * 0.078108)));
  q *= q;
  return sign(x) * (1.0 - 1.0 / (q * q));
}
// How far a row |y| from the centre of a rect of half size h reaches from the centre, on the side of a corner r
inline float reach(float ay, float2 h, float2 r) {
  float d = ay - (h.y - r.y);
  return d > 0.0 && r.y > 0.0 ? h.x - r.x + r.x * sqrt(max(0.0, 1.0 - (d / r.y) * (d / r.y))) : h.x;
}
inline float boxShadow(float2 p, device const float* D) {
  float4 d3 = simd_broadcast_first(*(device const float4*)(D + 12));
  float4 d4 = simd_broadcast_first(*(device const float4*)(D + 16));
  float4 d5 = simd_broadcast_first(*(device const float4*)(D + 20));
  float4 d6 = simd_broadcast_first(*(device const float4*)(D + 24));
  float2 lo = d3.zw, hi = d4.xy, h = (hi - lo) * 0.5;
  float sigma = max(d4.z, 1e-3), v = 0.0;
  p -= (lo + hi) * 0.5;
  float s4 = 4.0 * sigma;
  float a = max(-h.y, p.y - s4), b = min(h.y, p.y + s4);   // the rows whose blur reaches p
  if (b > a) {
    float invSigma = 1.0 / sigma;
    float k = 0.70710678 * invSigma;
    float straight = erfA((p.x + h.x) * k) - erfA((p.x - h.x) * k);
    float topLimit = h.y - max(d5.y, d5.w);
    float botLimit = h.y - max(d6.y, d6.w);
    if (-a <= topLimit && b <= botLimit) {
      if (p.y - s4 >= -h.y && p.y + s4 <= h.y) {
        // Full 8-sigma window inside straight vertical sides: the 16 midpoint Gaussian samples are fixed constants
        // dy = +-0.25, +-0.75, ..., +-3.75 whose normalized sum equals 0.49997336f.
        v = straight * 0.49997336f;
      } else {
        float step = (b - a) * (1.0 / 16.0);
        for (int i = 0; i < 16; i++) {
          float dy = (p.y - (a + (float(i) + 0.5) * step)) * invSigma;
          v += straight * exp(-0.5 * dy * dy);
        }
        v *= 0.5 * step / (2.5066283 * sigma);
      }
    } else {
      float step = (b - a) * (1.0 / 16.0);
      bool symTop = (d5.x == d5.z && d5.y == d5.w);
      bool symBot = (d6.x == d6.z && d6.y == d6.w);
      for (int i = 0; i < 16; i++) {
        float y = a + (float(i) + 0.5) * step, ay = abs(y), dy = (p.y - y) * invSigma;
        float diff;
        if (y < 0.0 ? (ay <= topLimit) : (ay <= botLimit)) {
          diff = straight;
        } else {
          float2 rL = y < 0.0 ? d5.xy : d6.zw;
          float left = reach(ay, h, rL);
          float right = (y < 0.0 ? symTop : symBot) ? left : reach(ay, h, y < 0.0 ? d5.zw : d6.xy);
          diff = (left == h.x && right == h.x) ? straight : (erfA((p.x + left) * k) - erfA((p.x - right) * k));
        }
        v += diff * exp(-0.5 * dy * dy);
      }
      v *= 0.5 * step / (2.5066283 * sigma);
    }
  }
  return d4.w > 0.5 ? 1.0 - v : v;
}

inline float4 paint(device const float* D, float2 pc, array<texture2d<float>, 16> imgs, sampler lin, sampler nea, sampler mip, device const float4* ramps) {
  int kind = int(D[0]);
  if (kind == 0 || (!kGrad && !kImage)) return float4(D[4], D[5], D[6], D[7]);
  float2 u = float2(D[8] * pc.x + D[10] * pc.y + D[12], D[9] * pc.x + D[11] * pc.y + D[13]);
  if (kGrad && kind == 4) return float4(D[4], D[5], D[6], D[7]) * boxShadow(u, D);
  if (kImage && (kind == 3 || !kGrad)) {
    if (u.x < D[22] || u.y < D[23] || u.x > D[22] + D[24] || u.y > D[23] + D[25]) return float4(0.0);
    float2 size = float2(D[27], D[28]), uv = u / size;
    int slot = int(D[21]);
    // D[26]: 0 nearest, 1 bilinear (the canvas API's imageSmoothingQuality low), 2 the area a pixel covers, averaged
    // (medium, high; scene images). The map is affine, so that area is exact: a parallelogram of dx by dy texels.
    // Where it is over a texel across, four taps over its quarters, each through the mipmaps at half its size: a box
    // about the pixel's footprint, so a shrunk image is averaged rather than skipped (bilinear taps miss texels below
    // half size), and sharper than trilinear's one blurred tap. Enlarged, it is the bilinear tap as before.
    float4 c;
    float2 dx = float2(D[8], D[9]), dy = float2(D[10], D[11]);
    if (D[26] > 1.5 && max(length(dx), length(dy)) > 1.0) {
      float2 gx = dx / size, gy = dy / size;
      c = 0.0;
      for (int k = 0; k < 4; k++) {
        float2 o = (float(k & 1) - 0.5) * 0.5 * gx + (float(k >> 1) - 0.5) * 0.5 * gy;
        c += imgs[slot].sample(mip, uv + o, gradient2d(gx * 0.5, gy * 0.5));
      }
      c *= 0.25;
    } else {
      c = D[26] > 0.5 ? imgs[slot].sample(lin, uv) : imgs[slot].sample(nea, uv);
    }
    return c.zyxw * D[3];
  }
  float t;
  if (kind == 1) {
    float2 p0 = float2(D[14], D[15]), dd = float2(D[17], D[18]) - p0; float L = dot(dd, dd);
    t = L > 0.0 ? dot(u - p0, dd) / L : 0.0;
  } else {
    float2 c0 = float2(D[14], D[15]), cd = float2(D[17], D[18]) - c0, pd = u - c0; float r0 = D[16], dr = D[19] - D[16];
    float a = dot(cd, cd) - dr * dr, b = dot(pd, cd) + r0 * dr, c = dot(pd, pd) - r0 * r0;
    if (abs(a) < 1e-6) { if (abs(b) < 1e-9) return float4(0.0); t = c / (2.0 * b); if (r0 + t * dr < 0.0) return float4(0.0); }
    else {
      float disc = b * b - a * c; if (disc < 0.0) return float4(0.0);
      float q = sqrt(disc), t1 = (b + q) / a, t2 = (b - q) / a, hi = max(t1, t2), lo = min(t1, t2);
      if (r0 + hi * dr >= 0.0) t = hi; else if (r0 + lo * dr >= 0.0) t = lo; else return float4(0.0);
    }
  }
  float x = clamp(t, 0.0, 1.0) * 255.0; int i = min(254, int(x));
  int base = int(D[20]) * 256;
  return mix(ramps[base + i], ramps[base + i + 1], x - float(i)) * D[3];
}

struct FineInfo {
  uint width;
  uint height;
  uint flags;  // bit 0: initialize non-fresh tiles from clearColor instead of reading dst
  uint pad;
  float4 clearColor;
};

kernel void fine(texture2d<float, access::read_write> dst [[texture(0)]],
                 array<texture2d<float>, 16> imgs [[texture(2)]],
                 texture2d<float, access::read> atlas [[texture(18)]],
                 device const int4* tiles [[buffer(0)]], device const int4* cmds4 [[buffer(1)]],
                 device const float4* pieces [[buffer(2)]], device const float2* crosses [[buffer(3)]],
                 device const float4* draws4 [[buffer(4)]], device const float4* ramps [[buffer(5)]],
                 constant FineInfo& info [[buffer(6)]], sampler lin [[sampler(0)]], sampler nea [[sampler(1)]],
                 sampler mip [[sampler(2)]], uint3 lid [[thread_position_in_threadgroup]],
                 uint3 gid [[threadgroup_position_in_grid]]) {
  int4 t = tiles[gid.x];
  bool fresh = (t.x >> 24) & 1; t.x &= 0xFFFFFF;
  uint2 p = uint2(uint(t.x) * 16 + lid.x, uint(t.y) * 16 + lid.y);
  if (p.x >= info.width || p.y >= info.height) return;
  // a tile whose first command paints it all opaque (or clears it) does not need what was there; a scene with a
  // full-canvas clearColor starts directly from that premultiplied RGBA in registers without reading dst
  bool hasClear = (info.flags & 1u) != 0u;
  float4 d = fresh ? float4(0.0) : (hasClear ? info.clearColor : dst.read(p).zyxw);
  int lastMask = -1; float cm = 1.0;   // consecutive draws usually share their clip
  float2 pc = float2(p) + 0.5;
  float px = float(lid.x), py = float(lid.y);
  int lx = int(lid.x), ly = int(lid.y);
  int k = 0;
  constexpr int kFullTile = (16 << 10) | (16 << 15);
  while (k < t.w) {
    // a draw's commands in this tile are consecutive; their windings add up before it paints once
    int4 c0 = simd_broadcast_first(cmds4[(t.z + k) * 2]);
    int4 c1 = simd_broadcast_first(cmds4[(t.z + k) * 2 + 1]);
    int draw = c0.x, end = k + 1;
    while (end < t.w && simd_broadcast_first(cmds4[(t.z + end) * 2].x) == draw) end++;
    float acc = 0.0;
    bool hit = false;
    float cmHere = 1.0;
    if (kClip) {
      int mt = c1.w;
      if (mt >= 0) {
        if (mt != lastMask) { lastMask = mt; cm = atlas.read(uint2((mt & 255) * 16 + lx, (mt >> 8) * 16 + ly)).r; }
        cmHere = cm;
      }
      if (!simd_any(cmHere != 0.0)) { k = end; continue; }
    }
    if (end == k + 1 && c0.z == 0 && c0.w >= 0 && c1.x == 0 && c1.z == kFullTile) {
      // Solid full-tile fast path: uniform backdrop coverage across the tile with no segment or crossing loops.
      acc = float(c1.y);
      hit = !kClip || cmHere != 0.0;
    } else {
      for (int j = k; j < end; j++) {
        int4 cj0 = j == k ? c0 : simd_broadcast_first(cmds4[(t.z + j) * 2]);
        int4 cj1 = j == k ? c1 : simd_broadcast_first(cmds4[(t.z + j) * 2 + 1]);
        int bb = cj1.z;   // the pixels this command can change; the others keep their colour
        bool inBox = (!kClip || cmHere != 0.0)
          && !(lx < (bb & 31) || ly < ((bb >> 5) & 31) || lx >= ((bb >> 10) & 31) || ly >= ((bb >> 15) & 31));
        if (!simd_any(inBox)) continue;
        if (inBox) {
          acc += tileAcc(cj0, cj1, pieces, crosses, px, py, t.xy);
          hit = true;
        }
      }
    }
    k = end;
    if (!simd_any(hit)) continue;
    // Uniform draw header loads before per-lane ` + "`" + `if (!hit)` + "`" + ` divergence so Apple GPU keeps them in uniform regs.
    device const float* D = (device const float*)(draws4 + draw * 8);
    float4 d0 = simd_broadcast_first(draws4[draw * 8]);
    float4 d7 = simd_broadcast_first(draws4[draw * 8 + 7]);
    if (!hit) continue;
    float cov = cover(acc, d0.z) * d7.y;
    int op = int(d0.y);
    float4 s = op == 26 ? float4(0.0) : paint(D, pc, imgs, lin, nea, mip, ramps) * cov;
    float4 r = kBlend ? composite(s, d, op, cov) : (op == 26 ? d * (1.0 - cov) : s + d * (1.0 - s.a));
    d = kClip ? mix(d, r, cmHere) : r;
  }
  dst.write(clamp(d, 0.0, 1.0).zyxw, p);
}

kernel void clearTex(texture2d<float, access::write> t [[texture(0)]], uint2 gid [[thread_position_in_grid]]) {
  if (gid.x < t.get_width() && gid.y < t.get_height()) t.write(float4(0.0), gid);
}

kernel void fillTex(texture2d<float, access::write> t [[texture(0)]],
                    constant float4& color [[buffer(0)]],
                    uint2 gid [[thread_position_in_grid]]) {
  if (gid.x < t.get_width() && gid.y < t.get_height()) t.write(clamp(color, 0.0, 1.0).zyxw, gid);
}

// One threadgroup per mask tile: the clip path's coverage of a canvas tile, times the level before's mask
// where that is partly open, written to the tile's place in the atlas. Job: canvas tile x, y, first command,
// command count; atlas tile, the level before's atlas tile (-1: none, or fully open), canvas columns.
kernel void maskk(texture2d<float, access::read_write> atlas [[texture(0)]],
                  device const int4* jobs [[buffer(0)]], device const int4* cmds4 [[buffer(1)]],
                  device const float4* pieces [[buffer(2)]], device const float2* crosses [[buffer(3)]],
                  device const float* draws [[buffer(4)]],
                  uint3 lid [[thread_position_in_threadgroup]], uint3 gid [[threadgroup_position_in_grid]]) {
  int4 t = jobs[gid.x * 2], m = jobs[gid.x * 2 + 1];
  float acc = 0.0;
  int lx = int(lid.x), ly = int(lid.y);
  for (int k = 0; k < t.w; k++) {   // one draw, the clip path: its commands' windings add up
    int4 c0 = simd_broadcast_first(cmds4[(t.z + k) * 2]);
    int4 c1 = simd_broadcast_first(cmds4[(t.z + k) * 2 + 1]);
    int bb = c1.z;
    bool inBox = !(lx < (bb & 31) || ly < ((bb >> 5) & 31) || lx >= ((bb >> 10) & 31) || ly >= ((bb >> 15) & 31));
    if (!simd_any(inBox)) continue;
    if (inBox) acc += tileAcc(c0, c1, pieces, crosses, float(lid.x), float(lid.y), t.xy);
  }
  float cov = cover(acc, draws[cmds4[t.z * 2].x * 32 + 2]);
  float pv = m.y >= 0 ? atlas.read(uint2((m.y & 255) * 16 + lx, (m.y >> 8) * 16 + ly)).r : 1.0;
  atlas.write(float4(cov * pv), uint2((m.x & 255) * 16 + lx, (m.x >> 8) * 16 + ly));
}

// A canvas resampled through a homography: each destination pixel maps back into the source and takes its bilinear
// sample, transparent outside it. CSS 3D turns seen in perspective draw this way: the element flat in a layer, then
// the layer mapped as a plane; the result is an ordinary canvas, drawn with the target's clip, alpha and blend.
struct WarpParams { float3x3 inverse; float2 srcSize; };
kernel void warp(texture2d<float, access::write> dst [[texture(0)]], texture2d<float> src [[texture(1)]], sampler smp [[sampler(0)]],
                 constant WarpParams &p [[buffer(0)]], uint2 gid [[thread_position_in_grid]]) {
  if (gid.x >= dst.get_width() || gid.y >= dst.get_height()) return;
  float3 q = p.inverse * float3(float(gid.x) + 0.5, float(gid.y) + 0.5, 1.0);
  dst.write(q.z > 0.0 ? src.sample(smp, q.xy / q.z / p.srcSize) : float4(0.0), gid);
}

// CSS's colour filters on a whole canvas: each stage a 4x5 matrix on straight RGBA, clamped after each as
// feColorMatrix clamps. Canvases hold premultiplied BGRA.
struct ColorStage { float4x4 m; float4 offset; };
kernel void colorFilter(texture2d<float, access::read_write> t [[texture(0)]], constant ColorStage *stages [[buffer(0)]],
                        constant uint &count [[buffer(1)]], uint2 gid [[thread_position_in_grid]]) {
  if (gid.x >= t.get_width() || gid.y >= t.get_height()) return;
  float4 p = t.read(gid).zyxw;
  if (p.a <= 0.0) return;
  float4 c = float4(p.rgb / p.a, p.a);
  for (uint k = 0; k < count; k++) c = clamp(stages[k].m * c + stages[k].offset, 0.0, 1.0);
  t.write(float4(c.rgb * c.a, c.a).zyxw, gid);
}

// Soft group mask: modulates an isolated offscreen canvas in place by a mask texture's alpha (mode 0) or Rec.709 luma
// (mode 1). Both textures hold premultiplied BGRA; outside the mask's [0, 1] box the factor is 0.
struct MaskParams {
  float2 invA;
  float2 invC;
  float2 invT;
  float2 maskSize;
  uint mode;
};
kernel void applyMask(texture2d<float, access::read_write> dst [[texture(0)]],
                      texture2d<float> mask [[texture(1)]],
                      sampler smp [[sampler(0)]],
                      constant MaskParams &p [[buffer(0)]],
                      uint2 gid [[thread_position_in_grid]]) {
  if (gid.x >= dst.get_width() || gid.y >= dst.get_height()) return;
  float4 d = dst.read(gid).zyxw;
  if (d.a <= 0.0) return;
  float2 pc = float2(gid) + 0.5;
  float2 u = float2(p.invA.x * pc.x + p.invC.x * pc.y + p.invT.x,
                    p.invA.y * pc.x + p.invC.y * pc.y + p.invT.y);
  float2 uv = u / p.maskSize;
  float4 m = (uv.x >= 0.0 && uv.y >= 0.0 && uv.x <= 1.0 && uv.y <= 1.0)
             ? mask.sample(smp, uv).zyxw
             : float4(0.0);
  float f = p.mode == 0 ? m.a : clamp(dot(m.rgb, float3(0.2126, 0.7152, 0.0722)), 0.0, 1.0);
  dst.write((d * f).zyxw, gid);
}

// Analytic SDF disc/bokeh batch: one threadgroup per touched 16x16 tile, one thread per pixel.
// Tile record: int4(tx, ty, discStart, discCount). Disc record: geom(deviceCx, deviceCy, radiusUser, softness),
// color(premultiplied RGBA). Supports all affine transforms, clip masks, and composite blend modes.
struct DiscParams {
  float2 invA;
  float2 invC;
  float scale;
  uint width;
  uint height;
  int op;
  uint clipped;
  uint conformal;
  uint pad0;
  uint pad1;
};
struct GPUDisc {
  float4 geom;
  float4 color;
};
kernel void drawDiscs(texture2d<float, access::read_write> dst [[texture(0)]],
                      texture2d<float, access::read> atlas [[texture(1)]],
                      device const int4* tiles [[buffer(0)]],
                      device const int* tileMasks [[buffer(1)]],
                      device const int* discIndices [[buffer(2)]],
                      device const GPUDisc* discs [[buffer(3)]],
                      constant DiscParams &params [[buffer(4)]],
                      uint3 lid [[thread_position_in_threadgroup]],
                      uint3 gid [[threadgroup_position_in_grid]]) {
  int4 t = tiles[gid.x];
  uint2 p = uint2(uint(t.x) * 16 + lid.x, uint(t.y) * 16 + lid.y);
  if (p.x >= params.width || p.y >= params.height) return;
  float cm = 1.0;
  if (params.clipped != 0) {
    int mt = tileMasks[gid.x];
    if (mt >= 0) cm = atlas.read(uint2((mt & 255) * 16 + int(lid.x), (mt >> 8) * 16 + int(lid.y))).r;
    if (cm == 0.0) return;
  }
  float4 d = dst.read(p).zyxw;
  float2 pc = float2(p) + 0.5;
  int op = params.op;
  for (int j = 0; j < t.w; j++) {
    GPUDisc disc = discs[discIndices[t.z + j]];
    float2 dp = pc - disc.geom.xy;
    float rUser = disc.geom.z;
    float soft = disc.geom.w;
    float cov = 0.0;
    if (params.conformal != 0) {
      float rPx = rUser * params.scale;
      float dPx = length(dp);
      if (dPx >= rPx + 0.5) continue;
      float edgeAA = clamp(rPx - dPx + 0.5, 0.0, 1.0);
      if (soft <= 0.0) {
        cov = edgeAA;
      } else {
        float dist = dPx / max(rPx, 1e-5);
        float inner = max(0.0, 1.0 - soft);
        float u = clamp((dist - inner) / max(1.0 - inner, 1e-5), 0.0, 1.0);
        float falloff = u < 0.55 ? mix(1.0, 0.42, u / 0.55) : mix(0.42, 0.0, (u - 0.55) / 0.45);
        cov = falloff * edgeAA;
      }
    } else {
      float2 du = dp.x * params.invA + dp.y * params.invC;
      float dUser = length(du);
      float dist = dUser / max(rUser, 1e-5);
      float edgeAA = 1.0;
      if (dUser > 1e-6) {
        float gradLen = length(float2(dot(du, params.invA), dot(du, params.invC))) / max(dUser * rUser, 1e-5);
        float pxDist = (dist - 1.0) / max(gradLen, 1e-5);
        if (pxDist >= 0.5) continue;
        edgeAA = clamp(0.5 - pxDist, 0.0, 1.0);
      }
      if (soft <= 0.0) {
        cov = edgeAA;
      } else {
        float inner = max(0.0, 1.0 - soft);
        float u = clamp((dist - inner) / max(1.0 - inner, 1e-5), 0.0, 1.0);
        float falloff = u < 0.55 ? mix(1.0, 0.42, u / 0.55) : mix(0.42, 0.0, (u - 0.55) / 0.45);
        cov = falloff * edgeAA;
      }
    }
    if (cov <= 0.0) continue;
    float4 s = disc.color * cov;
    float4 r = op == 0 ? (s + d * (1.0 - s.a)) : composite(s, d, op, cov);
    d = params.clipped != 0 ? mix(d, r, cm) : r;
  }
  dst.write(clamp(d, 0.0, 1.0).zyxw, p);
}
`
