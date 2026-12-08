package dolly

import (
	"encoding/json"
	"fmt"
	"strings"
)

// DollyError is a typed error returned by kit/dolly operations.
type DollyError struct {
	Kind    string
	Message string
	Cause   error
}

func (e *DollyError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("dolly %s: %s: %v", e.Kind, e.Message, e.Cause)
	}
	return fmt.Sprintf("dolly %s: %s", e.Kind, e.Message)
}

func (e *DollyError) Unwrap() error { return e.Cause }

// EaseKind names declarative poster easing presets.
type EaseKind string

const (
	EaseLinear         EaseKind = "linear"
	EaseEaseInOutCubic EaseKind = "easeInOutCubic"
	EaseEaseOutBack    EaseKind = "easeOutBack"
	EaseInQuad         EaseKind = "inQuad"
	EaseOutQuad        EaseKind = "outQuad"
	EaseInOutQuad      EaseKind = "inOutQuad"
	EaseInCubic        EaseKind = "inCubic"
	EaseOutCubic       EaseKind = "outCubic"
	EaseOutExpo        EaseKind = "outExpo"
	EaseOutElastic     EaseKind = "outElastic"
	EaseOutBounce      EaseKind = "outBounce"
	EaseSmooth         EaseKind = "smooth"
)

// Keyframe is one declarative (t, value, ease) entry.
type Keyframe struct {
	T     float64  `json:"t"`
	Value float64  `json:"value"`
	Ease  EaseKind `json:"ease,omitempty"`
}

// SpringConfig parameterizes an analytical damped harmonic spring animation.
type SpringConfig struct {
	Mass      float64  `json:"mass,omitempty"`
	Stiffness float64  `json:"stiffness,omitempty"`
	Damping   float64  `json:"damping,omitempty"`
	From      float64  `json:"from"`
	To        float64  `json:"to"`
	Delay     *float64 `json:"delay,omitempty"`
}

// AnimNumber accepts either a JSON number, {spring:{...}}, {keyframes:[...]}, or [...].
type AnimNumber struct {
	Static    *float64
	Spring    *SpringConfig
	Keyframes []Keyframe
}

func StaticNum(v float64) *AnimNumber {
	return &AnimNumber{Static: &v}
}

func (a *AnimNumber) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '[' {
		var kfs []Keyframe
		if err := json.Unmarshal(data, &kfs); err != nil {
			return err
		}
		a.Keyframes = kfs
		return nil
	}
	if trimmed[0] == '{' {
		var wrapper struct {
			Spring    *SpringConfig `json:"spring"`
			Keyframes []Keyframe    `json:"keyframes"`
		}
		if err := json.Unmarshal(data, &wrapper); err != nil {
			return err
		}
		a.Spring = wrapper.Spring
		a.Keyframes = wrapper.Keyframes
		return nil
	}
	var v float64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	a.Static = &v
	return nil
}

func (a AnimNumber) MarshalJSON() ([]byte, error) {
	if a.Spring != nil {
		return json.Marshal(struct {
			Spring *SpringConfig `json:"spring"`
		}{Spring: a.Spring})
	}
	if len(a.Keyframes) > 0 {
		return json.Marshal(struct {
			Keyframes []Keyframe `json:"keyframes"`
		}{Keyframes: a.Keyframes})
	}
	if a.Static != nil {
		return json.Marshal(*a.Static)
	}
	return []byte("0"), nil
}

// DollyTrack animates a named node's property over time.
type DollyTrack struct {
	Target    string        `json:"target"`
	Property  string        `json:"property"`
	Keyframes []Keyframe    `json:"keyframes,omitempty"`
	Spring    *SpringConfig `json:"spring,omitempty"`
}

// DollyGradientStop is a single gradient color stop.
type DollyGradientStop struct {
	Offset  float64  `json:"offset"`
	Color   string   `json:"color"`
	Opacity *float64 `json:"opacity,omitempty"`
}

// DollyGradient describes a linearGradient or radialGradient def.
type DollyGradient struct {
	Kind  string              `json:"kind"` // "linearGradient" or "radialGradient"
	ID    string              `json:"id"`
	X1    *float64            `json:"x1,omitempty"`
	Y1    *float64            `json:"y1,omitempty"`
	X2    *float64            `json:"x2,omitempty"`
	Y2    *float64            `json:"y2,omitempty"`
	CX    *float64            `json:"cx,omitempty"`
	CY    *float64            `json:"cy,omitempty"`
	R     *float64            `json:"r,omitempty"`
	FX    *float64            `json:"fx,omitempty"`
	FY    *float64            `json:"fy,omitempty"`
	Stops []DollyGradientStop `json:"stops,omitempty"`
}

// DollyPaint is either a CSS color string or an inline gradient object.
type DollyPaint struct {
	Color    string
	Gradient *DollyGradient
}

func (p *DollyPaint) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '"' {
		return json.Unmarshal(data, &p.Color)
	}
	var g DollyGradient
	if err := json.Unmarshal(data, &g); err != nil {
		return err
	}
	p.Gradient = &g
	return nil
}

func (p DollyPaint) MarshalJSON() ([]byte, error) {
	if p.Gradient != nil {
		return json.Marshal(p.Gradient)
	}
	return json.Marshal(p.Color)
}

// DollyShadow describes a drop shadow filter.
type DollyShadow struct {
	DX      float64  `json:"dx,omitempty"`
	DY      float64  `json:"dy,omitempty"`
	Blur    float64  `json:"blur,omitempty"`
	Color   string   `json:"color,omitempty"`
	Opacity *float64 `json:"opacity,omitempty"`
}

// DollyMask describes an SVG mask definition.
type DollyMask struct {
	ID       string      `json:"id"`
	Children []DollyNode `json:"children,omitempty"`
}

// DollyClip is either a boolean flag or an explicit rounded clipping rectangle.
type DollyClip struct {
	Flag   bool
	IsRect bool
	X      float64
	Y      float64
	Width  float64
	Height float64
	Radius float64
}

func (c *DollyClip) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "true" {
		c.Flag = true
		return nil
	}
	if trimmed == "false" || trimmed == "null" {
		return nil
	}
	var rect struct {
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
		Radius float64 `json:"radius"`
	}
	if err := json.Unmarshal(data, &rect); err != nil {
		return err
	}
	c.IsRect = true
	c.X, c.Y, c.Width, c.Height, c.Radius = rect.X, rect.Y, rect.Width, rect.Height, rect.Radius
	return nil
}

// DollyPadding supports uniform number, [v, h], [t, r, b, l], or {top, right, bottom, left}.
type DollyPadding struct {
	Top, Right, Bottom, Left float64
}

func (p *DollyPadding) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '[' {
		var arr []float64
		if err := json.Unmarshal(data, &arr); err != nil {
			return err
		}
		switch len(arr) {
		case 1:
			p.Top, p.Right, p.Bottom, p.Left = arr[0], arr[0], arr[0], arr[0]
		case 2:
			p.Top, p.Right, p.Bottom, p.Left = arr[0], arr[1], arr[0], arr[1]
		case 4:
			p.Top, p.Right, p.Bottom, p.Left = arr[0], arr[1], arr[2], arr[3]
		}
		return nil
	}
	if trimmed[0] == '{' {
		var sides struct {
			Top    float64 `json:"top"`
			Right  float64 `json:"right"`
			Bottom float64 `json:"bottom"`
			Left   float64 `json:"left"`
		}
		if err := json.Unmarshal(data, &sides); err != nil {
			return err
		}
		p.Top, p.Right, p.Bottom, p.Left = sides.Top, sides.Right, sides.Bottom, sides.Left
		return nil
	}
	var u float64
	if err := json.Unmarshal(data, &u); err != nil {
		return err
	}
	p.Top, p.Right, p.Bottom, p.Left = u, u, u, u
	return nil
}

// Point2D parses either [x, y] or {x, y}.
type Point2D struct {
	X, Y float64
}

func (p *Point2D) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '[' {
		var arr [2]float64
		if err := json.Unmarshal(data, &arr); err != nil {
			return err
		}
		p.X, p.Y = arr[0], arr[1]
		return nil
	}
	var obj struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	p.X, p.Y = obj.X, obj.Y
	return nil
}

// Flex layout enums.
type FlexDirection string

const (
	FlexRow    FlexDirection = "row"
	FlexColumn FlexDirection = "column"
)

type FlexAlign string

const (
	AlignStart   FlexAlign = "start"
	AlignCenter  FlexAlign = "center"
	AlignEnd     FlexAlign = "end"
	AlignStretch FlexAlign = "stretch"
)

type FlexJustify string

const (
	JustifyStart        FlexJustify = "start"
	JustifyCenter       FlexJustify = "center"
	JustifyEnd          FlexJustify = "end"
	JustifySpaceBetween FlexJustify = "spaceBetween"
	JustifySpaceAround  FlexJustify = "spaceAround"
)

// DollyNode is a tagged union node supporting all 10 Dolly 2D node kinds:
// node, layout, rect, circle, line, path, cubicBezier, txt, img, svg.
type DollyNode struct {
	Kind string `json:"kind"`

	// TransformCommon
	ID       string        `json:"id,omitempty"`
	X        *AnimNumber   `json:"x,omitempty"`
	Y        *AnimNumber   `json:"y,omitempty"`
	Scale    *AnimNumber   `json:"scale,omitempty"`
	ScaleX   *AnimNumber   `json:"scaleX,omitempty"`
	ScaleY   *AnimNumber   `json:"scaleY,omitempty"`
	Rotation *AnimNumber   `json:"rotation,omitempty"`
	Opacity  *AnimNumber   `json:"opacity,omitempty"`
	Clip     *DollyClip    `json:"clip,omitempty"`
	Mask     string        `json:"mask,omitempty"`
	Shadows  []DollyShadow `json:"shadows,omitempty"`

	// Shared size/layout/paint/stroke fields
	Width       *float64      `json:"width,omitempty"`
	Height      *float64      `json:"height,omitempty"`
	Direction   FlexDirection `json:"direction,omitempty"`
	Gap         *float64      `json:"gap,omitempty"`
	Padding     *DollyPadding `json:"padding,omitempty"`
	Align       string        `json:"align,omitempty"`
	Justify     FlexJustify   `json:"justify,omitempty"`
	Children    []DollyNode   `json:"children,omitempty"`
	Radius      *AnimNumber   `json:"radius,omitempty"`
	RX          *AnimNumber   `json:"rx,omitempty"`
	R           *AnimNumber   `json:"r,omitempty"`
	Fill        *DollyPaint   `json:"fill,omitempty"`
	Stroke      *DollyPaint   `json:"stroke,omitempty"`
	StrokeWidth *AnimNumber   `json:"strokeWidth,omitempty"`
	Start       *AnimNumber   `json:"start,omitempty"`
	End         *AnimNumber   `json:"end,omitempty"`
	LineDash    []float64     `json:"lineDash,omitempty"`
	Label       string        `json:"label,omitempty"`
	CX          *AnimNumber   `json:"cx,omitempty"`
	CY          *AnimNumber   `json:"cy,omitempty"`
	X1          *AnimNumber   `json:"x1,omitempty"`
	Y1          *AnimNumber   `json:"y1,omitempty"`
	X2          *AnimNumber   `json:"x2,omitempty"`
	Y2          *AnimNumber   `json:"y2,omitempty"`
	D           string        `json:"d,omitempty"`
	P0          *Point2D      `json:"p0,omitempty"`
	P1          *Point2D      `json:"p1,omitempty"`
	P2          *Point2D      `json:"p2,omitempty"`
	P3          *Point2D      `json:"p3,omitempty"`
	Text        string        `json:"text,omitempty"`
	FontSize    *AnimNumber   `json:"fontSize,omitempty"`
	FontWeight  string        `json:"fontWeight,omitempty"`
	Src         string        `json:"src,omitempty"`
	Markup      string        `json:"markup,omitempty"`
	SVG         string        `json:"svg,omitempty"`
	Fit         string        `json:"fit,omitempty"`
}

// DollyCamera controls the 2D scene camera viewport transform (pan, zoom, rotation).
type DollyCamera struct {
	X        *AnimNumber `json:"x,omitempty"`
	Y        *AnimNumber `json:"y,omitempty"`
	Zoom     *AnimNumber `json:"zoom,omitempty"`
	Rotation *AnimNumber `json:"rotation,omitempty"`
}

// DollyAudioCue places an audio asset or synthesized cue on the timeline for video export mixdown.
type DollyAudioCue struct {
	ID       string  `json:"id,omitempty"`
	Src      string  `json:"src,omitempty"`      // path to WAV/audio file or "synth:<uiSound>"
	Start    float64 `json:"start,omitempty"`    // seconds
	Duration float64 `json:"duration,omitempty"` // optional max duration in seconds
	Gain     float64 `json:"gain,omitempty"`     // linear gain (0 defaults to 1.0)
	Muted    bool    `json:"muted,omitempty"`
}

// DollyPostFX configures optional post-processing passes applied during RenderRGBA.
type DollyPostFX struct {
	BloomIntensity float64 `json:"bloomIntensity,omitempty"`
	BloomThreshold float64 `json:"bloomThreshold,omitempty"`
	BloomRadius    int     `json:"bloomRadius,omitempty"`
	FilmGrain      float64 `json:"filmGrain,omitempty"`
	Vignette       float64 `json:"vignette,omitempty"`
}

// DollySceneSpec is the root JSON specification of a Dolly 2D motion scene.
type DollySceneSpec struct {
	Version    *uint32         `json:"version,omitempty"`
	Width      *float64        `json:"width,omitempty"`
	Height     *float64        `json:"height,omitempty"`
	FPS        *float64        `json:"fps,omitempty"`
	Duration   *float64        `json:"duration,omitempty"`
	Background string          `json:"background,omitempty"`
	Camera     *DollyCamera    `json:"camera,omitempty"`
	PostFX     *DollyPostFX    `json:"postFx,omitempty"`
	Audio      []DollyAudioCue `json:"audio,omitempty"`
	Gradients  []DollyGradient `json:"gradients,omitempty"`
	Masks      []DollyMask     `json:"masks,omitempty"`
	Tracks     []DollyTrack    `json:"tracks,omitempty"`
	Root       DollyNode       `json:"root"`
}

// Diff computes structural patches between s and next for incremental re-rendering.
func (s *DollySceneSpec) Diff(next *DollySceneSpec) []Patch {
	return DiffDocuments(s, next)
}

// DetectUnsupported3DOrMetal detects forbidden 3D or Metal-only constructs in raw scene source.
func DetectUnsupported3DOrMetal(source string) (string, bool) {
	substrings := []string{
		"node3d", "camera3d", "dolly3d", "dolly-3d", "dolly-raster",
		"metalshader", "metal_shader", "postprocess", "post_process",
		"videotoolbox", "video_toolbox", ".metal",
	}
	lower := strings.ToLower(source)
	for _, pat := range substrings {
		if strings.Contains(lower, pat) {
			return pat, true
		}
	}
	for _, word := range []string{"mesh", "metal", "3d"} {
		if containsASCIIWord(lower, word) {
			return word, true
		}
	}
	return "", false
}

func containsASCIIWord(haystack, word string) bool {
	if len(word) == 0 || len(haystack) < len(word) {
		return false
	}
	start := 0
	for {
		idx := strings.Index(haystack[start:], word)
		if idx < 0 {
			return false
		}
		abs := start + idx
		prevOK := abs == 0 || !isWordByte(haystack[abs-1])
		prevNotHex := !(word == "3d" && abs > 0 && haystack[abs-1] == '#')
		end := abs + len(word)
		nextOK := end == len(haystack) || !isWordByte(haystack[end])
		if prevOK && prevNotHex && nextOK {
			return true
		}
		start = abs + 1
	}
}

func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// ValidateSource checks whether source is a valid JSON DollySceneSpec or JS 2D script.
func ValidateSource(source string) (*DollySceneSpec, bool, error) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return nil, false, &DollyError{Kind: "empty", Message: "empty dolly source"}
	}
	if tok, bad := DetectUnsupported3DOrMetal(trimmed); bad {
		return nil, false, &DollyError{Kind: "unsupported", Message: fmt.Sprintf("unsupported 3D/Metal token %q", tok)}
	}
	if strings.HasPrefix(trimmed, "{") {
		var spec DollySceneSpec
		if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
			return nil, false, &DollyError{Kind: "json", Message: "invalid dolly JSON spec", Cause: err}
		}
		return &spec, false, nil
	}
	return nil, true, nil
}
