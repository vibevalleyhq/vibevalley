use std::cell::RefCell;
use std::path::Path;
use std::time::Duration;

use nsh_base::text_view::{Alert, Block, CustomNode, Inline};
use nsh_core::ViewKind;
use nsh_core::element::Root;
use nsh_core::prelude::*;
use vibevalley_rich::markdown::{ResolvedMarkdownImage, read_local_image_dimensions, resolve_markdown_image_src};
use vibevalley_rich::{
    CustomNodeKind, NativeMarkdownDoc, VvCodeCopyEvent, VvDiagramPressEvent, VvGenUiActionEvent, VvIssuePressEvent, VvLinkPressEvent, VvMarkdownSize,
    VvMentionPressEvent, VvTaskPressEvent, is_incremental_streaming_safe, native_markdown_root, parse_vv_markdown, vv_markdown, vv_markdown_extensions,
    vv_markdown_options,
};

use crate::support::{DIAGRAM_CACHE_TEST_LOCK, TestHarness};

#[derive(Default)]
struct RecordedMarkdownEvents {
    links: Vec<String>,
    issues: Vec<u32>,
    mentions: Vec<String>,
    tasks: Vec<(u32, bool)>,
    copies: Vec<String>,
    genui_actions: Vec<(String, String)>,
    diagrams: Vec<String>,
}

thread_local! {
    static RECORDED_EVENTS: RefCell<RecordedMarkdownEvents> = RefCell::new(RecordedMarkdownEvents::default());
}

fn collect_inline_customs<'a>(inlines: &'a [Inline], out: &mut Vec<&'a CustomNode>) {
    for inline in inlines {
        match inline {
            Inline::Custom(node) => out.push(node),
            Inline::Strong { content }
            | Inline::Emphasis { content }
            | Inline::Strikethrough { content }
            | Inline::Underline { content }
            | Inline::Highlight { content, .. }
            | Inline::Superscript { content }
            | Inline::Subscript { content }
            | Inline::Small { content }
            | Inline::Link { content, .. } => collect_inline_customs(content, out),
            _ => {}
        }
    }
}

fn collect_all_inline_customs(blocks: &[Block]) -> Vec<&CustomNode> {
    let mut out = Vec::new();
    for block in blocks {
        match block {
            Block::Paragraph { content } | Block::Heading { content, .. } => collect_inline_customs(content, &mut out),
            Block::Blockquote { children, .. } => out.extend(collect_all_inline_customs(children)),
            Block::List { items, .. } => {
                for item in items {
                    out.extend(collect_all_inline_customs(&item.children));
                }
            }
            _ => {}
        }
    }
    out
}

#[test]
fn markdown_options_and_extensions_preserve_incremental_streaming() {
    for streaming in [false, true] {
        let opts = vv_markdown_options(streaming);
        assert!(opts.math);
        assert!(opts.alerts);
        assert!(opts.html);
        assert!(!opts.mdx);
        assert_eq!(opts.streaming, streaming);

        for mentions in [false, true] {
            let exts = vv_markdown_extensions(mentions);
            assert!(
                is_incremental_streaming_safe(&opts, &exts),
                "extensions must never install container/mdx so incremental.rs stays active"
            );
            assert!(exts.iter().all(|e| e.container.is_none()));
        }
    }
}

#[test]
fn inline_patterns_match_issues_and_mentions_while_skipping_code_and_links() {
    let md = "Fix #12, (#34) and #56 #78 with @alice and (@bob_2), @agent:laozhou.\n\n\
              Ignore foo#99, #12abc, email@example.com, `#404 @ghost`, and [link #500](https://example.com/#600).\n\n\
              ```rust\nlet x = \"#700 @nobody\";\n```";

    let doc = parse_vv_markdown(md, true, false);
    let customs = collect_all_inline_customs(&doc.blocks);

    let issues: Vec<&str> = customs
        .iter()
        .filter(|n| CustomNodeKind::parse(&n.name) == Some(CustomNodeKind::Issue))
        .filter_map(|n| n.attributes.get("2").map(String::as_str))
        .collect();
    assert_eq!(issues, vec!["12", "34", "56", "78"]);

    let mentions: Vec<&str> = customs
        .iter()
        .filter(|n| CustomNodeKind::parse(&n.name) == Some(CustomNodeKind::Mention))
        .filter_map(|n| n.attributes.get("2").map(String::as_str))
        .collect();
    assert_eq!(mentions, vec!["alice", "bob_2", "agent:laozhou"]);

    // Mentions disabled -> zero mention custom nodes.
    let doc_no_mentions = parse_vv_markdown(md, false, false);
    let no_mention_customs = collect_all_inline_customs(&doc_no_mentions.blocks);
    assert!(
        !no_mention_customs
            .iter()
            .any(|n| CustomNodeKind::parse(&n.name) == Some(CustomNodeKind::Mention))
    );
}

#[test]
fn block_language_extensions_dispatch_mermaid_canvas_chart_genui_and_preserve_code_blocks() {
    let md = "```mermaid\nflowchart LR\n  A --> B\n```\n\n\
              ```canvas\n{\"nodes\":[],\"edges\":[]}\n```\n\n\
              ```chart\n{\"kind\":\"bar\"}\n```\n\n\
              ```genui\n{\"widget\":\"card\"}\n```\n\n\
              ```rust\nfn ok() {}\n```";

    let doc = parse_vv_markdown(md, false, false);
    assert_eq!(doc.blocks.len(), 5);

    let block_kinds: Vec<&str> = doc
        .blocks
        .iter()
        .map(|b| match b {
            Block::Custom(node) => node.name.as_str(),
            Block::CodeBlock(cb) => cb.language.as_deref().unwrap_or("plain"),
            _ => "other",
        })
        .collect();

    assert_eq!(block_kinds, vec!["vv_mermaid", "vv_canvas", "vv_chart", "vv_genui", "rust"]);
}

#[test]
fn streaming_mode_repairs_partial_markdown_cleanly() {
    let partial = "Working on **important** fix for #99 with `unclosed";
    let doc = parse_vv_markdown(partial, true, true);
    assert!(!doc.blocks.is_empty());
    let customs = collect_all_inline_customs(&doc.blocks);
    assert!(
        customs
            .iter()
            .any(|n| { CustomNodeKind::parse(&n.name) == Some(CustomNodeKind::Issue) && n.attributes.get("2").map(String::as_str) == Some("99") })
    );
}

#[component]
fn MarkdownTestRoot() -> impl IntoElement {
    let source = concat!(
        "Visit [Docs](https://vibevalley.dev), check #42 with @helper.\n\n",
        "- [ ] Ship rich UI\n\n",
        "```mermaid\nflowchart LR\n  A[Start] --> B[Done]\n```\n\n",
        "```genui\n",
        "{\"op\":\"state_init\",\"state\":{\"enabled\":false}}\n",
        "{\"op\":\"set_node\",\"root\":true,\"node\":{\"id\":\"root\",\"kind\":\"switch\",\"bind\":\"enabled\",\"label\":\"Enable\"}}\n",
        "{\"op\":\"done\"}\n",
        "```\n\n",
        "```rust\nlet v = 7;\n```",
    );

    vv_markdown()
        .text(source)
        .mentions(true)
        .on_link_press(|ev: &VvLinkPressEvent| {
            RECORDED_EVENTS.with(|e| e.borrow_mut().links.push(ev.url.to_string()));
        })
        .on_issue_press(|ev: &VvIssuePressEvent| {
            RECORDED_EVENTS.with(|e| e.borrow_mut().issues.push(ev.number));
        })
        .on_mention_press(|ev: &VvMentionPressEvent| {
            RECORDED_EVENTS.with(|e| e.borrow_mut().mentions.push(ev.name.to_string()));
        })
        .on_task_press(|ev: &VvTaskPressEvent| {
            RECORDED_EVENTS.with(|e| e.borrow_mut().tasks.push((ev.index, ev.checked)));
        })
        .on_code_copy(|ev: &VvCodeCopyEvent| {
            RECORDED_EVENTS.with(|e| e.borrow_mut().copies.push(ev.code.to_string()));
        })
        .on_gen_ui_action(|ev: &VvGenUiActionEvent| {
            RECORDED_EVENTS.with(|e| {
                e.borrow_mut().genui_actions.push((ev.action.to_string(), ev.payload.to_string()));
            });
        })
        .on_diagram_press(|ev: &VvDiagramPressEvent| {
            RECORDED_EVENTS.with(|e| e.borrow_mut().diagrams.push(ev.source.to_string()));
        })
}

#[test]
fn vv_markdown_mounts_in_core_and_emits_typed_events_without_canvas_svg_view_kind() {
    let _guard = DIAGRAM_CACHE_TEST_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    RECORDED_EVENTS.with(|e| *e.borrow_mut() = RecordedMarkdownEvents::default());
    let mut harness = TestHarness::mount(Root::of::<MarkdownTestRoot>());

    // Mermaid diagram inside Markdown MUST mount as ViewKind::Image (never element::svg ViewKind::Canvas).
    assert!(!harness.has_view_kind(ViewKind::Canvas));
    assert!(harness.wait_until(std::time::Duration::from_secs(5), |h| h.find_test_id("diagram-image").is_some()));
    assert!(harness.has_view_kind(ViewKind::Image));

    // Press standard Markdown link ("Docs") via its inline TextLink node.
    let docs_link_id = harness.find_inline_link_with_text("Docs").expect("Markdown Docs link mounted");
    assert!(harness.press(docs_link_id));

    // Press GFM task list checkbox via its accessibility label.
    let task_id = harness.find_label("Ship rich UI").expect("GFM task checkbox mounted");
    assert!(harness.press(task_id));

    let issue_id = harness.find_test_id("vv-issue").expect("issue node mounted");
    assert!(harness.press(issue_id));

    let mention_id = harness.find_test_id("vv-mention").expect("mention node mounted");
    assert!(harness.press(mention_id));

    let genui_switch_id = harness.find_test_id("genui-switch-root").expect("genui switch mounted");
    assert!(harness.press(genui_switch_id));

    let copy_id = harness.find_test_id("code-copy").expect("code-copy button mounted");
    assert!(harness.press(copy_id));

    let diagram_expand_id = harness.find_test_id("diagram-expand").expect("interactive diagram expand mounted");
    assert!(harness.press(diagram_expand_id));

    RECORDED_EVENTS.with(|e| {
        let recorded = e.borrow();
        assert_eq!(recorded.links, vec!["https://vibevalley.dev"]);
        assert_eq!(recorded.tasks, vec![(0, true)]);
        assert_eq!(recorded.issues, vec![42]);
        assert_eq!(recorded.mentions, vec!["helper"]);
        assert_eq!(recorded.genui_actions, vec![("state_change".to_owned(), "enabled=true".to_owned())]);
        assert_eq!(recorded.copies, vec!["let v = 7;"]);
        assert_eq!(recorded.diagrams, vec!["flowchart LR\n  A[Start] --> B[Done]"]);
    });
    assert_eq!(harness.clipboard_writes, vec!["let v = 7;"]);
}

#[component]
fn MathAndGenUiRoot() -> impl IntoElement {
    let md = concat!(
        "Inline formula $E = mc^2$ in prose.\n\n",
        "$$\n\\sum_{i=1}^n i = \\frac{n(n+1)}{2}\n$$\n\n",
        "```genui\n",
        "{\"op\":\"state_init\",\"state\":{\"active\":false}}\n",
        "{\"op\":\"set_node\",\"root\":true,\"node\":{\"id\":\"root\",\"kind\":\"stack\",\"direction\":\"vertical\",\"gap\":8,\"children\":[\"sw\",\"label\"]}}\n",
        "{\"op\":\"set_node\",\"node\":{\"id\":\"sw\",\"kind\":\"switch\",\"bind\":\"active\",\"label\":\"Toggle\"}}\n",
        "{\"op\":\"set_node\",\"node\":{\"id\":\"label\",\"kind\":\"text\",\"value\":\"State: ${active}\"}}\n",
        "{\"op\":\"done\"}\n",
        "```\n",
    );
    vv_markdown().text(md)
}

#[test]
fn regression_ratex_math_updates_canvas_color_on_theme_toggle_without_resetting_genui() {
    use nsh_core::canvas::{CanvasOp, Paint};

    let mut harness = TestHarness::mount(Root::of::<MathAndGenUiRoot>());
    let inline_id = harness.find_test_id("math-inline").expect("inline math wrapper mounted");
    let block_id = harness.find_test_id("math-block").expect("block math wrapper mounted");
    assert!(harness.contains_text("State: false"));

    // Verify inline and block math formulas lay out with realistic non-zero dimensions
    // (inline must shrink-wrap to formula width rather than collapsing or stretching full-width).
    let inline_frame = harness.frames.get(&inline_id).copied().expect("inline math frame");
    assert!(
        inline_frame.size.width.0 > 20.0 && inline_frame.size.width.0 < 160.0,
        "inline math width should match formula size, got {:?}",
        inline_frame.size
    );
    assert!(
        inline_frame.size.height.0 > 10.0 && inline_frame.size.height.0 < 36.0,
        "inline math height should match line box, got {:?}",
        inline_frame.size
    );
    let block_frame = harness.frames.get(&block_id).copied().expect("block math frame");
    assert!(block_frame.size.height.0 > 20.0, "block math must have non-zero height: {:?}", block_frame.size);

    let canvas_fill_colors = |h: &TestHarness| -> Vec<u32> {
        h.canvases
            .values()
            .flat_map(|drawing| {
                drawing.ops.iter().filter_map(|op| match op {
                    CanvasOp::FillStyle(Paint::Color(c)) => Some(c.0),
                    _ => None,
                })
            })
            .collect()
    };

    // Light ink (#1c1917 -> 0x1c1917ff) vs Dark ink (#ecebe8 -> 0xecebe8ff).
    let light_ink_rgba: u32 = 0x1c19_17ff;
    let dark_ink_rgba: u32 = 0xeceb_e8ff;

    // 1. Light mode: both inline and block ratex canvases paint with light ink.
    assert_eq!(harness.canvases.len(), 2, "expected inline + block ratex math canvases");
    let light_fills = canvas_fill_colors(&harness);
    assert!(!light_fills.is_empty(), "ratex math canvases must emit fill colors");
    assert!(
        light_fills.iter().all(|&c| c == light_ink_rgba),
        "expected all math fills to match light ink 0x{light_ink_rgba:08x}, got {light_fills:08x?}"
    );

    // Mutate interactive GenUI switch state before toggling theme.
    let switch_id = harness.find_test_id("genui-switch-sw").expect("genui switch mounted");
    assert!(harness.press(switch_id));
    assert!(harness.contains_text("State: true"));

    // 2. Toggle Light -> Dark: both math canvases must repaint in dark ink, while GenUI keeps State: true.
    harness.set_dark(true);
    assert_eq!(harness.canvases.len(), 2, "expected 2 live math canvases after toggling to dark");
    let dark_fills = canvas_fill_colors(&harness);
    assert!(!dark_fills.is_empty());
    assert!(
        dark_fills.iter().all(|&c| c == dark_ink_rgba),
        "expected all math fills to switch to dark ink 0x{dark_ink_rgba:08x}, got {dark_fills:08x?}"
    );
    assert!(harness.contains_text("State: true"), "GenUI state must survive Light->Dark toggle");

    // 3. Toggle Dark -> Light: both math canvases must return to light ink, and GenUI still keeps State: true.
    harness.set_dark(false);
    assert_eq!(harness.canvases.len(), 2, "expected 2 live math canvases after toggling back to light");
    let restored_fills = canvas_fill_colors(&harness);
    assert!(!restored_fills.is_empty());
    assert!(
        restored_fills.iter().all(|&c| c == light_ink_rgba),
        "expected all math fills to return to light ink 0x{light_ink_rgba:08x}, got {restored_fills:08x?}"
    );
    assert!(harness.contains_text("State: true"), "GenUI state must survive Dark->Light toggle");
}

#[test]
fn doc_size_preset_establishes_editorial_heading_hierarchy_and_preserves_chat_presets() {
    for preset in [VvMarkdownSize::Sm, VvMarkdownSize::Base, VvMarkdownSize::Doc] {
        assert!(preset.h1_pt() > preset.h2_pt(), "{preset:?}: H1 must exceed H2");
        assert!(preset.h2_pt() > preset.h3_pt(), "{preset:?}: H2 must exceed H3");
        assert!(preset.h3_pt() > preset.h4_pt(), "{preset:?}: H3 must exceed H4");
        assert!(preset.h4_pt() >= preset.body_pt(), "{preset:?}: H4 must be >= body");
        assert!(preset.h4_pt() >= preset.h5_pt(), "{preset:?}: H4 must be >= H5");
        assert!(preset.h5_pt() >= preset.h6_pt(), "{preset:?}: H5 must be >= H6");
        assert!(preset.line_height_pt() > preset.body_pt(), "{preset:?}: line height > body");
        assert!(preset.h1_mt_pt() > 0.0 && preset.h2_mt_pt() > 0.0 && preset.h3_mt_pt() > 0.0);
        assert!(preset.paragraph_my_pt() > 0.0 && preset.list_item_my_pt() > 0.0);
    }

    assert_eq!(VvMarkdownSize::Base.body_pt(), 14.0);
    assert_eq!(VvMarkdownSize::Base.line_height_pt(), 23.0);
    assert_eq!(VvMarkdownSize::Base.h1_pt(), 19.0);
    assert_eq!(VvMarkdownSize::Base.h2_pt(), 16.5);
    assert_eq!(VvMarkdownSize::Base.h3_pt(), 14.5);

    assert_eq!(VvMarkdownSize::Sm.body_pt(), 13.0);
    assert!(VvMarkdownSize::Sm.line_height_pt() >= 20.0);
    assert!(VvMarkdownSize::Sm.h1_pt() >= 17.0);

    assert!(VvMarkdownSize::Doc.is_doc());
    assert!(!VvMarkdownSize::Base.is_doc());
    assert!(!VvMarkdownSize::Sm.is_doc());
    assert!(VvMarkdownSize::Doc.body_pt() > VvMarkdownSize::Base.body_pt());
    assert!(VvMarkdownSize::Doc.line_height_pt() > VvMarkdownSize::Base.line_height_pt());
    assert!(VvMarkdownSize::Doc.h1_pt() > VvMarkdownSize::Doc.h2_pt());
}

#[test]
fn resolve_markdown_image_src_handles_relative_file_absolute_remote_and_missing_paths() {
    let repo_root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..").canonicalize().expect("repo root canonical");
    let expected_farm = repo_root.join("docs/images/farm.png").canonicalize().expect("farm.png exists");
    let repo_root_str = repo_root.to_string_lossy();
    let docs_dir = repo_root.join("docs");
    let docs_dir_str = docs_dir.to_string_lossy();
    let subsystems_dir = repo_root.join("docs/subsystems");
    let subsystems_dir_str = subsystems_dir.to_string_lossy();

    // Repo-relative path (`docs/images/farm.png`) and query-stripped variant.
    assert_eq!(
        resolve_markdown_image_src("docs/images/farm.png", Some(&repo_root_str)),
        ResolvedMarkdownImage::LocalFile {
            path: expected_farm.clone(),
            uri: expected_farm.to_string_lossy().into_owned(),
        }
    );
    assert_eq!(
        resolve_markdown_image_src("./images/farm.png?raw=1", Some(&docs_dir_str)),
        ResolvedMarkdownImage::LocalFile {
            path: expected_farm.clone(),
            uri: expected_farm.to_string_lossy().into_owned(),
        }
    );
    assert_eq!(
        resolve_markdown_image_src("../images/farm.png", Some(&subsystems_dir_str)),
        ResolvedMarkdownImage::LocalFile {
            path: expected_farm.clone(),
            uri: expected_farm.to_string_lossy().into_owned(),
        }
    );

    // Absolute filesystem path and `file://` URI.
    let abs_str = expected_farm.to_string_lossy().into_owned();
    assert_eq!(
        resolve_markdown_image_src(&abs_str, None),
        ResolvedMarkdownImage::LocalFile {
            path: expected_farm.clone(),
            uri: abs_str.clone(),
        }
    );
    assert_eq!(
        resolve_markdown_image_src(&format!("file://{abs_str}"), None),
        ResolvedMarkdownImage::LocalFile {
            path: expected_farm.clone(),
            uri: abs_str,
        }
    );

    // Remote HTTP(S) & data URIs stay untouched as remote sources.
    assert_eq!(
        resolve_markdown_image_src("https://vibevalley.dev/banner.png", Some(&repo_root_str)),
        ResolvedMarkdownImage::Remote {
            uri: "https://vibevalley.dev/banner.png".to_owned(),
        }
    );
    assert_eq!(
        resolve_markdown_image_src("http://127.0.0.1:8790/img.png", None),
        ResolvedMarkdownImage::Remote {
            uri: "http://127.0.0.1:8790/img.png".to_owned(),
        }
    );
    assert_eq!(
        resolve_markdown_image_src("data:image/png;base64,AAAA", None),
        ResolvedMarkdownImage::Remote {
            uri: "data:image/png;base64,AAAA".to_owned(),
        }
    );

    // Missing file and relative path without base_dir both yield Missing explicitly.
    assert_eq!(
        resolve_markdown_image_src("docs/images/nonexistent.png", Some(&repo_root_str)),
        ResolvedMarkdownImage::Missing {
            raw: "docs/images/nonexistent.png".to_owned(),
        }
    );
    assert_eq!(
        resolve_markdown_image_src("docs/images/farm.png", None),
        ResolvedMarkdownImage::Missing {
            raw: "docs/images/farm.png".to_owned(),
        }
    );

    // Local PNG header probe reads natural dimensions synchronously.
    let dims = read_local_image_dimensions(&expected_farm).expect("PNG dimensions readable");
    assert_eq!(dims, (1440.0, 900.0));
}

#[test]
fn real_readme_parses_html_h1_images_alerts_table_and_mermaid_cleanly() {
    let repo_root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..").canonicalize().expect("repo root canonical");
    let readme = std::fs::read_to_string(repo_root.join("README.md")).expect("README.md readable");
    let doc = parse_vv_markdown(&readme, false, false);

    // `<h1 align="center">VibeValley · 码农场物语</h1>` must become a Level-1 Heading block.
    assert!(
        matches!(doc.blocks.first(), Some(Block::Heading { level: 1, .. })),
        "expected README HTML <h1> to parse as Block::Heading level 1, got {:?}",
        doc.blocks.first()
    );

    let mut image_srcs = Vec::new();
    let mut alerts = Vec::new();
    let mut has_table = false;
    let mut has_mermaid = false;
    for block in &doc.blocks {
        match block {
            Block::Paragraph { content } => {
                for inline in content {
                    if let Inline::Image(img) = inline {
                        image_srcs.push(img.src.clone());
                    }
                }
            }
            Block::Blockquote { alert: Some(kind), .. } => alerts.push(*kind),
            Block::Table(table) => {
                has_table = table.columns() == 2 && !table.rows.is_empty();
            }
            Block::Custom(node) if CustomNodeKind::parse(&node.name) == Some(CustomNodeKind::Mermaid) => {
                has_mermaid = true;
            }
            _ => {}
        }
    }

    assert!(image_srcs.contains(&"docs/images/farm.png".to_owned()));
    assert!(image_srcs.contains(&"docs/images/map.png".to_owned()));
    assert!(alerts.contains(&Alert::Warning));
    assert!(alerts.contains(&Alert::Note));
    assert!(has_table);
    assert!(has_mermaid);

    let root_str = repo_root.to_string_lossy();
    for src in &image_srcs {
        assert!(
            matches!(resolve_markdown_image_src(src, Some(&root_str)), ResolvedMarkdownImage::LocalFile { .. }),
            "expected README image {src} to resolve locally"
        );
    }
}

#[component]
fn DocPreviewWithImagesRoot() -> impl IntoElement {
    let repo_root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..").canonicalize().expect("repo root canonical");
    let base_dir = SharedString::from(repo_root.to_string_lossy().into_owned());
    let md = concat!(
        "<h1 align=\"center\">VibeValley</h1>\n\n",
        "![Farm screenshot](docs/images/farm.png)\n\n",
        "![Missing graphic](docs/images/missing-preview.png)\n",
    );

    vv_markdown().text(md).size(VvMarkdownSize::Doc).base_dir(Some(base_dir))
}

#[test]
fn doc_preview_mounts_relative_image_with_nonzero_aspect_ratio_and_missing_fallback() {
    let harness = TestHarness::mount(Root::of::<DocPreviewWithImagesRoot>());

    assert!(harness.contains_text("VibeValley"));
    assert!(harness.has_view_kind(ViewKind::Image));

    // Resolved local relative PNG mounts with non-zero proportional frame + caption.
    let img_id = harness.find_test_id("vv-markdown-image").expect("resolved local image mounted");
    let img_frame = harness.frames.get(&img_id).copied().expect("resolved image frame");
    assert!(
        img_frame.size.width.0 > 100.0 && img_frame.size.height.0 > 60.0,
        "resolved local image must lay out with non-zero dimensions, got {:?}",
        img_frame.size
    );
    let rendered_aspect = img_frame.size.width.0 / img_frame.size.height.0;
    assert!(
        (rendered_aspect - (1440.0 / 900.0)).abs() < 0.08,
        "expected 16:10 aspect ratio (~1.6), got {rendered_aspect} ({:?})",
        img_frame.size
    );
    assert!(harness.find_test_id("vv-image-caption").is_some());
    assert!(harness.contains_text("Farm screenshot"));

    // Unresolvable image mounts clean fallback badge showing alt + path.
    assert!(harness.find_test_id("vv-image-missing").is_some());
    assert!(harness.contains_text("Missing graphic"));
    assert!(harness.contains_text("docs/images/missing-preview.png"));
}

#[test]
fn native_markdown_root_mounts_and_updates_without_quickjs() {
    let native = native_markdown_root(
        NativeMarkdownDoc {
            text: "# Initial Title\n\nInitial body copy.".to_string(),
            base_dir: None,
        },
        None,
    );
    let mut harness = TestHarness::mount(native.root);
    assert!(harness.contains_text("Initial Title"));
    assert!(harness.contains_text("Initial body copy."));

    native
        .doc_tx
        .send(NativeMarkdownDoc {
            text: "# Reloaded Heading\n\nUpdated from watcher.".to_string(),
            base_dir: None,
        })
        .expect("send updated markdown doc");

    let updated = harness.wait_until(Duration::from_secs(2), |h| h.contains_text("Reloaded Heading"));
    assert!(updated, "native markdown root should reactively update on doc_tx");
    assert!(harness.contains_text("Updated from watcher."));
}

#[test]
fn repeated_issue_reference_renders_full_chip_once_then_compact() {
    #[component]
    fn RepeatedIssueWithDirRoot() -> impl IntoElement {
        let issue: vibevalley_protocol::Issue = serde_json::from_value(serde_json::json!({
            "id": "i5", "number": 5, "title": "Implement Refresh Token", "description": "", "status": "in_progress",
            "mandate": { "strength": "explicit", "maxBotReviewRounds": 0, "autoSubmitPr": false },
            "moves": [], "priority": "medium", "deliver": "change", "criteria": [], "checks": [], "questions": [], "findings": [],
            "assignments": [], "blockedBy": [], "createdAt": 0, "stage": { "state": "working", "acts": [] }, "bodyNoteId": "note_i5", "seq": 1
        }))
        .expect("valid issue");
        let rev = vibevalley_rich::issue_chip::set_directory(&[issue]);
        vv_markdown()
            .text("First #5 and second #5 in the same message.".to_string())
            .issue_revision(rev)
    }

    let harness = TestHarness::mount(Root::of::<RepeatedIssueWithDirRoot>());
    assert!(harness.contains_text("#5 Implement Refresh…"));
    let chips = harness.find_all_test_ids("vv-issue");
    assert_eq!(chips.len(), 2, "expected both #5 references to mount as vv-issue");
}

#[test]
fn diagram_hover_overlay_aligns_with_scaled_image_and_clamps_tooltip() {
    let _guard = DIAGRAM_CACHE_TEST_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    const SRC: &str = r#"flowchart LR
  subgraph Before["Before（工单 UI 强耦合 Git 与重拆单）"]
    IP1["IssuesPage"] --> CD["CloseDialog (879L) + closeFlow (414L)"]
    CD --> CH["model/changes.ts + issue.diff.get + issue.review"]
    IP1 --> IDV1["IssueDetailView"]
    IDV1 --> FD["FamilyDetail (455L DAG)"]
    IDV1 --> ID1["IssueDetail + ConflictFiles + failed-project-check"]
  end

  subgraph After["After（边界清晰：工单仅追踪状态、卡点与只读事实）"]
    IP2["IssuesPage + Pulse Radar + Active Filters"] -->|"直接状态流转 + 5s Undo"| SM["sendMove(done/canceled)"]
    IP2 --> RD["ReopenDialog (45L)"]
    IP2 --> CV["CardView / IssueList + cardLivePulse 原地解卡"]
    IP2 --> IDV2["IssueDetailView"]
    IDV2 --> ID2["IssueDetail + Live Status Hero + 只读事实"]
    IDV2 --> TD["TodoDetail + SubIssuesSection"]
    CV -->|"一键直达现场"| RUN["/runs?session=..."]
  end"#;

    let rendered = vibevalley_rich::render_diagram(SRC, false).expect("render diagram");
    assert!(rendered.width > 900.0 && rendered.height > 600.0, "expected wide tall diagram");

    #[component]
    fn ScaledDiagramRoot() -> impl IntoElement {
        view().w(px(720.0)).child(vibevalley_rich::vv_diagram().source(SRC).interactive(true))
    }

    let mut harness = TestHarness::mount_with_size(Root::of::<ScaledDiagramRoot>(), Size::new(px(760.0), px(700.0)));
    assert!(harness.wait_until(Duration::from_secs(5), |h| h.find_test_id("diagram-image").is_some()));

    let img_id = harness.find_test_id("diagram-image").expect("diagram-image");
    let canvas_id = harness.find_test_id("diagram-canvas").expect("diagram-canvas");
    let preview_id = harness.find_test_id("diagram-preview").expect("diagram-preview");

    let img_frame = harness.frames.get(&img_id).expect("image frame");
    let canvas_frame = harness.frames.get(&canvas_id).expect("canvas frame");
    let preview_frame = harness.frames.get(&preview_id).expect("preview frame");

    // Canvas wrapper and painted SVG image must share the exact scaled dimensions.
    assert!(
        (canvas_frame.size.width.0 - img_frame.size.width.0).abs() <= 1.0,
        "canvas width {:?} must match image width {:?}",
        canvas_frame.size,
        img_frame.size
    );
    assert!(
        (canvas_frame.size.height.0 - img_frame.size.height.0).abs() <= 1.0,
        "canvas height {:?} must match image height {:?} (not unscaled intrinsic height {})",
        canvas_frame.size,
        img_frame.size,
        rendered.height
    );
    let expected_aspect = rendered.width / rendered.height;
    let actual_aspect = canvas_frame.size.width.0 / canvas_frame.size.height.0;
    assert!(
        (actual_aspect - expected_aspect).abs() < 0.02,
        "scaled canvas aspect {actual_aspect:.4} drifted from intrinsic {expected_aspect:.4}"
    );
    assert!(
        (preview_frame.size.height.0 - (canvas_frame.size.height.0 + 20.0)).abs() <= 2.0,
        "preview body height {} should wrap scaled canvas {} + 20pt padding",
        preview_frame.size.height.0,
        canvas_frame.size.height.0
    );

    // Deliver Taffy's layout frame to `on_layout` (mirrors the desktop host commit loop).
    let canvas_frame_val = *canvas_frame;
    assert!(
        harness
            .core
            .component_event(canvas_id, nsh_core::EventKind::Layout, &nsh_core::EventPayload::Layout(canvas_frame_val),)
    );
    harness.commit();

    // Move mouse over the scaled center of node CD (`CloseDialog`) and verify hover highlight alignment.
    let lw = canvas_frame_val.size.width.0;
    let lh = canvas_frame_val.size.height.0;
    let cd = rendered.hit_map.nodes.iter().find(|n| n.id == "CD").expect("CD node");
    let ip1 = rendered.hit_map.nodes.iter().find(|n| n.id == "IP1").expect("IP1 upstream node");
    let hover_x = ((cd.x + cd.w * 0.5) as f32) * lw;
    let hover_y = ((cd.y + cd.h * 0.5) as f32) * lh;

    assert!(harness.core.component_event(
        canvas_id,
        nsh_core::EventKind::MouseMove,
        &nsh_core::EventPayload::Mouse(nsh_core::MouseEvent::new(
            point(px(hover_x), px(hover_y)),
            point(px(hover_x), px(hover_y)),
            nsh_core::keymap::Modifiers::default(),
            None,
        )),
    ));
    harness.commit();

    let hover_id = harness.find_test_id("diagram-hover-node").expect("diagram-hover-node");
    let hover_frame = harness.frames.get(&hover_id).expect("hover frame");
    let expected_cd_x = ((cd.x as f32) * lw - 2.0).max(0.0);
    let expected_cd_y = ((cd.y as f32) * lh - 2.0).max(0.0);
    let expected_cd_w = (cd.w as f32) * lw + 4.0;
    let expected_cd_h = (cd.h as f32) * lh + 4.0;
    assert!(
        (hover_frame.origin.x.0 - expected_cd_x).abs() <= 1.5 && (hover_frame.origin.y.0 - expected_cd_y).abs() <= 1.5,
        "hover box origin {:?} drifted from expected ({expected_cd_x:.1}, {expected_cd_y:.1})",
        hover_frame.origin
    );
    assert!(
        (hover_frame.size.width.0 - expected_cd_w).abs() <= 1.5 && (hover_frame.size.height.0 - expected_cd_h).abs() <= 1.5,
        "hover box size {:?} drifted from expected ({expected_cd_w:.1}, {expected_cd_h:.1})",
        hover_frame.size
    );

    let up_id = harness.find_test_id("diagram-upstream-node").expect("diagram-upstream-node");
    let up_frame = harness.frames.get(&up_id).expect("upstream frame");
    let expected_ip1_y = ((ip1.y as f32) * lh - 2.0).max(0.0);
    let expected_ip1_h = (ip1.h as f32) * lh + 4.0;
    assert!(
        (up_frame.origin.y.0 - expected_ip1_y).abs() <= 1.5 && (up_frame.size.height.0 - expected_ip1_h).abs() <= 1.5,
        "upstream node vertical frame ({}, {}) drifted from expected ({expected_ip1_y:.1}, {expected_ip1_h:.1})",
        up_frame.origin.y.0,
        up_frame.size.height.0
    );

    let tip_id = harness.find_test_id("diagram-hover-tooltip").expect("diagram-hover-tooltip");
    let tip_frame = harness.frames.get(&tip_id).expect("tooltip frame");
    assert!(
        tip_frame.origin.x.0 >= 3.0 && tip_frame.origin.x.0 + tip_frame.size.width.0 <= lw - 3.0,
        "tooltip horizontal frame {:?} should stay within canvas width {lw}",
        tip_frame
    );
    assert!(
        tip_frame.origin.y.0 >= 3.0 && tip_frame.origin.y.0 + tip_frame.size.height.0 <= 268.0,
        "tooltip vertical frame {:?} should stay within visible interactive preview height",
        tip_frame
    );
}

#[test]
fn diagram_does_not_stretch_small_graph_beyond_intrinsic_width() {
    let _guard = DIAGRAM_CACHE_TEST_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    const SMALL_SRC: &str = "flowchart LR\n  A[Start] --> B[End]";
    let rendered = vibevalley_rich::render_diagram(SMALL_SRC, false).expect("render small diagram");

    #[component]
    fn WideContainerSmallDiagramRoot() -> impl IntoElement {
        view().w(px(800.0)).child(vibevalley_rich::vv_diagram().source(SMALL_SRC).interactive(true))
    }

    let mut harness = TestHarness::mount_with_size(Root::of::<WideContainerSmallDiagramRoot>(), Size::new(px(840.0), px(500.0)));
    assert!(harness.wait_until(Duration::from_secs(5), |h| h.find_test_id("diagram-canvas").is_some()));

    let canvas_id = harness.find_test_id("diagram-canvas").expect("diagram-canvas");
    let img_id = harness.find_test_id("diagram-image").expect("diagram-image");
    let canvas_frame = harness.frames.get(&canvas_id).expect("canvas frame");
    let img_frame = harness.frames.get(&img_id).expect("image frame");

    assert!(
        (canvas_frame.size.width.0 - rendered.width).abs() <= 1.5 && (canvas_frame.size.height.0 - rendered.height).abs() <= 1.5,
        "small diagram {:?} should keep intrinsic size ({}, {})",
        canvas_frame.size,
        rendered.width,
        rendered.height
    );
    assert_eq!(canvas_frame.size, img_frame.size);
}

#[test]
fn file_link_mounts_with_tooltip_overlay_and_forwards_link_press() {
    static PRESSED: std::sync::Mutex<Vec<String>> = std::sync::Mutex::new(Vec::new());
    PRESSED.lock().unwrap_or_else(|p| p.into_inner()).clear();

    #[component]
    fn FileLinkTestRoot() -> impl IntoElement {
        view().w(px(600.0)).child(
            vv_markdown()
                .text("Check [preview.png](file:///tmp/preview.png) and bare file:///tmp/notes.rs#L12-L18.")
                .on_link_press(move |ev: &VvLinkPressEvent| {
                    PRESSED.lock().unwrap_or_else(|p| p.into_inner()).push(ev.url.to_string());
                }),
        )
    }

    let mut harness = TestHarness::mount_with_size(Root::of::<FileLinkTestRoot>(), Size::new(px(640.0), px(320.0)));
    harness.commit();

    let file_link_id = harness.find_test_id("vv-file-link").expect("mounted vv-file-link element");
    harness.press(file_link_id);
    harness.commit();

    let clicks = PRESSED.lock().unwrap_or_else(|p| p.into_inner()).clone();
    assert_eq!(clicks, vec!["file:///tmp/preview.png".to_owned()]);
}
