//go:build darwin && !ios

package motion_test

const scene3DMetalSource = scene3DMetalPartA + scene3DMetalPartB

const scene3DMetalPartA = `// Scene3D.metal: the native 3D's shaders. The lighting is Three.js r180's MeshPhysicalMaterial, chunk for chunk (bsdfs,
// lights_physical_pars_fragment, envmap_physical_pars_fragment, cube_uv_reflection_fragment), so a scene moved off
// Three.js keeps its look; the environment is its PMREM (cubeUV atlas and spherical Gaussian blur), the post chain its
// UnrealBloomPass and OutputPass. Where Metal and GL differ the GL answer is kept: dFdy is GL's (y up), textures are
// sampled with GL's flipped v, and GLSL's mod is floor-based.
#include <metal_stdlib>
using namespace metal;

#define PI 3.141592653589793
#define RECIPROCAL_PI 0.3183098861837907
#define EPSILON 1e-6

inline float pow2(float x) { return x * x; }
inline float pow4(float x) { float x2 = x * x; return x2 * x2; }
inline float max3(float3 v) { return max(max(v.x, v.y), v.z); }
inline float glmod(float x, float y) { return x - y * floor(x / y); }
inline float3 inverseTransformDirection(float3 dir, float4x4 view) {
  // (vec4(dir, 0.0) * viewMatrix).xyz: the transpose of the view's rotation
  return normalize(float3(dot(dir, view[0].xyz), dot(dir, view[1].xyz), dot(dir, view[2].xyz)));
}

// ---------------------------------------------------------------------------------------------------------------------
// uniforms

struct FrameU {
  float4x4 view;        // the camera's world matrix, inverted
  float4x4 proj;        // projection, z mapped to Metal's 0...1
  float4 lights;        // x: light count, y: shadow light index (-1 if none)
  float4 env;           // x: 1 with an environment, y: its intensity
  float4 time;          // x: seconds (sky, dust)
  float4x4 shadowMatrix;
  float4 shadowParams;  // x: enabled (1/0), y: bias, z: pcfStep (radius / size)
};
struct LightU {
  float4 color;       // rgb: colour times intensity, w: 0 hemisphere, 1 directional, 2 point
  float4 vec;         // view space: a hemisphere's or directional light's direction (normalized), a point light's position
  float4 params;      // point: x distance, y decay
  float4 ground;      // hemisphere: ground colour times intensity
};
struct DrawU {
  float4x4 model;
  float4x4 modelView;
  float4x4 normalMatrix;  // inverse transpose of modelView's upper 3x3
  float4 flags;           // x: flip the normal (back side), y: double sided, z: receiveShadow
};
struct MaterialU {
  float4 color;       // rgb linear, a: opacity
  float4 pbr;         // roughness, metalness, clearcoat, clearcoatRoughness
  float4 sheen;       // sheenColor (times sheen), sheenRoughness
  float4 extra;       // x: anisotropy, y: alphaTest, z: has a map, w: opaque (alpha written as 1)
  float4 features;    // x: clearcoat on, y: sheen on, z: anisotropy on
  float4 emissive;    // rgb: emissive * emissiveIntensity, w: has emissive (1/0)
  float4 maps;        // x: hasNormalMap, y: hasRoughnessMap, z: hasMetalnessMap, w: hasEmissiveMap
};
struct ShadowDrawU {
  float4x4 lightViewProj;
  float4x4 model;
};
struct SkyU {
  float4 top, mid, bottom, glowDir, glowColor;  // rgb (glowDir xyz)
  float4 params;      // x: glow, y: stars
};
struct DustU {
  float4 color;       // rgb, a: alpha
  float4 params;      // x: pixel ratio
};

struct VIn {
  float3 position [[attribute(0)]];
  float3 normal [[attribute(1)]];
  float2 uv [[attribute(2)]];
};

// ---------------------------------------------------------------------------------------------------------------------
// cubeUV: Three.js's PMREM atlas (cube_uv_reflection_fragment). The atlas is 768 x 1024 for a 256 cube: rows count up
// from the atlas's first row as GL's y does, which is how every pass here reads and writes it.

constant float CUBEUV_MAX_MIP = 8.0;
constant float CUBEUV_TEXEL_WIDTH = 1.0 / 768.0;
constant float CUBEUV_TEXEL_HEIGHT = 1.0 / 1024.0;
constant float cubeUV_minMipLevel = 4.0;
constant float cubeUV_minTileSize = 16.0;

float getFace(float3 direction) {
  float3 a = abs(direction);
  float face = -1.0;
  if (a.x > a.z) {
    if (a.x > a.y) face = direction.x > 0.0 ? 0.0 : 3.0;
    else face = direction.y > 0.0 ? 1.0 : 4.0;
  } else {
    if (a.z > a.y) face = direction.z > 0.0 ? 2.0 : 5.0;
    else face = direction.y > 0.0 ? 1.0 : 4.0;
  }
  return face;
}
float2 getUV(float3 direction, float face) {
  float2 uv;
  if (face == 0.0) uv = float2(direction.z, direction.y) / abs(direction.x);
  else if (face == 1.0) uv = float2(-direction.x, -direction.z) / abs(direction.y);
  else if (face == 2.0) uv = float2(-direction.x, direction.y) / abs(direction.z);
  else if (face == 3.0) uv = float2(-direction.z, direction.y) / abs(direction.x);
  else if (face == 4.0) uv = float2(-direction.x, direction.z) / abs(direction.y);
  else uv = float2(direction.x, direction.y) / abs(direction.z);
  return 0.5 * (uv + 1.0);
}
float3 bilinearCubeUV(texture2d<float> envMap, sampler s, float3 direction, float mipInt) {
  float face = getFace(direction);
  float filterInt = max(cubeUV_minMipLevel - mipInt, 0.0);
  mipInt = max(mipInt, cubeUV_minMipLevel);
  float faceSize = exp2(mipInt);
  float2 uv = getUV(direction, face) * (faceSize - 2.0) + 1.0;
  if (face > 2.0) { uv.y += faceSize; face -= 3.0; }
  uv.x += face * faceSize;
  uv.x += filterInt * 3.0 * cubeUV_minTileSize;
  uv.y += 4.0 * (exp2(CUBEUV_MAX_MIP) - faceSize);
  uv.x *= CUBEUV_TEXEL_WIDTH;
  uv.y *= CUBEUV_TEXEL_HEIGHT;
  return envMap.sample(s, uv, level(0)).rgb;
}
float roughnessToMip(float roughness) {
  float mip = 0.0;
  if (roughness >= 0.8) mip = (1.0 - roughness) * (-1.0 - -2.0) / (1.0 - 0.8) + -2.0;
  else if (roughness >= 0.4) mip = (0.8 - roughness) * (2.0 - -1.0) / (0.8 - 0.4) + -1.0;
  else if (roughness >= 0.305) mip = (0.4 - roughness) * (3.0 - 2.0) / (0.4 - 0.305) + 2.0;
  else if (roughness >= 0.21) mip = (0.305 - roughness) * (4.0 - 3.0) / (0.305 - 0.21) + 3.0;
  else mip = -2.0 * log2(1.16 * roughness);
  return mip;
}
float4 textureCubeUV(texture2d<float> envMap, sampler s, float3 sampleDir, float roughness) {
  float mip = clamp(roughnessToMip(roughness), -2.0, CUBEUV_MAX_MIP);
  float mipF = fract(mip);
  float mipInt = floor(mip);
  float3 color0 = bilinearCubeUV(envMap, s, sampleDir, mipInt);
  if (mipF == 0.0) return float4(color0, 1.0);
  float3 color1 = bilinearCubeUV(envMap, s, sampleDir, mipInt + 1.0);
  return float4(mix(color0, color1, mipF), 1.0);
}

// ---------------------------------------------------------------------------------------------------------------------
// BSDFs (bsdfs, lights_physical_pars_fragment)

struct PhysicalMaterial {
  float3 diffuseColor;
  float roughness;
  float3 specularColor;
  float specularF90;
  float clearcoat;
  float clearcoatRoughness;
  float3 clearcoatF0;
  float clearcoatF90;
  float3 sheenColor;
  float sheenRoughness;
  float anisotropy;
  float alphaT;
  float3 anisotropyT;
  float3 anisotropyB;
};

inline float3 BRDF_Lambert(float3 diffuseColor) { return RECIPROCAL_PI * diffuseColor; }
inline float3 F_Schlick(float3 f0, float f90, float dotVH) {
  float fresnel = exp2((-5.55473 * dotVH - 6.98316) * dotVH);
  return f0 * (1.0 - fresnel) + (f90 * fresnel);
}
float V_GGX_SmithCorrelated(float alpha, float dotNL, float dotNV) {
  float a2 = pow2(alpha);
  float gv = dotNL * sqrt(a2 + (1.0 - a2) * pow2(dotNV));
  float gl = dotNV * sqrt(a2 + (1.0 - a2) * pow2(dotNL));
  return 0.5 / max(gv + gl, EPSILON);
}
float D_GGX(float alpha, float dotNH) {
  float a2 = pow2(alpha);
  float denom = pow2(dotNH) * (a2 - 1.0) + 1.0;
  return RECIPROCAL_PI * a2 / pow2(denom);
}
float V_GGX_SmithCorrelated_Anisotropic(float alphaT, float alphaB, float dotTV, float dotBV, float dotTL, float dotBL,
                                        float dotNV, float dotNL) {
  float gv = dotNL * length(float3(alphaT * dotTV, alphaB * dotBV, dotNV));
  float gl = dotNV * length(float3(alphaT * dotTL, alphaB * dotBL, dotNL));
  float v = 0.5 / (gv + gl);
  return saturate(v);
}
float D_GGX_Anisotropic(float alphaT, float alphaB, float dotNH, float dotTH, float dotBH) {
  float a2 = alphaT * alphaB;
  float3 v = float3(alphaB * dotTH, alphaT * dotBH, a2 * dotNH);
  float v2 = max(dot(v, v), 1e-12);
  float w2 = a2 / v2;
  return RECIPROCAL_PI * a2 * pow2(w2);
}
inline float3 safeNormalize(float3 v, float3 fallback) {
  return length_squared(v) > 1e-12 ? normalize(v) : fallback;
}
float3 BRDF_GGX_Clearcoat(float3 lightDir, float3 viewDir, float3 normal, thread const PhysicalMaterial& m) {
  float alpha = pow2(m.clearcoatRoughness);
  float3 halfDir = safeNormalize(lightDir + viewDir, normal);
  float dotNL = saturate(dot(normal, lightDir));
  float dotNV = saturate(dot(normal, viewDir));
  float dotNH = saturate(dot(normal, halfDir));
  float dotVH = saturate(dot(viewDir, halfDir));
  float3 F = F_Schlick(m.clearcoatF0, m.clearcoatF90, dotVH);
  float V = V_GGX_SmithCorrelated(alpha, dotNL, dotNV);
  float D = D_GGX(alpha, dotNH);
  return F * (V * D);
}
float3 BRDF_GGX(float3 lightDir, float3 viewDir, float3 normal, thread const PhysicalMaterial& m, bool anisotropic) {
  float alpha = pow2(m.roughness);
  float3 halfDir = safeNormalize(lightDir + viewDir, normal);
  float dotNL = saturate(dot(normal, lightDir));
  float dotNV = saturate(dot(normal, viewDir));
  float dotNH = saturate(dot(normal, halfDir));
  float dotVH = saturate(dot(viewDir, halfDir));
  float3 F = F_Schlick(m.specularColor, m.specularF90, dotVH);
  float V, D;
  if (anisotropic) {
    float dotTL = dot(m.anisotropyT, lightDir), dotTV = dot(m.anisotropyT, viewDir), dotTH = dot(m.anisotropyT, halfDir);
    float dotBL = dot(m.anisotropyB, lightDir), dotBV = dot(m.anisotropyB, viewDir), dotBH = dot(m.anisotropyB, halfDir);
    V = V_GGX_SmithCorrelated_Anisotropic(m.alphaT, alpha, dotTV, dotBV, dotTL, dotBL, dotNV, dotNL);
    D = D_GGX_Anisotropic(m.alphaT, alpha, dotNH, dotTH, dotBH);
  } else {
    V = V_GGX_SmithCorrelated(alpha, dotNL, dotNV);
    D = D_GGX(alpha, dotNH);
  }
  return F * (V * D);
}
float D_Charlie(float roughness, float dotNH) {
  float alpha = pow2(roughness);
  float invAlpha = 1.0 / alpha;
  float cos2h = dotNH * dotNH;
  float sin2h = max(1.0 - cos2h, 0.0078125);
  return (2.0 + invAlpha) * pow(sin2h, invAlpha * 0.5) / (2.0 * PI);
}
float V_Neubelt(float dotNV, float dotNL) { return saturate(1.0 / (4.0 * (dotNL + dotNV - dotNL * dotNV))); }
float3 BRDF_Sheen(float3 lightDir, float3 viewDir, float3 normal, float3 sheenColor, float sheenRoughness) {
  float3 halfDir = safeNormalize(lightDir + viewDir, normal);
  float dotNL = saturate(dot(normal, lightDir));
  float dotNV = saturate(dot(normal, viewDir));
  float dotNH = saturate(dot(normal, halfDir));
  return sheenColor * (D_Charlie(sheenRoughness, dotNH) * V_Neubelt(dotNV, dotNL));
}
float IBLSheenBRDF(float3 normal, float3 viewDir, float roughness) {
  float dotNV = saturate(dot(normal, viewDir));
  float r2 = roughness * roughness;
  float a = roughness < 0.25 ? -339.2 * r2 + 161.4 * roughness - 25.9 : -8.48 * r2 + 14.3 * roughness - 9.95;
  float b = roughness < 0.25 ? 44.0 * r2 - 23.7 * roughness + 3.26 : 1.97 * r2 - 3.27 * roughness + 0.72;
  float DG = exp(a * dotNV + b) + (roughness < 0.25 ? 0.0 : 0.1 * (roughness - 0.25));
  return saturate(DG * RECIPROCAL_PI);
}
float2 DFGApprox(float3 normal, float3 viewDir, float roughness) {
  float dotNV = saturate(dot(normal, viewDir));
  const float4 c0 = float4(-1, -0.0275, -0.572, 0.022);
  const float4 c1 = float4(1, 0.0425, 1.04, -0.04);
  float4 r = roughness * c0 + c1;
  float a004 = min(r.x * r.x, exp2(-9.28 * dotNV)) * r.x + r.y;
  return float2(-1.04, 1.04) * a004 + r.zw;
}
float3 EnvironmentBRDF(float3 normal, float3 viewDir, float3 specularColor, float specularF90, float roughness) {
  float2 fab = DFGApprox(normal, viewDir, roughness);
  return specularColor * fab.x + specularF90 * fab.y;
}
void computeMultiscattering(float3 normal, float3 viewDir, float3 specularColor, float specularF90, float roughness,
                            thread float3& singleScatter, thread float3& multiScatter) {
  float2 fab = DFGApprox(normal, viewDir, roughness);
  float3 Fr = specularColor;
  float3 FssEss = Fr * fab.x + specularF90 * fab.y;
  float Ess = fab.x + fab.y;
  float Ems = 1.0 - Ess;
  float3 Favg = Fr + (1.0 - Fr) * 0.047619;
  float3 Fms = FssEss * Favg / (1.0 - Ems * Favg);
  singleScatter += FssEss;
  multiScatter += Fms * Ems;
}
float getDistanceAttenuation(float lightDistance, float cutoffDistance, float decayExponent) {
  float distanceFalloff = 1.0 / max(pow(lightDistance, decayExponent), 0.01);
  if (cutoffDistance > 0.0) distanceFalloff *= pow2(saturate(1.0 - pow4(lightDistance / cutoffDistance)));
  return distanceFalloff;
}
// normal_fragment_begin's getTangentFrame, with GL's dFdy
float3x3 getTangentFrame(float3 eye_pos, float3 surf_norm, float2 uv) {
  float3 q0 = dfdx(eye_pos);
  float3 q1 = -dfdy(eye_pos);
  float2 st0 = dfdx(uv);
  float2 st1 = -dfdy(uv);
  float3 N = surf_norm;
  float3 q1perp = cross(q1, N);
  float3 q0perp = cross(N, q0);
  float3 T = q1perp * st0.x + q0perp * st1.x;
  float3 B = q1perp * st0.y + q0perp * st1.y;
  float det = max(dot(T, T), dot(B, B));
  float scale = (det == 0.0) ? 0.0 : rsqrt(det);
  return float3x3(T * scale, B * scale, N);
}

// ---------------------------------------------------------------------------------------------------------------------
// meshes

struct VOut {
  float4 position [[position]];
  float3 normal;
  float3 viewPosition;
  float2 uv;
};

struct VOutPBR {
  float4 position [[position]];
  float3 normal;
  float3 viewPosition;
  float2 uv;
  float3 worldPos;
};

vertex float4 shadowVertex(VIn in [[stage_in]], constant ShadowDrawU& s [[buffer(1)]]) {
  return s.lightViewProj * (s.model * float4(in.position, 1.0));
}

float computeShadow(float3 worldPos, constant FrameU& f, depth2d<float> shadowMap, sampler shadowSampler) {
  float4 lp = f.shadowMatrix * float4(worldPos, 1.0);
  float3 proj = lp.xyz / lp.w;
  float2 uv = float2(proj.x * 0.5 + 0.5, 0.5 - proj.y * 0.5);
  if (uv.x < 0.0 || uv.x > 1.0 || uv.y < 0.0 || uv.y > 1.0 || proj.z < 0.0 || proj.z > 1.0) return 1.0;
  float depth = proj.z - f.shadowParams.y;
  float step = f.shadowParams.z;
  float sum = 0.0;
  for (int dy = -1; dy <= 1; dy++) {
    for (int dx = -1; dx <= 1; dx++) {
      sum += shadowMap.sample_compare(shadowSampler, uv + float2(float(dx), float(dy)) * step, depth);
    }
  }
  return sum / 9.0;
}

vertex VOut meshVertex(VIn in [[stage_in]], constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]]) {
  VOut out;
  float4 mv = d.modelView * float4(in.position, 1.0);
  out.position = f.proj * mv;
  float3 n = (d.normalMatrix * float4(in.normal, 0.0)).xyz;
  if (d.flags.x > 0.5) n = -n;
  out.normal = normalize(n);
  out.viewPosition = -mv.xyz;
  out.uv = in.uv;
  return out;
}

vertex VOutPBR meshPBRVertex(VIn in [[stage_in]], constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]]) {
  VOutPBR out;
  float4 mv = d.modelView * float4(in.position, 1.0);
  out.position = f.proj * mv;
  float3 n = (d.normalMatrix * float4(in.normal, 0.0)).xyz;
  if (d.flags.x > 0.5) n = -n;
  out.normal = normalize(n);
  out.viewPosition = -mv.xyz;
  out.uv = in.uv;
  out.worldPos = (d.model * float4(in.position, 1.0)).xyz;
  return out;
}

fragment float4 physicalFragment(VOut in [[stage_in]], bool front [[front_facing]], constant FrameU& f [[buffer(1)]],
                                 constant DrawU& d [[buffer(2)]], constant MaterialU& mu [[buffer(3)]],
                                 constant LightU* lights [[buffer(4)]], texture2d<float> envMap [[texture(0)]],
                                 sampler envSampler [[sampler(0)]]) {
  float4 diffuseColor = mu.color;
  float faceDirection = front ? 1.0 : -1.0;
  float3 normal = normalize(in.normal);
  if (d.flags.y > 0.5) normal *= faceDirection;
  bool anisotropic = mu.features.z > 0.5, useClearcoat = mu.features.x > 0.5, useSheen = mu.features.y > 0.5;
  float3x3 tbn = float3x3(1.0);
  if (anisotropic) {
    tbn = getTangentFrame(-in.viewPosition, normal, in.uv);
    if (d.flags.y > 0.5) { tbn[0] *= faceDirection; tbn[1] *= faceDirection; }
  }
  float3 nonPerturbedNormal = normal;
  float3 clearcoatNormal = nonPerturbedNormal;
  float roughnessFactor = mu.pbr.x, metalnessFactor = mu.pbr.y;

  PhysicalMaterial material;
  material.diffuseColor = diffuseColor.rgb * (1.0 - metalnessFactor);
  float3 dxy = max(abs(dfdx(nonPerturbedNormal)), abs(dfdy(nonPerturbedNormal)));
  float geometryRoughness = max(max(dxy.x, dxy.y), dxy.z);
  material.roughness = max(roughnessFactor, 0.0525);
  material.roughness += geometryRoughness;
  material.roughness = min(material.roughness, 1.0);
  // IOR 1.5, specularIntensity 1, specularColor white
  material.specularF90 = mix(1.0, 1.0, metalnessFactor);
  material.specularColor = mix(min(pow2((1.5 - 1.0) / (1.5 + 1.0)) * float3(1.0), float3(1.0)) * 1.0, diffuseColor.rgb,
                               metalnessFactor);
  material.clearcoat = saturate(mu.pbr.z);
  material.clearcoatRoughness = max(mu.pbr.w, 0.0525);
  material.clearcoatRoughness += geometryRoughness;
  material.clearcoatRoughness = min(material.clearcoatRoughness, 1.0);
  material.clearcoatF0 = float3(0.04);
  material.clearcoatF90 = 1.0;
  material.sheenColor = mu.sheen.rgb;
  material.sheenRoughness = clamp(mu.sheen.w, 0.07, 1.0);
  material.anisotropy = 0.0;
  material.alphaT = 0.0;
  material.anisotropyT = float3(0.0);
  material.anisotropyB = float3(0.0);
  if (anisotropic) {
    float2 anisotropyV = float2(mu.extra.x, 0.0);
    material.anisotropy = length(anisotropyV);
    if (material.anisotropy == 0.0) {
      anisotropyV = float2(1.0, 0.0);
    } else {
      anisotropyV /= material.anisotropy;
      material.anisotropy = saturate(material.anisotropy);
    }
    material.alphaT = mix(pow2(material.roughness), 1.0, pow2(material.anisotropy));
    material.anisotropyT = tbn[0] * anisotropyV.x + tbn[1] * anisotropyV.y;
    material.anisotropyB = tbn[1] * anisotropyV.x - tbn[0] * anisotropyV.y;
  }

  float3 geometryPosition = -in.viewPosition;
  float3 geometryNormal = normal;
  float3 geometryViewDir = normalize(in.viewPosition);
  float3 geometryClearcoatNormal = useClearcoat ? clearcoatNormal : float3(0.0);
  float3 directDiffuse = 0.0, directSpecular = 0.0, indirectDiffuse = 0.0, indirectSpecular = 0.0;
  float3 clearcoatSpecularDirect = 0.0, clearcoatSpecularIndirect = 0.0, sheenSpecularDirect = 0.0,
         sheenSpecularIndirect = 0.0;
  float3 irradiance = float3(0.0);
  int count = int(f.lights.x);
  // point lights, then directional ones (lights_fragment_begin's order); then the hemisphere lights' irradiance
  for (int pass = 0; pass < 2; pass++) {
    for (int i = 0; i < count; i++) {
      LightU L = lights[i];
      int type = int(L.color.w);
      if ((pass == 0 && type != 2) || (pass == 1 && type != 1)) continue;
      float3 dir, color;
      if (type == 2) {
        float3 lVector = L.vec.xyz - geometryPosition;
        dir = normalize(lVector);
        color = L.color.rgb * getDistanceAttenuation(length(lVector), L.params.x, L.params.y);
      } else {
        dir = L.vec.xyz;
        color = L.color.rgb;
      }
      float dotNL = saturate(dot(geometryNormal, dir));
      float3 lightIrradiance = dotNL * color;
      if (useClearcoat) {
        float dotNLcc = saturate(dot(geometryClearcoatNormal, dir));
        clearcoatSpecularDirect += dotNLcc * color * BRDF_GGX_Clearcoat(dir, geometryViewDir, geometryClearcoatNormal, material);
      }
      if (useSheen) {
        sheenSpecularDirect += lightIrradiance * BRDF_Sheen(dir, geometryViewDir, geometryNormal, material.sheenColor,
                                                            material.sheenRoughness);
      }
      directSpecular += lightIrradiance * BRDF_GGX(dir, geometryViewDir, geometryNormal, material, anisotropic);
      directDiffuse += lightIrradiance * BRDF_Lambert(material.diffuseColor);
    }
  }
  for (int i = 0; i < count; i++) {
    LightU L = lights[i];
    if (int(L.color.w) != 0) continue;
    float hemiDiffuseWeight = 0.5 * dot(geometryNormal, L.vec.xyz) + 0.5;
    irradiance += mix(L.ground.rgb, L.color.rgb, hemiDiffuseWeight);
  }
  float3 iblIrradiance = float3(0.0), radiance = float3(0.0), clearcoatRadiance = float3(0.0);
  if (f.env.x > 0.5) {
    float envMapIntensity = f.env.y;
    // getIBLIrradiance
    float3 worldNormal = inverseTransformDirection(geometryNormal, f.view);
    iblIrradiance += PI * textureCubeUV(envMap, envSampler, worldNormal, 1.0).rgb * envMapIntensity;
    // getIBLRadiance (anisotropic: through the bent normal)
    float3 n = geometryNormal;
    if (anisotropic) {
      float3 bentNormal = cross(material.anisotropyB, geometryViewDir);
      bentNormal = safeNormalize(cross(bentNormal, material.anisotropyB), geometryNormal);
      n = normalize(mix(bentNormal, geometryNormal, pow2(pow2(1.0 - material.anisotropy * (1.0 - material.roughness)))));
    }
    float3 reflectVec = reflect(-geometryViewDir, n);
    reflectVec = normalize(mix(reflectVec, n, material.roughness * material.roughness));
    reflectVec = inverseTransformDirection(reflectVec, f.view);
    radiance += textureCubeUV(envMap, envSampler, reflectVec, material.roughness).rgb * envMapIntensity;
    if (useClearcoat) {
      float3 r = reflect(-geometryViewDir, geometryClearcoatNormal);
      r = normalize(mix(r, geometryClearcoatNormal, material.clearcoatRoughness * material.clearcoatRoughness));
      r = inverseTransformDirection(r, f.view);
      clearcoatRadiance += textureCubeUV(envMap, envSampler, r, material.clearcoatRoughness).rgb * envMapIntensity;
    }
  }
  // RE_IndirectDiffuse, RE_IndirectSpecular
  indirectDiffuse += irradiance * BRDF_Lambert(material.diffuseColor);
  if (useClearcoat) {
    clearcoatSpecularIndirect += clearcoatRadiance * EnvironmentBRDF(geometryClearcoatNormal, geometryViewDir,
                                                                    material.clearcoatF0, material.clearcoatF90,
                                                                    material.clearcoatRoughness);
  }
  if (useSheen) {
    sheenSpecularIndirect += iblIrradiance * material.sheenColor *
                             IBLSheenBRDF(geometryNormal, geometryViewDir, material.sheenRoughness);
  }
  float3 singleScattering = float3(0.0), multiScattering = float3(0.0);
  float3 cosineWeightedIrradiance = iblIrradiance * RECIPROCAL_PI;
  computeMultiscattering(geometryNormal, geometryViewDir, material.specularColor, material.specularF90,
                         material.roughness, singleScattering, multiScattering);
  float3 totalScattering = singleScattering + multiScattering;
  float3 diffuse = material.diffuseColor * (1.0 - max(max(totalScattering.r, totalScattering.g), totalScattering.b));
  indirectSpecular += radiance * singleScattering;
  indirectSpecular += multiScattering * cosineWeightedIrradiance;
  indirectDiffuse += diffuse * cosineWeightedIrradiance;

  float3 totalDiffuse = directDiffuse + indirectDiffuse;
  float3 totalSpecular = directSpecular + indirectSpecular;
  float3 outgoingLight = totalDiffuse + totalSpecular;
  if (useSheen) {
    float sheenEnergyComp = 1.0 - 0.157 * max3(material.sheenColor);
    outgoingLight = outgoingLight * sheenEnergyComp + sheenSpecularDirect + sheenSpecularIndirect;
  }
  if (useClearcoat) {
    float dotNVcc = saturate(dot(geometryClearcoatNormal, geometryViewDir));
    float3 Fcc = F_Schlick(material.clearcoatF0, material.clearcoatF90, dotNVcc);
    outgoingLight = outgoingLight * (1.0 - material.clearcoat * Fcc) +
                    (clearcoatSpecularDirect + clearcoatSpecularIndirect) * material.clearcoat;
  }
  return float4(outgoingLight, mu.extra.w > 0.5 ? 1.0 : diffuseColor.a);
}

// Textured / emissive / shadowed MeshPhysicalMaterial (kept separate from physicalFragment so untextured scenes stay
// bit-identical under Metal shader compilation).
inline float4 evaluatePhysicalPBR(float4 baseColor, float3 inNormal, float3 inViewPosition, float2 inUV,
                                  float3 inWorldPos, bool front, constant FrameU& f, constant DrawU& d,
                                  constant MaterialU& mu, constant LightU* lights, texture2d<float> envMap,
                                  texture2d<float> map, texture2d<float> normalMap, texture2d<float> roughnessMap,
                                  texture2d<float> metalnessMap, texture2d<float> emissiveMap,
                                  depth2d<float> shadowMap, sampler envSampler, sampler mapSampler,
                                  sampler shadowSampler) {
  float4 diffuseColor = baseColor;
  float2 texUV = float2(inUV.x, 1.0 - inUV.y);
  if (mu.extra.z > 0.5) diffuseColor *= map.sample(mapSampler, texUV);
  if (mu.extra.y > 0.0 && diffuseColor.a < mu.extra.y) discard_fragment();
  float faceDirection = front ? 1.0 : -1.0;
  float3 normal = normalize(inNormal);
  if (d.flags.y > 0.5) normal *= faceDirection;
  bool anisotropic = mu.features.z > 0.5, useClearcoat = mu.features.x > 0.5, useSheen = mu.features.y > 0.5;
  bool hasNormalMap = mu.maps.x > 0.5;
  float3x3 tbn = float3x3(1.0);
  if (anisotropic || hasNormalMap) {
    tbn = getTangentFrame(-inViewPosition, normal, inUV);
    if (d.flags.y > 0.5) { tbn[0] *= faceDirection; tbn[1] *= faceDirection; }
  }
  float3 nonPerturbedNormal = normal;
  if (hasNormalMap) {
    float3 mapN = normalMap.sample(mapSampler, texUV).xyz * 2.0 - 1.0;
    normal = normalize(tbn * mapN);
  }
  float3 clearcoatNormal = nonPerturbedNormal;
  float roughnessFactor = mu.pbr.x, metalnessFactor = mu.pbr.y;
  if (mu.maps.y > 0.5) roughnessFactor *= roughnessMap.sample(mapSampler, texUV).g;
  if (mu.maps.z > 0.5) metalnessFactor *= metalnessMap.sample(mapSampler, texUV).b;

  PhysicalMaterial material;
  material.diffuseColor = diffuseColor.rgb * (1.0 - metalnessFactor);
  float3 dxy = max(abs(dfdx(nonPerturbedNormal)), abs(dfdy(nonPerturbedNormal)));
  float geometryRoughness = max(max(dxy.x, dxy.y), dxy.z);
  material.roughness = max(roughnessFactor, 0.0525);
  material.roughness += geometryRoughness;
  material.roughness = min(material.roughness, 1.0);
  material.specularF90 = mix(1.0, 1.0, metalnessFactor);
  material.specularColor = mix(min(pow2((1.5 - 1.0) / (1.5 + 1.0)) * float3(1.0), float3(1.0)) * 1.0, diffuseColor.rgb,
                               metalnessFactor);
  material.clearcoat = saturate(mu.pbr.z);
  material.clearcoatRoughness = max(mu.pbr.w, 0.0525);
  material.clearcoatRoughness += geometryRoughness;
  material.clearcoatRoughness = min(material.clearcoatRoughness, 1.0);
  material.clearcoatF0 = float3(0.04);
  material.clearcoatF90 = 1.0;
  material.sheenColor = mu.sheen.rgb;
  material.sheenRoughness = clamp(mu.sheen.w, 0.07, 1.0);
  material.anisotropy = 0.0;
  material.alphaT = 0.0;
  material.anisotropyT = float3(0.0);
  material.anisotropyB = float3(0.0);
  if (anisotropic) {
    float2 anisotropyV = float2(mu.extra.x, 0.0);
`
