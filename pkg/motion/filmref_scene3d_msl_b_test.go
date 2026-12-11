//go:build darwin && !ios

package motion_test

const scene3DMetalPartB = `    material.anisotropy = length(anisotropyV);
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

  float3 geometryPosition = -inViewPosition;
  float3 geometryNormal = normal;
  float3 geometryViewDir = normalize(inViewPosition);
  float3 geometryClearcoatNormal = useClearcoat ? clearcoatNormal : float3(0.0);
  float3 directDiffuse = 0.0, directSpecular = 0.0, indirectDiffuse = 0.0, indirectSpecular = 0.0;
  float3 clearcoatSpecularDirect = 0.0, clearcoatSpecularIndirect = 0.0, sheenSpecularDirect = 0.0,
         sheenSpecularIndirect = 0.0;
  float3 irradiance = float3(0.0);
  int count = int(f.lights.x);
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
        if (f.shadowParams.x > 0.5 && d.flags.z > 0.5 && i == int(f.lights.y)) {
          color *= computeShadow(inWorldPos, f, shadowMap, shadowSampler);
        }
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
    float3 worldNormal = inverseTransformDirection(geometryNormal, f.view);
    iblIrradiance += PI * textureCubeUV(envMap, envSampler, worldNormal, 1.0).rgb * envMapIntensity;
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
  if (mu.emissive.w > 0.5) {
    float3 em = mu.emissive.rgb;
    if (mu.maps.w > 0.5) em *= emissiveMap.sample(mapSampler, texUV).rgb;
    outgoingLight += em;
  }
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

fragment float4 physicalPBRFragment(VOutPBR in [[stage_in]], bool front [[front_facing]],
                                    constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]],
                                    constant MaterialU& mu [[buffer(3)]], constant LightU* lights [[buffer(4)]],
                                    texture2d<float> envMap [[texture(0)]], texture2d<float> map [[texture(1)]],
                                    texture2d<float> normalMap [[texture(2)]],
                                    texture2d<float> roughnessMap [[texture(3)]],
                                    texture2d<float> metalnessMap [[texture(4)]],
                                    texture2d<float> emissiveMap [[texture(5)]],
                                    depth2d<float> shadowMap [[texture(6)]], sampler envSampler [[sampler(0)]],
                                    sampler mapSampler [[sampler(1)]], sampler shadowSampler [[sampler(2)]]) {
  return evaluatePhysicalPBR(mu.color, in.normal, in.viewPosition, in.uv, in.worldPos, front, f, d, mu, lights,
                             envMap, map, normalMap, roughnessMap, metalnessMap, emissiveMap, shadowMap, envSampler,
                             mapSampler, shadowSampler);
}

// Shadow-catcher floor: renders only soft PCF contact shadows over transparent/existing background
fragment float4 shadowCatcherFragment(VOutPBR in [[stage_in]], constant FrameU& f [[buffer(1)]],
                                      constant MaterialU& mu [[buffer(3)]], depth2d<float> shadowMap [[texture(6)]],
                                      sampler shadowSampler [[sampler(2)]]) {
  if (f.shadowParams.x <= 0.5) discard_fragment();
  float s = computeShadow(in.worldPos, f, shadowMap, shadowSampler);
  float alpha = saturate((1.0 - s) * mu.color.a);
  if (alpha <= 0.0001) discard_fragment();
  return float4(mu.color.rgb, alpha);
}

// MeshBasicMaterial and SpriteMaterial: colour times the map, no light
fragment float4 basicFragment(VOut in [[stage_in]], constant MaterialU& mu [[buffer(3)]],
                              texture2d<float> map [[texture(1)]], sampler mapSampler [[sampler(1)]]) {
  float4 diffuseColor = mu.color;
  if (mu.extra.z > 0.5) diffuseColor *= map.sample(mapSampler, float2(in.uv.x, 1.0 - in.uv.y));
  if (diffuseColor.a < mu.extra.y) discard_fragment();
  return float4(diffuseColor.rgb, mu.extra.w > 0.5 ? 1.0 : diffuseColor.a);
}

// ---------------------------------------------------------------------------------------------------------------------
// GPU-instanced meshes (kept separate from single-instance shaders so existing scenes stay bit-identical)

struct VOutInstanced {
  float4 position [[position]];
  float3 normal;
  float3 viewPosition;
  float2 uv;
  float3 worldPos;
  float4 instanceColor;
};

inline float3x3 inverseTranspose3x3(float3x3 m) {
  float3 c0 = cross(m[1], m[2]);
  float3 c1 = cross(m[2], m[0]);
  float3 c2 = cross(m[0], m[1]);
  float det = dot(m[0], c0);
  if (abs(det) <= 1e-12) return m;
  float invDet = 1.0 / det;
  return float3x3(c0 * invDet, c1 * invDet, c2 * invDet);
}

vertex float4 instancedShadowVertex(VIn in [[stage_in]], uint iid [[instance_id]],
                                    constant ShadowDrawU& s [[buffer(1)]],
                                    device const float4x4* instanceMatrices [[buffer(13)]]) {
  float4x4 world = s.model * instanceMatrices[iid];
  return s.lightViewProj * (world * float4(in.position, 1.0));
}

vertex VOutInstanced instancedMeshVertex(VIn in [[stage_in]], uint iid [[instance_id]],
                                         constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]],
                                         device const float4x4* instanceMatrices [[buffer(13)]],
                                         device const float4* instanceColors [[buffer(14)]]) {
  VOutInstanced out;
  float4x4 world = d.model * instanceMatrices[iid];
  float4x4 mvMat = f.view * world;
  float4 mv = mvMat * float4(in.position, 1.0);
  out.position = f.proj * mv;
  float3x3 normalMat = inverseTranspose3x3(float3x3(mvMat[0].xyz, mvMat[1].xyz, mvMat[2].xyz));
  float3 n = normalMat * in.normal;
  if (d.flags.x > 0.5) n = -n;
  out.normal = normalize(n);
  out.viewPosition = -mv.xyz;
  out.uv = in.uv;
  out.worldPos = (world * float4(in.position, 1.0)).xyz;
  out.instanceColor = d.flags.w > 0.5 ? instanceColors[iid] : float4(1.0);
  return out;
}

fragment float4 instancedBasicFragment(VOutInstanced in [[stage_in]], constant MaterialU& mu [[buffer(3)]],
                                       texture2d<float> map [[texture(1)]], sampler mapSampler [[sampler(1)]]) {
  float4 diffuseColor = mu.color * in.instanceColor;
  if (mu.extra.z > 0.5) diffuseColor *= map.sample(mapSampler, float2(in.uv.x, 1.0 - in.uv.y));
  if (diffuseColor.a < mu.extra.y) discard_fragment();
  return float4(diffuseColor.rgb, mu.extra.w > 0.5 ? 1.0 : diffuseColor.a);
}

fragment float4 instancedPhysicalFragment(VOutInstanced in [[stage_in]], bool front [[front_facing]],
                                          constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]],
                                          constant MaterialU& mu [[buffer(3)]], constant LightU* lights [[buffer(4)]],
                                          texture2d<float> envMap [[texture(0)]], texture2d<float> map [[texture(1)]],
                                          texture2d<float> normalMap [[texture(2)]],
                                          texture2d<float> roughnessMap [[texture(3)]],
                                          texture2d<float> metalnessMap [[texture(4)]],
                                          texture2d<float> emissiveMap [[texture(5)]],
                                          depth2d<float> shadowMap [[texture(6)]], sampler envSampler [[sampler(0)]],
                                          sampler mapSampler [[sampler(1)]], sampler shadowSampler [[sampler(2)]]) {
  return evaluatePhysicalPBR(mu.color * in.instanceColor, in.normal, in.viewPosition, in.uv, in.worldPos, front, f, d,
                             mu, lights, envMap, map, normalMap, roughnessMap, metalnessMap, emissiveMap, shadowMap,
                             envSampler, mapSampler, shadowSampler);
}

// sprite_vert: a quad at the object's origin, facing the camera, as wide and tall as the object's scale
vertex VOut spriteVertex(VIn in [[stage_in]], constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]]) {
  VOut out;
  float4 mv = d.modelView * float4(0.0, 0.0, 0.0, 1.0);
  float2 scale = float2(length(d.model[0].xyz), length(d.model[1].xyz));
  float2 aligned = (in.position.xy - (float2(0.5) - float2(0.5))) * scale;
  mv.xy += aligned;
  out.position = f.proj * mv;
  out.normal = float3(0.0, 0.0, 1.0);
  out.viewPosition = -mv.xyz;
  out.uv = in.uv;
  return out;
}

// ---------------------------------------------------------------------------------------------------------------------
// built in: the sky dome and the dust

struct SkyOut {
  float4 position [[position]];
  float3 dir;
};
vertex SkyOut skyVertex(VIn in [[stage_in]], constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]]) {
  SkyOut out;
  out.dir = normalize(in.position);
  out.position = f.proj * (d.modelView * float4(in.position, 1.0));
  return out;
}
inline float skyHash(float3 p) { return fract(sin(dot(p, float3(127.1, 311.7, 74.7))) * 43758.5453); }
fragment float4 skyFragment(SkyOut in [[stage_in]], constant FrameU& f [[buffer(1)]], constant SkyU& s [[buffer(3)]]) {
  float3 vD = in.dir;
  float y = vD.y;
  float3 c = y > 0.0 ? mix(s.mid.rgb, s.top.rgb, smoothstep(0.0, 0.55, y)) : mix(s.mid.rgb, s.bottom.rgb, smoothstep(0.0, 0.25, -y));
  float g = max(dot(vD, s.glowDir.xyz), 0.0);
  float glow = s.params.x;
  c += s.glowColor.rgb * (pow(g, 6.0) * glow + pow(g, 60.0) * glow * 0.8);
  float3 q = floor(vD * 420.0);
  float h = skyHash(q);
  float t = f.time.x;
  float tw = 0.6 + 0.4 * sin(t * (1.0 + skyHash(q + 3.0) * 3.0) + skyHash(q + 7.0) * 6.28);
  c += float3(1.0, 0.95, 0.85) * step(0.9965, h) * s.params.y * smoothstep(0.02, 0.3, y) * tw * 1.4;
  return float4(c, 1.0);
}

struct DustOut {
  float4 position [[position]];
  float size [[point_size]];
  float alpha;
};
vertex DustOut dustVertex(VIn in [[stage_in]], constant FrameU& f [[buffer(1)]], constant DrawU& d [[buffer(2)]],
                          constant DustU& u [[buffer(3)]]) {
  DustOut out;
  float seed = in.uv.x, t = f.time.x;
  float3 p = in.position;
  p.y += glmod(t * (0.08 + seed * 0.12) + seed * 14.0, 14.0) - in.position.y;
  p.x += sin(t * 0.2 + seed * 30.0) * 0.6;
  p.z += cos(t * 0.17 + seed * 20.0) * 0.6;
  float4 mv = d.modelView * float4(p, 1.0);
  out.size = (2.0 + seed * 4.0) * u.params.x * (12.0 / max(-mv.z, 1e-4));
  out.alpha = 0.35 + 0.65 * fract(seed * 7.13);
  out.position = f.proj * mv;
  return out;
}
fragment float4 dustFragment(DustOut in [[stage_in]], float2 pc [[point_coord]], constant DustU& u [[buffer(3)]]) {
  float dd = length(pc - 0.5);
  float a = smoothstep(0.5, 0.0, dd);
  return float4(u.color.rgb * a * in.alpha * u.color.a, 1.0);
}

// ---------------------------------------------------------------------------------------------------------------------
// full-screen passes: the bloom, the output transform, the grade

struct Quad {
  float4 position [[position]];
  float2 uv;
};
vertex Quad quadVertex(uint vid [[vertex_id]]) {
  // one triangle over the whole target; uv (0, 0) at its first row, as every pass here reads and writes
  float2 p = float2((vid << 1) & 2, vid & 2);
  Quad q;
  q.position = float4(p.x * 2.0 - 1.0, 1.0 - p.y * 2.0, 0.0, 1.0);
  q.uv = p;
  return q;
}

struct HighPassU { float4 params; };  // x: threshold, y: smoothWidth
fragment float4 highPassFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]], sampler s [[sampler(0)]],
                                 constant HighPassU& u [[buffer(0)]]) {
  float4 texel = t.sample(s, in.uv);
  float v = dot(float3(0.2126, 0.7152, 0.0722), texel.xyz);
  float alpha = smoothstep(u.params.x, u.params.x + u.params.y, v);
  return mix(float4(0.0), texel, alpha);
}

struct BlurU {
  float4 dirSize;         // xy: direction, zw: 1 / size
  float4 radius;          // x: kernel radius
  float4 coefficients[3]; // up to 11
};
fragment float4 blurFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]], sampler s [[sampler(0)]],
                             constant BlurU& u [[buffer(0)]]) {
  constant float* w = (constant float*)u.coefficients;
  int radius = int(u.radius.x);
  float weightSum = w[0];
  float3 diffuseSum = t.sample(s, in.uv).rgb * weightSum;
  for (int i = 1; i < radius; i++) {
    float x = float(i);
    float2 offset = u.dirSize.xy * u.dirSize.zw * x;
    float3 a = t.sample(s, in.uv + offset).rgb, b = t.sample(s, in.uv - offset).rgb;
    diffuseSum += (a + b) * w[i];
    weightSum += 2.0 * w[i];
  }
  return float4(diffuseSum / weightSum, 1.0);
}

struct CompositeU { float4 params; };  // x: strength, y: radius
fragment float4 compositeFragment(Quad in [[stage_in]], texture2d<float> b1 [[texture(0)]], texture2d<float> b2 [[texture(1)]],
                                  texture2d<float> b3 [[texture(2)]], texture2d<float> b4 [[texture(3)]],
                                  texture2d<float> b5 [[texture(4)]], sampler s [[sampler(0)]],
                                  constant CompositeU& u [[buffer(0)]]) {
  float r = u.params.y;
  float f1 = mix(1.0, 1.2 - 1.0, r), f2 = mix(0.8, 1.2 - 0.8, r), f3 = mix(0.6, 1.2 - 0.6, r);
  float f4 = mix(0.4, 1.2 - 0.4, r), f5 = mix(0.2, 1.2 - 0.2, r);
  return u.params.x * (f1 * b1.sample(s, in.uv) + f2 * b2.sample(s, in.uv) + f3 * b3.sample(s, in.uv) +
                       f4 * b4.sample(s, in.uv) + f5 * b5.sample(s, in.uv));
}
// the bloom added to the picture: CopyShader under AdditiveBlending (source colour times its alpha)
fragment float4 copyFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]], sampler s [[sampler(0)]]) {
  return t.sample(s, in.uv);
}

struct OutputU { float4 params; };  // x: tone mapping (0 none, 1 neutral), y: exposure
float3 NeutralToneMapping(float3 color, float exposure) {
  const float StartCompression = 0.8 - 0.04;
  const float Desaturation = 0.15;
  color *= exposure;
  float x = min(color.r, min(color.g, color.b));
  float offset = x < 0.08 ? x - 6.25 * x * x : 0.04;
  color -= offset;
  float peak = max(color.r, max(color.g, color.b));
  if (peak < StartCompression) return color;
  float d = 1. - StartCompression;
  float newPeak = 1. - d * d / (peak + d - StartCompression);
  color *= newPeak / peak;
  float g = 1. - 1. / (Desaturation * (peak - newPeak) + 1.);
  return mix(color, float3(newPeak), g);
}
fragment float4 outputFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]], sampler s [[sampler(0)]],
                               constant OutputU& u [[buffer(0)]]) {
  float4 c = t.sample(s, in.uv);
  if (u.params.x > 0.5) c.rgb = NeutralToneMapping(c.rgb, u.params.y);
  // sRGBTransferOETF
  float3 lo = c.rgb * 12.92, hi = pow(c.rgb, float3(0.41666)) * 1.055 - float3(0.055);
  c.rgb = select(hi, lo, c.rgb <= float3(0.0031308));
  return c;
}
fragment float4 outputTransparentFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]],
                                          sampler s [[sampler(0)]], constant OutputU& u [[buffer(0)]]) {
  float4 c = t.sample(s, in.uv);
  float a = saturate(c.a);
  if (a <= 1e-6) return float4(0.0, 0.0, 0.0, 0.0);
  float3 rgb = max(c.rgb / a, float3(0.0));
  if (u.params.x > 0.5) rgb = NeutralToneMapping(rgb, u.params.y);
  rgb = max(rgb, float3(0.0));
  float3 lo = rgb * 12.92, hi = pow(rgb, float3(0.41666)) * 1.055 - float3(0.055);
  return float4(select(hi, lo, rgb <= float3(0.0031308)), a);
}

struct GradeU {
  float4 a;     // x: aberration, y: vignette, z: grain, w: fade
  float4 tint;  // rgb
  float4 fade;  // rgb: the colour faded to
  float4 b;     // x: aspect, y: time
};
fragment float4 gradeFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]], sampler s [[sampler(0)]],
                              constant GradeU& u [[buffer(0)]]) {
  float2 d = in.uv - 0.5;
  d.x *= u.b.x;
  float r = length(d);
  float2 off = d * u.a.x * r;
  float3 c = float3(t.sample(s, in.uv + off).r, t.sample(s, in.uv).g, t.sample(s, in.uv - off).b);
  c *= u.tint.rgb;
  c *= 1. - u.a.y * smoothstep(.45, 1.25, r);
  float h = fract(sin(dot(in.uv * 1000.0, float2(12.9898, 78.233)) + u.b.y * 17.3) * 43758.5453);
  c += (h - .5) * u.a.z;
  c = mix(c, u.fade.rgb, u.a.w);
  return float4(c, 1.0).bgra;
}
fragment float4 gradeTransparentFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]],
                                         sampler s [[sampler(0)]], constant GradeU& u [[buffer(0)]]) {
  float4 center = t.sample(s, in.uv);
  float a = saturate(center.a);
  if (a <= 1e-6) return float4(0.0, 0.0, 0.0, 0.0);
  float2 d = in.uv - 0.5;
  d.x *= u.b.x;
  float r = length(d);
  float2 off = d * u.a.x * r;
  float3 c = u.a.x != 0.0 ? float3(t.sample(s, in.uv + off).r, center.g, t.sample(s, in.uv - off).b) : center.rgb;
  c *= u.tint.rgb;
  c *= 1. - u.a.y * smoothstep(.45, 1.25, r);
  float h = fract(sin(dot(in.uv * 1000.0, float2(12.9898, 78.233)) + u.b.y * 17.3) * 43758.5453);
  c += (h - .5) * u.a.z;
  c = mix(c, u.fade.rgb, u.a.w);
  return float4(saturate(c) * a, a).bgra;
}

struct OutputGradeU {
  float4 output;  // x: tone mapping (0 none, 1 neutral), y: exposure
  float4 a;       // x: aberration (0 on fused path), y: vignette, z: grain, w: fade
  float4 tint;    // rgb
  float4 fade;    // rgb: the colour faded to
  float4 b;       // x: aspect, y: time
};

inline float toFP16RTZ(float x) {
  // Apple Silicon rgba16Float render targets truncate float32 -> float16 toward zero;
  // for normal FP16 range (|x| >= 2^-14), masking the low 13 mantissa bits matches hardware RTZ exactly.
  uint u = as_type<uint>(x);
  if ((u & 0x7FFFFFFFu) < 0x38800000u) return float(half(x));
  return as_type<float>(u & 0xFFFFE000u);
}

inline float3 toFP16RTZ3(float3 v) {
  return float3(toFP16RTZ(v.x), toFP16RTZ(v.y), toFP16RTZ(v.z));
}

// Fused OutputPass + GradePass for aberration == 0, writing BGRA bytes directly into an rgba8Unorm canvas target.
fragment float4 outputGradeFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]],
                                    sampler s [[sampler(0)]], constant OutputGradeU& u [[buffer(0)]]) {
  float3 rgb = t.sample(s, in.uv).rgb;
  if (u.output.x > 0.5) rgb = NeutralToneMapping(rgb, u.output.y);
  float3 lo = rgb * 12.92, hi = pow(rgb, float3(0.41666)) * 1.055 - float3(0.055);
  float3 c = toFP16RTZ3(select(hi, lo, rgb <= float3(0.0031308)));
  float2 d = in.uv - 0.5;
  d.x *= u.b.x;
  float r = length(d);
  c *= u.tint.rgb;
  c *= 1. - u.a.y * smoothstep(.45, 1.25, r);
  float h = fract(sin(dot(in.uv * 1000.0, float2(12.9898, 78.233)) + u.b.y * 17.3) * 43758.5453);
  c += (h - .5) * u.a.z;
  c = mix(c, u.fade.rgb, u.a.w);
  return float4(c, 1.0).bgra;
}

fragment float4 outputGradeTransparentFragment(Quad in [[stage_in]], texture2d<float> t [[texture(0)]],
                                               sampler s [[sampler(0)]], constant OutputGradeU& u [[buffer(0)]]) {
  float4 raw = t.sample(s, in.uv);
  float a = saturate(raw.a);
  if (a <= 1e-6) return float4(0.0, 0.0, 0.0, 0.0);
  float3 rgb = max(raw.rgb / a, float3(0.0));
  if (u.output.x > 0.5) rgb = NeutralToneMapping(rgb, u.output.y);
  rgb = max(rgb, float3(0.0));
  float3 lo = rgb * 12.92, hi = pow(rgb, float3(0.41666)) * 1.055 - float3(0.055);
  float3 c = toFP16RTZ3(select(hi, lo, rgb <= float3(0.0031308)));
  a = saturate(toFP16RTZ(a));
  if (a <= 1e-6) return float4(0.0, 0.0, 0.0, 0.0);
  float2 d = in.uv - 0.5;
  d.x *= u.b.x;
  float r = length(d);
  c *= u.tint.rgb;
  c *= 1. - u.a.y * smoothstep(.45, 1.25, r);
  float h = fract(sin(dot(in.uv * 1000.0, float2(12.9898, 78.233)) + u.b.y * 17.3) * 43758.5453);
  c += (h - .5) * u.a.z;
  c = mix(c, u.fade.rgb, u.a.w);
  return float4(saturate(c) * a, a).bgra;
}

// Converts a 2D canvas texture (premultiplied BGRA stored in rgba8Unorm) to straight-alpha RGBA sRGB bytes,
// matching GPUPainter.readPixels' exact integer unpremultiplication.
fragment float4 canvasToTexture3DFragment(Quad in [[stage_in]], texture2d<float> src [[texture(0)]]) {
  float4 c = src.read(uint2(in.position.xy)).bgra;
  uint4 b = uint4(round(c * 255.0));
  if (b.a == 0) return float4(0.0);
  if (b.a < 255) {
    b.rgb = min(uint3(255), (b.rgb * 255 + b.a / 2) / b.a);
  }
  return float4(b) / 255.0;
}

// ---------------------------------------------------------------------------------------------------------------------
// PMREM: the environment's cube faces into the atlas, then its spherical Gaussian blurs (PMREMGenerator)

// getDirection(uv, face) of PMREM's common vertex shader
float3 pmremDirection(float2 uv, float face) {
  uv = 2.0 * uv - 1.0;
  float3 direction = float3(uv, 1.0);
  if (face == 0.0) direction = direction.zyx;
  else if (face == 1.0) { direction = direction.xzy; direction.xz *= -1.0; }
  else if (face == 2.0) direction.x *= -1.0;
  else if (face == 3.0) { direction = direction.zyx; direction.xz *= -1.0; }
  else if (face == 4.0) { direction = direction.xzy; direction.xy *= -1.0; }
  else if (face == 5.0) direction.z *= -1.0;
  return direction;
}

// a rendered cube face into the atlas's first level: the face's rows run top down, the atlas's up
kernel void pmremFace(texture2d<float, access::read> face [[texture(0)]], texture2d<float, access::write> atlas [[texture(1)]],
                      constant uint2& place [[buffer(0)]], uint2 gid [[thread_position_in_grid]]) {
  uint size = face.get_width();
  if (gid.x >= size || gid.y >= size) return;
  atlas.write(face.read(uint2(gid.x, size - 1 - gid.y)), uint2(place.x + gid.x, place.y + gid.y));
}

// the blur's getSample: the direction turned by theta about the axis (Rodrigues), read from the level below
float3 pmremSample(texture2d<float> src, sampler s, float3 outputDirection, float3 axis, float theta, float mipInt) {
  float c = cos(theta);
  float3 d = outputDirection * c + cross(axis, outputDirection) * sin(theta) + axis * dot(axis, outputDirection) * (1.0 - c);
  return bilinearCubeUV(src, s, d, mipInt);
}

struct PMREMBlurU {
  float4 region;        // x, y, size of the level written (its 3 x 2 faces)
  float4 params;        // x: samples, y: latitudinal, z: dTheta, w: mipInt of the level read
  float4 poleAxis;
  float4 weights[5];    // 20
};
kernel void pmremBlur(texture2d<float> src [[texture(0)]], texture2d<float, access::write> dst [[texture(1)]],
                      sampler s [[sampler(0)]], constant PMREMBlurU& u [[buffer(0)]], uint2 gid [[thread_position_in_grid]]) {
  float size = u.region.z;
  if (float(gid.x) >= 3.0 * size || float(gid.y) >= 2.0 * size) return;
  float face = floor(float(gid.x) / size) + (float(gid.y) >= size ? 3.0 : 0.0);
  float2 p = float2(fmod(float(gid.x), size), fmod(float(gid.y), size));
  float texelSize = 1.0 / (size - 2.0);
  float2 uv = -texelSize + (p + 0.5) / size * (1.0 + 2.0 * texelSize);
  float3 outputDirection = pmremDirection(uv, face);
  float3 axis = u.params.y > 0.5 ? u.poleAxis.xyz : cross(u.poleAxis.xyz, outputDirection);
  if (all(axis == float3(0.0))) axis = float3(outputDirection.z, 0.0, -outputDirection.x);
  if (all(axis == float3(0.0))) axis = float3(1.0, 0.0, 0.0);
  axis = normalize(axis);
  constant float* w = (constant float*)u.weights;
  int samples = int(u.params.x);
  float dTheta = u.params.z, mipInt = u.params.w;
  float3 color = w[0] * pmremSample(src, s, outputDirection, axis, 0.0, mipInt);
  for (int i = 1; i < 20; i++) {
    if (i >= samples) break;
    float theta = dTheta * float(i);
    color += w[i] * pmremSample(src, s, outputDirection, axis, -1.0 * theta, mipInt);
    color += w[i] * pmremSample(src, s, outputDirection, axis, theta, mipInt);
  }
  dst.write(float4(color, 1.0), uint2(u.region.x + gid.x, u.region.y + gid.y));
}

kernel void clearAtlas(texture2d<float, access::write> t [[texture(0)]], uint2 gid [[thread_position_in_grid]]) {
  if (gid.x < t.get_width() && gid.y < t.get_height()) t.write(float4(0.0, 0.0, 0.0, 1.0), gid);
}
`
