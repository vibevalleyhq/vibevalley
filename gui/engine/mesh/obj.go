package mesh

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// DefaultOBJPalette maps common Low-Poly material names to Jiangnan palette colors.
var DefaultOBJPalette = map[string]math3d.ColorRGB{
	"default":    math3d.HexRGB(0xD8D2C5),
	"stone":      math3d.HexRGB(0xB8B5AC),
	"wall":       math3d.HexRGB(0xF2EFE6),
	"roof":       math3d.HexRGB(0x454B57),
	"wood":       math3d.HexRGB(0x8C5E3C),
	"soil":       math3d.HexRGB(0x70533C),
	"soil_dry":   math3d.HexRGB(0xB9995A),
	"grass":      math3d.HexRGB(0x7DA36B),
	"leaf":       math3d.HexRGB(0x5F9657),
	"gold":       math3d.HexRGB(0xE8B949),
	"water":      math3d.HexRGB(0x5CA4B0),
	"rack":       math3d.HexRGB(0x363D4A),
	"led_cyan":   math3d.HexRGB(0x58D6E8),
	"led_green":  math3d.HexRGB(0x63D67B),
	"led_amber":  math3d.HexRGB(0xF5B94C),
	"led_red":    math3d.HexRGB(0xE05A4F),
}

// ParseOBJ parses a Wavefront .obj stream into a flat-shaded Low-Poly Mesh.
// Supports `v x y z`, `usemtl name`, and `f` faces with 3, 4, or N vertices
// (convex N-gons with N > 4 are fan-triangulated; quads are kept planar).
// If palette is nil, DefaultOBJPalette is used.
func ParseOBJ(name string, r io.Reader, palette map[string]math3d.ColorRGB) (*Mesh, error) {
	if palette == nil {
		palette = DefaultOBJPalette
	}
	m := New(name)
	var verts []math3d.Vec3
	curColor := palette["default"]
	if curColor == (math3d.ColorRGB{}) {
		curColor = math3d.HexRGB(0xD8D2C5)
	}
	curEmissive := float32(0.0)

	scanner := bufio.NewScanner(r)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "v":
			if len(fields) < 4 {
				return nil, fmt.Errorf("obj %s:%d: vertex requires 3 coords", name, lineNo)
			}
			x, err1 := strconv.ParseFloat(fields[1], 32)
			y, err2 := strconv.ParseFloat(fields[2], 32)
			z, err3 := strconv.ParseFloat(fields[3], 32)
			if err1 != nil || err2 != nil || err3 != nil {
				return nil, fmt.Errorf("obj %s:%d: invalid vertex float", name, lineNo)
			}
			verts = append(verts, math3d.V3(float32(x), float32(y), float32(z)))

		case "usemtl":
			if len(fields) >= 2 {
				mat := strings.ToLower(fields[1])
				if c, ok := palette[mat]; ok {
					curColor = c
				}
				if strings.HasPrefix(mat, "led_") || strings.Contains(mat, "glow") {
					curEmissive = 0.85
				} else {
					curEmissive = 0.0
				}
			}

		case "f":
			if len(fields) < 4 {
				continue
			}
			idx := make([]int, 0, len(fields)-1)
			for _, tok := range fields[1:] {
				vStr, _, _ := strings.Cut(tok, "/")
				raw, err := strconv.Atoi(vStr)
				if err != nil {
					return nil, fmt.Errorf("obj %s:%d: invalid face index %q", name, lineNo, tok)
				}
				var vi int
				if raw > 0 {
					vi = raw - 1
				} else {
					vi = len(verts) + raw
				}
				if vi < 0 || vi >= len(verts) {
					return nil, fmt.Errorf("obj %s:%d: vertex index %d out of range [0,%d)", name, lineNo, vi, len(verts))
				}
				idx = append(idx, vi)
			}
			switch len(idx) {
			case 3:
				m.AddTriEx(verts[idx[0]], verts[idx[1]], verts[idx[2]], curColor, 1.0, curEmissive, false)
			case 4:
				m.AddQuadEx(verts[idx[0]], verts[idx[1]], verts[idx[2]], verts[idx[3]], curColor, 1.0, curEmissive, false)
			default:
				// Fan triangulate N-gons.
				for i := 1; i+1 < len(idx); i++ {
					m.AddTriEx(verts[idx[0]], verts[idx[i]], verts[idx[i+1]], curColor, 1.0, curEmissive, false)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("obj %s: scan error: %w", name, err)
	}
	return m, nil
}

// LoadOBJFile loads a Wavefront .obj file from disk into a Mesh.
func LoadOBJFile(path string, palette map[string]math3d.ColorRGB) (*Mesh, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return ParseOBJ(path, f, palette)
}
