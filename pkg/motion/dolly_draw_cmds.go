package motion

import "github.com/egoist/mygo/ui"

// DollyDrawCmd is one strongly-typed immediate-mode 2D drawing operation emitted by
// @dolly/graphics/draw's Draw recorder and painted directly onto mygo GPU ui.Painter.
type DollyDrawCmd struct {
	Op string `json:"op"` // "clear" | "fill" | "stroke" | "text" | "image" | "group" | "lines" | "discs" | "ribbon"

	// Geometry
	Path *DollyPathSpec `json:"path,omitempty"`

	// Paint & Look
	Paint  *DollyPaint      `json:"paint,omitempty"`
	Alpha  float64          `json:"alpha,omitempty"`
	Blend  string           `json:"blend,omitempty"`
	Blur   float64          `json:"blur,omitempty"`
	Shadow *ReactiveShadow  `json:"shadow,omitempty"`
	Rule   string           `json:"rule,omitempty"` // "nonzero" | "evenodd"

	// Stroke parameters
	LineWidth  float64   `json:"lineWidth,omitempty"`
	LineCap    string    `json:"lineCap,omitempty"`
	LineJoin   string    `json:"lineJoin,omitempty"`
	Miter      float64   `json:"miter,omitempty"`
	Dash       []float64 `json:"dash,omitempty"`
	DashOffset float64   `json:"dashOffset,omitempty"`

	// Text parameters
	Text          string       `json:"text,omitempty"`
	X             float64      `json:"x,omitempty"`
	Y             float64      `json:"y,omitempty"`
	Font          string       `json:"font,omitempty"`
	Align         string       `json:"align,omitempty"`
	Baseline      string       `json:"baseline,omitempty"`
	MaxWidth      float64      `json:"maxWidth,omitempty"`
	LetterSpacing float64      `json:"letterSpacing,omitempty"`
	StrokePaint   *DollyPaint  `json:"strokePaint,omitempty"`
	StrokeWidth   float64      `json:"strokeWidth,omitempty"`

	// Image / Layer parameters
	ImgSrc string  `json:"imgSrc,omitempty"`
	SX     float64 `json:"sx,omitempty"`
	SY     float64 `json:"sy,omitempty"`
	SW     float64 `json:"sw,omitempty"`
	SH     float64 `json:"sh,omitempty"`
	DX     float64 `json:"dx,omitempty"`
	DY     float64 `json:"dy,omitempty"`
	DW     float64 `json:"dw,omitempty"`
	DH     float64 `json:"dh,omitempty"`
	Smooth *bool   `json:"smooth,omitempty"`

	// Group / Layer replay parameters
	Group    *DollyGroupSpec `json:"group,omitempty"`
	Children []DollyDrawCmd  `json:"children,omitempty"`

	// Batch / Ribbon parameters
	Lines        []DollyLineSeg  `json:"lines,omitempty"`
	Discs        []DollyDiscItem `json:"discs,omitempty"`
	RibbonPts    [][2]float64    `json:"ribbonPts,omitempty"`
	RibbonWidths []float64       `json:"ribbonWidths,omitempty"`
	RibbonCap    string          `json:"ribbonCap,omitempty"`

	// Phase 2: Live Metal GPU target, 3D scene rasterizer, on-demand video, and pre-composited blend bitmap
	GPUTargetID   int               `json:"gpuTargetId,omitempty"`
	Scene3D       *DollyScene3DSpec `json:"scene3d,omitempty"`
	VideoTime     float64           `json:"videoTime,omitempty"`
	PrecompBitmap *ui.Bitmap        `json:"-"`
}

// DollyPathSpec encodes either a fast-path primitive (box/roundRect/circle/ellipse) or an SVG path string.
type DollyPathSpec struct {
	D         string      `json:"d,omitempty"`
	Box       *[4]float64 `json:"box,omitempty"`       // [x, y, w, h]
	RoundRect *[5]float64 `json:"roundRect,omitempty"` // [x, y, w, h, r]
	Circle    *[3]float64 `json:"circle,omitempty"`    // [cx, cy, r]
	Ellipse   *[4]float64 `json:"ellipse,omitempty"`   // [cx, cy, rx, ry]
}

// DollyPaint encodes a solid CSS color, linear gradient, or radial gradient.
type DollyPaint struct {
	Kind  string           `json:"kind"` // "color" | "linear" | "radial"
	Color string           `json:"color,omitempty"`
	X0    float64          `json:"x0,omitempty"`
	Y0    float64          `json:"y0,omitempty"`
	X1    float64          `json:"x1,omitempty"`
	Y1    float64          `json:"y1,omitempty"`
	R0    float64          `json:"r0,omitempty"`
	R1    float64          `json:"r1,omitempty"`
	Stops []VectorGradStop `json:"stops,omitempty"`
}

// DollyGroupSpec encodes a d.group(opts, body) transform, alpha, and clip scope.
type DollyGroupSpec struct {
	X         float64        `json:"x,omitempty"`
	Y         float64        `json:"y,omitempty"`
	OriginX   float64        `json:"ox,omitempty"`
	OriginY   float64        `json:"oy,omitempty"`
	HasOrigin bool           `json:"hasOrigin,omitempty"`
	Rotate    float64        `json:"rotate,omitempty"` // radians
	ScaleX    float64        `json:"sx,omitempty"`
	ScaleY    float64        `json:"sy,omitempty"`
	HasScale  bool           `json:"hasScale,omitempty"`
	Matrix    *[6]float64    `json:"matrix,omitempty"` // [a, b, c, d, e, f]
	Reset     bool           `json:"reset,omitempty"`
	Alpha     float64        `json:"alpha,omitempty"`
	HasAlpha  bool           `json:"hasAlpha,omitempty"`
	Blend     string         `json:"blend,omitempty"`
	Blur      float64        `json:"blur,omitempty"`
	Clip      *DollyPathSpec `json:"clip,omitempty"`
}

// DollyLineSeg is one segment inside a LineBatch draw.
type DollyLineSeg struct {
	X0    float64 `json:"x0"`
	Y0    float64 `json:"y0"`
	X1    float64 `json:"x1"`
	Y1    float64 `json:"y1"`
	Width float64 `json:"w"`
	Color string  `json:"c"`
}

// DollyDiscItem is one disc inside a DiscBatch draw.
type DollyDiscItem struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	R     float64 `json:"r"`
	Soft  float64 `json:"s,omitempty"`
	Color string  `json:"c"`
}
