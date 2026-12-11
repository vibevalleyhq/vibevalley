package motion

import (
	"sync"

	"github.com/MoeForge/moejs"
)

var (
	dollyModMu    sync.Mutex
	dollyModCache = make(map[string]*moejs.Module)
)

func canonicalBuiltinSpec(spec string) string {
	switch spec {
	case "vv:motion", "@vv/motion", "@dolly/core":
		return "vv:motion"
	case "vv:motion/2d", "@vv/motion/2d", "@dolly/graphics/2d":
		return "vv:motion/2d"
	case "vv:motion/draw", "@dolly/graphics/draw":
		return "vv:motion/draw"
	case "vv:motion/film", "@dolly/graphics/film":
		return "vv:motion/film"
	case "vv:motion/hand", "@dolly/graphics/hand":
		return "vv:motion/hand"
	case "vv:motion/explainer", "@dolly/graphics/explainer":
		return "vv:motion/explainer"
	case "vv:motion/3d", "@dolly/graphics/3d":
		return "vv:motion/3d"
	case "vv:motion/gpu", "@dolly/graphics/gpu":
		return "vv:motion/gpu"
	case "vv:motion/audio", "@dolly/audio":
		return "vv:motion/audio"
	default:
		return ""
	}
}

// resolveDollyBuiltinModule compiles (once per process) and returns any built-in
// vv:motion/* (and temporary @dolly/* alias) virtual ES module.
func resolveDollyBuiltinModule(spec string) (*moejs.Module, error) {
	canon := canonicalBuiltinSpec(spec)
	if canon == "" {
		return nil, nil
	}
	src, ok := dollyBuiltinSource(canon)
	if !ok {
		return nil, nil
	}
	dollyModMu.Lock()
	defer dollyModMu.Unlock()
	if m, cached := dollyModCache[canon]; cached {
		return m, nil
	}
	m, err := moejs.CompileTS(canon, src)
	if err != nil {
		return nil, err
	}
	dollyModCache[canon] = m
	return m, nil
}

func dollyBuiltinSource(canon string) (string, bool) {
	switch canon {
	case "vv:motion":
		return "export { __jsx, __Fragment, defineProject, scene, Row, Col, Rect, Txt, Code, Path } from \"vv:motion/_jsx\";\n" + dollyCoreModuleTS, true
	case "vv:motion/2d":
		return dolly2DModuleTS, true
	case "vv:motion/draw":
		return dollyDrawModuleTS + "\n" + dollyDrawFXTS, true
	case "vv:motion/film":
		return dollyFilmModuleTS, true
	case "vv:motion/hand":
		return dollyHandModuleTS, true
	case "vv:motion/explainer":
		return dollyExplainerModuleTS, true
	case "vv:motion/3d":
		return dolly3DModuleTS, true
	case "vv:motion/gpu":
		return dollyGPUModuleTS, true
	case "vv:motion/audio":
		return dollyAudioModuleTS, true
	default:
		return "", false
	}
}
