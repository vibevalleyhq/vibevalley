package dolly

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/js"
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
		const ease = (name, u) => dolly.ease(String(name), Number(u));
		const spring = (cfg, at) => dolly.__spring(JSON.stringify(cfg || {}), at === undefined ? t : Number(at));
		const keyframes = (list, at) => dolly.__keyframes(JSON.stringify(list || []), at === undefined ? t : Number(at));
		const mk = (kind) => (props) => Object.assign({ kind }, props || {});
		const __dsl = {
			Node: mk("node"),
			Layout: mk("layout"),
			Rect: mk("rect"),
			Circle: mk("circle"),
			Line: mk("line"),
			Path: mk("path"),
			CubicBezier: mk("cubicBezier"),
			Txt: mk("txt"),
			Img: mk("img"),
			Svg: mk("svg"),
			useTime,
			spring,
			keyframes,
			ease,
		};
		let __dslResult = undefined;
		const __registerScene = (fn) => {
			if (typeof fn === "function") {
				__dslResult = fn(__dsl);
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
