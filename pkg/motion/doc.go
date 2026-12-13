// Package motion implements VibeValley's pure-Go (CGO_ENABLED=0) direct
// TypeScript/TSX motion-graphics runtime built on github.com/MoeForge/moejs,
// github.com/egoist/mygo/ui, github.com/egoist/mygo/ui/shader,
// github.com/egoist/mygo/plugins/render, pkg/shiki, pkg/audio, and the
// isolated Metal PBR 3D renderer in pkg/motion/world3d.
//
// The public TypeScript API follows a "1 Core + 1 Kit" architecture embedded
// via //go:embed sdk/*.ts:
//   - "vv:motion": minimal composable core (defineMotion, scene, val,
//     CueTimeline with tl.sfx procedural audio cues, at/springAt, ease,
//     <Box>/<Text>/<Vector>/<Media>/<Audio>/<Canvas>/<Shader>/<World3D>,
//     kerning-preserving layoutTextRuns, Shiki tokenizeCode, live GPU Kage
//     fx/glass/sheen/mask/blend/2.5D perspective modifiers, and escape hatches).
//   - "vv:motion/kit": 100% pure-TSX userland batteries (story/Subtitles,
//     CodeMorph/CodeView/WindowFrame, SplitText, CursorRig, StageCamera/Camera2D,
//     MorphSurface, Ruby, RoughBox/WriteOn, NumberTicker/LineChart/BarGroup/Callout)
//     built strictly on top of "vv:motion" with zero private host hooks.
//
// Rendering & Export Architecture:
//   - 100% GPU compositor: blur, bloom, frosted glass, paper/grain/vignette/sheen,
//     alpha/luma masks, W3C blend modes, and 2.5D ray-plane perspective tilt run
//     live on Metal/GPU Kage shaders across both 60fps Studio playback and export.
//   - Lookahead frame prefetch overlaps moejs evaluation with GPU painting in Studio,
//     while ExportVideo parallelizes frame evaluation across multiple moejs worker VMs
//     and muxes 48 kHz procedural SFX + soundtrack audio via hardware VideoToolbox.
package motion
