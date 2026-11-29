//! Native Typst preview bridge backed by pure-Rust `vibevalley-typst`.

use std::path::Path;

pub use vibevalley_typst::{DocPdfInput, ExportedPdf, RenderedTypstSvg, TypstDiagnostic, compile_typst_svg, export_doc_to_pdf};

use crate::chart_hit::rasterize_svg_to_png_data_url;

/// Compiles standalone Typst markup into a JSON payload for `VvRichExport::render_typst_svg`.
pub fn render_typst_svg_json(source: &str, note_dir: Option<&str>, dark: bool, max_width: Option<f64>) -> String {
    let dir = note_dir.map(str::trim).filter(|s| !s.is_empty()).map(Path::new);
    match compile_typst_svg(source, dir, dark, max_width) {
        Ok(rendered) => {
            let png_data_url = rasterize_svg_to_png_data_url(&rendered.svg, 2.0).ok();
            serde_json::json!({
                "ok": true,
                "svg": rendered.svg,
                "width": rendered.width,
                "height": rendered.height,
                "pageCount": rendered.page_count,
                "pngDataUrl": png_data_url,
                "diagnostics": Vec::<TypstDiagnostic>::new(),
            })
            .to_string()
        }
        Err(diagnostics) => serde_json::json!({
            "ok": false,
            "diagnostics": diagnostics,
        })
        .to_string(),
    }
}
