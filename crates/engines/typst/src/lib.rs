//! Sandboxed pure-Rust Typst compiler and `DocBlock -> Typst -> Vector PDF` export engine.

mod chart_svg;
mod code_hl;
mod doc_to_typst;
mod fonts;
mod pdf;
mod svg;
mod world;

use std::path::Path;

use serde::{Deserialize, Serialize};
use vibevalley_protocol::{DocBlock, NotePdfPreset};

/// Structured source diagnostic returned by Typst compilation with user-relative 1-based line & column.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TypstDiagnostic {
    pub line: u32,
    pub column: u32,
    pub message: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub hints: Vec<String>,
}

/// Rendered vector SVG output from compiling a Typst snippet.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct RenderedTypstSvg {
    pub svg: String,
    pub width: f64,
    pub height: f64,
    pub page_count: u32,
}

/// Compiled vector PDF output for a `Doc` note.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ExportedPdf {
    pub bytes: Vec<u8>,
    pub page_count: u32,
    pub bookmark_count: u32,
}

/// Input parameters for exporting a `Doc` note to vector PDF.
pub struct DocPdfInput<'a> {
    pub title: &'a str,
    pub blocks: &'a [DocBlock],
    pub note_dir: Option<&'a Path>,
    pub cover_path: Option<&'a Path>,
    pub cover_focal_y: Option<f64>,
    pub preset: NotePdfPreset,
    pub include_speaker_notes: bool,
}

/// Compiles standalone Typst markup into SVG for interactive `BlockKind::Typst` preview.
pub fn compile_typst_svg(source: &str, note_dir: Option<&Path>, dark: bool, max_width: Option<f64>) -> Result<RenderedTypstSvg, Vec<TypstDiagnostic>> {
    svg::compile_typst_svg(source, note_dir, dark, max_width)
}

/// Compiles a VibeValley `Doc` note into a vector PDF byte buffer.
pub fn export_doc_to_pdf(input: &DocPdfInput<'_>) -> Result<ExportedPdf, String> {
    pdf::export_doc_to_pdf(input)
}
