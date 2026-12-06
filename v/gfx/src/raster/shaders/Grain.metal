// Grain.metal: Paper Shaders' grain gradient (github.com/paper-design/shaders, packages/shaders/src/shaders/
// grain-gradient.ts, Apache-2.0), @dolly/graphics/draw's grainGradient(): up to seven colours in one of seven moving
// shapes (wave, dots, truchet, corners, ripple, blob, sphere), broken up by grainy noise. Ported line for line from its
// GLSL, reading the same noise as Paper.metal (PaperNoise.png) with the same filtering; the vertex shader's v_objectUV
// and v_patternUV are Sizing.metal's. ShaderLayer compiles it after its prelude, the `struct Uniforms` grainGradient()
// declares (src/graphics/draw/grain.ts: the names used here; upstream's u_colors[7] is color0...color6) and
// Sizing.metal, with safe maths. Its colour is premultiplied as the GLSL's is.

#define TWO_PI 6.28318530718
#define PI 3.14159265358979323846
#define MAX_COLOR_COUNT 7

constexpr sampler noiseSampler(filter::linear, address::clamp_to_edge);

/// GLSL's mod: x - y * floor(x / y) (Metal's fmod truncates).
static float3 gmod(float3 x, float y) { return x - y * floor(x / y); }
static float2 gmod(float2 x, float y) { return x - y * floor(x / y); }
/// GLSL's clamp, min(max(x, lo), hi), for upstream's clamp(0., 1., x) (the arguments turned round: min(1., x)).
static float gclamp(float x, float lo, float hi) { return min(max(x, lo), hi); }

static float3 permute(float3 x) { return gmod(((x * 34.0) + 1.0) * x, 289.0); }
static float snoise(float2 v) {
  const float4 C = float4(0.211324865405187, 0.366025403784439, -0.577350269189626, 0.024390243902439);
  float2 i = floor(v + dot(v, C.yy));
  float2 x0 = v - i + dot(i, C.xx);
  float2 i1;
  i1 = (x0.x > x0.y) ? float2(1.0, 0.0) : float2(0.0, 1.0);
  float4 x12 = x0.xyxy + C.xxzz;
  x12.xy -= i1;
  i = gmod(i, 289.0);
  float3 p = permute(permute(i.y + float3(0.0, i1.y, 1.0)) + i.x + float3(0.0, i1.x, 1.0));
  float3 m = max(0.5 - float3(dot(x0, x0), dot(x12.xy, x12.xy), dot(x12.zw, x12.zw)), 0.0);
  m = m * m;
  m = m * m;
  float3 x = 2.0 * fract(p * C.www) - 1.0;
  float3 h = abs(x) - 0.5;
  float3 ox = floor(x + 0.5);
  float3 a0 = x - ox;
  m *= 1.79284291400159 - 0.85373472095314 * (a0 * a0 + h * h);
  float3 g;
  g.x = a0.x * x0.x + h.x * x0.y;
  g.yz = a0.yz * x12.xz + h.yz * x12.yw;
  return 130.0 * dot(m, g);
}

static float2 rotate(float2 uv, float th) { return float2x2(float2(cos(th), sin(th)), float2(-sin(th), cos(th))) * uv; }

static float randomR(float2 p, texture2d<float> noiseTex) {
  float2 uv = floor(p) / 100. + .5;
  return noiseTex.sample(noiseSampler, fract(uv)).r;
}

static float valueNoiseR(float2 st, texture2d<float> noiseTex) {
  float2 i = floor(st);
  float2 f = fract(st);
  float a = randomR(i, noiseTex);
  float b = randomR(i + float2(1.0, 0.0), noiseTex);
  float c = randomR(i + float2(0.0, 1.0), noiseTex);
  float d = randomR(i + float2(1.0, 1.0), noiseTex);
  float2 u = f * f * (3.0 - 2.0 * f);
  float x1 = mix(a, b, u.x);
  float x2 = mix(c, d, u.x);
  return mix(x1, x2, u.y);
}
static float4 fbmR(float2 n0, float2 n1, float2 n2, float2 n3, texture2d<float> noiseTex) {
  float amplitude = 0.2;
  float4 total = float4(0.);
  for (int i = 0; i < 3; i++) {
    n0 = rotate(n0, 0.3);
    n1 = rotate(n1, 0.3);
    n2 = rotate(n2, 0.3);
    n3 = rotate(n3, 0.3);
    total.x += valueNoiseR(n0, noiseTex) * amplitude;
    total.y += valueNoiseR(n1, noiseTex) * amplitude;
    total.z += valueNoiseR(n2, noiseTex) * amplitude;
    total.z += valueNoiseR(n3, noiseTex) * amplitude;
    n0 *= 1.99;
    n1 *= 1.99;
    n2 *= 1.99;
    n3 *= 1.99;
    amplitude *= 0.6;
  }
  return total;
}

static float hash11(float p) {
  p = fract(p * 0.3183099) + 0.1;
  p *= p + 19.19;
  return fract(p * p);
}

static float2 truchet(float2 uv, float idx) {
  idx = fract(((idx - .5) * 2.));
  if (idx > 0.75) {
    uv = float2(1.0) - uv;
  } else if (idx > 0.5) {
    uv = float2(1.0 - uv.x, uv.y);
  } else if (idx > 0.25) {
    uv = 1.0 - float2(1.0 - uv.x, uv.y);
  }
  return uv;
}

fragment float4 dollyFragment(DollyQuad q [[stage_in]], constant Uniforms& un [[buffer(0)]],
                              constant DollyInfo& info [[buffer(1)]], texture2d<float> noiseTex [[texture(1)]]) {
  Sizing z = {info.pixels, info.pixels.x / info.size.x, un.fit, un.zoom, un.rotation, un.offsetX, un.offsetY,
              un.originX, un.originY, un.worldWidth, un.worldHeight};
  float2 v_objectBoxSize, v_patternBoxSize;
  float2 v_objectUV = objectUV(q.uv, z, v_objectBoxSize);
  float2 v_patternUV = patternUV(q.uv, z, v_patternBoxSize);
  float2 u_resolution = z.res;
  float u_pixelRatio = z.pixelRatio;
  const float4 u_colors[MAX_COLOR_COUNT] = {un.color0, un.color1, un.color2, un.color3,
                                            un.color4, un.color5, un.color6};

  const float firstFrameOffset = 7.;
  float t = .1 * (un.time + firstFrameOffset);

  float2 shape_uv = float2(0.);
  float2 grain_uv = float2(0.);

  float r = un.rotation * PI / 180.;
  float cr = cos(r);
  float sr = sin(r);
  float2x2 graphicRotation = float2x2(float2(cr, sr), float2(-sr, cr));
  float2 graphicOffset = float2(-un.offsetX, un.offsetY);

  if (un.shape > 3.5) {
    shape_uv = v_objectUV;
    grain_uv = shape_uv;

    // apply inverse transform to grain_uv so it respects the originXY
    grain_uv = transpose(graphicRotation) * grain_uv;
    grain_uv *= un.zoom;
    grain_uv -= graphicOffset;
    grain_uv *= v_objectBoxSize;
    grain_uv *= .7;
  } else {
    shape_uv = .5 * v_patternUV;
    grain_uv = 100. * v_patternUV;

    // apply inverse transform to grain_uv so it respects the originXY
    grain_uv = transpose(graphicRotation) * grain_uv;
    grain_uv *= un.zoom;
    if (un.fit > 0.) {
      float2 givenBoxSize = float2(un.worldWidth, un.worldHeight);
      givenBoxSize = max(givenBoxSize, float2(1.)) * u_pixelRatio;
      float patternBoxRatio = givenBoxSize.x / givenBoxSize.y;
      float2 patternBoxGivenSize = float2((un.worldWidth == 0.) ? u_resolution.x : givenBoxSize.x,
                                          (un.worldHeight == 0.) ? u_resolution.y : givenBoxSize.y);
      patternBoxRatio = patternBoxGivenSize.x / patternBoxGivenSize.y;
      float patternBoxNoFitBoxWidth =
        patternBoxRatio * min(patternBoxGivenSize.x / patternBoxRatio, patternBoxGivenSize.y);
      grain_uv /= (patternBoxNoFitBoxWidth / v_patternBoxSize.x);
    }
    float2 patternBoxScale = u_resolution.xy / v_patternBoxSize;
    grain_uv -= graphicOffset / patternBoxScale;
    grain_uv *= 1.6;
  }

  float shape = 0.;

  if (un.shape < 1.5) {
    // Sine wave

    float wave = cos(.5 * shape_uv.x - 4. * t) * sin(1.5 * shape_uv.x + 2. * t) * (.75 + .25 * cos(6. * t));
    shape = 1. - smoothstep(-1., 1., shape_uv.y + wave);

  } else if (un.shape < 2.5) {
    // Grid (dots)

    float stripeIdx = floor(2. * shape_uv.x / TWO_PI);
    float rand = hash11(stripeIdx * 100.);
    rand = sign(rand - .5) * pow(4. * abs(rand), .3);
    shape = sin(shape_uv.x) * cos(shape_uv.y - 5. * rand * t);
    shape = pow(abs(shape), 4.);

  } else if (un.shape < 3.5) {
    // Truchet pattern

    float n2 = valueNoiseR(shape_uv * .4 - 3.75 * t, noiseTex);
    shape_uv.x += 10.;
    shape_uv *= .6;

    float2 tile = truchet(fract(shape_uv), randomR(floor(shape_uv), noiseTex));

    float distance1 = length(tile);
    float distance2 = length(tile - float2(1.));

    n2 -= .5;
    n2 *= .1;
    shape = smoothstep(.2, .55, distance1 + n2) * (1. - smoothstep(.45, .8, distance1 - n2));
    shape += smoothstep(.2, .55, distance2 + n2) * (1. - smoothstep(.45, .8, distance2 - n2));

    shape = pow(shape, 1.5);

  } else if (un.shape < 4.5) {
    // Corners

    shape_uv *= .6;
    float2 outer = float2(.5);

    float2 bl = smoothstep(float2(0.), outer, shape_uv + float2(.1 + .1 * sin(3. * t), .2 - .1 * sin(5.25 * t)));
    float2 tr = smoothstep(float2(0.), outer, 1. - shape_uv);
    shape = 1. - bl.x * bl.y * tr.x * tr.y;

    shape_uv = -shape_uv;
    bl = smoothstep(float2(0.), outer, shape_uv + float2(.1 + .1 * sin(3. * t), .2 - .1 * cos(5.25 * t)));
    tr = smoothstep(float2(0.), outer, 1. - shape_uv);
    shape -= bl.x * bl.y * tr.x * tr.y;

    shape = 1. - smoothstep(0., 1., shape);

  } else if (un.shape < 5.5) {
    // Ripple

    shape_uv *= 2.;
    float dist = length(.4 * shape_uv);
    float waves = sin(pow(dist, 1.2) * 5. - 3. * t) * .5 + .5;
    shape = waves;

  } else if (un.shape < 6.5) {
    // Blob

    t *= 2.;

    float2 f1_traj = .25 * float2(1.3 * sin(t), .2 + 1.3 * cos(.6 * t + 4.));
    float2 f2_traj = .2 * float2(1.2 * sin(-t), 1.3 * sin(1.6 * t));
    float2 f3_traj = .25 * float2(1.7 * cos(-.6 * t), cos(-1.6 * t));
    float2 f4_traj = .3 * float2(1.4 * cos(.8 * t), 1.2 * sin(-.6 * t - 3.));

    shape = .5 * pow(1. - gclamp(0., 1., length(shape_uv + f1_traj)), 5.);
    shape += .5 * pow(1. - gclamp(0., 1., length(shape_uv + f2_traj)), 5.);
    shape += .5 * pow(1. - gclamp(0., 1., length(shape_uv + f3_traj)), 5.);
    shape += .5 * pow(1. - gclamp(0., 1., length(shape_uv + f4_traj)), 5.);

    shape = smoothstep(.0, .9, shape);
    float edge = smoothstep(.25, .3, shape);
    shape = mix(.0, shape, edge);

  } else {
    // Sphere

    shape_uv *= 2.;
    float d = 1. - pow(length(shape_uv), 2.);
    float3 pos = float3(shape_uv, sqrt(max(d, 0.)));
    float3 lightPos = normalize(float3(cos(1.5 * t), .8, sin(1.25 * t)));
    shape = .5 + .5 * dot(lightPos, pos);
    shape *= step(0., d);
  }

  float baseNoise = snoise(grain_uv * .5);
  float4 fbmVals = fbmR(.002 * grain_uv + 10., .003 * grain_uv, .001 * grain_uv, rotate(.4 * grain_uv, 2.), noiseTex);
  float grainDist = baseNoise * snoise(grain_uv * .2) - fbmVals.x - fbmVals.y;
  float rawNoise = .75 * baseNoise - fbmVals.w - fbmVals.z;
  float noise = clamp(rawNoise, 0., 1.);

  shape += un.intensity * 2. / un.colorsCount * (grainDist + .5);
  shape += un.noise * 10. / un.colorsCount * noise;

  float aa = fwidth(shape);

  shape = clamp(shape - .5 / un.colorsCount, 0., 1.);
  float totalShape = smoothstep(0., un.softness + 2. * aa, clamp(shape * un.colorsCount, 0., 1.));
  float mixer = shape * (un.colorsCount - 1.);

  int cntStop = int(un.colorsCount) - 1;
  float4 gradient = u_colors[0];
  gradient.rgb *= gradient.a;
  for (int i = 1; i < MAX_COLOR_COUNT; i++) {
    if (i > cntStop) break;

    float localT = clamp(mixer - float(i - 1), 0., 1.);
    localT = smoothstep(.5 - .5 * un.softness - aa, .5 + .5 * un.softness + aa, localT);

    float4 c = u_colors[i];
    c.rgb *= c.a;
    gradient = mix(gradient, c, localT);
  }

  float3 color = gradient.rgb * totalShape;
  float opacity = gradient.a * totalShape;

  float3 bgColor = un.colorBack.rgb * un.colorBack.a;
  color = color + bgColor * (1.0 - opacity);
  opacity = opacity + un.colorBack.a * (1.0 - opacity);

  return clamp(float4(color, opacity), 0., 1.);
}
