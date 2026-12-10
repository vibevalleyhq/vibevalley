package dolly

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/js"
)

// DollyRuntimeLimits configures resource quotas for sandboxed kit/js (goja) evaluation.
type DollyRuntimeLimits struct {
	MemoryLimitBytes int64
	MaxCallStackSize int
	Timeout          time.Duration
}

// DefaultRuntimeLimits returns safe default execution limits for Dolly scripts.
func DefaultRuntimeLimits() DollyRuntimeLimits {
	return DollyRuntimeLimits{
		MemoryLimitBytes: 16 * 1024 * 1024,
		MaxCallStackSize: 128,
		Timeout:          1500 * time.Millisecond,
	}
}

// DollyScriptEval holds the evaluated poster SVG, digest, and metadata at timeSecs.
type DollyScriptEval struct {
	Width        float64         `json:"width"`
	Height       float64         `json:"height"`
	DurationSecs float64         `json:"durationSecs"`
	TimeSecs     float64         `json:"timeSecs"`
	NodeCount    int             `json:"nodeCount"`
	SVG          string          `json:"svg"`
	SHA256       string          `json:"sha256"`
	Spec         *DollySceneSpec `json:"-"`
}

// DollySourceInspection summarizes any Dolly JSON spec or script source.
type DollySourceInspection struct {
	SourceKind   string  `json:"sourceKind"`
	Width        float64 `json:"width"`
	Height       float64 `json:"height"`
	DurationSecs float64 `json:"durationSecs"`
	NodeCount    int     `json:"nodeCount"`
	Has3D        bool    `json:"has3d"`
	PosterSHA256 string  `json:"posterSha256"`
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func countNodes(node *DollyNode) int {
	total := 1
	for i := range node.Children {
		total += countNodes(&node.Children[i])
	}
	return total
}

func evalSpec(spec *DollySceneSpec, tSecs float64, dark bool) (*DollyScriptEval, error) {
	svg, err := EvaluateFrame(spec, tSecs, dark)
	if err != nil {
		return nil, err
	}
	w := defaultWidth
	if spec.Width != nil {
		w = *spec.Width
	}
	h := defaultHeight
	if spec.Height != nil {
		h = *spec.Height
	}
	dur := 3.0
	if spec.Duration != nil {
		dur = *spec.Duration
	}
	return &DollyScriptEval{
		Width:        w,
		Height:       h,
		DurationSecs: dur,
		TimeSecs:     tSecs,
		NodeCount:    countNodes(&spec.Root),
		SVG:          svg,
		SHA256:       sha256Hex([]byte(svg)),
		Spec:         spec,
	}, nil
}

// NewClockForSpec creates a FrameClock configured for spec's duration and fps.
func NewClockForSpec(spec *DollySceneSpec, fps uint32) *FrameClock {
	if fps < 1 {
		if spec != nil && spec.FPS != nil && *spec.FPS >= 1 {
			fps = uint32(math.Round(*spec.FPS))
		} else {
			fps = 30
		}
	}
	dur := 3.0
	if spec != nil && spec.Duration != nil && *spec.Duration > 0 {
		dur = *spec.Duration
	}
	totalFrames := max(int64(1), int64(math.Round(dur*float64(fps))))
	return NewFrameClock(fps, totalFrames)
}

// EvaluateTrackAt evaluates a DollyTrack's Keyframes or Spring at tSecs.
func EvaluateTrackAt(track DollyTrack, tSecs float64) float64 {
	if track.Spring != nil {
		return EvalSpring(track.Spring, tSecs)
	}
	if len(track.Keyframes) > 0 {
		return EvalKeyframes(track.Keyframes, tSecs)
	}
	return 0
}

// EvaluateScript evaluates a Dolly JSON spec or JS scene script in an isolated kit/js (goja)
// sandbox with preemptive timeout and zero ambient IO.
func EvaluateScript(ctx context.Context, source string, tSecs float64, dark bool, limits DollyRuntimeLimits) (*DollyScriptEval, error) {
	spec, isScript, err := ValidateSource(source)
	if err != nil {
		return nil, err
	}
	if !isScript {
		return evalSpec(spec, tSecs, dark)
	}

	jsLim := js.DollyLimits()
	if limits.Timeout > 0 {
		jsLim.Timeout = limits.Timeout
	}
	if limits.MemoryLimitBytes > 0 {
		jsLim.MaxMemoryBytes = int(limits.MemoryLimitBytes)
	}
	if limits.MaxCallStackSize > 0 {
		jsLim.MaxCallStackSize = limits.MaxCallStackSize
	}

	sb, err := js.New(js.Options{Limits: jsLim})
	if err != nil {
		return nil, &DollyError{Kind: "runtime", Message: "failed to initialize goja sandbox", Cause: err}
	}

	err = sb.NewObject().
		SetFunc("ease", func(name string, x float64) float64 {
			return Ease(EasingByName(name), x)
		}).
		SetFunc("cubicBezier", func(x1, y1, x2, y2, u float64) float64 {
			return CubicBezier(x1, y1, x2, y2, u)
		}).
		SetFunc("__spring", func(cfgJSON string, at float64) float64 {
			var cfg SpringConfig
			if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
				return 0
			}
			return EvalSpring(&cfg, at)
		}).
		SetFunc("__keyframes", func(kfJSON string, at float64) float64 {
			var kfs []Keyframe
			if err := json.Unmarshal([]byte(kfJSON), &kfs); err != nil {
				return 0
			}
			return EvalKeyframes(kfs, at)
		}).
		SetFloat("time", tSecs).
		SetBool("dark", dark).
		BindGlobal("dolly")
	if err != nil {
		return nil, &DollyError{Kind: "runtime", Message: "failed to bind dolly host API", Cause: err}
	}
	if err := sb.SetGlobal("__t", tSecs); err != nil {
		return nil, &DollyError{Kind: "runtime", Message: "failed to bind __t", Cause: err}
	}

	trimmed := strings.TrimSpace(source)
	wrapped := fmt.Sprintf(`(function(t) {
		const useTime = () => t;
		const useFrame = (fps) => Math.floor(t * (Number(fps) > 0 ? Number(fps) : 30));
		const ease = Object.assign(
			function(name, u) { return dolly.ease(String(name), Number(u)); },
			{
				linear: (u) => dolly.ease("linear", Number(u)),
				inQuad: (u) => dolly.ease("inQuad", Number(u)),
				outQuad: (u) => dolly.ease("outQuad", Number(u)),
				inOutQuad: (u) => dolly.ease("inOutQuad", Number(u)),
				inCubic: (u) => dolly.ease("inCubic", Number(u)),
				outCubic: (u) => dolly.ease("outCubic", Number(u)),
				inOutCubic: (u) => dolly.ease("inOutCubic", Number(u)),
				inQuart: (u) => dolly.ease("inQuart", Number(u)),
				outQuart: (u) => dolly.ease("outQuart", Number(u)),
				inOutQuart: (u) => dolly.ease("inOutQuart", Number(u)),
				inQuint: (u) => dolly.ease("inQuint", Number(u)),
				outQuint: (u) => dolly.ease("outQuint", Number(u)),
				inOutQuint: (u) => dolly.ease("inOutQuint", Number(u)),
				inSine: (u) => dolly.ease("inSine", Number(u)),
				outSine: (u) => dolly.ease("outSine", Number(u)),
				inOutSine: (u) => dolly.ease("inOutSine", Number(u)),
				inExpo: (u) => dolly.ease("inExpo", Number(u)),
				outExpo: (u) => dolly.ease("outExpo", Number(u)),
				inOutExpo: (u) => dolly.ease("inOutExpo", Number(u)),
				inCirc: (u) => dolly.ease("inCirc", Number(u)),
				outCirc: (u) => dolly.ease("outCirc", Number(u)),
				inOutCirc: (u) => dolly.ease("inOutCirc", Number(u)),
				inBack: (u) => dolly.ease("inBack", Number(u)),
				outBack: (u) => dolly.ease("outBack", Number(u)),
				inOutBack: (u) => dolly.ease("inOutBack", Number(u)),
				inElastic: (u) => dolly.ease("inElastic", Number(u)),
				outElastic: (u) => dolly.ease("outElastic", Number(u)),
				inOutElastic: (u) => dolly.ease("inOutElastic", Number(u)),
				inBounce: (u) => dolly.ease("inBounce", Number(u)),
				outBounce: (u) => dolly.ease("outBounce", Number(u)),
				inOutBounce: (u) => dolly.ease("inOutBounce", Number(u)),
				smooth: (u) => dolly.ease("smooth", Number(u)),
				cubicBezier: (x1, y1, x2, y2, u) => dolly.cubicBezier(Number(x1), Number(y1), Number(x2), Number(y2), Number(u)),
			}
		);
		const spring = (cfg, at) => dolly.__spring(JSON.stringify(cfg || {}), at === undefined ? t : Number(at));
		const keyframes = (list, at) => dolly.__keyframes(JSON.stringify(list || []), at === undefined ? t : Number(at));
		const animate = (from, to, start, duration, easeName) => {
			const s = Number(start || 0);
			const d = Number(duration || 1);
			if (t <= s) return Number(from);
			if (d <= 0 || t >= s + d) return Number(to);
			const p = ease(easeName || "inOutCubic", (t - s) / d);
			return Number(from) + (Number(to) - Number(from)) * p;
		};
		const mk = (kind) => (props, ...kids) => {
			const node = Object.assign({ kind }, props || {});
			if (kids.length > 0) {
				node.children = (node.children || []).concat(kids.flat().filter(Boolean));
			}
			return node;
		};
		const rect = mk("rect");
		const text = (txtOrProps, props) => typeof txtOrProps === "string" ? Object.assign({ kind: "txt", text: txtOrProps }, props || {}) : mk("txt")(txtOrProps);
		const txt = text;
		const circle = mk("circle");
		const line = mk("line");
		const path = mk("path");
		const group = mk("group");
		const layout = mk("layout");
		const video = mk("video");
		const img = mk("img");
		const svg = mk("svg");
		const camera = (props) => Object.assign({ x: 0, y: 0, zoom: 1, rotation: 0 }, props || {});
		const audio = (props) => Object.assign({ start: 0, gain: 1 }, props || {});
		const __dsl = {
			Node: mk("node"),
			Group: group,
			Layout: layout,
			Rect: rect,
			Circle: circle,
			Line: line,
			Path: path,
			CubicBezier: mk("cubicBezier"),
			Txt: txt,
			Text: text,
			Img: img,
			Svg: svg,
			Video: video,
			Camera: camera,
			Audio: audio,
			rect,
			text,
			txt,
			circle,
			line,
			path,
			group,
			layout,
			video,
			img,
			svg,
			camera,
			audio,
			animate,
			useTime,
			useFrame,
			spring,
			keyframes,
			ease,
		};
		let __dslResult = undefined;
		const __registerScene = (fnOrSpec) => {
			if (typeof fnOrSpec === "function") {
				__dslResult = fnOrSpec(__dsl);
			} else if (fnOrSpec && typeof fnOrSpec === "object") {
				__dslResult = fnOrSpec;
			}
			return __dslResult;
		};
		return (function(scene) {
			const exports = {};
			const module = { exports };
			%s
			let out = __dslResult !== undefined ? __dslResult
				: (typeof scene === "function" && scene !== __registerScene) ? scene(t)
				: typeof render === "function" ? render(t)
				: typeof module.exports === "function" ? module.exports(t)
				: module.exports;
			if (out && typeof out === "object" && !out.root && typeof out.kind === "string") {
				out = { width: 640, height: 220, duration: 3.0, root: out };
			}
			return JSON.stringify(out);
		})(__registerScene);
	})(__t)`, trimmed)

	val, err := sb.Eval(ctx, "dolly_scene.js", wrapped)
	if err != nil {
		return nil, &DollyError{Kind: "script", Message: "dolly script execution failed", Cause: err}
	}
	specJSON := val.String()
	var parsed DollySceneSpec
	if err := json.Unmarshal([]byte(specJSON), &parsed); err != nil {
		return nil, &DollyError{Kind: "json", Message: "dolly script returned invalid spec JSON", Cause: err}
	}
	return evalSpec(&parsed, tSecs, dark)
}

// InspectSource inspects a Dolly JSON spec or JS script and returns its deterministic poster digest.
func InspectSource(ctx context.Context, source string, tSecs float64, dark bool) (*DollySourceInspection, error) {
	ev, err := EvaluateScript(ctx, source, tSecs, dark, DefaultRuntimeLimits())
	if err != nil {
		return nil, err
	}
	kind := "script"
	if strings.HasPrefix(strings.TrimSpace(source), "{") {
		kind = "json"
	}
	return &DollySourceInspection{
		SourceKind:   kind,
		Width:        ev.Width,
		Height:       ev.Height,
		DurationSecs: ev.DurationSecs,
		NodeCount:    ev.NodeCount,
		Has3D:        false,
		PosterSHA256: ev.SHA256,
	}, nil
}
