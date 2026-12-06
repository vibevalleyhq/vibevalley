//! Canonical starter directory builder for all 4 [`NoteType`] primitives
//! (`doc`, `base`, `canvas`, `media`).

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    AcceptancePreset, BaseCellValue, BaseColumn, BaseColumnConstraints, BaseColumnKind, BaseDecoration, BaseGalleryAspectRatio, BaseGalleryCardSize,
    BaseGalleryConfig, BaseGalleryFit, BaseRow, BaseSelectOption, BaseSheet, BaseTemplateKind, BaseViewConfig, BaseViewKind, BlockKind, DocBlock, JsNumber,
    NoteType,
};

use crate::acceptance::acceptance_base_document;
use crate::base::{BaseDocument, ensure_primary_column, serialize_base_document};
use crate::doc::{DocDocument, markdown_to_blocks, serialize_doc_document};
use crate::manifest::{NoteManifest, default_manifest, serialize_manifest, type_spec};
use crate::path::MANIFEST_FILE;

/// One initial file written when creating a note directory.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct StarterFile {
    pub path: String,
    pub mime: String,
    pub content: String,
}

/// Complete starter directory layout (`manifest.json` + directories + `structure/*` files).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct StarterDirectory {
    pub manifest: NoteManifest,
    pub dirs: Vec<String>,
    pub files: Vec<StarterFile>,
}

fn json_file(path: &str, value: Value) -> StarterFile {
    let mut content = serde_json::to_string_pretty(&value).expect("starter json serializes");
    content.push('\n');
    StarterFile {
        path: path.to_owned(),
        mime: "application/json".to_owned(),
        content,
    }
}

fn clean_title(title: &str, fallback: &str) -> String {
    let trimmed = title.trim();
    if trimmed.is_empty() { fallback.to_owned() } else { trimmed.to_owned() }
}

/// Returns the initial `structure/*` starter files for `note_type`.
pub fn starter_files_for_type(note_type: NoteType, title: &str) -> Vec<StarterFile> {
    match note_type {
        NoteType::Doc => {
            let label = clean_title(title, "Untitled Doc");
            let doc = DocDocument {
                version: 1,
                blocks: vec![
                    DocBlock {
                        id: "b1".to_owned(),
                        kind: BlockKind::Heading { level: 1, text: label },
                        collapsed: None,
                        children: None,
                    },
                    DocBlock {
                        id: "b2".to_owned(),
                        kind: BlockKind::Prose { text: String::new() },
                        collapsed: None,
                        children: None,
                    },
                ],
            };
            vec![StarterFile {
                path: "structure/doc.json".to_owned(),
                mime: "application/json".to_owned(),
                content: serialize_doc_document(&doc).expect("starter doc serializes"),
            }]
        }
        NoteType::Base => {
            let doc = base_document_for_template(BaseTemplateKind::Blank, title);
            vec![StarterFile {
                path: "structure/base.json".to_owned(),
                mime: "application/json".to_owned(),
                content: serialize_base_document(&doc).expect("starter base serializes"),
            }]
        }
        NoteType::Canvas => {
            let label = clean_title(title, "Untitled Canvas");
            vec![json_file(
                "structure/board.json",
                json!({
                    "version": 1,
                    "grid": "architectural",
                    "theme": "warm",
                    "viewport": { "x": 0, "y": 0, "zoom": 1 },
                    "elements": {
                        "t1": {
                            "id": "t1",
                            "type": "text",
                            "variant": "title",
                            "x": 80,
                            "y": 40,
                            "w": 640,
                            "h": 54,
                            "label": label
                        }
                    }
                }),
            )]
        }
        NoteType::Media => {
            let label = clean_title(title, "Untitled Media");
            vec![json_file(
                "structure/media.json",
                json!({
                    "version": 1,
                    "title": label,
                    "mediaKind": "audio",
                    "caption": "",
                    "durationSec": null,
                    "posterAsset": null,
                    "items": []
                }),
            )]
        }
    }
}

fn base_col(id: &str, name: &str, kind: BaseColumnKind, width: u32) -> BaseColumn {
    BaseColumn {
        id: id.to_owned(),
        name: name.to_owned(),
        kind,
        options: None,
        agent_config: None,
        formula: None,
        width: Some(width),
        is_primary: None,
        description: None,
        default_value: None,
        constraints: None,
        frozen: None,
    }
}

fn primary_col(id: &str, name: &str, width: u32) -> BaseColumn {
    BaseColumn {
        is_primary: Some(true),
        frozen: Some(true),
        constraints: Some(BaseColumnConstraints {
            required: Some(true),
            ..Default::default()
        }),
        ..base_col(id, name, BaseColumnKind::Text, width)
    }
}

fn opt(value: &str, label: &str, color: &str) -> BaseSelectOption {
    BaseSelectOption {
        value: value.to_owned(),
        label: Some(label.to_owned()),
        color: Some(color.to_owned()),
    }
}

fn txt(v: impl Into<String>) -> BaseCellValue {
    BaseCellValue::Text { value: v.into() }
}

fn num(v: f64) -> BaseCellValue {
    BaseCellValue::Number { value: JsNumber(v) }
}

fn prog(current: f64, total: Option<f64>) -> BaseCellValue {
    BaseCellValue::Progress {
        current: JsNumber(current),
        total: total.map(JsNumber),
    }
}

fn strs(items: &[&str]) -> BaseCellValue {
    BaseCellValue::Strings {
        items: items.iter().map(|s| (*s).to_owned()).collect(),
    }
}

fn make_row(id: &str, ts: i64, entries: Vec<(&str, BaseCellValue)>) -> BaseRow {
    BaseRow {
        id: id.to_owned(),
        cells: entries.into_iter().map(|(k, v)| (k.to_owned(), v)).collect(),
        note_id: String::new(),
        annotation_ref: None,
        created_at: ts,
        updated_at: ts,
    }
}

fn make_view(id: &str, name: impl Into<String>, kind: BaseViewKind) -> BaseViewConfig {
    BaseViewConfig {
        id: id.to_owned(),
        name: name.into(),
        kind,
        ..Default::default()
    }
}

fn make_doc(name: String, columns: Vec<BaseColumn>, rows: Vec<BaseRow>, views: Vec<BaseViewConfig>, decoration: Option<BaseDecoration>) -> BaseDocument {
    BaseDocument {
        version: 1,
        sheets: vec![BaseSheet {
            id: "sheet1".to_owned(),
            name,
            columns,
            rows,
            views,
            decoration,
        }],
    }
}

fn make_decoration(cover: &str, focal_y: f64, icon: &str, accent: &str, subtitle: &str) -> Option<BaseDecoration> {
    Some(BaseDecoration {
        cover_asset: Some(cover.to_owned()),
        cover_focal_y: Some(JsNumber(focal_y)),
        icon: Some(icon.to_owned()),
        accent: Some(accent.to_owned()),
        subtitle: Some(subtitle.to_owned()),
    })
}

/// Builds a rich starter [`BaseDocument`] for one of the 5 [`BaseTemplateKind`] presets.
pub fn base_document_for_template(template: BaseTemplateKind, title: &str) -> BaseDocument {
    use BaseColumnKind as K;
    let strict = || {
        Some(BaseColumnConstraints {
            strict_options: Some(true),
            ..Default::default()
        })
    };
    let mut doc = match template {
        BaseTemplateKind::Blank => {
            let label = clean_title(title, &t("server.base.starter.untitled", &[]));
            let first = t("server.base.starter.firstRow", &[("label", label.clone().into())]);
            make_doc(
                label,
                vec![
                    BaseColumn {
                        is_primary: Some(true),
                        ..base_col("c_title", &t("server.base.starter.title", &[]), K::Text, 260)
                    },
                    BaseColumn {
                        options: Some(vec![
                            opt("todo", &t("server.base.starter.todo", &[]), "stone"),
                            opt("doing", &t("server.base.starter.doing", &[]), "amber"),
                            opt("done", &t("server.base.starter.done", &[]), "green"),
                        ]),
                        ..base_col("c_status", &t("server.base.starter.status", &[]), K::Select, 140)
                    },
                    base_col("c_issue", &t("server.base.starter.issue", &[]), K::IssueRef, 140),
                ],
                vec![make_row("r1", 0, vec![("c_title", txt(first)), ("c_status", txt("todo"))])],
                vec![
                    make_view("v_table", t("server.base.starter.table", &[]), BaseViewKind::Table),
                    BaseViewConfig {
                        group_by: Some("c_status".to_owned()),
                        ..make_view("v_board", "Board", BaseViewKind::Board)
                    },
                ],
                None,
            )
        }
        BaseTemplateKind::BookShelf => make_doc(
            clean_title(title, "Personal Bookshelf"),
            vec![
                primary_col("c_title", "书名", 250),
                base_col("c_author", "作者", K::Text, 150),
                base_col("c_cover", "封面", K::Media, 110),
                BaseColumn {
                    options: Some(vec![
                        opt("want", "想读", "stone"),
                        opt("reading", "在读", "amber"),
                        opt("finished", "已读", "green"),
                        opt("dropped", "搁置", "red"),
                    ]),
                    constraints: strict(),
                    ..base_col("c_status", "状态", K::Select, 110)
                },
                BaseColumn {
                    constraints: Some(BaseColumnConstraints {
                        rating_max: Some(5),
                        ..Default::default()
                    }),
                    ..base_col("c_rating", "评分", K::Rating, 120)
                },
                base_col("c_progress", "阅读进度", K::Progress, 150),
                BaseColumn {
                    options: Some(vec![
                        opt("systems", "Systems", "blue"),
                        opt("design", "Design", "amber"),
                        opt("fiction", "Fiction", "green"),
                        opt("history", "History", "stone"),
                    ]),
                    constraints: Some(BaseColumnConstraints {
                        allow_create_option: Some(true),
                        ..Default::default()
                    }),
                    ..base_col("c_tags", "标签", K::MultiSelect, 150)
                },
                base_col("c_link", "豆瓣 / 链接", K::Url, 190),
                base_col("c_read_at", "日期", K::Date, 130),
            ],
            vec![
                make_row(
                    "r1",
                    1,
                    vec![
                        ("c_title", txt("Designing Data-Intensive Applications")),
                        ("c_author", txt("Martin Kleppmann")),
                        ("c_status", txt("reading")),
                        ("c_rating", num(5.0)),
                        ("c_progress", prog(340.0, Some(610.0))),
                        ("c_tags", strs(&["systems"])),
                        ("c_link", txt("https://dataintensive.net")),
                        ("c_read_at", txt("2026-11-10")),
                    ],
                ),
                make_row(
                    "r2",
                    2,
                    vec![
                        ("c_title", txt("The Design of Everyday Things")),
                        ("c_author", txt("Don Norman")),
                        ("c_status", txt("finished")),
                        ("c_rating", num(5.0)),
                        ("c_progress", prog(368.0, Some(368.0))),
                        ("c_tags", strs(&["design"])),
                        ("c_link", txt("https://book.douban.com/subject/26430183/")),
                        ("c_read_at", txt("2026-10-18")),
                    ],
                ),
            ],
            vec![
                BaseViewConfig {
                    gallery: Some(BaseGalleryConfig {
                        cover_column_id: Some("c_cover".to_owned()),
                        aspect_ratio: Some(BaseGalleryAspectRatio::Portrait2x3),
                        fit: Some(BaseGalleryFit::Cover),
                        card_size: Some(BaseGalleryCardSize::Md),
                        visible_columns: Some(["c_author", "c_rating", "c_progress", "c_status"].map(str::to_owned).to_vec()),
                        show_subtitle: Some(true),
                    }),
                    ..make_view("v_gallery", "书架", BaseViewKind::Gallery)
                },
                make_view("v_table", "书目表", BaseViewKind::Table),
                BaseViewConfig {
                    group_by: Some("c_status".to_owned()),
                    ..make_view("v_board", "按阅读状态", BaseViewKind::Board)
                },
            ],
            make_decoration(
                "preset:morning",
                0.45,
                "notes",
                "wheat",
                "Curated personal bookshelf — covers, reading progress, ratings & row notes",
            ),
        ),
        BaseTemplateKind::GameLibrary => make_doc(
            clean_title(title, "Game Collection"),
            vec![
                primary_col("c_title", "游戏名", 240),
                base_col("c_cover", "封面胶囊", K::Media, 120),
                BaseColumn {
                    options: Some(vec![
                        opt("pc", "PC / Steam", "blue"),
                        opt("switch", "Switch", "red"),
                        opt("ps5", "PS5", "stone"),
                        opt("mac", "macOS", "green"),
                    ]),
                    constraints: strict(),
                    ..base_col("c_platform", "平台", K::Select, 130)
                },
                BaseColumn {
                    options: Some(vec![
                        opt("backlog", "待玩", "stone"),
                        opt("playing", "游玩中", "amber"),
                        opt("completed", "已通关", "green"),
                        opt("plat", "全成就", "wheat"),
                    ]),
                    constraints: strict(),
                    ..base_col("c_status", "状态", K::Select, 120)
                },
                BaseColumn {
                    constraints: Some(BaseColumnConstraints {
                        rating_max: Some(5),
                        ..Default::default()
                    }),
                    ..base_col("c_rating", "评分", K::Rating, 120)
                },
                base_col("c_progress", "完成度", K::Progress, 150),
                BaseColumn {
                    constraints: Some(BaseColumnConstraints {
                        min: Some(JsNumber(0.0)),
                        ..Default::default()
                    }),
                    ..base_col("c_hours", "时长 (h)", K::Number, 100)
                },
                base_col("c_store", "Steam 商店", K::Url, 200),
            ],
            vec![
                make_row(
                    "r1",
                    1,
                    vec![
                        ("c_title", txt("Hollow Knight")),
                        ("c_platform", txt("pc")),
                        ("c_status", txt("completed")),
                        ("c_rating", num(5.0)),
                        ("c_progress", prog(100.0, Some(100.0))),
                        ("c_hours", num(48.0)),
                        ("c_store", txt("https://store.steampowered.com/app/367520/")),
                    ],
                ),
                make_row(
                    "r2",
                    2,
                    vec![
                        ("c_title", txt("Balatro")),
                        ("c_platform", txt("switch")),
                        ("c_status", txt("playing")),
                        ("c_rating", num(5.0)),
                        ("c_progress", prog(65.0, Some(100.0))),
                        ("c_hours", num(32.0)),
                        ("c_store", txt("https://store.steampowered.com/app/2379780/")),
                    ],
                ),
            ],
            vec![
                BaseViewConfig {
                    gallery: Some(BaseGalleryConfig {
                        cover_column_id: Some("c_cover".to_owned()),
                        aspect_ratio: Some(BaseGalleryAspectRatio::Landscape16x9),
                        fit: Some(BaseGalleryFit::Cover),
                        card_size: Some(BaseGalleryCardSize::Md),
                        visible_columns: Some(["c_platform", "c_rating", "c_progress", "c_hours"].map(str::to_owned).to_vec()),
                        show_subtitle: Some(true),
                    }),
                    ..make_view("v_gallery", "游戏墙", BaseViewKind::Gallery)
                },
                make_view("v_table", "清单", BaseViewKind::Table),
                BaseViewConfig {
                    group_by: Some("c_status".to_owned()),
                    ..make_view("v_board", "按游玩进度", BaseViewKind::Board)
                },
            ],
            make_decoration(
                "preset:evening",
                0.5,
                "farm",
                "water",
                "16:9 wide game capsules, platforms, playtime & Steam store links",
            ),
        ),
        BaseTemplateKind::Watchlist => make_doc(
            clean_title(title, "Watchlist"),
            vec![
                primary_col("c_title", "片名", 240),
                base_col("c_poster", "海报", K::Media, 110),
                BaseColumn {
                    options: Some(vec![
                        opt("film", "Film", "berry"),
                        opt("series", "Series", "blue"),
                        opt("talk", "Talk", "amber"),
                    ]),
                    ..base_col("c_kind", "类别", K::Select, 110)
                },
                BaseColumn {
                    options: Some(vec![
                        opt("queue", "想看", "stone"),
                        opt("watching", "在看", "amber"),
                        opt("watched", "已看", "green"),
                    ]),
                    ..base_col("c_status", "状态", K::Select, 110)
                },
                base_col("c_rating", "评分", K::Rating, 120),
                base_col("c_progress", "进度", K::Progress, 140),
                base_col("c_url", "链接", K::Url, 180),
            ],
            vec![make_row(
                "r1",
                1,
                vec![
                    ("c_title", txt("Spirited Away")),
                    ("c_kind", txt("film")),
                    ("c_status", txt("watched")),
                    ("c_rating", num(5.0)),
                    ("c_progress", prog(100.0, None)),
                    ("c_url", txt("https://movie.douban.com/subject/1291561/")),
                ],
            )],
            vec![
                BaseViewConfig {
                    gallery: Some(BaseGalleryConfig {
                        cover_column_id: Some("c_poster".to_owned()),
                        aspect_ratio: Some(BaseGalleryAspectRatio::Portrait2x3),
                        fit: Some(BaseGalleryFit::Cover),
                        card_size: Some(BaseGalleryCardSize::Md),
                        show_subtitle: Some(true),
                        ..Default::default()
                    }),
                    ..make_view("v_gallery", "海报墙", BaseViewKind::Gallery)
                },
                make_view("v_table", "片单", BaseViewKind::Table),
            ],
            make_decoration("preset:night", 0.45, "video", "berry", "Curated films, series & talks watchlist"),
        ),
        BaseTemplateKind::Acceptance => acceptance_base_document(AcceptancePreset::General, &[], None, 0),
        BaseTemplateKind::UiReview => acceptance_base_document(AcceptancePreset::UiReview, &[], None, 0),
    };
    for sheet in &mut doc.sheets {
        ensure_primary_column(sheet);
    }
    doc
}

/// The entry file of a `note_type` note seeded from Markdown (a channel message saved as a note): a doc's blocks, a base
/// with one row holding the title and the text, a canvas with a title and a sticky, a media note with the text as
/// its caption.
pub fn markdown_entry_content(note_type: NoteType, title: &str, markdown: &str) -> String {
    let label = clean_title(title, type_spec(note_type).slug);
    match note_type {
        NoteType::Doc => serialize_doc_document(&DocDocument {
            version: 1,
            blocks: markdown_to_blocks(markdown),
        })
        .expect("markdown doc serializes"),
        NoteType::Base => {
            let mut doc = make_doc(
                label.clone(),
                vec![
                    base_col("c_title", &t("server.base.starter.title", &[]), BaseColumnKind::Text, 240),
                    base_col("c_notes", &t("server.base.starter.notes", &[]), BaseColumnKind::Text, 360),
                ],
                vec![make_row("r1", 0, vec![("c_title", txt(label)), ("c_notes", txt(markdown))])],
                vec![make_view("v_table", t("server.base.starter.table", &[]), BaseViewKind::Table)],
                None,
            );
            ensure_primary_column(&mut doc.sheets[0]);
            serialize_base_document(&doc).expect("markdown base serializes")
        }
        NoteType::Canvas => {
            json_file(
                "structure/board.json",
                json!({
                    "version": 1,
                    "grid": "architectural",
                    "theme": "warm",
                    "viewport": { "x": 0, "y": 0, "zoom": 1 },
                    "elements": {
                        "t1": { "id": "t1", "type": "text", "variant": "title", "x": 80, "y": 40, "w": 640, "h": 54, "label": label },
                        "c1": { "id": "c1", "type": "shape", "shape": "sticky", "x": 80, "y": 120, "w": 420, "h": 220, "title": label, "body": markdown }
                    }
                }),
            )
            .content
        }
        NoteType::Media => {
            json_file(
                "structure/media.json",
                json!({
                    "version": 1,
                    "title": label,
                    "mediaKind": "audio",
                    "caption": markdown,
                    "durationSec": null,
                    "posterAsset": null,
                    "items": []
                }),
            )
            .content
        }
    }
}

/// Builds the complete starter directory (`manifest.json`, directories, and `structure/*` files)
/// for a new note of `note_type`.
pub fn starter_directory(id: &str, note_type: NoteType, title: &str) -> StarterDirectory {
    let spec = type_spec(note_type);
    let label = clean_title(title, spec.slug);
    let structure_files = starter_files_for_type(note_type, &label);
    let mut manifest = default_manifest(id, note_type, &label);
    manifest.files = structure_files.iter().map(|f| f.path.clone()).collect();

    let manifest_json = serialize_manifest(&manifest).expect("starter manifest is valid");
    let mut files = Vec::with_capacity(structure_files.len() + 1);
    files.push(StarterFile {
        path: MANIFEST_FILE.to_owned(),
        mime: "application/json".to_owned(),
        content: manifest_json,
    });
    files.extend(structure_files);

    StarterDirectory {
        manifest,
        dirs: spec.default_dirs.iter().map(|d| (*d).to_owned()).collect(),
        files,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::base::parse_base_document;
    use crate::doc::parse_doc_document;

    #[test]
    fn markdown_seeds_each_note_type_entry() {
        let md = "Fix login redirect loop\n\n> [Source](/chat/design?m=42)";

        let doc = parse_doc_document(&markdown_entry_content(NoteType::Doc, "Fix login", md)).unwrap();
        assert!(matches!(&doc.blocks[0].kind, BlockKind::Prose { text } if text == "Fix login redirect loop"));
        assert!(matches!(&doc.blocks[1].kind, BlockKind::Quote { text, .. } if text.contains("/chat/design?m=42")));

        let base = parse_base_document(&markdown_entry_content(NoteType::Base, " Fix login ", md)).unwrap();
        let sheet = &base.sheets[0];
        assert_eq!(sheet.name, "Fix login");
        assert_eq!(sheet.columns[0].is_primary, Some(true));
        assert_eq!(sheet.rows[0].cells.get("c_notes"), Some(&BaseCellValue::Text { value: md.to_owned() }));

        let board: Value = serde_json::from_str(&markdown_entry_content(NoteType::Canvas, "Fix login", md)).unwrap();
        assert_eq!(board["elements"]["c1"]["body"], md);

        let media: Value = serde_json::from_str(&markdown_entry_content(NoteType::Media, "", md)).unwrap();
        assert_eq!(media["caption"], md);
        assert_eq!(media["title"], type_spec(NoteType::Media).slug);
    }

    #[test]
    fn regression_starter_base_column_names_follow_the_locale() {
        let names = |doc: &BaseDocument| doc.sheets[0].columns.iter().map(|c| c.name.clone()).collect::<Vec<_>>();
        let blank = base_document_for_template(BaseTemplateKind::Blank, "");
        assert_eq!(names(&blank), ["标题", "状态", "工单"]);
        assert_eq!(blank.sheets[0].name, "未命名多维表");
        let seeded = parse_base_document(&markdown_entry_content(NoteType::Base, "x", "y")).unwrap();
        assert_eq!(names(&seeded), ["标题", "备注"]);
    }
}
