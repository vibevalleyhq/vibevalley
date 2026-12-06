use std::collections::{BTreeSet, HashMap};

use crate::engine::model::{BoardDoc, ElementId, Point2, Rect2};

const CELL_SIZE: f64 = 256.0;
const MAX_CELLS_PER_ELEMENT: i64 = 1024;
const MAX_QUERY_CELLS: i64 = 4096;

#[derive(Debug, Clone, Default)]
pub struct SpatialIndex {
    cells: HashMap<(i32, i32), Vec<usize>>,
    overflow: Vec<usize>,
    rects: Vec<Rect2>,
}

impl SpatialIndex {
    pub fn build(doc: &BoardDoc) -> Self {
        let lookup = doc.rect_lookup();
        let mut cells: HashMap<(i32, i32), Vec<usize>> = HashMap::new();
        let mut overflow = Vec::new();
        let mut rects = Vec::with_capacity(doc.elements.len());
        for (idx, el) in doc.elements.iter().enumerate() {
            let r = el.visual_bbox(&lookup);
            rects.push(r);
            let Some((gx0, gy0, gx1, gy1)) = bounded_cell_range(r, MAX_CELLS_PER_ELEMENT) else {
                if rect_is_finite(r) {
                    overflow.push(idx);
                }
                continue;
            };
            for gx in gx0..=gx1 {
                for gy in gy0..=gy1 {
                    cells.entry((gx, gy)).or_default().push(idx);
                }
            }
        }
        Self { cells, overflow, rects }
    }

    pub fn rect_of(&self, idx: usize) -> Option<Rect2> {
        self.rects.get(idx).copied()
    }

    pub fn query_rect(&self, world_rect: Rect2) -> Vec<usize> {
        if !rect_is_finite(world_rect) {
            return Vec::new();
        }
        let Some((gx0, gy0, gx1, gy1)) = bounded_cell_range(world_rect, MAX_QUERY_CELLS) else {
            return self
                .rects
                .iter()
                .enumerate()
                .filter_map(|(idx, r)| r.intersects(world_rect).then_some(idx))
                .collect();
        };
        let mut unique = BTreeSet::new();
        for &idx in &self.overflow {
            if self.rects.get(idx).is_some_and(|r| r.intersects(world_rect)) {
                unique.insert(idx);
            }
        }
        for gx in gx0..=gx1 {
            for gy in gy0..=gy1 {
                if let Some(list) = self.cells.get(&(gx, gy)) {
                    for &idx in list {
                        if self.rects.get(idx).is_some_and(|r| r.intersects(world_rect)) {
                            unique.insert(idx);
                        }
                    }
                }
            }
        }
        unique.into_iter().collect()
    }

    pub fn query_point(&self, pt: Point2, radius: f64) -> Vec<usize> {
        self.query_rect(Rect2::new(pt.x - radius, pt.y - radius, radius * 2.0, radius * 2.0))
    }

    pub fn visible_element_ids(&self, doc: &BoardDoc, world_rect: Rect2, margin: f64) -> Vec<ElementId> {
        self.query_rect(world_rect.expand(margin))
            .into_iter()
            .filter_map(|idx| doc.elements.get(idx).map(|e| e.id.clone()))
            .collect()
    }
}

fn rect_is_finite(r: Rect2) -> bool {
    r.x.is_finite() && r.y.is_finite() && r.w.is_finite() && r.h.is_finite() && r.right().is_finite() && r.bottom().is_finite()
}

fn bounded_cell_range(rect: Rect2, max_cells: i64) -> Option<(i32, i32, i32, i32)> {
    if !rect_is_finite(rect) {
        return None;
    }
    let fx0 = (rect.x / CELL_SIZE).floor();
    let fy0 = (rect.y / CELL_SIZE).floor();
    let fx1 = (rect.right() / CELL_SIZE).floor();
    let fy1 = (rect.bottom() / CELL_SIZE).floor();
    if fx0 < f64::from(i32::MIN) || fx1 > f64::from(i32::MAX) || fy0 < f64::from(i32::MIN) || fy1 > f64::from(i32::MAX) {
        return None;
    }
    let gx0 = fx0 as i32;
    let gy0 = fy0 as i32;
    let gx1 = fx1 as i32;
    let gy1 = fy1 as i32;
    let w = i64::from(gx1) - i64::from(gx0) + 1;
    let h = i64::from(gy1) - i64::from(gy0) + 1;
    if w <= 0 || h <= 0 || w.saturating_mul(h) > max_cells {
        return None;
    }
    Some((gx0, gy0, gx1, gy1))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::model::{ElementKind, ElementRecord, ExtraFields, ShapeKind, StrokeStyle, TextAlign, WbFill};

    #[test]
    fn spatial_index_handles_huge_and_non_finite_rects_without_oom() {
        let mut doc = BoardDoc::default();
        doc.elements.push(ElementRecord {
            id: "huge".into(),
            rev: 1,
            z: 0,
            locked: false,
            group_id: None,
            parent_id: None,
            rotation_deg: 0.0,
            opacity: 1.0,
            extra: ExtraFields::default(),
            kind: ElementKind::Shape {
                x: -1e9,
                y: -1e9,
                w: 2e9,
                h: 2e9,
                shape: ShapeKind::Rect,
                title: String::new(),
                body: String::new(),
                fill: WbFill::default(),
                stroke: None,
                stroke_style: StrokeStyle::default(),
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Center,
            },
        });
        let index = SpatialIndex::build(&doc);
        assert_eq!(index.query_rect(Rect2::new(0.0, 0.0, 100.0, 100.0)), vec![0]);
        assert_eq!(index.query_rect(Rect2::new(-1e9, -1e9, 2e9, 2e9)), vec![0]);
        assert!(index.query_rect(Rect2::new(f64::NAN, 0.0, 10.0, 10.0)).is_empty());
    }
}
