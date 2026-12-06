// Paper.metal: Paper Shaders' paper texture (github.com/paper-design/shaders, packages/shaders/src/shaders/
// paper-texture.ts, Apache-2.0), @dolly/graphics/draw's paper(): grain, fibre, folds, wrinkles, crumples and drops lit
// from one side, alone or over a picture that bends with them. Ported line for line from its GLSL, reading the same
// noise (PaperNoise.png, get-shader-noise-texture.ts' 128 × 128) with the same filtering; the vertex shader's v_imageUV
// is Sizing.metal's. ShaderLayer compiles it after its prelude, the `struct Uniforms` paper() declares
// (src/graphics/draw/paper.ts: the names used here) and Sizing.metal, with safe maths, as WebGL runs it. Its colour is
// premultiplied as the GLSL's is.

#define TWO_PI 6.28318530718
#define PI 3.14159265358979323846

constexpr sampler noiseSampler(filter::linear, address::clamp_to_edge);
constexpr sampler imageSampler(filter::linear, mip_filter::linear, address::clamp_to_edge);
#define NOISE(uv) noise.sample(noiseSampler, (uv), metal::level(0.))

/// GLSL's mod: x - y * floor(x / y) (Metal's fmod truncates).
static float gmod(float x, float y) { return x - y * floor(x / y); }

static float getUvFrame(float2 uv) {
  float2 invAA = .5 / clamp(fwidth(uv), float2(1e-5), float2(.02));
  float2 lo = clamp(uv * invAA + .5, 0., 1.);
  float2 hi = clamp((1. - uv) * invAA + .5, 0., 1.);
  return lo.x * hi.x * lo.y * hi.y;
}

static float lst(float edge0, float edge1, float x) { return clamp((x - edge0) / (edge1 - edge0), 0.0, 1.0); }

static float hash21(float2 p) {
  p = fract(p * float2(0.3183099, 0.3678794)) + 0.1;
  p += dot(p, p + 19.19);
  return fract(p.x * p.y);
}

static float2 hash22(float2 p) {
  p = fract(p * float2(0.3183099, 0.3678794)) + 0.1;
  p += dot(p, p.yx + 19.19);
  return fract(float2(p.x * p.y, p.x + p.y));
}

static float getRoughness(float2 p, float2 lightDir, float2 seedShift, float basePixel, constant Uniforms& un,
                          texture2d<float> noise) {
  float2 u = p / float2(2, 4);
  float w = 100. * basePixel;
  float eps = 4. * w;

  float size = mix(3.2, .8, un.roughnessSize);
  float logLac = log2(2.1);
  float level = -log2(w + 1e-8) / logLac;
  float baseLevel = floor(level) - 2.;
  float fade = fract(level);

  float2 px = (u.x + float2(eps, -eps)) * .1;
  float py = u.y * .1;

  float2 sum = float2(0.);
  float norm = 0., amp = .5;
  float freq = exp2(baseLevel * logLac);
  for (int i = 0; i < 4; i++) {
    float absIdx = baseLevel + float(i);
    float2 qx = size * px * freq;
    float qy = size * py * freq;

    float wi = 1.;
    if (i == 0) wi = 1. - fade;
    if (i == 3) wi = fade;

    float2 fx = fract(qx);
    float fy = fract(qy);
    float2 shift = .5 + absIdx * .3 + seedShift;
    float uvY = floor(qy) / 50. + shift.y;
    float2 s0a = NOISE(fract(float2(floor(qx.x) / 50. + shift.x, uvY))).rg;
    float2 s1a = NOISE(fract(float2(ceil(qx.x) / 50. + shift.x, uvY))).rg;
    float2 s0b = NOISE(fract(float2(floor(qx.y) / 50. + shift.x, uvY))).rg;
    float2 s1b = NOISE(fract(float2(ceil(qx.y) / 50. + shift.x, uvY))).rg;
    float2 ny0 = mix(float2(s0a.r, s0b.r), float2(s0a.g, s0b.g), fy);
    float2 ny1 = mix(float2(s1a.r, s1b.r), float2(s1a.g, s1b.g), fy);
    float2 n = mix(ny0, ny1, fx);

    sum += amp * wi * n;
    norm += amp * wi;
    amp *= .8;
    freq *= 2.1;
  }

  float2 r = sum / norm;
  float dx = .5 + r.x - r.y;
  float grain = 3. * dx * dx - .7;

  float rowBand = fract(dot(p, lightDir) * .05 * size);
  return grain + .6 * un.roughnessRows * (rowBand - .5);
}

static float getFiber(float2 p, float2 seedShift, float basePixel, constant Uniforms& un, texture2d<float> noise) {
  float size = mix(4., 1., un.fiberSize);
  float w = 50. * basePixel;
  float level = -log2(w + 1e-8);
  float baseLevel = floor(level) - 3.;
  float fade = fract(level);

  float2 grad = float2(0.);
  float scale = 1.;
  float amp = 1.;
  float freq = pow(1.7, baseLevel);
  for (int i = 0; i < 5; i++) {
    float absIdx = baseLevel + float(i);
    float2 q = size * p * freq;

    float an = absIdx * .8;
    float rc = cos(an), rs = sin(an);
    q = float2(rc * q.x - rs * q.y, rs * q.x + rc * q.y);

    float wi = 1.;
    if (i == 0) wi = 1. - fade;
    if (i == 4) wi = fade;

    float2 iq = floor(q);
    float2 fq = fract(q);
    float shift = absIdx * .3;
    float4 uv = fract(float4(iq, iq + 1.) / 50. + .5 + shift + seedShift.xyxy);
    float aF = NOISE(uv.xy).b;
    float bF = NOISE(uv.zy).b;
    float cF = NOISE(uv.xw).b;
    float dF = NOISE(uv.zw).b;
    float2 u = fq * fq * (3. - 2. * fq);
    float2 du = 8. * fq * (1. - fq);
    float dx = du.x * mix(bF - aF, dF - cF, u.y);
    float dy = du.y * mix(cF - aF, dF - bF, u.x);
    grad += wi * amp * scale * float2(rc * dx + rs * dy, -rs * dx + rc * dy);
    scale *= 1.7;
    amp *= .5;
    freq *= 1.7;
  }

  return clamp(.333 * length(grad), 0., 1.);
}

static float2 smoothNoise(float2 p, texture2d<float> noise) {
  float2 t = p * 50. - .5;
  float2 i = floor(t);
  float2 f = fract(t);
  f = f * f * (3. - 2. * f);
  return NOISE(fract((i + f + .5) / float2(50.))).rg;
}

static float getDrops(float2 uv, float2 seedShift) {
  float2 iDropsUV = floor(uv);
  float2 fDropsUV = fract(uv);
  float dropsMinDist = 1.;
  for (int y = -1; y < 2; y += 1) {
    for (int x = -1; x < 2; x += 1) {
      float2 neighbor = float2(float(y), float(x));
      float2 offset = hash22(iDropsUV + neighbor + 50. * seedShift);
      float2 pos = neighbor + offset - fDropsUV;
      dropsMinDist *= min(1., dot(pos, pos));
    }
  }
  return .5 * lst(.09, .08, sqrt(sqrt(dropsMinDist)));
}

static float2 getCellTilt(float idx, float radius, float seed) {
  float2 rand = hash22(float2(idx + 31., idx * seed + 17.));
  float an = rand.x * TWO_PI;
  return float2(cos(an), sin(an)) * mix(.3, 1.7, rand.y * rand.y) * mix(.7, 1., radius);
}

static float2 getCrumpleDetail(float2 uv, float freq, float shift, float basePixel, float seed, thread float& depth) {
  depth = 0.;
  float2 v = uv * freq;
  float pixel = .9 * freq * basePixel;
  float2 base = floor(v);
  float n1 = 9., n2 = 9.;
  float2 s1 = float2(0.), s2 = float2(0.), q1 = float2(0.), q2 = float2(0.);

  for (int y = -1; y <= 1; y++) {
    for (int x = -1; x <= 1; x++) {
      float2 cell = base + float2(float(x), float(y));
      float2 q = hash22(float2(cell.y * 1.9 + 3.1 + shift, cell.x * 1.3 + .11 * seed));
      float keep = .8;
      if (q.y > keep) continue;

      float2 r = hash22(float2(cell.x + .37 * seed + shift + 11.1, cell.y - .21 * seed + 5.7));
      float2 s = cell + .06 + .88 * r;

      float2 d = v - s;
      float dsq = dot(d, d);
      if (dsq < n1) {
        n2 = n1;
        s2 = s1;
        q2 = q1;
        n1 = dsq;
        s1 = s;
        q1 = q;
      } else if (dsq < n2) {
        n2 = dsq;
        s2 = s;
        q2 = q;
      }
    }
  }

  if (n1 > 8.) return float2(0.);

  float an1 = q1.x * TWO_PI, mag1 = q1.y / .8;
  float2 t1 = float2(cos(an1), sin(an1)) * mix(.3, 1.7, mag1 * mag1);
  float an2 = q2.x * TWO_PI, mag2 = q2.y / .8;
  float2 t2 = float2(cos(an2), sin(an2)) * mix(.3, 1.7, mag2 * mag2);

  float2 span = s1 - s2;
  float spanLen = max(length(span), 1e-4);
  float toEdge = (n2 - n1) / (2. * spanLen);

  float pair = hash21(s1 + s2 + 1.7 * abs(s1 - s2));
  float pairSoft = .05 + .1 * step(pair, .4);
  float b = clamp(toEdge / max(1.5 * pixel, .5 * pairSoft), 0., 1.);
  b = b * b * (3. - 2. * b);
  float d1 = max(sqrt(n1), 1e-4);
  depth = .2 * d1;
  float shoulderAmt = max(0., 1. - toEdge / .42) * b;
  float2 shoulder = float2(0.);
  if (shoulderAmt > 0.) {
    float d2 = max(sqrt(n2), 1e-4);
    shoulder = shoulderAmt * ((v - s2) / d2 - (v - s1) / d1);
  }

  float2 mid = .5 * (t1 + t2);
  return mid + (t1 - mid) * b + .9 * shoulder;
}

#define MAX_CRUMPLE_COUNT 15

static float4 getCrumples(float2 uv, float crumpleCount, float seed) {
  float crumpleN = max(2., floor(crumpleCount + .5));
  float near = 60000., nearB = 60000.;
  float idx = 0., rad = 0.;
  float2 nearP = float2(0.), nearPb = float2(0.);
  float4 seeds[MAX_CRUMPLE_COUNT];
  for (int i = 0; i < MAX_CRUMPLE_COUNT; i++) {
    if (float(i) >= crumpleN) break;
    float2 rand = hash22(float2(float(i), float(i) * seed));
    float an = rand.x * TWO_PI;
    float2 p = float2(cos(an), sin(an)) * rand.y;
    seeds[i] = float4(p, rand);

    float2 d = uv - p;
    float dsq = dot(d, d);
    if (dsq < near) {
      nearB = near;
      nearPb = nearP;
      near = dsq;
      idx = float(i);
      rad = rand.y;
      nearP = p;
    } else if (dsq < nearB) {
      nearB = dsq;
      nearPb = p;
    }
  }
  float l = sqrt(near), lb = sqrt(nearB);
  float2 dir = (uv - nearP) / max(l, 1e-4);
  float edge = lst(0., .5, lb - l);

  float shoulderLimit = l + .5;

  float2 tilt = getCellTilt(idx, rad, seed);
  float tiltSum = 1.;
  float2 wide = float2(0.);
  float wideSum = 0.;
  float toEdge = 9., edgeSoft = 0.;

  for (int i = 0; i < MAX_CRUMPLE_COUNT; i++) {
    if (float(i) >= crumpleN) break;
    if (float(i) == idx) continue;
    float4 sd = seeds[i];
    float2 p = sd.xy;
    float2 rand = sd.zw;

    float2 d = uv - p;
    float dsq = dot(d, d);

    if (dsq < shoulderLimit * shoulderLimit) {
      float di = sqrt(dsq);
      float shoulder = lst(.5, 0., di - l);
      wide += shoulder * (d / max(di, 1e-4) - dir);
      wideSum += shoulder;
    }

    float pairSoft = .01 + .05 * step(.2, rand.x) + .3 * rand.y;
    float toBisector = (dsq - near) / (.2 * max(length(p - nearP), 1e-4));
    if (toBisector < toEdge) {
      toEdge = toBisector;
      edgeSoft = pairSoft;
    }

    float w = 1. - toBisector / pairSoft;
    if (w > 0.) {
      w *= w;
      tilt += w * getCellTilt(float(i), rand.y, seed);
      tiltSum += w;
    }
  }

  float blend = clamp(toEdge / edgeSoft, 0., 1.);
  float2 sharp = (1. - edge) * ((uv - nearPb) / max(lb, 1e-4) - dir);
  float2 rounding = mix(sharp, wide / max(wideSum, 1.), min(2. * edgeSoft, 1.));
  float radial = l / max(l + toEdge, 1e-4);

  return float4(tilt / tiltSum + rounding * blend * radial, .2 * l, edge);
}

static void getFolds(float2 coord, float2 offset, float2 count, float2 noise, float2 baseFwidth, thread float2& slope,
                     thread float2& dark, thread float2& lift) {
  float2 g = coord * count + .5 * offset + noise;
  float2 dx = fract(g) - .5;
  float2 adx = abs(dx);
  float foldRadius = .3;
  float2 t = clamp(adx / foldRadius, 0., 1.);
  dark = t * t * (3. - 2. * t);
  lift = 1. - t;
  lift *= lift;

  float2 crease = clamp(dx / max(count * baseFwidth, float2(1e-5)), -1., 1.);
  slope = crease * (1. - dark);

  float2 lineWidth = .02 * count * mix(float2(2.5), float2(.8), dark.yx) + .1 * noise;
  slope -= 1. - smoothstep(float2(0.), lineWidth, adx);
}

fragment float4 dollyFragment(DollyQuad q [[stage_in]], constant Uniforms& un [[buffer(0)]],
                              constant DollyInfo& info [[buffer(1)]], texture2d<float> image [[texture(0)]],
                              texture2d<float> noise [[texture(1)]]) {
  bool isImage = un.isImage > .5;
  bool clip = un.clip > .5;
  // without a picture upstream reads a transparent pixel: an aspect ratio of 1
  float imageAspectRatio = isImage ? float(image.get_width()) / float(image.get_height()) : 1.;
  Sizing z = {info.pixels, info.pixels.x / info.size.x, un.fit, un.zoom, un.rotation, un.offsetX, un.offsetY,
              un.originX, un.originY, 0., 0.};
  float2 v_imageUV = imageUV(q.uv, imageAspectRatio, z);

  float2 patternUV = (v_imageUV - .5) * float2(imageAspectRatio, 1.);
  float basePixel = max(length(dfdx(patternUV)), length(dfdy(patternUV)));
  float2 baseFwidth = fwidth(patternUV);

  float pattern = 0.;

  float crumpleDepth = 0.;
  float wrinkleDepth = 0.;
  float foldDepth = 0.;
  float roughness = 0.;
  float fiber = 0.;
  float drops = 0.;

  float grazing = 0.7;
  float lightRad = un.angle * PI / 180.;
  float2 lightDir = float2(sin(lightRad), -cos(lightRad));
  float foldAngleInSector = gmod(un.angle, 90.);
  float foldLightRad = (un.angle - foldAngleInSector + mix(12., 78., foldAngleInSector / 90.)) * PI / 180.;
  float2 foldLightDir = float2(sin(foldLightRad), -cos(foldLightRad));
  float2 relief = float2(0.);
  float2 foldSlope = float2(0.);
  float reliefAmount = 0.;
  float foldInk = 1.;
  float2 crumpleFlow = float2(0.);

  float2 warpNoise = float2(0.);
  if (un.crumples > 0. || un.folds > 0. || un.wrinkles > 0.) {
    warpNoise = smoothNoise(patternUV * .1 + .2 + .6 * fract(.017 * un.seed), noise) - .5;
  }
  float2 crumplesUV = (patternUV * .9) + .012 * warpNoise;

  if (un.crumples > 0.) {
    float4 crumples = getCrumples(crumplesUV, un.crumpleCount, un.seed);

    float2 crumpleTilt = .5 * un.crumples * crumples.xy;
    crumpleTilt -= .1 * max(dot(crumpleTilt, lightDir), 0.) * lightDir;
    relief += crumpleTilt;
    reliefAmount += .6 * un.crumples;
    crumpleFlow = crumples.w * crumpleTilt;

    crumpleDepth = clamp(5. * crumples.z, 0., 1.);
  }

  if (un.wrinkles > 0.) {
    float detailFreq = mix(10., 1., un.wrinkleSize);
    float detailAmp = .2;
    float2 detailGrad = float2(0.);
    float detailDepth = 0., depthSum = 0.;
    for (int i = 0; i < 3; i++) {
      float layerDepth;
      detailGrad += detailAmp * getCrumpleDetail(crumplesUV, detailFreq, 31. * float(i), basePixel, un.seed, layerDepth);
      detailDepth += detailAmp * layerDepth;
      depthSum += detailAmp;
      detailAmp *= (.5 + .2 * detailGrad.x);
      detailFreq *= 2.1;
    }

    float2 detailTilt = 1.5 * un.wrinkles * detailGrad;
    detailTilt -= .65 * max(dot(detailTilt, lightDir), 0.) * lightDir;
    relief += detailTilt;
    reliefAmount += .6 * un.wrinkles;

    wrinkleDepth = clamp(5. * detailDepth / max(depthSum, 1e-4), 0., 1.);
  }

  if (un.folds > 0.) {
    float2 foldOffset = float2(1. - 2. * un.foldOffsetX, 1. - 2. * un.foldOffsetY);
    float2 foldCount = float2(mix(3., .5, un.foldSizeX), mix(3., .5, un.foldSizeY));
    float2 foldNoise = .005 * warpNoise * foldCount;
    float2 uv = patternUV + .03 * crumpleFlow;

    float2 slope, dark, lift;
    getFolds(uv, foldOffset, foldCount, foldNoise, baseFwidth, slope, dark, lift);

    foldSlope = un.folds * slope;
    reliefAmount += 1. * un.folds;
    float2 ink = mix(float2(.96), float2(1.), dark);
    float flatness = dark.x * dark.y;
    foldInk *= mix(1., ink.x * ink.y * mix(.5, .3, flatness), un.folds);

    foldDepth = un.folds * (lift.y * foldLightDir.y - lift.x * foldLightDir.x);
  }

  float unlit = cos(grazing);
  float lit = unlit;

  if (reliefAmount > 0.) {
    float lightFalloff = clamp(.5 + dot(v_imageUV - .5, lightDir), 0., 1.);
    float lightPower = mix(.5, 1., lightFalloff);
    float slope = clamp(dot(relief, lightDir) + dot(foldSlope, foldLightDir), -1.2, 1.2);
    lit = max(cos(slope + grazing), 0.);

    pattern += (clamp(reliefAmount, 0., 1.) * unlit + (lit - unlit)) * foldInk * lightPower;
  }

  patternUV += .04 * crumpleFlow;

  float2 seedShift = floor(fract(un.seed * float2(.7548776662, .5698402909)) * 50.) / 50.;

  if (un.roughness > 0.) {
    roughness = un.roughness * getRoughness(1000. * patternUV, lightDir, seedShift, basePixel, un, noise);
    pattern += roughness;
  }

  if (un.fiber > 0.) {
    fiber = un.fiber * getFiber(50. * patternUV, seedShift, basePixel, un, noise);
    pattern += fiber;
  }

  if (un.drops > 0.) {
    drops = un.drops * getDrops(patternUV * 10., seedShift);
  }

  pattern = clamp(pattern, 0., 1.);

  float3 backColor = un.colorBack.rgb * un.colorBack.a;
  float backOpacity = un.colorBack.a;
  float3 baseColor = un.colorPaper.rgb * un.colorPaper.a;
  float baseOpacity = un.colorPaper.a;
  float3 shadowColor = un.colorShadow.rgb * un.colorShadow.a;
  float shadowOpacity = un.colorShadow.a;

  float notClipped = clip ? .1 : 1.;
  float2 imageCenteredUV = v_imageUV - .5;
  float edgeDist = 2. * max(abs(imageCenteredUV.x), abs(imageCenteredUV.y));
  float wrinkleDistortion = mix(.38, .0175, smoothstep(0., 1., edgeDist));
  float scaleDistortion = .15 * un.crumples * (crumpleDepth - .5) + wrinkleDistortion * un.wrinkles * (wrinkleDepth - .5) +
                          .05 * foldDepth;
  float2 linearDistortion = notClipped * .002 * lightDir * drops;
  float radialDistortion = notClipped * .02 * (roughness + fiber);
  float2 centeredUV = imageCenteredUV * (1. - un.distortion * scaleDistortion);
  centeredUV -= un.distortion * linearDistortion;
  float2 imageUV = .5 + centeredUV * (1. - abs(un.distortion) * radialDistortion * dot(centeredUV, centeredUV));

  float3 color = shadowColor * pattern;
  float opacity = shadowOpacity * pattern;
  color += baseColor * (1. - opacity);
  opacity += baseOpacity * (1. - opacity);

  // the frame's derivatives are taken where every fragment of the quad takes them, as the GLSL's (under a uniform
  // branch) are
  float frame = getUvFrame(imageUV);
  if (isImage) {
    float4 picture = image.sample(imageSampler, imageUV);
    frame *= picture.a;

    float maxC = max(max(picture.r, picture.g), picture.b);
    float minC = min(min(picture.r, picture.g), picture.b);
    float sat = maxC > 0. ? (maxC - minC) / maxC : 0.;
    float midC = picture.r + picture.g + picture.b - maxC - minC;
    float secondaryness = maxC > minC ? (midC - minC) / (maxC - minC) : 0.;
    float satDampen = sat * (1. - .5 * secondaryness);
    float darkDampen = 1. - dot(float3(.2126, .7152, .0722), picture.rgb);
    float dampen = mix(0., .7, un.blending) * max(satDampen, darkDampen);

    float3 paper = float3(1.) - opacity + color;
    float3 pic = picture.rgb * paper * un.blending + picture.rgb * (1. - un.blending);
    pic = mix(pic, float3(1.), .6 * pow(dampen, 2. + 3. * pattern));

    color = mix(color, pic, frame);
    opacity = frame + opacity * (1. - frame);

    if (clip) {
      color *= frame;
      opacity *= frame;
    }
  }

  color *= mix(float3(1.), .5 * un.colorShadow.rgb, drops * shadowOpacity);

  color += backColor * (1. - opacity);
  opacity += backOpacity * (1. - opacity);

  return clamp(float4(color, opacity), 0., 1.);
}
