package motion

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"
)

// DollyScene3DSpec is the strongly-typed 3D scene snapshot emitted by @dolly/graphics/3d
// and rendered via Metal Scene3D.metal on macOS (with CPU Z-buffer fallback on other platforms).
type DollyScene3DSpec struct {
	Width        int                `json:"w"`
	Height       int                `json:"h"`
	Background   string             `json:"bg,omitempty"`
	SkyTop       string             `json:"skyTop,omitempty"`
	SkyBot       string             `json:"skyBot,omitempty"`
	CamPos       [3]float64         `json:"camPos"`
	CamTarget    [3]float64         `json:"camTarget"`
	CamWorld     [16]float64        `json:"camWorld,omitempty"`
	HasCamWorld  bool               `json:"hasCamWorld,omitempty"`
	CamFOV       float64            `json:"camFov"`
	CamNear      float64            `json:"camNear,omitempty"`
	CamFar       float64            `json:"camFar,omitempty"`
	HasEnv       bool               `json:"hasEnv,omitempty"`
	EnvPreset    int                `json:"envPreset,omitempty"`
	EnvBlur      float64            `json:"envBlur,omitempty"`
	EnvIntensity float64            `json:"envIntensity,omitempty"`
	NeutralTone  bool               `json:"neutralTone,omitempty"`
	Exposure     float64            `json:"exposure,omitempty"`
	Transparent  bool               `json:"transparent,omitempty"`
	Time         float64            `json:"time,omitempty"`
	Bloom        DollyBloom3DSpec   `json:"bloom,omitempty"`
	Grade        DollyGrade3DSpec   `json:"grade,omitempty"`
	Lights       []DollyLight3D     `json:"lights,omitempty"`
	Textures     []DollyTex3DSpec   `json:"textures,omitempty"`
	Draws        []DollyDraw3DSpec  `json:"draws,omitempty"`
	Meshes       []DollyMesh3DSpec  `json:"meshes,omitempty"`
}

type DollyBloom3DSpec struct {
	Strength  float64 `json:"strength,omitempty"`
	Radius    float64 `json:"radius,omitempty"`
	Threshold float64 `json:"threshold,omitempty"`
}

type DollyGrade3DSpec struct {
	Aberration float64    `json:"aberration,omitempty"`
	Vignette   float64    `json:"vignette,omitempty"`
	Grain      float64    `json:"grain,omitempty"`
	Fade       float64    `json:"fade,omitempty"`
	FadeColor  [3]float64 `json:"fadeColor,omitempty"`
	Tint       [3]float64 `json:"tint,omitempty"`
}

// DollyLight3D represents one light source in a @dolly/graphics/3d scene.
type DollyLight3D struct {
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

type DollyTex3DSpec struct {
	ID     int            `json:"id"`
	Key    string         `json:"key,omitempty"`
	Kind   string         `json:"kind"` // "layer" | "image" | "rgba64" | "cached"
	W      int            `json:"w,omitempty"`
	H      int            `json:"h,omitempty"`
	Cmds   []DollyDrawCmd `json:"cmds,omitempty"`
	ImgSrc string         `json:"imgSrc,omitempty"`
	RGBA64 string         `json:"rgba64,omitempty"`
}

type DollyGeo3DSpec struct {
	ID     int        `json:"id,omitempty"`
	Kind   string     `json:"kind"` // "plane"|"circle"|"box"|"cylinder"|"sphere"|"torus"|"tube"|"extrude"
	Params [4]float64 `json:"params,omitempty"`
	Points []float64  `json:"points,omitempty"`
	Offset [3]float64 `json:"offset,omitempty"`
}

type DollyMat3DSpec struct {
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

type DollySky3DSpec struct {
	TopRGB  [3]float64 `json:"topRGB"`
	MidRGB  [3]float64 `json:"midRGB"`
	BotRGB  [3]float64 `json:"botRGB"`
	GlowDir [3]float64 `json:"glowDir"`
	GlowRGB [3]float64 `json:"glowRGB"`
	Glow    float64    `json:"glow"`
	Stars   float64    `json:"stars"`
}

type DollyDust3DSpec struct {
	ColorRGB   [3]float64 `json:"colorRGB"`
	Alpha      float64    `json:"alpha"`
	PixelRatio float64    `json:"pixelRatio"`
	Positions  []float64  `json:"positions,omitempty"`
	Seeds      []float64  `json:"seeds,omitempty"`
}

type DollyInstances3DSpec struct {
	Count    int       `json:"count"`
	Matrices []float64 `json:"matrices,omitempty"`
	Colors   []float64 `json:"colors,omitempty"`
}

type DollyDraw3DSpec struct {
	ID            int                   `json:"id,omitempty"`
	Kind          string                `json:"kind"` // "mesh"|"sprite"|"sky"|"dust"
	RenderOrder   float64               `json:"renderOrder,omitempty"`
	World         [16]float64           `json:"world"`
	CastShadow    bool                  `json:"castShadow,omitempty"`
	ReceiveShadow bool                  `json:"receiveShadow,omitempty"`
	Geo           *DollyGeo3DSpec       `json:"geo,omitempty"`
	Mat           *DollyMat3DSpec       `json:"mat,omitempty"`
	Sky           *DollySky3DSpec       `json:"sky,omitempty"`
	Dust          *DollyDust3DSpec      `json:"dust,omitempty"`
	Instances     *DollyInstances3DSpec `json:"instances,omitempty"`
}

// DollyMesh3DSpec represents one positioned, rotated, scaled mesh for CPU fallback.
type DollyMesh3DSpec struct {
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

type vec3f struct{ x, y, z float64 }

func (a vec3f) add(b vec3f) vec3f    { return vec3f{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec3f) sub(b vec3f) vec3f    { return vec3f{a.x - b.x, a.y - b.y, a.z - b.z} }
func (a vec3f) mul(s float64) vec3f  { return vec3f{a.x * s, a.y * s, a.z * s} }
func (a vec3f) dot(b vec3f) float64  { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a vec3f) cross(b vec3f) vec3f  { return vec3f{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x} }
func (a vec3f) len() float64         { return math.Sqrt(a.x*a.x + a.y*a.y + a.z*a.z) }
func (a vec3f) norm() vec3f {
	l := a.len()
	if l < 1e-9 {
		return vec3f{0, 1, 0}
	}
	return vec3f{a.x / l, a.y / l, a.z / l}
}

type tri3D struct {
	a, b, c    vec3f
	na, nb, nc vec3f
}

func rasterizeDollyScene3D(spec *DollyScene3DSpec, outW, outH int) *ui.Bitmap {
	if spec == nil {
		return nil
	}
	if bm := renderDollyScene3DMetal(spec, outW, outH); bm != nil {
		return bm
	}
	w, h := outW, outH
	if w <= 0 || h <= 0 {
		w, h = spec.Width, spec.Height
	}
	if w <= 0 || h <= 0 {
		w, h = 640, 360
	}
	// Cap internal software raster resolution to 960px long edge for fast preview.
	if maxE := max(w, h); maxE > 960 {
		s := 960.0 / float64(maxE)
		w = max(2, int(math.Round(float64(w)*s)))
		h = max(2, int(math.Round(float64(h)*s)))
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	zbuf := make([]float32, w*h)
	for i := range zbuf {
		zbuf[i] = math.MaxFloat32
	}

	// Fill background or sky gradient
	bg, hasBG := ParseColorCached(spec.Background)
	if !hasBG {
		bg = RGBAf{0.04, 0.05, 0.07, 1}
	}
	skyTop, hasSky := ParseColorCached(spec.SkyTop)
	skyBot, _ := ParseColorCached(spec.SkyBot)
	for y := range h {
		c := bg
		if hasSky {
			u := float64(y) / float64(max(1, h-1))
			c = lerpColor(skyTop, skyBot, u)
		}
		r := uint8(math.Round(clamp01(c.R) * 255))
		g := uint8(math.Round(clamp01(c.G) * 255))
		b := uint8(math.Round(clamp01(c.B) * 255))
		a := uint8(math.Round(clamp01(c.A) * 255))
		row := y * img.Stride
		for x := range w {
			o := row + x*4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = r, g, b, a
		}
	}

	// Camera basis
	eye := vec3f{spec.CamPos[0], spec.CamPos[1], spec.CamPos[2]}
	tgt := vec3f{spec.CamTarget[0], spec.CamTarget[1], spec.CamTarget[2]}
	fwd := tgt.sub(eye).norm()
	up := vec3f{0, 1, 0}
	if math.Abs(fwd.dot(up)) > 0.99 {
		up = vec3f{0, 0, 1}
	}
	right := fwd.cross(up).norm()
	camUp := right.cross(fwd).norm()

	fov := spec.CamFOV
	if fov <= 0 {
		fov = 45
	}
	fScale := 1.0 / math.Tan((fov*math.Pi/180.0)*0.5)
	aspect := float64(w) / float64(max(1, h))
	halfW := float64(w) * 0.5
	halfH := float64(h) * 0.5

	project := func(p vec3f) (sx, sy, depth float64, ok bool) {
		rel := p.sub(eye)
		z := rel.dot(fwd)
		if z <= 0.05 {
			return 0, 0, z, false
		}
		x := rel.dot(right)
		y := rel.dot(camUp)
		ndcX := (x * fScale / aspect) / z
		ndcY := (y * fScale) / z
		return halfW + ndcX*halfW, halfH - ndcY*halfH, z, true
	}

	shade := func(worldPos, n vec3f, m *DollyMesh3DSpec, base, emis RGBAf) (float64, float64, float64) {
		if m.Unlit {
			return base.R + emis.R, base.G + emis.G, base.B + emis.B
		}
		var lr, lg, lb float64
		if len(spec.Lights) == 0 {
			// Default studio three-point fill
			d := math.Max(0, n.dot(vec3f{0.5, 0.8, 0.4}.norm()))
			amb := 0.25
			lr = base.R * (amb + 0.85*d)
			lg = base.G * (amb + 0.85*d)
			lb = base.B * (amb + 0.85*d)
		} else {
			viewDir := eye.sub(worldPos).norm()
			shininess := 8.0 + (1.0-clamp01(m.Roughness))*48.0
			for _, lt := range spec.Lights {
				lc, ok := ParseColorCached(lt.Color)
				if !ok {
					lc = RGBAf{1, 1, 1, 1}
				}
				inten := lt.Intensity
				if inten <= 0 {
					inten = 1
				}
				switch lt.Kind {
				case "hemisphere":
					gc, _ := ParseColorCached(lt.Ground)
					u := n.y*0.5 + 0.5
					hc := lerpColor(gc, lc, u)
					lr += base.R * hc.R * inten * 0.6
					lg += base.G * hc.G * inten * 0.6
					lb += base.B * hc.B * inten * 0.6
				case "point":
					lvec := vec3f{lt.Pos[0], lt.Pos[1], lt.Pos[2]}.sub(worldPos)
					dist := lvec.len()
					ldir := lvec.norm()
					atten := 1.0 / (1.0 + 0.04*dist*dist)
					ndotl := math.Max(0, n.dot(ldir))
					halfV := ldir.add(viewDir).norm()
					specF := math.Pow(math.Max(0, n.dot(halfV)), shininess) * (0.2 + 0.6*m.Metalness)
					lr += (base.R*ndotl + specF) * lc.R * inten * atten
					lg += (base.G*ndotl + specF) * lc.G * inten * atten
					lb += (base.B*ndotl + specF) * lc.B * inten * atten
				default: // directional
					ldir := vec3f{lt.Pos[0], lt.Pos[1], lt.Pos[2]}.norm()
					ndotl := math.Max(0, n.dot(ldir))
					halfV := ldir.add(viewDir).norm()
					specF := math.Pow(math.Max(0, n.dot(halfV)), shininess) * (0.18 + 0.55*m.Metalness)
					lr += (base.R*ndotl + specF) * lc.R * inten
					lg += (base.G*ndotl + specF) * lc.G * inten
					lb += (base.B*ndotl + specF) * lc.B * inten
				}
			}
		}
		return clamp01(lr + emis.R), clamp01(lg + emis.G), clamp01(lb + emis.B)
	}

	for mi := range spec.Meshes {
		m := &spec.Meshes[mi]
		if m.Opacity <= 0.004 {
			continue
		}
		base, ok := ParseColorCached(m.Color)
		if !ok {
			base = RGBAf{0.8, 0.8, 0.85, 1}
		}
		emis, _ := ParseColorCached(m.Emissive)
		alpha := clamp01(m.Opacity * base.A)
		tris := buildMesh3DTris(m.GeoKind, m.GeoParams)

		sx, sy, sz := m.Scale[0], m.Scale[1], m.Scale[2]
		if sx == 0 && sy == 0 && sz == 0 {
			sx, sy, sz = 1, 1, 1
		}
		xformPt := func(p vec3f) vec3f {
			q := vec3f{p.x * sx, p.y * sy, p.z * sz}
			q = rotEulerXYZ(q, m.Rot[0], m.Rot[1], m.Rot[2])
			return vec3f{q.x + m.Pos[0], q.y + m.Pos[1], q.z + m.Pos[2]}
		}
		xformNorm := func(n vec3f) vec3f {
			return rotEulerXYZ(n, m.Rot[0], m.Rot[1], m.Rot[2]).norm()
		}

		for _, tr := range tris {
			wa, wb, wc := xformPt(tr.a), xformPt(tr.b), xformPt(tr.c)
			ax, ay, az, okA := project(wa)
			bx, by, bz, okB := project(wb)
			cx, cy, cz, okC := project(wc)
			if !okA || !okB || !okC {
				continue
			}
			area := (bx-ax)*(cy-ay) - (by-ay)*(cx-ax)
			if math.Abs(area) < 0.25 {
				continue
			}
			faceN := xformNorm(tr.na.add(tr.nb).add(tr.nc).norm())
			center := wa.add(wb).add(wc).mul(1.0 / 3.0)
			if faceN.dot(eye.sub(center)) < 0 {
				faceN = faceN.mul(-1)
			}
			cr, cg, cb := shade(center, faceN, m, base, emis)
			rU := uint8(math.Round(cr * 255))
			gU := uint8(math.Round(cg * 255))
			bU := uint8(math.Round(cb * 255))

			minX := max(0, int(math.Floor(min(ax, min(bx, cx)))))
			maxX := min(w-1, int(math.Ceil(max(ax, max(bx, cx)))))
			minY := max(0, int(math.Floor(min(ay, min(by, cy)))))
			maxY := min(h-1, int(math.Ceil(max(ay, max(by, cy)))))
			invArea := 1.0 / area
			for py := minY; py <= maxY; py++ {
				fy := float64(py) + 0.5
				row := py * img.Stride
				zrow := py * w
				for px := minX; px <= maxX; px++ {
					fx := float64(px) + 0.5
					w0 := ((bx-ax)*(fy-ay) - (by-ay)*(fx-ax)) * invArea
					w1 := ((cx-bx)*(fy-by) - (cy-by)*(fx-bx)) * invArea
					w2 := 1.0 - w0 - w1
					if w0 < -1e-4 || w1 < -1e-4 || w2 < -1e-4 {
						continue
					}
					z := float32(w2*az + w0*bz + w1*cz)
					zi := zrow + px
					if z >= zbuf[zi] {
						continue
					}
					zbuf[zi] = z
					o := row + px*4
					if alpha >= 0.995 {
						img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = rU, gU, bU, 255
					} else {
						inv := 1.0 - alpha
						img.Pix[o] = uint8(float64(rU)*alpha + float64(img.Pix[o])*inv)
						img.Pix[o+1] = uint8(float64(gU)*alpha + float64(img.Pix[o+1])*inv)
						img.Pix[o+2] = uint8(float64(bU)*alpha + float64(img.Pix[o+2])*inv)
						img.Pix[o+3] = 255
					}
				}
			}
		}
	}
	return ui.NewBitmap(img)
}

func rotEulerXYZ(p vec3f, rx, ry, rz float64) vec3f {
	if rx != 0 {
		c, s := math.Cos(rx), math.Sin(rx)
		p = vec3f{p.x, p.y*c - p.z*s, p.y*s + p.z*c}
	}
	if ry != 0 {
		c, s := math.Cos(ry), math.Sin(ry)
		p = vec3f{p.x*c + p.z*s, p.y, -p.x*s + p.z*c}
	}
	if rz != 0 {
		c, s := math.Cos(rz), math.Sin(rz)
		p = vec3f{p.x*c - p.y*s, p.x*s + p.y*c, p.z}
	}
	return p
}

func buildMesh3DTris(kind string, params [4]float64) []tri3D {
	switch kind {
	case "sphere":
		r := params[0]
		if r <= 0 {
			r = 1
		}
		return makeSphereTris(r, 14, 10)
	case "cylinder":
		rt, rb, h := params[0], params[1], params[2]
		if rt <= 0 && rb <= 0 {
			rt, rb = 1, 1
		}
		if h <= 0 {
			h = 1
		}
		return makeCylinderTris(rt, rb, h, 16)
	case "torus":
		r, tr := params[0], params[1]
		if r <= 0 {
			r = 1
		}
		if tr <= 0 {
			tr = 0.3
		}
		return makeTorusTris(r, tr, 18, 10)
	case "plane":
		w, h := params[0], params[1]
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		hw, hh := w*0.5, h*0.5
		n := vec3f{0, 0, 1}
		a, b, c, d := vec3f{-hw, -hh, 0}, vec3f{hw, -hh, 0}, vec3f{hw, hh, 0}, vec3f{-hw, hh, 0}
		return []tri3D{{a, b, c, n, n, n}, {a, c, d, n, n, n}}
	case "circle":
		r := params[0]
		if r <= 0 {
			r = 1
		}
		const segs = 20
		n := vec3f{0, 0, 1}
		out := make([]tri3D, 0, segs)
		for i := range segs {
			a0 := 2 * math.Pi * float64(i) / segs
			a1 := 2 * math.Pi * float64(i+1) / segs
			out = append(out, tri3D{
				a: vec3f{}, b: vec3f{math.Cos(a0) * r, math.Sin(a0) * r, 0}, c: vec3f{math.Cos(a1) * r, math.Sin(a1) * r, 0},
				na: n, nb: n, nc: n,
			})
		}
		return out
	default: // box
		w, h, d := params[0], params[1], params[2]
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		if d <= 0 {
			d = 1
		}
		return makeBoxTris(w, h, d)
	}
}

func makeBoxTris(w, h, d float64) []tri3D {
	hw, hh, hd := w*0.5, h*0.5, d*0.5
	faces := []struct {
		v [4]vec3f
		n vec3f
	}{
		{[4]vec3f{{-hw, -hh, hd}, {hw, -hh, hd}, {hw, hh, hd}, {-hw, hh, hd}}, vec3f{0, 0, 1}},
		{[4]vec3f{{hw, -hh, -hd}, {-hw, -hh, -hd}, {-hw, hh, -hd}, {hw, hh, -hd}}, vec3f{0, 0, -1}},
		{[4]vec3f{{-hw, hh, hd}, {hw, hh, hd}, {hw, hh, -hd}, {-hw, hh, -hd}}, vec3f{0, 1, 0}},
		{[4]vec3f{{-hw, -hh, -hd}, {hw, -hh, -hd}, {hw, -hh, hd}, {-hw, -hh, hd}}, vec3f{0, -1, 0}},
		{[4]vec3f{{hw, -hh, hd}, {hw, -hh, -hd}, {hw, hh, -hd}, {hw, hh, hd}}, vec3f{1, 0, 0}},
		{[4]vec3f{{-hw, -hh, -hd}, {-hw, -hh, hd}, {-hw, hh, hd}, {-hw, hh, -hd}}, vec3f{-1, 0, 0}},
	}
	out := make([]tri3D, 0, 12)
	for _, f := range faces {
		out = append(out,
			tri3D{f.v[0], f.v[1], f.v[2], f.n, f.n, f.n},
			tri3D{f.v[0], f.v[2], f.v[3], f.n, f.n, f.n},
		)
	}
	return out
}

func makeSphereTris(r float64, segU, segV int) []tri3D {
	pt := func(u, v int) vec3f {
		th := 2 * math.Pi * float64(u) / float64(segU)
		ph := math.Pi * float64(v) / float64(segV)
		return vec3f{math.Sin(ph) * math.Cos(th) * r, math.Cos(ph) * r, math.Sin(ph) * math.Sin(th) * r}
	}
	out := make([]tri3D, 0, segU*segV*2)
	for v := range segV {
		for u := range segU {
			a, b, c, d := pt(u, v), pt(u+1, v), pt(u+1, v+1), pt(u, v+1)
			na, nb, nc, nd := a.norm(), b.norm(), c.norm(), d.norm()
			out = append(out, tri3D{a, b, c, na, nb, nc}, tri3D{a, c, d, na, nc, nd})
		}
	}
	return out
}

func makeCylinderTris(rt, rb, h float64, segs int) []tri3D {
	hh := h * 0.5
	out := make([]tri3D, 0, segs*4)
	for i := range segs {
		a0 := 2 * math.Pi * float64(i) / float64(segs)
		a1 := 2 * math.Pi * float64(i+1) / float64(segs)
		c0, s0, c1, s1 := math.Cos(a0), math.Sin(a0), math.Cos(a1), math.Sin(a1)
		t0, t1 := vec3f{c0 * rt, hh, s0 * rt}, vec3f{c1 * rt, hh, s1 * rt}
		b0, b1 := vec3f{c0 * rb, -hh, s0 * rb}, vec3f{c1 * rb, -hh, s1 * rb}
		n0, n1 := vec3f{c0, 0, s0}, vec3f{c1, 0, s1}
		out = append(out, tri3D{b0, b1, t1, n0, n1, n1}, tri3D{b0, t1, t0, n0, n1, n0})
		nt, nb := vec3f{0, 1, 0}, vec3f{0, -1, 0}
		out = append(out, tri3D{vec3f{0, hh, 0}, t0, t1, nt, nt, nt}, tri3D{vec3f{0, -hh, 0}, b1, b0, nb, nb, nb})
	}
	return out
}

func makeTorusTris(r, tr float64, segU, segV int) []tri3D {
	pt := func(u, v int) (vec3f, vec3f) {
		a := 2 * math.Pi * float64(u) / float64(segU)
		b := 2 * math.Pi * float64(v) / float64(segV)
		ca, sa, cb, sb := math.Cos(a), math.Sin(a), math.Cos(b), math.Sin(b)
		rr := r + tr*cb
		p := vec3f{rr * ca, rr * sa, tr * sb}
		n := vec3f{cb * ca, cb * sa, sb}
		return p, n
	}
	out := make([]tri3D, 0, segU*segV*2)
	for u := range segU {
		for v := range segV {
			a, na := pt(u, v)
			b, nb := pt(u+1, v)
			c, nc := pt(u+1, v+1)
			d, nd := pt(u, v+1)
			out = append(out, tri3D{a, b, c, na, nb, nc}, tri3D{a, c, d, na, nc, nd})
		}
	}
	return out
}

const dolly3DOutlineTS = `
// SVG path outline sampler matching Three.js SVGLoader + Path.getPoints (outline.rs).
export function outline(d: string, divisions = 12): [number, number][] {
  if (typeof d !== "string") return [];
  const cmds = d.match(/[a-df-z][^a-df-z]*/gi) || [];
  type Curve = { res: number; pt: (t: number) => [number, number] };
  const curves: Curve[] = [];
  let cx = 0, cy = 0, px = 0, py = 0, kx = 0, ky = 0, fx = 0, fy = 0, started = false;
  const parseNums = (s: string, isArc: boolean): number[] => {
    if (!isArc) return (s.match(/[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?/gi) || []).map(Number);
    const out: number[] = [];
    let i = 0;
    const skip = () => { while (i < s.length && (s[i] === " " || s[i] === "," || s[i] === "\t" || s[i] === "\n" || s[i] === "\r")) i++; };
    const readF = () => {
      skip();
      const m = s.slice(i).match(/^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?/i);
      if (!m) return NaN;
      i += m[0].length;
      return Number(m[0]);
    };
    const readFlag = () => {
      skip();
      if (i < s.length && (s[i] === "0" || s[i] === "1")) return Number(s[i++]);
      return NaN;
    };
    while (true) {
      skip();
      if (i >= s.length) break;
      const rx = readF(), ry = readF(), rot = readF(), laf = readFlag(), sf = readFlag(), x = readF(), y = readF();
      if (Number.isNaN(y)) break;
      out.push(rx, ry, rot, laf, sf, x, y);
    }
    return out;
  };
  const line = (x0: number, y0: number, x1: number, y1: number) =>
    curves.push({ res: 1, pt: (t) => (t === 1 ? [x1, y1] : [x0 + (x1 - x0) * t, y0 + (y1 - y0) * t]) });
  const quad = (x0: number, y0: number, x1: number, y1: number, x2: number, y2: number) =>
    curves.push({ res: divisions, pt: (t) => { const k = 1 - t; return [k*k*x0 + 2*k*t*x1 + t*t*x2, k*k*y0 + 2*k*t*y1 + t*t*y2]; } });
  const cubic = (x0: number, y0: number, x1: number, y1: number, x2: number, y2: number, x3: number, y3: number) =>
    curves.push({ res: divisions, pt: (t) => { const k = 1 - t; return [k*k*k*x0 + 3*k*k*t*x1 + 3*k*t*t*x2 + t*t*t*x3, k*k*k*y0 + 3*k*k*t*y1 + 3*k*t*t*y2 + t*t*t*y3]; } });
  const arc = (x1: number, y1: number, rxIn: number, ryIn: number, phiDeg: number, laf: number, sf: number, x2: number, y2: number) => {
    let rx = Math.abs(rxIn), ry = Math.abs(ryIn);
    if (rx === 0 || ry === 0) { line(x1, y1, x2, y2); return; }
    const phi = (phiDeg * Math.PI) / 180;
    const cphi = Math.cos(phi), sphi = Math.sin(phi);
    const dx2 = (x1 - x2) * 0.5, dy2 = (y1 - y2) * 0.5;
    const x1p = cphi * dx2 + sphi * dy2, y1p = -sphi * dx2 + cphi * dy2;
    let rx2 = rx * rx, ry2 = ry * ry, x1p2 = x1p * x1p, y1p2 = y1p * y1p;
    const lam = x1p2 / rx2 + y1p2 / ry2;
    if (lam > 1) { const sc = Math.sqrt(lam); rx *= sc; ry *= sc; rx2 = rx * rx; ry2 = ry * ry; }
    const num = Math.max(0, rx2 * ry2 - rx2 * y1p2 - ry2 * x1p2);
    const den = rx2 * y1p2 + ry2 * x1p2;
    const coef = (laf === sf ? -1 : 1) * Math.sqrt(den > 0 ? num / den : 0);
    const cxp = (coef * rx * y1p) / ry, cyp = (-coef * ry * x1p) / rx;
    const acx = cphi * cxp - sphi * cyp + (x1 + x2) * 0.5;
    const acy = sphi * cxp + cphi * cyp + (y1 + y2) * 0.5;
    const ang = (ux: number, uy: number, vx: number, vy: number) => {
      const dot = ux * vx + uy * vy;
      const len = Math.hypot(ux, uy) * Math.hypot(vx, vy) || 1;
      const a = Math.acos(Math.max(-1, Math.min(1, dot / len)));
      return ux * vy - uy * vx < 0 ? -a : a;
    };
    const a1 = ang(1, 0, (x1p - cxp) / rx, (y1p - cyp) / ry);
    let da = ang((x1p - cxp) / rx, (y1p - cyp) / ry, (-x1p - cxp) / rx, (-y1p - cyp) / ry);
    if (!sf && da > 0) da -= Math.PI * 2;
    if (sf && da < 0) da += Math.PI * 2;
    curves.push({
      res: divisions * 2,
      pt: (t) => {
        const a = a1 + t * da;
        const ex = rx * Math.cos(a), ey = ry * Math.sin(a);
        return [acx + ex * cphi - ey * sphi, acy + ex * sphi + ey * cphi];
      },
    });
  };
  for (const raw of cmds) {
    const ch = raw[0], up = ch.toUpperCase(), rel = ch !== up;
    if (up === "M" && started) break;
    const nums = parseNums(raw.slice(1), up === "A");
    if (up === "M") {
      for (let j = 0; j + 1 < nums.length; j += 2) {
        px = rel ? px + nums[j] : nums[j];
        py = rel ? py + nums[j + 1] : nums[j + 1];
        kx = px; ky = py;
        if (j === 0) { cx = px; cy = py; fx = px; fy = py; }
        else { line(cx, cy, px, py); cx = px; cy = py; }
      }
      started = true;
    } else if (up === "H") {
      for (const n of nums) { px = rel ? px + n : n; kx = px; ky = py; line(cx, cy, px, py); cx = px; cy = py; }
    } else if (up === "V") {
      for (const n of nums) { py = rel ? py + n : n; kx = px; ky = py; line(cx, cy, px, py); cx = px; cy = py; }
    } else if (up === "L") {
      for (let j = 0; j + 1 < nums.length; j += 2) {
        px = rel ? px + nums[j] : nums[j]; py = rel ? py + nums[j + 1] : nums[j + 1];
        kx = px; ky = py; line(cx, cy, px, py); cx = px; cy = py;
      }
    } else if (up === "C") {
      for (let j = 0; j + 5 < nums.length; j += 6) {
        const x1 = rel ? px + nums[j] : nums[j], y1 = rel ? py + nums[j + 1] : nums[j + 1];
        const x2 = rel ? px + nums[j + 2] : nums[j + 2], y2 = rel ? py + nums[j + 3] : nums[j + 3];
        const x3 = rel ? px + nums[j + 4] : nums[j + 4], y3 = rel ? py + nums[j + 5] : nums[j + 5];
        cubic(cx, cy, x1, y1, x2, y2, x3, y3);
        kx = x2; ky = y2; px = x3; py = y3; cx = px; cy = py;
      }
    } else if (up === "S") {
      for (let j = 0; j + 3 < nums.length; j += 4) {
        const x1 = 2 * px - kx, y1 = 2 * py - ky;
        const x2 = rel ? px + nums[j] : nums[j], y2 = rel ? py + nums[j + 1] : nums[j + 1];
        const x3 = rel ? px + nums[j + 2] : nums[j + 2], y3 = rel ? py + nums[j + 3] : nums[j + 3];
        cubic(cx, cy, x1, y1, x2, y2, x3, y3);
        kx = x2; ky = y2; px = x3; py = y3; cx = px; cy = py;
      }
    } else if (up === "Q") {
      for (let j = 0; j + 3 < nums.length; j += 4) {
        const x1 = rel ? px + nums[j] : nums[j], y1 = rel ? py + nums[j + 1] : nums[j + 1];
        const x2 = rel ? px + nums[j + 2] : nums[j + 2], y2 = rel ? py + nums[j + 3] : nums[j + 3];
        quad(cx, cy, x1, y1, x2, y2);
        kx = x1; ky = y1; px = x2; py = y2; cx = px; cy = py;
      }
    } else if (up === "T") {
      for (let j = 0; j + 1 < nums.length; j += 2) {
        const x1 = 2 * px - kx, y1 = 2 * py - ky;
        const x2 = rel ? px + nums[j] : nums[j], y2 = rel ? py + nums[j + 1] : nums[j + 1];
        quad(cx, cy, x1, y1, x2, y2);
        kx = x1; ky = y1; px = x2; py = y2; cx = px; cy = py;
      }
    } else if (up === "A") {
      for (let j = 0; j + 6 < nums.length; j += 7) {
        const x2 = rel ? px + nums[j + 5] : nums[j + 5], y2 = rel ? py + nums[j + 6] : nums[j + 6];
        arc(cx, cy, nums[j], nums[j + 1], nums[j + 2], nums[j + 3], nums[j + 4], x2, y2);
        px = x2; py = y2; kx = px; ky = py; cx = px; cy = py;
      }
    } else if (up === "Z") {
      if (cx !== fx || cy !== fy) line(cx, cy, fx, fy);
      cx = fx; cy = fy; px = fx; py = fy; kx = fx; ky = fy;
    }
  }
  const out: [number, number][] = [];
  for (const c of curves) {
    for (let k = 0; k <= c.res; k++) {
      const p = c.pt(k / c.res);
      const last = out[out.length - 1];
      if (last && last[0] === p[0] && last[1] === p[1]) continue;
      out.push(p);
    }
  }
  return out;
}

`
