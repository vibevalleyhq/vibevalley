//! Vector PDF compiler and outline bookmark counter for `DocPdfInput`.

use typst::foundations::{Label, NativeElement, Output, Selector, StyleChain};
use typst::model::HeadingElem;
use typst_pdf::PdfOptions;

use crate::doc_to_typst::build_doc_typst;
use crate::world::{SandboxedNoteWorld, extract_diagnostics};
use crate::{DocPdfInput, ExportedPdf};

pub(crate) fn export_doc_to_pdf(input: &DocPdfInput<'_>) -> Result<ExportedPdf, String> {
    let (typst_source, virtual_files) = build_doc_typst(input);
    let line_count = typst_source.lines().count().max(1) as u32;
    let world = SandboxedNoteWorld::new(typst_source, input.note_dir, virtual_files);

    let warned = typst::compile(&world);
    let doc = warned.output.map_err(|errors| {
        let diags = extract_diagnostics(&world, &errors, 0, line_count);
        diags
            .into_iter()
            .map(|d| format!("line {}:{} — {}", d.line, d.column, d.message))
            .collect::<Vec<_>>()
            .join("; ")
    })?;

    let bytes = typst_pdf::pdf(&doc, &PdfOptions::default()).map_err(|errors| errors.iter().map(|e| e.message.to_string()).collect::<Vec<_>>().join("; "))?;

    if !bytes.starts_with(b"%PDF-") {
        return Err("generated output does not start with %PDF-".to_owned());
    }

    let page_count = query_page_count(&doc);
    let bookmark_count = count_outline_bookmarks(&doc);

    Ok(ExportedPdf {
        bytes,
        page_count,
        bookmark_count,
    })
}

fn query_page_count<D: Output>(doc: &D) -> u32 {
    let Ok(label) = Label::construct("__vv_end".into()) else {
        return 1;
    };
    let matches = doc.introspector().query(&Selector::Label(label));
    matches
        .first()
        .and_then(|item| item.location())
        .and_then(|loc| doc.introspector().pages(loc))
        .map_or(1, |n| n.get() as u32)
}

fn count_outline_bookmarks<D: Output>(doc: &D) -> u32 {
    let elems = doc.introspector().query(&HeadingElem::ELEM.select());
    elems
        .iter()
        .filter(|elem| {
            elem.to_packed::<HeadingElem>().is_some_and(|heading| {
                heading
                    .bookmarked
                    .get(StyleChain::default())
                    .unwrap_or_else(|| heading.outlined.get(StyleChain::default()))
            })
        })
        .count() as u32
}
