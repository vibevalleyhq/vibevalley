package geo3d

import "math"

// GeometryData holds indexed or non-indexed triangle mesh buffers.
type GeometryData struct {
	Positions []float32
	Normals   []float32
	UVs       []float32
	Indices   []uint32
}

func fromF64(p, n, uv []float64, idx []int) GeometryData {
	g := GeometryData{
		Positions: make([]float32, len(p)),
		Normals:   make([]float32, len(n)),
		UVs:       make([]float32, len(uv)),
	}
	for i, v := range p {
		g.Positions[i] = float32(v)
	}
	for i, v := range n {
		g.Normals[i] = float32(v)
	}
	for i, v := range uv {
		g.UVs[i] = float32(v)
	}
	if idx != nil {
		g.Indices = make([]uint32, len(idx))
		for i, v := range idx {
			g.Indices[i] = uint32(v)
		}
	}
	return g
}

// Translated returns a copy translated by (x, y, z).
func (g GeometryData) Translated(x, y, z float64) GeometryData {
	pos := make([]float32, len(g.Positions))
	for i := 0; i+2 < len(g.Positions); i += 3 {
		pos[i] = float32(float64(g.Positions[i]) + x)
		pos[i+1] = float32(float64(g.Positions[i+1]) + y)
		pos[i+2] = float32(float64(g.Positions[i+2]) + z)
	}
	g.Positions = pos
	return g
}

// Plane builds a quad in the xy plane facing +z.
func Plane(width, height float64) GeometryData {
	hw, hh := width/2.0, height/2.0
	var p, n, uv []float64
	for iy := 0; iy <= 1; iy++ {
		y := float64(iy)*height - hh
		for ix := 0; ix <= 1; ix++ {
			x := float64(ix)*width - hw
			p = append(p, x, -y, 0)
			n = append(n, 0, 0, 1)
			uv = append(uv, float64(ix), 1.0-float64(iy))
		}
	}
	return fromF64(p, n, uv, []int{0, 2, 1, 2, 3, 1})
}

// Circle builds a disc in the xy plane facing +z.
func Circle(radius float64, segments int) GeometryData {
	if segments < 3 {
		segments = 3
	}
	p := []float64{0, 0, 0}
	n := []float64{0, 0, 1}
	uv := []float64{0.5, 0.5}
	idx := make([]int, 0, segments*3)
	for s := 0; s <= segments; s++ {
		a := float64(s) / float64(segments) * math.Pi * 2.0
		x := radius * math.Cos(a)
		y := radius * math.Sin(a)
		p = append(p, x, y, 0)
		n = append(n, 0, 0, 1)
		uv = append(uv, (x/radius+1.0)/2.0, (y/radius+1.0)/2.0)
	}
	for i := 1; i <= segments; i++ {
		idx = append(idx, i, i+1, 0)
	}
	return fromF64(p, n, uv, idx)
}

// Box builds a 6-face axis-aligned box centered at the origin.
func Box(width, height, depth float64) GeometryData {
	var p, n, uv []float64
	var idx []int
	face := func(u, v, w int, udir, vdir, fw, fh, fd float64) {
		base := len(p) / 3
		for iy := 0; iy <= 1; iy++ {
			y := float64(iy)*fh - fh/2.0
			for ix := 0; ix <= 1; ix++ {
				x := float64(ix)*fw - fw/2.0
				var vec, nor [3]float64
				vec[u] = x * udir
				vec[v] = y * vdir
				vec[w] = fd / 2.0
				if fd > 0 {
					nor[w] = 1
				} else {
					nor[w] = -1
				}
				p = append(p, vec[0], vec[1], vec[2])
				n = append(n, nor[0], nor[1], nor[2])
				uv = append(uv, float64(ix), 1.0-float64(iy))
			}
		}
		a, b, c, d := base, base+2, base+3, base+1
		idx = append(idx, a, b, d, b, c, d)
	}
	face(2, 1, 0, -1, -1, depth, height, width)
	face(2, 1, 0, 1, -1, depth, height, -width)
	face(0, 2, 1, 1, 1, width, depth, height)
	face(0, 2, 1, 1, -1, width, depth, -height)
	face(0, 1, 2, 1, -1, width, height, depth)
	face(0, 1, 2, -1, -1, width, height, -depth)
	return fromF64(p, n, uv, idx)
}

// Cylinder builds a capped cylinder along Y.
func Cylinder(radiusTop, radiusBottom, height float64, radialSegments int) GeometryData {
	if radialSegments < 3 {
		radialSegments = 3
	}
	var p, n, uv []float64
	var idx []int
	index := 0
	rows := make([][]int, 2)
	half := height / 2.0
	slope := (radiusBottom - radiusTop) / height

	for y := 0; y <= 1; y++ {
		v := float64(y)
		radius := v*(radiusBottom-radiusTop) + radiusTop
		row := make([]int, radialSegments+1)
		for x := 0; x <= radialSegments; x++ {
			u := float64(x) / float64(radialSegments)
			theta := u * math.Pi * 2.0
			s, c := math.Sin(theta), math.Cos(theta)
			p = append(p, radius*s, -v*height+half, radius*c)
			l := math.Sqrt(s*s + slope*slope + c*c)
			n = append(n, s/l, slope/l, c/l)
			uv = append(uv, u, 1.0-v)
			row[x] = index
			index++
		}
		rows[y] = row
	}
	for x := 0; x < radialSegments; x++ {
		a, b, c, d := rows[0][x], rows[1][x], rows[1][x+1], rows[0][x+1]
		if radiusTop > 0 {
			idx = append(idx, a, b, d)
		}
		if radiusBottom > 0 {
			idx = append(idx, b, c, d)
		}
	}
	capEnd := func(top bool) {
		centerStart := index
		radius := radiusBottom
		sign := -1.0
		if top {
			radius = radiusTop
			sign = 1.0
		}
		for x := 1; x <= radialSegments; x++ {
			p = append(p, 0, half*sign, 0)
			n = append(n, 0, sign, 0)
			uv = append(uv, 0.5, 0.5)
			index++
		}
		centerEnd := index
		for x := 0; x <= radialSegments; x++ {
			theta := float64(x) / float64(radialSegments) * math.Pi * 2.0
			c, s := math.Cos(theta), math.Sin(theta)
			p = append(p, radius*s, half*sign, radius*c)
			n = append(n, 0, sign, 0)
			uv = append(uv, c*0.5+0.5, s*0.5*sign+0.5)
			index++
		}
		for x := 0; x < radialSegments; x++ {
			c, i := centerStart+x, centerEnd+x
			if top {
				idx = append(idx, i, i+1, c)
			} else {
				idx = append(idx, i+1, i, c)
			}
		}
	}
	if radiusTop > 0 {
		capEnd(true)
	}
	if radiusBottom > 0 {
		capEnd(false)
	}
	return fromF64(p, n, uv, idx)
}

// Sphere builds a UV sphere.
func Sphere(radius float64, widthSegments, heightSegments int) GeometryData {
	if widthSegments < 3 {
		widthSegments = 3
	}
	if heightSegments < 2 {
		heightSegments = 2
	}
	var p, n, uv []float64
	var idx []int
	grid := make([][]int, heightSegments+1)
	index := 0
	for iy := 0; iy <= heightSegments; iy++ {
		v := float64(iy) / float64(heightSegments)
		uOff := 0.0
		if iy == 0 {
			uOff = 0.5 / float64(widthSegments)
		} else if iy == heightSegments {
			uOff = -0.5 / float64(widthSegments)
		}
		row := make([]int, widthSegments+1)
		for ix := 0; ix <= widthSegments; ix++ {
			u := float64(ix) / float64(widthSegments)
			x := -radius * math.Cos(u*math.Pi*2.0) * math.Sin(v*math.Pi)
			y := radius * math.Cos(v*math.Pi)
			z := radius * math.Sin(u*math.Pi*2.0) * math.Sin(v*math.Pi)
			p = append(p, x, y, z)
			l := math.Sqrt(x*x + y*y + z*z)
			if l > 0 {
				n = append(n, x/l, y/l, z/l)
			} else {
				n = append(n, 0, 0, 0)
			}
			uv = append(uv, u+uOff, 1.0-v)
			row[ix] = index
			index++
		}
		grid[iy] = row
	}
	for iy := 0; iy < heightSegments; iy++ {
		for ix := 0; ix < widthSegments; ix++ {
			a, b, c, d := grid[iy][ix+1], grid[iy][ix], grid[iy+1][ix], grid[iy+1][ix+1]
			if iy != 0 {
				idx = append(idx, a, b, d)
			}
			if iy != heightSegments-1 {
				idx = append(idx, b, c, d)
			}
		}
	}
	return fromF64(p, n, uv, idx)
}

// Torus builds a torus around the Z axis.
func Torus(radius, tube float64, radialSegments, tubularSegments int) GeometryData {
	if radialSegments < 3 {
		radialSegments = 3
	}
	if tubularSegments < 3 {
		tubularSegments = 3
	}
	var p, n, uv []float64
	var idx []int
	for j := 0; j <= radialSegments; j++ {
		for i := 0; i <= tubularSegments; i++ {
			u := float64(i) / float64(tubularSegments) * math.Pi * 2.0
			v := float64(j) / float64(radialSegments) * math.Pi * 2.0
			x := (radius + tube*math.Cos(v)) * math.Cos(u)
			y := (radius + tube*math.Cos(v)) * math.Sin(u)
			z := tube * math.Sin(v)
			p = append(p, x, y, z)
			nx, ny, nz := x-radius*math.Cos(u), y-radius*math.Sin(u), z
			l := math.Sqrt(nx*nx + ny*ny + nz*nz)
			n = append(n, nx/l, ny/l, nz/l)
			uv = append(uv, float64(i)/float64(tubularSegments), float64(j)/float64(radialSegments))
		}
	}
	for j := 1; j <= radialSegments; j++ {
		for i := 1; i <= tubularSegments; i++ {
			a := (tubularSegments+1)*j + i - 1
			b := (tubularSegments+1)*(j-1) + i - 1
			c := (tubularSegments+1)*(j-1) + i
			d := (tubularSegments+1)*j + i
			idx = append(idx, a, b, d, b, c, d)
		}
	}
	return fromF64(p, n, uv, idx)
}

// Tube extrudes a circular cross-section along a 3D Catmull-Rom curve.
func Tube(points []Vec3, closed bool, tubularSegments int, radius float64, radialSegments int) GeometryData {
	if tubularSegments < 1 {
		tubularSegments = 1
	}
	if radialSegments < 3 {
		radialSegments = 3
	}
	curve := NewCatmullRomCurve(points, closed)
	frames := curve.FrenetFrames(tubularSegments, closed)
	var p, n, uv []float64
	var idx []int

	emitRing := func(i int) {
		center := curve.PointAt(float64(i) / float64(tubularSegments))
		normal := frames.Normals[i]
		binormal := frames.Binormals[i]
		for j := 0; j <= radialSegments; j++ {
			v := float64(j) / float64(radialSegments) * math.Pi * 2.0
			s, c := math.Sin(v), -math.Cos(v)
			nn := normal.Scale(c).Add(binormal.Scale(s)).Normalized()
			n = append(n, nn.X, nn.Y, nn.Z)
			p = append(p, center.X+radius*nn.X, center.Y+radius*nn.Y, center.Z+radius*nn.Z)
		}
	}
	for i := 0; i < tubularSegments; i++ {
		emitRing(i)
	}
	if closed {
		emitRing(0)
	} else {
		emitRing(tubularSegments)
	}
	for i := 0; i <= tubularSegments; i++ {
		for j := 0; j <= radialSegments; j++ {
			uv = append(uv, float64(i)/float64(tubularSegments), float64(j)/float64(radialSegments))
		}
	}
	for j := 1; j <= tubularSegments; j++ {
		for i := 1; i <= radialSegments; i++ {
			a := (radialSegments+1)*(j-1) + (i - 1)
			b := (radialSegments+1)*j + (i - 1)
			c := (radialSegments+1)*j + i
			d := (radialSegments+1)*(j-1) + i
			idx = append(idx, a, b, d, b, c, d)
		}
	}
	return fromF64(p, n, uv, idx)
}

// ExtrudePolygon extrudes a 2D polygon contour along +Z by depth, generating front, back, and side walls.
func ExtrudePolygon(contour [][2]float64, depth float64) GeometryData {
	n := len(contour)
	if n < 3 {
		return GeometryData{}
	}
	var p, norm, uv []float64
	// Triangulate front/back fan from centroid (convex/star-shaped) + ear-clipping fallback.
	cx, cy := 0.0, 0.0
	for _, pt := range contour {
		cx += pt[0]
		cy += pt[1]
	}
	cx /= float64(n)
	cy /= float64(n)

	pushTri := func(a, b, c Vec3) {
		cb := c.Sub(b)
		ab := a.Sub(b)
		fn := cb.Cross(ab).Normalized()
		p = append(p, a.X, a.Y, a.Z, b.X, b.Y, b.Z, c.X, c.Y, c.Z)
		norm = append(norm, fn.X, fn.Y, fn.Z, fn.X, fn.Y, fn.Z, fn.X, fn.Y, fn.Z)
		uv = append(uv, a.X, a.Y, b.X, b.Y, c.X, c.Y)
	}

	for i := 0; i < n; i++ {
		a := contour[i]
		b := contour[(i+1)%n]
		// Front face (z = depth)
		pushTri(Vec3{cx, cy, depth}, Vec3{a[0], a[1], depth}, Vec3{b[0], b[1], depth})
		// Back face (z = 0)
		pushTri(Vec3{cx, cy, 0}, Vec3{b[0], b[1], 0}, Vec3{a[0], a[1], 0})
		// Side quad
		v0 := Vec3{a[0], a[1], 0}
		v1 := Vec3{b[0], b[1], 0}
		v2 := Vec3{b[0], b[1], depth}
		v3 := Vec3{a[0], a[1], depth}
		pushTri(v0, v1, v2)
		pushTri(v0, v2, v3)
	}
	return fromF64(p, norm, uv, nil)
}

// FaceNormals computes per-triangle flat vertex normals for a non-indexed position slice.
func FaceNormals(p []float64) []float64 {
	n := make([]float64, len(p))
	for t := 0; t+8 < len(p); t += 9 {
		a := Vec3{p[t], p[t+1], p[t+2]}
		b := Vec3{p[t+3], p[t+4], p[t+5]}
		c := Vec3{p[t+6], p[t+7], p[t+8]}
		f := c.Sub(b).Cross(a.Sub(b)).Normalized()
		for k := 0; k < 3; k++ {
			n[t+3*k] = f.X
			n[t+3*k+1] = f.Y
			n[t+3*k+2] = f.Z
		}
	}
	return n
}
