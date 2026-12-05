// `doc` note exports. A note becomes one self-contained HTML page (assets inlined, print CSS); printing that page
// from a browser makes the PDF, so no typesetting engine is compiled in.

mod chart_svg;
mod highlight;
mod html;
mod math;

pub use html::{DocHtmlInput, load_note_assets, render_doc_html};
