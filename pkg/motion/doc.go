// Package motion implements VibeValley's pure-Go (CGO_ENABLED=0) direct
// TypeScript/TSX motion-graphics runtime built on github.com/MoeForge/moejs,
// github.com/egoist/mygo/ui, github.com/egoist/mygo/plugins/render, and pkg/shiki.
//
// Projects are plain directories containing project.tsx (or project.ts),
// optional scenes/*.tsx modules, and static assets (fonts, images, SVGs, audio).
// No external bundler (esbuild/Node) and no pre-baked .film stream files are needed:
//   - TSX files are transpiled in-memory with 1:1 line-number preservation.
//   - Multi-file ESM graphs compile via moejs.CompileTS + moejs.Link in milliseconds.
//   - Scenes build strong-typed node trees and declarative Timeline tracks evaluated
//     in O(1) at any timestamp t for instant scrubbing and 4K Retina live preview.
//   - ExportVideo encodes 1080p/4K MP4/MOV directly via hardware VideoToolbox.
package motion
