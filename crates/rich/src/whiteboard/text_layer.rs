use std::cell::RefCell;
use std::collections::HashMap;
use std::sync::Arc;

use nsh_core::canvas::CanvasFont;
use nsh_core::prelude::*;

use crate::engine::whiteboard::{ScreenRect, TextRun, TextRunMetrics, visible_pieces};

/// Measured runs kept between frames; cleared whole when full.
const METRICS_CAPACITY: usize = 4096;

#[derive(PartialEq, Eq, Hash)]
struct MetricsKey {
    text: Arc<str>,
    family: Option<Arc<str>>,
    size_bits: u32,
    weight: u16,
    italic: bool,
}

thread_local! {
    // Runs are measured at the painter's unscaled size, so panning and zooming measure nothing again.
    static METRICS: RefCell<HashMap<MetricsKey, TextRunMetrics>> = RefCell::new(HashMap::new());
}

fn font_shorthand(font: &CanvasFont) -> String {
    let style = if font.italic { "italic " } else { "" };
    let family = font.family.as_deref().unwrap_or("system-ui");
    format!("{style}{} {}px {family}", font.weight, font.size.0)
}

fn measure(run: &TextRun) -> TextRunMetrics {
    let key = MetricsKey {
        text: run.text.clone(),
        family: run.font.family.clone(),
        size_bits: run.font.size.0.to_bits(),
        weight: run.font.weight,
        italic: run.font.italic,
    };
    METRICS.with_borrow_mut(|cache| {
        if let Some(found) = cache.get(&key) {
            return *found;
        }
        let measured = text_metrics(&font_shorthand(&run.font), &run.text);
        let metrics = TextRunMetrics {
            width: measured.width.0,
            ascent: measured.ascent.0,
            descent: measured.descent.0,
        };
        if cache.len() >= METRICS_CAPACITY {
            cache.clear();
        }
        cache.insert(key, metrics);
        metrics
    })
}

/// The run as one line of native text whose line box starts at (`left`, `top`) in its parent.
fn run_label(run: &TextRun, line: ScreenRect, left: f32, top: f32) -> Text {
    let mut label = text(run.text.to_string())
        .absolute()
        .left(px(left))
        .top(px(top))
        // A definite width keeps layout from shrinking the line where it runs past the stage.
        .w(px(line.w.ceil() + 1.0))
        .text_size(px(run.font_size()))
        // Exactly ascent plus descent, so the text engine adds no leading above the glyphs.
        .line_height(px(line.h))
        .font_weight(FontWeight(run.font.weight))
        .text_color(Hsla::from(run.color))
        .whitespace_nowrap();
    if let Some(family) = run.font.family.as_deref() {
        label = label.font_family(family.to_owned());
    }
    if run.font.italic {
        label = label.italic();
    }
    label
}

/// The board's text as native text elements over the canvas, one per run, clipped where a
/// shape painted after the run covers it.
pub(super) fn build_text_layer(runs: &[TextRun], viewport: (f32, f32)) -> AnyElement {
    let view_rect = ScreenRect::new(0.0, 0.0, viewport.0.max(1.0), viewport.1.max(1.0));
    let mut layer = view()
        .test_id("wb-text-layer")
        .absolute()
        .inset(px(0.0))
        .overflow_hidden()
        .pointer_events(PointerEvents::None)
        .accessibility_elements_hidden(true);
    for run in runs {
        let line = run.line_box(measure(run));
        if line.w <= 0.0 || line.h <= 0.0 {
            continue;
        }
        // Glyphs may overhang their advance box a little; clip pieces keep that margin.
        let size = run.font_size();
        let reach = line.inflate(size * 0.3, size * 0.15);
        if !reach.intersects(&view_rect) {
            continue;
        }
        if run.covers.is_empty() {
            layer = layer.child(run_label(run, line, line.x, line.y));
            continue;
        }
        let pieces = visible_pieces(reach, &run.covers);
        if pieces.len() == 1 && pieces[0] == reach {
            layer = layer.child(run_label(run, line, line.x, line.y));
            continue;
        }
        for piece in pieces {
            layer = layer.child(
                view()
                    .absolute()
                    .left(px(piece.x))
                    .top(px(piece.y))
                    .w(px(piece.w))
                    .h(px(piece.h))
                    .overflow_hidden()
                    .child(run_label(run, line, line.x - piece.x, line.y - piece.y)),
            );
        }
    }
    layer.into_element()
}
