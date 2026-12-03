use crate::svg::builder::num;
use crate::svg::edges::{marker, marker_trim};

use super::types::{RelationEnd, RelationType};

const TRIANGLE: f64 = 12.0;
const DIAMOND: f64 = 16.0;
const HALF: f64 = 6.0;
const RING: f64 = 5.0;

pub fn class_marker_trim(kind: RelationEnd) -> f64 {
    match kind {
        RelationEnd::Type(RelationType::Extension) => TRIANGLE,
        RelationEnd::Type(RelationType::Composition | RelationType::Aggregation) => DIAMOND,
        RelationEnd::Type(RelationType::Lollipop) => 2.0 * RING,
        RelationEnd::Type(RelationType::Dependency) => marker_trim("arrow_point"),
        RelationEnd::None => 0.0,
    }
}

/// Draws an end marker whose tip is at `(x, y)`, pointing along `(dx, dy)`.
#[allow(clippy::too_many_arguments)]
pub fn class_marker(kind: RelationEnd, x: f64, y: f64, dx: f64, dy: f64, color: &str, bg: &str) -> String {
    let nx = -dy;
    let ny = dx;
    match kind {
        RelationEnd::Type(RelationType::Extension) => {
            let bx = x - dx * TRIANGLE;
            let by = y - dy * TRIANGLE;
            format!(
                r#"<path class="pele-marker" d="M{},{}L{},{}L{},{}Z" stroke-linejoin="round"/>"#,
                num(x),
                num(y),
                num(bx + nx * HALF),
                num(by + ny * HALF),
                num(bx - nx * HALF),
                num(by - ny * HALF),
            )
        }
        RelationEnd::Type(RelationType::Composition | RelationType::Aggregation) => {
            let mx = x - (dx * DIAMOND) / 2.0;
            let my = y - (dy * DIAMOND) / 2.0;
            let half = HALF - 1.0;
            let fill_attr = match kind {
                RelationEnd::Type(RelationType::Composition) => format!(r#" fill="{color}""#),
                RelationEnd::Type(RelationType::Aggregation | RelationType::Extension | RelationType::Dependency | RelationType::Lollipop)
                | RelationEnd::None => String::new(),
            };
            format!(
                r#"<path class="pele-marker" d="M{},{}L{},{}L{},{}L{},{}Z" stroke-linejoin="round"{fill_attr}/>"#,
                num(x),
                num(y),
                num(mx + nx * half),
                num(my + ny * half),
                num(x - dx * DIAMOND),
                num(y - dy * DIAMOND),
                num(mx - nx * half),
                num(my - ny * half),
            )
        }
        RelationEnd::Type(RelationType::Lollipop) => format!(
            r#"<circle class="pele-marker" cx="{}" cy="{}" r="{}"/>"#,
            num(x - dx * RING),
            num(y - dy * RING),
            num(RING),
        ),
        RelationEnd::Type(RelationType::Dependency) => marker("arrow_point", x, y, dx, dy, color, bg),
        RelationEnd::None => String::new(),
    }
}
