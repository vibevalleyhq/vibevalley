//! Pure 2D Cartesian geometry primitives (`Point2`, `Vec2`, `Rect2`) shared by
//! whiteboard/canvas models, layout engines, and 2D motion/raster pipelines.

use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Copy, PartialEq, Default, Serialize, Deserialize)]
pub struct Point2 {
    pub x: f64,
    pub y: f64,
}

impl Point2 {
    pub const ZERO: Self = Self { x: 0.0, y: 0.0 };

    pub const fn new(x: f64, y: f64) -> Self {
        Self { x, y }
    }

    pub fn distance(self, other: Self) -> f64 {
        self.distance_sq(other).sqrt()
    }

    pub fn distance_sq(self, other: Self) -> f64 {
        let dx = self.x - other.x;
        let dy = self.y - other.y;
        dx * dx + dy * dy
    }

    pub fn offset(self, delta: Vec2) -> Self {
        Self {
            x: self.x + delta.x,
            y: self.y + delta.y,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Default, Serialize, Deserialize)]
pub struct Vec2 {
    pub x: f64,
    pub y: f64,
}

impl Vec2 {
    pub const ZERO: Self = Self { x: 0.0, y: 0.0 };

    pub const fn new(x: f64, y: f64) -> Self {
        Self { x, y }
    }

    pub fn length(self) -> f64 {
        (self.x * self.x + self.y * self.y).sqrt()
    }

    pub fn normalized(self) -> Option<Self> {
        let len = self.length();
        (len > 1e-9).then(|| Self {
            x: self.x / len,
            y: self.y / len,
        })
    }

    pub fn scale(self, factor: f64) -> Self {
        Self {
            x: self.x * factor,
            y: self.y * factor,
        }
    }

    pub fn perp(self) -> Self {
        Self { x: -self.y, y: self.x }
    }
}

impl std::ops::Sub<Point2> for Point2 {
    type Output = Vec2;

    fn sub(self, rhs: Point2) -> Vec2 {
        Vec2::new(self.x - rhs.x, self.y - rhs.y)
    }
}

impl std::ops::Add<Vec2> for Point2 {
    type Output = Point2;

    fn add(self, rhs: Vec2) -> Point2 {
        self.offset(rhs)
    }
}

#[repr(C)]
#[derive(Debug, Clone, Copy, PartialEq, Default, Serialize, Deserialize)]
pub struct Rect2<T = f64> {
    pub x: T,
    pub y: T,
    pub w: T,
    pub h: T,
}

impl<T: Copy> Rect2<T> {
    pub const fn new(x: T, y: T, w: T, h: T) -> Self {
        Self { x, y, w, h }
    }
}

impl Rect2<f64> {
    pub const ZERO: Self = Self {
        x: 0.0,
        y: 0.0,
        w: 0.0,
        h: 0.0,
    };

    pub fn from_corners(a: Point2, b: Point2) -> Self {
        let min_x = a.x.min(b.x);
        let min_y = a.y.min(b.y);
        let max_x = a.x.max(b.x);
        let max_y = a.y.max(b.y);
        Self {
            x: min_x,
            y: min_y,
            w: max_x - min_x,
            h: max_y - min_y,
        }
    }

    pub fn right(self) -> f64 {
        self.x + self.w
    }

    pub fn bottom(self) -> f64 {
        self.y + self.h
    }

    pub fn center(self) -> Point2 {
        Point2::new(self.x + self.w * 0.5, self.y + self.h * 0.5)
    }

    pub fn expand(self, margin: f64) -> Self {
        Self {
            x: self.x - margin,
            y: self.y - margin,
            w: (self.w + margin * 2.0).max(0.0),
            h: (self.h + margin * 2.0).max(0.0),
        }
    }

    pub fn union(self, other: Self) -> Self {
        let x = self.x.min(other.x);
        let y = self.y.min(other.y);
        let r = self.right().max(other.right());
        let b = self.bottom().max(other.bottom());
        Self::new(x, y, (r - x).max(0.0), (b - y).max(0.0))
    }

    pub fn contains_point(self, pt: Point2) -> bool {
        pt.x >= self.x && pt.x <= self.right() && pt.y >= self.y && pt.y <= self.bottom()
    }

    pub fn contains_rect(self, other: Self) -> bool {
        other.x >= self.x && other.y >= self.y && other.right() <= self.right() && other.bottom() <= self.bottom()
    }

    pub fn intersects(self, other: Self) -> bool {
        self.x <= other.right() && self.right() >= other.x && self.y <= other.bottom() && self.bottom() >= other.y
    }

    pub fn intersects_with_margin(self, other: Self, margin: f64) -> bool {
        self.x < other.right() + margin && self.right() + margin > other.x && self.y < other.bottom() + margin && self.bottom() + margin > other.y
    }
}

impl Rect2<f32> {
    pub fn right(&self) -> f32 {
        self.x + self.w
    }

    pub fn bottom(&self) -> f32 {
        self.y + self.h
    }

    pub fn intersects(&self, other: &Self) -> bool {
        self.x < other.right() && other.x < self.right() && self.y < other.bottom() && other.y < self.bottom()
    }

    pub fn inflate(&self, dx: f32, dy: f32) -> Self {
        Self::new(self.x - dx, self.y - dy, self.w + dx * 2.0, self.h + dy * 2.0)
    }

    /// Pushes the parts of `self` outside `cut`: at most four disjoint rectangles.
    pub fn minus(&self, cut: &Self, out: &mut Vec<Self>) {
        if !self.intersects(cut) {
            out.push(*self);
            return;
        }
        let top = self.y.max(cut.y);
        let bottom = self.bottom().min(cut.bottom());
        if cut.y > self.y {
            out.push(Self::new(self.x, self.y, self.w, cut.y - self.y));
        }
        if cut.bottom() < self.bottom() {
            out.push(Self::new(self.x, cut.bottom(), self.w, self.bottom() - cut.bottom()));
        }
        if cut.x > self.x {
            out.push(Self::new(self.x, top, cut.x - self.x, bottom - top));
        }
        if cut.right() < self.right() {
            out.push(Self::new(cut.right(), top, self.right() - cut.right(), bottom - top));
        }
    }
}

pub fn rotate_point(pt: Point2, origin: Point2, angle_deg: f64) -> Point2 {
    if angle_deg.abs() <= 1e-6 {
        return pt;
    }
    let rad = angle_deg.to_radians();
    let (sin, cos) = rad.sin_cos();
    let dx = pt.x - origin.x;
    let dy = pt.y - origin.y;
    Point2::new(origin.x + dx * cos - dy * sin, origin.y + dx * sin + dy * cos)
}

pub fn unrotate_point(pt: Point2, origin: Point2, angle_deg: f64) -> Point2 {
    rotate_point(pt, origin, -angle_deg)
}

pub fn rotated_bbox(rect: Rect2, angle_deg: f64) -> Rect2 {
    if angle_deg.abs() <= 1e-6 {
        return rect;
    }
    let center = rect.center();
    let corners = [
        rotate_point(Point2::new(rect.x, rect.y), center, angle_deg),
        rotate_point(Point2::new(rect.right(), rect.y), center, angle_deg),
        rotate_point(Point2::new(rect.right(), rect.bottom()), center, angle_deg),
        rotate_point(Point2::new(rect.x, rect.bottom()), center, angle_deg),
    ];
    let mut min_x = f64::INFINITY;
    let mut min_y = f64::INFINITY;
    let mut max_x = f64::NEG_INFINITY;
    let mut max_y = f64::NEG_INFINITY;
    for c in corners {
        min_x = min_x.min(c.x);
        min_y = min_y.min(c.y);
        max_x = max_x.max(c.x);
        max_y = max_y.max(c.y);
    }
    Rect2::new(min_x, min_y, max_x - min_x, max_y - min_y)
}
