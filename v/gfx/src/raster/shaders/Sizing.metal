// Sizing.metal: Paper Shaders' vertex shader (github.com/paper-design/shaders, packages/shaders/src/vertex-shader.ts,
// Apache-2.0), what its shaders (Paper.metal, Grain.metal) place their graphics by: fit, zoom (upstream's u_scale),
// rotation, offset, origin and world size. Its outputs are linear in the quad, so each is worked out per fragment here
// from where the fragment is, line for line as the GLSL does it. ShaderLayer compiles it before a builtin's own source.

/// How a builtin's graphics sit in its picture: `res` its size in pixels, `pixelRatio` pixels per logical unit
/// (upstream's device pixels per CSS pixel; world sizes are in logical units), the rest upstream's sizing uniforms.
struct Sizing {
  float2 res;
  float pixelRatio;
  float fit;
  float scale;
  float rotation;
  float offsetX;
  float offsetY;
  float originX;
  float originY;
  float worldWidth;
  float worldHeight;
};

/// gl_Position.xy * .5 at a point of the quad (uv 0...1 from the top left): -.5...5, y up.
static float2 sizingUV(float2 quv) { return float2(quv.x - .5, .5 - quv.y); }

static float3 getBoxSize(float boxRatio, float2 givenBoxSize, thread const Sizing& z) {
  float2 box = float2(0.);
  // fit = none
  box.x = boxRatio * min(givenBoxSize.x / boxRatio, givenBoxSize.y);
  float noFitBoxWidth = box.x;
  if (z.fit == 1.) {  // fit = contain
    box.x = boxRatio * min(z.res.x / boxRatio, z.res.y);
  } else if (z.fit == 2.) {  // fit = cover
    box.x = boxRatio * max(z.res.x / boxRatio, z.res.y);
  }
  box.y = box.x / boxRatio;
  return float3(box, noFitBoxWidth);
}

static float2x2 sizingRotation(thread const Sizing& z) {
  float r = z.rotation * 3.14159265358979323846 / 180.;
  return float2x2(float2(cos(r), sin(r)), float2(-sin(r), cos(r)));
}

static float2 sizingGivenBoxSize(thread const Sizing& z) {
  return max(float2(z.worldWidth, z.worldHeight), float2(1.)) * z.pixelRatio;
}

/// v_objectUV and v_objectBoxSize.
static float2 objectUV(float2 quv, thread const Sizing& z, thread float2& objectBoxSize) {
  float2 uv = sizingUV(quv);
  float2 boxOrigin = float2(.5 - z.originX, z.originY - .5);
  float2 givenBoxSize = sizingGivenBoxSize(z);
  float2 graphicOffset = float2(-z.offsetX, z.offsetY);

  float fixedRatio = 1.;
  float2 fixedRatioBoxGivenSize =
    float2((z.worldWidth == 0.) ? z.res.x : givenBoxSize.x, (z.worldHeight == 0.) ? z.res.y : givenBoxSize.y);

  objectBoxSize = getBoxSize(fixedRatio, fixedRatioBoxGivenSize, z).xy;
  float2 objectWorldScale = z.res.xy / objectBoxSize;

  float2 v = uv;
  v *= objectWorldScale;
  v += boxOrigin * (objectWorldScale - 1.);
  v += graphicOffset;
  v /= z.scale;
  v = sizingRotation(z) * v;
  return v;
}

/// v_patternUV and v_patternBoxSize.
static float2 patternUV(float2 quv, thread const Sizing& z, thread float2& patternBoxSize) {
  float2 uv = sizingUV(quv);
  float2 boxOrigin = float2(.5 - z.originX, z.originY - .5);
  float2 givenBoxSize = sizingGivenBoxSize(z);
  float2 graphicOffset = float2(-z.offsetX, z.offsetY);

  float2 patternBoxGivenSize =
    float2((z.worldWidth == 0.) ? z.res.x : givenBoxSize.x, (z.worldHeight == 0.) ? z.res.y : givenBoxSize.y);
  float patternBoxRatio = patternBoxGivenSize.x / patternBoxGivenSize.y;

  float3 boxSizeData = getBoxSize(patternBoxRatio, patternBoxGivenSize, z);
  patternBoxSize = boxSizeData.xy;
  float patternBoxNoFitBoxWidth = boxSizeData.z;
  float2 patternBoxScale = z.res.xy / patternBoxSize;

  float2 v = uv;
  v += graphicOffset / patternBoxScale;
  v += boxOrigin;
  v -= boxOrigin / patternBoxScale;
  v *= z.res.xy;
  v /= z.pixelRatio;
  if (z.fit > 0.) {
    v *= (patternBoxNoFitBoxWidth / patternBoxSize.x);
  }
  v /= z.scale;
  v = sizingRotation(z) * v;
  v += boxOrigin / patternBoxScale;
  v -= boxOrigin;
  // x100 is a default multiplier between vertex and fragmant shaders
  // we use it to avoid UV presision issues
  v *= .01;
  return v;
}

/// v_imageUV, for a picture of aspect ratio `ar`.
static float2 imageUV(float2 quv, float ar, thread const Sizing& z) {
  float2 uv = sizingUV(quv);
  float2 boxOrigin = float2(.5 - z.originX, z.originY - .5);
  float2 graphicOffset = float2(-z.offsetX, z.offsetY);

  float2 imageBoxSize;
  if (z.fit == 1.) {  // contain
    imageBoxSize.x = min(z.res.x / ar, z.res.y) * ar;
  } else if (z.fit == 2.) {  // cover
    imageBoxSize.x = max(z.res.x / ar, z.res.y) * ar;
  } else {
    imageBoxSize.x = min(10.0, 10.0 / ar * ar);
  }
  imageBoxSize.y = imageBoxSize.x / ar;
  float2 imageBoxScale = z.res.xy / imageBoxSize;

  float2 v = uv;
  v *= imageBoxScale;
  v += boxOrigin * (imageBoxScale - 1.);
  v += graphicOffset;
  v /= z.scale;
  v.x *= ar;
  v = sizingRotation(z) * v;
  v.x /= ar;

  v += .5;
  v.y = 1. - v.y;
  return v;
}
