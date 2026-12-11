// Package motion implements VibeValley's pure-Go (CGO_ENABLED=0) direct
// TypeScript/TSX motion-graphics runtime built on github.com/MoeForge/moejs,
// github.com/egoist/mygo/ui, github.com/egoist/mygo/plugins/render, pkg/shiki,
// and the isolated Metal PBR 3D renderer in pkg/motion/world3d.
//
// The public TypeScript API follows a "1 Core + 1 Kit" architecture embedded
// via //go:embed sdk/*.ts:
//   - "vv:motion": minimal composable core (~18 primitives: defineMotion, scene,
//     val, CueTimeline, at/springAt, ease, <Box>/<Text>/<Vector>/<Media>/<Audio>/
//     <Canvas>/<Shader>/<World3D>, composable fx/mask/blend modifiers, and escape hatches).
//   - "vv:motion/kit": 100% pure-TSX userland batteries (story/Subtitles, CodeView/
//     WindowFrame, Camera2D, RoughBox/WriteOn, NumberTicker/LineChart/BarGroup/Callout)
//     built strictly on top of "vv:motion" with zero private host hooks.
//
// Projects are plain directories containing project.tsx (or project.ts),
// optional scenes/*.tsx modules, and static assets (fonts, images, SVGs, audio).
// No external bundler (esbuild/Node) and no pre-baked .film stream files are needed:
//   - TSX files are transpiled in-memory with 1:1 line-number preservation.
//   - Multi-file ESM graphs compile via moejs.CompileTS + moejs.Link in milliseconds.
//   - Scenes evaluate deterministically at any timestamp t for instant 4K Retina preview.
//   - ExportVideo encodes 1080p/4K MP4/MOV directly via hardware VideoToolbox.
package motion
