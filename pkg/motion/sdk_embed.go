package motion

import (
	_ "embed"
	"os"
	"path/filepath"
	"sync"

	"github.com/MoeForge/moejs"
)

//go:embed sdk/jsx_runtime.ts
var sdkJSXRuntimeTS string

//go:embed sdk/scene2d_core.ts
var sdkScene2DCoreTS string

//go:embed sdk/scene2d_nodes.ts
var sdkScene2DNodesTS string

//go:embed sdk/scene2d_layout.ts
var sdkScene2DLayoutTS string

//go:embed sdk/painter2d.ts
var sdkPainter2DTS string

//go:embed sdk/world3d.ts
var sdkWorld3DTS string

//go:embed sdk/gpu.ts
var sdkGPUTS string

//go:embed sdk/core.ts
var sdkCoreTS string

//go:embed sdk/kit.ts
var sdkKitTS string

//go:embed sdk/kit_composer.ts
var sdkKitComposerTS string

//go:embed sdk/kit_ruby.ts
var sdkKitRubyTS string

func sdkKitSource() string {
	return sdkKitTS + "\n" + sdkKitComposerTS + "\n" + sdkKitRubyTS
}

var (
	sdkModMu    sync.Mutex
	sdkModCache = make(map[string]*moejs.Module)
)

func compileCachedSDKModule(name, src string) (*moejs.Module, error) {
	sdkModMu.Lock()
	defer sdkModMu.Unlock()
	if m, ok := sdkModCache[name]; ok {
		return m, nil
	}
	m, err := moejs.CompileTS(name, src)
	if err != nil {
		return nil, err
	}
	sdkModCache[name] = m
	return m, nil
}

// resolveBuiltinModule compiles (once per process) and returns the built-in
// "vv:motion" and "vv:motion/kit" virtual ES modules. Internal "vv:motion/_*"
// modules are only accessible to built-in SDK modules, never to user scripts.
func resolveBuiltinModule(spec string, internalAllowed bool) (*moejs.Module, error) {
	switch spec {
	case "vv:motion":
		return compileCachedSDKModule("vv:motion", sdkCoreTS)
	case "vv:motion/kit":
		return compileCachedSDKModule("vv:motion/kit", sdkKitSource())
	}
	if !internalAllowed {
		return nil, nil
	}
	switch spec {
	case "vv:motion/_jsx":
		return compileCachedSDKModule("vv:motion/_jsx", sdkJSXRuntimeTS)
	case "vv:motion/_scene2d":
		return compileCachedSDKModule("vv:motion/_scene2d", sdkScene2DCoreTS+"\n"+sdkScene2DNodesTS+"\n"+sdkScene2DLayoutTS)
	case "vv:motion/_painter2d":
		return compileCachedSDKModule("vv:motion/_painter2d", sdkPainter2DTS)
	case "vv:motion/_world3d":
		return compileCachedSDKModule("vv:motion/_world3d", sdkWorld3DTS)
	case "vv:motion/_gpu":
		return compileCachedSDKModule("vv:motion/_gpu", sdkGPUTS)
	default:
		return nil, nil
	}
}

const envDTSContent = `declare module "vv:motion" {
  export function defineMotion(cfg: any): any;
  export function scene(id: string, optsOrFn: any, fn?: any): any;
  export function val<T>(initial: T): { (): T; set(v: T): void; map<U>(fn: (v: T) => U): () => U };
  export function ref<T = any>(): { (v?: T): T; current: T | null };
  export function refs<T = any>(): T[] & { (v?: T): T[] };
  export function at(start: number, end: number, easeFn?: any): number;
  export function springAt(start: number, opts?: { mass?: number; stiffness?: number; damping?: number }): number;
  export const ease: Record<string, (t: number) => number> & { cubicBezier(x1: number, y1: number, x2: number, y2: number): (t: number) => number };
  export const fx: {
    paper(preset?: any): any;
    grain(amount?: number): any;
    blur(radius: number): any;
    shadow(opts: { blur?: number; color?: string; offset?: [number, number] }): any;
    bloom(strength: number, threshold?: number, radius?: number): any;
    vignette(amount?: number): any;
    glass(opts?: { blur?: number; tint?: string; sheen?: number }): any;
    sheen(amount?: number, angle?: number): any;
    shader(msl: string, uniforms?: Record<string, any>): any;
  };
  export const grad: {
    linear(angleDeg: number, stops: [number, string][]): any;
    radial(stops: [number, string][], cx?: number, cy?: number, r?: number): any;
  };
  export const geo: Record<string, (...args: any[]) => any>;
  export const mat: Record<string, (...args: any[]) => any>;
  export const gpu: Record<string, (...args: any[]) => any>;
  export function createLayer(w: number, h: number, fn: (p: any) => void): any;
  export function Box(props?: any, ...children: any[]): any;
  export function Text(props?: any, ...children: any[]): any;
  export function Vector(props?: any, ...children: any[]): any;
  export function Media(props?: any, ...children: any[]): any;
  export function Audio(props?: any): any;
  export function Canvas(props?: any): any;
  export function Shader(props?: any): any;
  export function World3D(props?: any, ...children: any[]): any;
  export function Group3D(props?: any, ...children: any[]): any;
  export function Mesh3D(props?: any): any;
  export function Light3D(props?: any): any;
  export function Sky3D(props?: any): any;
  export function Dust3D(props?: any): any;
  export function svgPath(d: string): any;
  export function createDiscBatch(capacity?: number): any;
  export function createLineBatch(capacity?: number): any;
  export function readJSON<T = any>(relPath: string): T | null;
  export function useTime(): number;
  export function useStage(): { width: number; height: number; fps: number };
  export function measureText(str: string, font?: any): { width: number; height: number };
  export function layoutTextRuns(str: string, opts?: any): { width: number; height: number; lineCount: number; runs: any[] };
  export function tokenizeCode(code: string, lang?: string, theme?: string): any[];
  export function __jsx(tag: any, props: any, ...children: any[]): any;
  export const __Fragment: unique symbol;
}

declare module "vv:motion/kit" {
  type RubyValue = number | (() => number);
  export interface RubyProps {
    size?: number;
    sides?: number;
    color?: string | (() => string);
    speed?: number;
    angle?: RubyValue;
    tilt?: RubyValue;
    rotate?: RubyValue;
    x?: RubyValue;
    y?: RubyValue;
    scale?: RubyValue;
    opacity?: RubyValue;
  }
  export function Ruby(props?: RubyProps): any;
  export function story(cfg: any): any;
  export function Subtitles(props: any): any;
  export function CodeView(props: any): any;
  export function WindowFrame(props: any, ...children: any[]): any;
  export function Camera2D(props: any, ...children: any[]): any;
  export const sketch: { wobblePath(pts: [number, number][], opts?: any): string; hatchRect(w: number, h: number, opts?: any): string };
  export function RoughBox(props: any, ...children: any[]): any;
  export function WriteOn(props: any): any;
  export function NumberTicker(props: any): any;
  export function LineChart(props: any): any;
  export function BarGroup(props: any): any;
  export function Callout(props: any): any;
  export function SplitText(props: any): any;
  export function CodeMorph(props: any): any;
  export function CursorRig(props: any): any;
  export function StageCamera(props: any, ...children: any[]): any;
  export function MorphSurface(props: any): any;
}
`

// WriteEnvDTS writes env.d.ts and tsconfig.json into dir for IDE / AI Agent TSX autocomplete.
func writeEnvDTS(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "env.d.ts"), []byte(envDTSContent), 0o644); err != nil {
		return err
	}
	const tsconfig = "{\n  \"compilerOptions\": {\n    \"target\": \"ES2022\",\n    \"module\": \"ESNext\",\n    \"jsx\": \"preserve\",\n    \"strict\": true,\n    \"noEmit\": true\n  },\n  \"include\": [\"**/*.ts\", \"**/*.tsx\", \"env.d.ts\"]\n}\n"
	return os.WriteFile(filepath.Join(dir, "tsconfig.json"), []byte(tsconfig), 0o644)
}
