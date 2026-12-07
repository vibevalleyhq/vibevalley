// Package geo3d provides exact IEEE-754 3D curves, procedural mesh geometry,
// SVG outline extrusion, 3D scene transforms, and perspective projection.
package geo3d

import "math"

// Vec3 is a 3D double-precision Euclidean vector.
type Vec3 struct {
	X, Y, Z float64
}

func NewVec3(x, y, z float64) Vec3        { return Vec3{X: x, Y: y, Z: z} }
func (a Vec3) Add(b Vec3) Vec3            { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a Vec3) Sub(b Vec3) Vec3            { return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a Vec3) Scale(s float64) Vec3       { return Vec3{a.X * s, a.Y * s, a.Z * s} }
func (a Vec3) Div(s float64) Vec3         { return Vec3{a.X / s, a.Y / s, a.Z / s} }
func (a Vec3) Dot(b Vec3) float64         { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func (a Vec3) Cross(b Vec3) Vec3          { return Vec3{a.Y*b.Z - a.Z*b.Y, a.Z*b.X - a.X*b.Z, a.X*b.Y - a.Y*b.X} }
func (a Vec3) Length() float64            { return math.Sqrt(a.X*a.X + a.Y*a.Y + a.Z*a.Z) }
func (a Vec3) Distance(b Vec3) float64    { return a.Sub(b).Length() }
func (a Vec3) SquaredDist(b Vec3) float64 { d := a.Sub(b); return d.Dot(d) }

func (a Vec3) Normalized() Vec3 {
	l := a.Length()
	if l == 0 {
		return a
	}
	return a.Div(l)
}

// RotateAxis rotates v around unit axis by angle radians (Rodrigues / Matrix4.makeRotationAxis).
func RotateAxis(v, axis Vec3, angle float64) Vec3 {
	c := math.Cos(angle)
	s := math.Sin(angle)
	t := 1.0 - c
	x, y, z := axis.X, axis.Y, axis.Z
	tx, ty := t*x, t*y
	m00, m01, m02 := tx*x+c, tx*y-s*z, tx*z+s*y
	m10, m11, m12 := tx*y+s*z, ty*y+c, ty*z-s*x
	m20, m21, m22 := tx*z-s*y, ty*z+s*x, t*z*z+c
	return Vec3{
		m00*v.X + m01*v.Y + m02*v.Z,
		m10*v.X + m11*v.Y + m12*v.Z,
		m20*v.X + m21*v.Y + m22*v.Z,
	}
}

// FrenetFrames holds tangents, normals, and binormals sampled along a 3D curve.
type FrenetFrames struct {
	Tangents  []Vec3
	Normals   []Vec3
	Binormals []Vec3
}

// CatmullRomCurve is a centripetal 3D Catmull-Rom spline parameterized by arc length.
type CatmullRomCurve struct {
	Points  []Vec3
	Closed  bool
	lengths []float64
}

// NewCatmullRomCurve builds a centripetal Catmull-Rom curve and precomputes its 200-step arc-length LUT.
func NewCatmullRomCurve(points []Vec3, closed bool) *CatmullRomCurve {
	cache := make([]float64, 201)
	if len(points) >= 2 {
		last := catmullPointStatic(points, closed, 0.0)
		sum := 0.0
		for p := 1; p <= 200; p++ {
			cur := catmullPointStatic(points, closed, float64(p)/200.0)
			sum += cur.Distance(last)
			cache[p] = sum
			last = cur
		}
	}
	return &CatmullRomCurve{Points: points, Closed: closed, lengths: cache}
}

func catmullPointStatic(pts []Vec3, closed bool, t float64) Vec3 {
	if len(pts) == 0 {
		return Vec3{}
	}
	if len(pts) == 1 {
		return pts[0]
	}
	l := len(pts)
	span := l - 1
	if closed {
		span = l
	}
	p := float64(span) * t
	intPt := int(math.Floor(p))
	weight := p - float64(intPt)
	if closed {
		if intPt <= 0 {
			intPt += (int(math.Abs(float64(intPt)))/l + 1) * l
		}
	} else if weight == 0.0 && intPt == l-1 {
		intPt = l - 2
		weight = 1.0
	}
	var p0, p3 Vec3
	if closed || intPt > 0 {
		p0 = pts[(intPt-1)%l]
	} else {
		p0 = pts[0].Sub(pts[1]).Add(pts[0])
	}
	p1 := pts[intPt%l]
	p2 := pts[(intPt+1)%l]
	if closed || intPt+2 < l {
		p3 = pts[(intPt+2)%l]
	} else {
		p3 = pts[l-1].Sub(pts[l-2]).Add(pts[l-1])
	}
	dt0 := math.Pow(p0.SquaredDist(p1), 0.25)
	dt1 := math.Pow(p1.SquaredDist(p2), 0.25)
	dt2 := math.Pow(p2.SquaredDist(p3), 0.25)
	if dt1 < 1e-4 {
		dt1 = 1.0
	}
	if dt0 < 1e-4 {
		dt0 = dt1
	}
	if dt2 < 1e-4 {
		dt2 = dt1
	}
	axis := func(x0, x1, x2, x3 float64) float64 {
		t1 := ((x1-x0)/dt0 - (x2-x0)/(dt0+dt1) + (x2-x1)/dt1) * dt1
		t2 := ((x2-x1)/dt1 - (x3-x1)/(dt1+dt2) + (x3-x2)/dt2) * dt1
		c0 := x1
		c1 := t1
		c2 := -3.0*x1 + 3.0*x2 - 2.0*t1 - t2
		c3 := 2.0*x1 - 2.0*x2 + t1 + t2
		w2 := weight * weight
		w3 := w2 * weight
		return c0 + c1*weight + c2*w2 + c3*w3
	}
	return Vec3{axis(p0.X, p1.X, p2.X, p3.X), axis(p0.Y, p1.Y, p2.Y, p3.Y), axis(p0.Z, p1.Z, p2.Z, p3.Z)}
}

func (c *CatmullRomCurve) Point(t float64) Vec3 {
	return catmullPointStatic(c.Points, c.Closed, t)
}

func (c *CatmullRomCurve) UToT(u float64) float64 {
	il := len(c.lengths)
	target := u * c.lengths[il-1]
	low, high := 0, il-1
	for low <= high {
		mid := low + (high-low)/2
		cmp := c.lengths[mid] - target
		if cmp < 0 {
			low = mid + 1
		} else if cmp > 0 {
			high = mid - 1
		} else {
			high = mid
			break
		}
	}
	if high < 0 {
		high = 0
	}
	if c.lengths[high] == target || high+1 >= il {
		return float64(high) / float64(il-1)
	}
	before, after := c.lengths[high], c.lengths[high+1]
	if after == before {
		return float64(high) / float64(il-1)
	}
	return (float64(high) + (target-before)/(after-before)) / float64(il-1)
}

func (c *CatmullRomCurve) PointAt(u float64) Vec3 {
	return c.Point(c.UToT(u))
}

func (c *CatmullRomCurve) TangentAt(u float64) Vec3 {
	t := c.UToT(u)
	a := c.Point(math.Max(0.0, t-0.0001))
	b := c.Point(math.Min(1.0, t+0.0001))
	return b.Sub(a).Normalized()
}

// FrenetFrames computes continuous Frenet-Serret frames along the curve.
func (c *CatmullRomCurve) FrenetFrames(segments int, closed bool) FrenetFrames {
	if segments < 1 {
		segments = 1
	}
	tangents := make([]Vec3, segments+1)
	for i := 0; i <= segments; i++ {
		tangents[i] = c.TangentAt(float64(i) / float64(segments))
	}
	normals := make([]Vec3, segments+1)
	binormals := make([]Vec3, segments+1)

	var normal Vec3
	minVal := math.MaxFloat64
	tx, ty, tz := math.Abs(tangents[0].X), math.Abs(tangents[0].Y), math.Abs(tangents[0].Z)
	if tx <= minVal {
		minVal = tx
		normal = Vec3{1, 0, 0}
	}
	if ty <= minVal {
		minVal = ty
		normal = Vec3{0, 1, 0}
	}
	if tz <= minVal {
		normal = Vec3{0, 0, 1}
	}
	vec := tangents[0].Cross(normal).Normalized()
	normals[0] = tangents[0].Cross(vec)
	binormals[0] = tangents[0].Cross(normals[0])

	for i := 1; i <= segments; i++ {
		normals[i] = normals[i-1]
		v := tangents[i-1].Cross(tangents[i])
		if v.Length() > 1e-12 {
			v = v.Normalized()
			d := tangents[i-1].Dot(tangents[i])
			if d > 1 {
				d = 1
			} else if d < -1 {
				d = -1
			}
			normals[i] = RotateAxis(normals[i], v, math.Acos(d))
		}
		binormals[i] = tangents[i].Cross(normals[i])
	}
	if closed {
		d := normals[0].Dot(normals[segments])
		if d > 1 {
			d = 1
		} else if d < -1 {
			d = -1
		}
		theta := math.Acos(d) / float64(segments)
		if tangents[0].Dot(normals[0].Cross(normals[segments])) > 0 {
			theta = -theta
		}
		for i := 1; i <= segments; i++ {
			normals[i] = RotateAxis(normals[i], tangents[i], theta*float64(i))
			binormals[i] = tangents[i].Cross(normals[i])
		}
	}
	return FrenetFrames{Tangents: tangents, Normals: normals, Binormals: binormals}
}
