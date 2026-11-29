use std::fs;
use std::os::unix::fs::symlink;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use nsh_js::{Host, HostOptions};
use vibevalley_protocol::{BlockKind, DocBlock, DocChartSeries, DocKpiItem, JsNumber, NotePdfPreset};
use vibevalley_rich::{DocPdfInput, compile_typst_svg, export_doc_to_pdf, registry};

struct TestDir(PathBuf);

impl TestDir {
    fn new(prefix: &str) -> Self {
        static SEQ: AtomicU64 = AtomicU64::new(1);
        let id = SEQ.fetch_add(1, Ordering::Relaxed);
        let path = std::env::temp_dir().join(format!("{prefix}-{}-{id}", std::process::id()));
        let _ = fs::remove_dir_all(&path);
        fs::create_dir_all(&path).expect("create test tempdir");
        Self(path)
    }

    fn path(&self) -> &Path {
        &self.0
    }
}

impl Drop for TestDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn block(id: &str, kind: BlockKind) -> DocBlock {
    DocBlock {
        id: id.to_owned(),
        kind,
        collapsed: None,
        children: None,
    }
}

#[test]
fn exports_full_multiblock_doc_to_vector_pdf_doc_and_slides() {
    let dir = TestDir::new("vv-typst-pdf");
    let note_dir = dir.path().join("note_1");
    fs::create_dir_all(note_dir.join("asset")).expect("asset dir");
    fs::write(
        note_dir.join("asset/logo.svg"),
        r##"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 32" width="64" height="32"><rect width="64" height="32" fill="#4D7A2A"/></svg>"##,
    )
    .expect("write svg asset");

    let mut table_rows = Vec::new();
    for i in 1..=38 {
        table_rows.push(vec![format!("Row {i}"), format!("指标 {i}"), format!("{:.1}%", i as f64 * 1.5)]);
    }

    let blocks = vec![
        block(
            "h1",
            BlockKind::Heading {
                level: 1,
                text: "中文架构总览 Architecture Overview".to_owned(),
            },
        ),
        block(
            "p1",
            BlockKind::Prose {
                text: "支持 **中文混排**、inline `code` 以及 [VibeValley](https://vibevalley.dev)。".to_owned(),
            },
        ),
        block(
            "c1",
            BlockKind::Code {
                language: Some("rust".to_owned()),
                code: "fn main() {\n    let msg = \"hello typst\";\n    println!(\"{msg}\");\n}".to_owned(),
            },
        ),
        block(
            "m1",
            BlockKind::Math {
                expression: "\\frac{1}{n} \\sum_{i=1}^{n} x_i \\leq \\sqrt{\\sigma^2 + 1}".to_owned(),
                display: Some(true),
            },
        ),
        block(
            "ch1",
            BlockKind::Chart {
                title: Some("Weekly Throughput".to_owned()),
                kind: "bar".to_owned(),
                labels: vec!["W1".into(), "W2".into(), "W3".into()],
                series: vec![DocChartSeries {
                    name: "Merged".into(),
                    data: vec![JsNumber(12.0), JsNumber(19.0), JsNumber(27.0)],
                }],
            },
        ),
        block(
            "d1",
            BlockKind::Diagram {
                title: Some("Pipeline".to_owned()),
                source: "flowchart LR\n  Doc[DocBlock] --> Typst[Typst World]\n  Typst --> PDF[Vector PDF]".to_owned(),
            },
        ),
        block(
            "ty1",
            BlockKind::Typst {
                title: Some("Theorem Box".to_owned()),
                source: "= 嵌入定理\n$ integral_0^1 x^2 d x = 1 / 3 $\n#image(\"asset/logo.svg\", width: 32pt)".to_owned(),
            },
        ),
        block(
            "k1",
            BlockKind::Kpi {
                items: vec![DocKpiItem {
                    label: "Latency".into(),
                    value: "18ms".into(),
                    delta: Some("-12%".into()),
                    tone: Some("good".into()),
                }],
            },
        ),
        block(
            "h2",
            BlockKind::Heading {
                level: 2,
                text: "多页表格与分页".to_owned(),
            },
        ),
        block(
            "t1",
            BlockKind::Table {
                headers: vec!["ID".into(), "名称".into(), "进度".into()],
                rows: table_rows,
                alignments: Some(vec!["left".into(), "left".into(), "right".into()]),
                column_widths: None,
                row_heights: None,
            },
        ),
        block(
            "pb1",
            BlockKind::PageBreak {
                title: Some("Second Slide".to_owned()),
                speaker_notes: Some("Explain the multi-page repeating table header.".to_owned()),
            },
        ),
        block(
            "p2",
            BlockKind::Prose {
                text: "Slide body after page break.".to_owned(),
            },
        ),
    ];

    let doc_pdf = export_doc_to_pdf(&DocPdfInput {
        title: "VibeValley PDF Export Spec",
        blocks: &blocks,
        note_dir: Some(&note_dir),
        cover_path: None,
        cover_focal_y: None,
        preset: NotePdfPreset::Doc,
        include_speaker_notes: false,
    })
    .expect("export doc pdf");
    assert!(doc_pdf.bytes.starts_with(b"%PDF-"));
    assert!(doc_pdf.page_count >= 2, "expected multi-page doc PDF, got {}", doc_pdf.page_count);
    assert!(doc_pdf.bookmark_count >= 2, "expected >= 2 bookmarks, got {}", doc_pdf.bookmark_count);

    let slides_pdf = export_doc_to_pdf(&DocPdfInput {
        title: "VibeValley Slides Spec",
        blocks: &blocks,
        note_dir: Some(&note_dir),
        cover_path: None,
        cover_focal_y: None,
        preset: NotePdfPreset::Slides,
        include_speaker_notes: true,
    })
    .expect("export slides pdf");
    assert!(slides_pdf.bytes.starts_with(b"%PDF-"));
    assert!(slides_pdf.page_count >= 2, "expected multi-slide PDF, got {}", slides_pdf.page_count);
}

#[test]
fn sandbox_blocks_path_traversal_external_packages_and_symlink_escapes() {
    let dir = TestDir::new("vv-typst-sec");
    let note_dir = dir.path().join("note_sec");
    fs::create_dir_all(note_dir.join("asset")).expect("asset dir");
    fs::create_dir_all(note_dir.join("structure")).expect("structure dir");
    fs::write(note_dir.join("structure/doc.json"), r#"{"version":1,"blocks":[]}"#).expect("write doc.json");

    let secret_outside = dir.path().join("secret.txt");
    fs::write(&secret_outside, "top-secret").expect("write outside secret");
    symlink(&secret_outside, note_dir.join("asset/escape.txt")).expect("create escaping symlink");

    for (case_name, source, expected_line) in [
        ("parent traversal", "= Title\n#image(\"../../../../etc/passwd\")", 2u32),
        ("absolute read", "= Title\n#let x = read(\"/etc/passwd\")", 2u32),
        ("sibling structure dir", "= Title\n\n#image(\"../structure/doc.json\")", 3u32),
        ("direct structure dir", "#read(\"structure/doc.json\")", 1u32),
        ("external package", "#import \"@preview/cetz:0.1.0\": canvas", 1u32),
        ("symlink escape", "= Title\n#read(\"asset/escape.txt\")", 2u32),
    ] {
        let res = compile_typst_svg(source, Some(&note_dir), false, Some(520.0));
        let diags = res.expect_err(&format!("expected security sandbox error for {case_name}"));
        assert!(!diags.is_empty(), "{case_name} produced empty diagnostics");
        assert_eq!(diags[0].line, expected_line, "{case_name} diagnostic line mismatch: {diags:?}");
    }
}

#[test]
fn quickjs_rich_module_renders_typst_svg_with_dark_mode_and_diagnostics() {
    let dir = TestDir::new("vv-typst-js");
    let note_dir = dir.path().join("note_js");
    fs::create_dir_all(note_dir.join("asset")).expect("asset dir");

    let options = HostOptions {
        ui_sets: vec![nsh_base::registry(), registry()],
        ..HostOptions::default()
    };
    let host = Host::with_options(options).expect("QuickJS host");

    let note_dir_json = serde_json::to_string(note_dir.to_str().unwrap()).unwrap();
    let script = format!(
        r###"
        import {{ nativeModule }} from "nsh";
        const rich = nativeModule("vibevalley/rich");
        const okRes = JSON.parse(rich.renderTypstSvg("= Typst Preview\n$ sum_(k=1)^n k $", {note_dir_json}, true, 540));
        if (!okRes.ok) throw new Error("expected ok typst render: " + JSON.stringify(okRes));
        if (!okRes.svg.includes("<svg")) throw new Error("missing <svg");
        if (!okRes.pngDataUrl || !okRes.pngDataUrl.startsWith("data:image/png;base64,")) {{
            throw new Error("missing pngDataUrl");
        }}
        const badRes = JSON.parse(rich.renderTypstSvg("#let x = 1\n#unknown_symbol_xyz", {note_dir_json}, false, 540));
        if (badRes.ok) throw new Error("expected error for unknown symbol");
        if (!badRes.diagnostics.length || badRes.diagnostics[0].line !== 2) {{
            throw new Error("expected diagnostic at line 2: " + JSON.stringify(badRes));
        }}
        "###
    );

    host.eval_source(&script).expect("QuickJS eval calling renderTypstSvg should succeed");
}
