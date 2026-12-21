// Package world3d implements the isolated pure-Go Metal PBR 3D renderer
// (with CPU Z-buffer fallback) used by pkg/motion's <World3D> and 3D scenes.
package world3d

import (
	"encoding/json"
	"image"

	"github.com/egoist/mygo/ui"
)

// LayerRasterizer rasterizes a 2D draw-command layer (raw JSON) into an RGBA image
// for 3D textures that reference a 2D layer.
type LayerRasterizer func(w, h int, rawCmds json.RawMessage) (*image.RGBA, error)

// SceneSpec is the strongly-typed 3D scene snapshot rendered via Metal PBR on macOS
// (with CPU Z-buffer fallback on other platforms).
type SceneSpec struct {
	Width        int             `json:"w"`
	Height       int             `json:"h"`
	Background   string          `json:"bg,omitempty"`
	SkyTop       string          `json:"skyTop,omitempty"`
	SkyBot       string          `json:"skyBot,omitempty"`
	CamPos       [3]float64      `json:"camPos"`
	CamTarget    [3]float64      `json:"camTarget"`
	CamWorld     [16]float64     `json:"camWorld,omitempty"`
	HasCamWorld  bool            `json:"hasCamWorld,omitempty"`
	CamFOV       float64         `json:"camFov"`
	CamNear      float64         `json:"camNear,omitempty"`
	CamFar       float64         `json:"camFar,omitempty"`
	HasEnv       bool            `json:"hasEnv,omitempty"`
	EnvPreset    int             `json:"envPreset,omitempty"`
	EnvBlur      float64         `json:"envBlur,omitempty"`
	EnvIntensity float64         `json:"envIntensity,omitempty"`
	NeutralTone  bool            `json:"neutralTone,omitempty"`
	Exposure     float64         `json:"exposure,omitempty"`
	Transparent  bool            `json:"transparent,omitempty"`
	Time         float64         `json:"time,omitempty"`
	Bloom        BloomSpec       `json:"bloom,omitempty"`
	Grade        GradeSpec       `json:"grade,omitempty"`
	Lights       []LightSpec     `json:"lights,omitempty"`
	Textures     []TexSpec       `json:"textures,omitempty"`
	Draws        []DrawSpec      `json:"draws,omitempty"`
	Meshes       []MeshSpec      `json:"meshes,omitempty"`
}

// BloomSpec configures HDR bloom post-processing for a 3D scene.
type BloomSpec struct {
	Strength  float64 `json:"strength,omitempty"`
	Radius    float64 `json:"radius,omitempty"`
	Threshold float64 `json:"threshold,omitempty"`
}

// GradeSpec configures post-processing color grading for a 3D scene.
type GradeSpec struct {
	Aberration float64    `json:"aberration,omitempty"`
	Vignette   float64    `json:"vignette,omitempty"`
	Grain      float64    `json:"grain,omitempty"`
	Fade       float64    `json:"fade,omitempty"`
	FadeColor  [3]float64 `json:"fadeColor,omitempty"`
	Tint       [3]float64 `json:"tint,omitempty"`
}

// LightSpec represents one light source in a 3D scene.
type LightSpec struct {
	Kind         string     `json:"kind"` // "directional" | "hemisphere" | "point"
	Pos          [3]float64 `json:"pos"`
	Color        string     `json:"color,omitempty"`
	Ground       string     `json:"ground,omitempty"`
	ColorRGB     [3]float64 `json:"colorRGB,omitempty"`
	GroundRGB    [3]float64 `json:"groundRGB,omitempty"`
	Intensity    float64    `json:"intensity"`
	Distance     float64    `json:"distance,omitempty"`
	Decay        float64    `json:"decay,omitempty"`
	CastShadow   bool       `json:"castShadow,omitempty"`
	ShadowExtent float64    `json:"shadowExtent,omitempty"`
	ShadowNear   float64    `json:"shadowNear,omitempty"`
	ShadowFar    float64    `json:"shadowFar,omitempty"`
	ShadowBias   float64    `json:"shadowBias,omitempty"`
	ShadowRadius float64    `json:"shadowRadius,omitempty"`
}

// TexSpec describes an uploaded texture referenced by 3D materials.
type TexSpec struct {
	ID     int             `json:"id"`
	Key    string          `json:"key,omitempty"`
	Kind   string          `json:"kind"` // "layer" | "image" | "rgba64" | "cached"
	W      int             `json:"w,omitempty"`
	H      int             `json:"h,omitempty"`
	Cmds   json.RawMessage `json:"cmds,omitempty"`
	ImgSrc string          `json:"imgSrc,omitempty"`
	RGBA64 string          `json:"rgba64,omitempty"`
}

// GeoSpec describes procedural 3D geometry.
type GeoSpec struct {
	ID     int        `json:"id,omitempty"`
	Key    string     `json:"key,omitempty"`
	Kind   string     `json:"kind"` // "plane"|"circle"|"box"|"cylinder"|"sphere"|"torus"|"tube"|"extrude"
	Params [4]float64 `json:"params,omitempty"`
	Points []float64  `json:"points,omitempty"`
	Offset [3]float64 `json:"offset,omitempty"`
}

// MatSpec describes PBR or unlit 3D material properties.
type MatSpec struct {
	ID                 int        `json:"id,omitempty"`
	Kind               string     `json:"kind"` // "physical"|"basic"|"sprite"|"shadow"
	ColorRGB           [3]float64 `json:"colorRGB"`
	Opacity            float64    `json:"opacity"`
	Transparent        bool       `json:"transparent,omitempty"`
	Side               string     `json:"side,omitempty"`     // "front"|"back"|"double"
	Blending           string     `json:"blending,omitempty"` // "normal"|"additive"
	DepthWrite         bool       `json:"depthWrite"`
	DepthTest          bool       `json:"depthTest"`
	AlphaTest          float64    `json:"alphaTest,omitempty"`
	MapID              int        `json:"mapId,omitempty"`
	NormalMapID        int        `json:"normalMapId,omitempty"`
	RoughnessMapID     int        `json:"roughnessMapId,omitempty"`
	MetalnessMapID     int        `json:"metalnessMapId,omitempty"`
	EmissiveMapID      int        `json:"emissiveMapId,omitempty"`
	EmissiveRGB        [3]float64 `json:"emissiveRGB,omitempty"`
	EmissiveIntensity  float64    `json:"emissiveIntensity,omitempty"`
	ShadowCatcher      bool       `json:"shadowCatcher,omitempty"`
	Roughness          float64    `json:"roughness"`
	Metalness          float64    `json:"metalness"`
	Clearcoat          float64    `json:"clearcoat,omitempty"`
	ClearcoatRoughness float64    `json:"clearcoatRoughness,omitempty"`
	Sheen              float64    `json:"sheen,omitempty"`
	SheenRGB           [3]float64 `json:"sheenRGB,omitempty"`
	SheenRoughness     float64    `json:"sheenRoughness,omitempty"`
	Anisotropy         float64    `json:"anisotropy,omitempty"`
}

// SkySpec describes a procedural gradient + stars sky dome.
type SkySpec struct {
	TopRGB  [3]float64 `json:"topRGB"`
	MidRGB  [3]float64 `json:"midRGB"`
	BotRGB  [3]float64 `json:"botRGB"`
	GlowDir [3]float64 `json:"glowDir"`
	GlowRGB [3]float64 `json:"glowRGB"`
	Glow    float64    `json:"glow"`
	Stars   float64    `json:"stars"`
}

// DustSpec describes 3D floating dust particles.
type DustSpec struct {
	Key        string     `json:"key,omitempty"`
	ColorRGB   [3]float64 `json:"colorRGB"`
	Alpha      float64    `json:"alpha"`
	PixelRatio float64    `json:"pixelRatio"`
	Positions  []float64  `json:"positions,omitempty"`
	Seeds      []float64  `json:"seeds,omitempty"`
}

// InstancesSpec describes GPU-instanced transforms and colors.
type InstancesSpec struct {
	Key      string    `json:"key,omitempty"`
	Count    int       `json:"count"`
	Matrices []float64 `json:"matrices,omitempty"`
	Colors   []float64 `json:"colors,omitempty"`
}

// DrawSpec represents a single 3D draw item (mesh, sprite, sky, or dust).
type DrawSpec struct {
	ID            int            `json:"id,omitempty"`
	Kind          string         `json:"kind"` // "mesh"|"sprite"|"sky"|"dust"
	RenderOrder   float64        `json:"renderOrder,omitempty"`
	World         [16]float64    `json:"world"`
	CastShadow    bool           `json:"castShadow,omitempty"`
	ReceiveShadow bool           `json:"receiveShadow,omitempty"`
	Geo           *GeoSpec       `json:"geo,omitempty"`
	Mat           *MatSpec       `json:"mat,omitempty"`
	Sky           *SkySpec       `json:"sky,omitempty"`
	Dust          *DustSpec      `json:"dust,omitempty"`
	Instances     *InstancesSpec `json:"instances,omitempty"`
}

// MeshSpec represents one positioned, rotated, scaled mesh for CPU fallback.
type MeshSpec struct {
	GeoKind   string     `json:"geoKind"` // "box" | "sphere" | "cylinder" | "torus" | "plane" | "circle"
	GeoParams [4]float64 `json:"geoParams"`
	Pos       [3]float64 `json:"pos"`
	Rot       [3]float64 `json:"rot"` // radians XYZ
	Scale     [3]float64 `json:"scale"`
	Color     string     `json:"color"`
	Emissive  string     `json:"emissive,omitempty"`
	Opacity   float64    `json:"opacity"`
	Roughness float64    `json:"roughness"`
	Metalness float64    `json:"metalness"`
	Unlit     bool       `json:"unlit,omitempty"`
}

// Render renders a 3D scene using Metal PBR on macOS, falling back to CPU Z-buffer rasterization.
func Render(spec *SceneSpec, outW, outH int, raster LayerRasterizer) *ui.Bitmap {
	if spec == nil {
		return nil
	}
	if bm := renderMetal(spec, outW, outH, raster); bm != nil {
		return bm
	}
	return renderCPU(spec, outW, outH)
}
