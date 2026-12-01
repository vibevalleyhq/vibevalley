//! Canonical starter directory builder for all 4 [`NoteType`] primitives
//! (`doc`, `base`, `canvas`, `media`).

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use vibevalley_i18n::t;
use vibevalley_protocol::{
    AcceptancePreset, BaseCellValue, BaseColumn, BaseColumnConstraints, BaseColumnKind, BaseDecoration, BaseGalleryAspectRatio, BaseGalleryCardSize,
    BaseGalleryConfig, BaseGalleryFit, BaseRow, BaseSelectOption, BaseSheet, BaseTemplateKind, BaseViewConfig, BaseViewKind, BlockKind, DocBlock, JsNumber,
    NoteType,
};

use crate::note::acceptance::acceptance_base_document;
use crate::note::base::{BaseDocument, ensure_primary_column, serialize_base_document};
use crate::note::doc::{DocDocument, markdown_to_blocks, serialize_doc_document};
use crate::note::manifest::{NoteManifest, default_manifest, serialize_manifest, type_spec};
use crate::note::path::MANIFEST_FILE;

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

fn base_col(id: &str, name: &str, kind: BaseColumnKind) -> BaseColumn {
    BaseColumn {
        id: id.to_owned(),
        name: name.to_owned(),
        kind,
        options: None,
        agent_config: None,
        formula: None,
        width: None,
        is_primary: None,
        description: None,
        default_value: None,
        constraints: None,
        frozen: None,
    }
}

fn opt(value: &str, label: &str, color: &str) -> BaseSelectOption {
    BaseSelectOption {
        value: value.to_owned(),
        label: Some(label.to_owned()),
        color: Some(color.to_owned()),
    }
}

/// Builds a rich starter [`BaseDocument`] for one of the 5 [`BaseTemplateKind`] presets.
pub fn base_document_for_template(template: BaseTemplateKind, title: &str) -> BaseDocument {
    let mut doc = match template {
        BaseTemplateKind::Blank => {
            let label = clean_title(title, &t("server.base.starter.untitled", &[]));
            let mut starter_cells = BTreeMap::new();
            starter_cells.insert(
                "c_title".to_owned(),
                BaseCellValue::Text {
                    value: t("server.base.starter.firstRow", &[("label", label.clone().into())]),
                },
            );
            starter_cells.insert("c_status".to_owned(), BaseCellValue::Text { value: "todo".to_owned() });
            BaseDocument {
                version: 1,
                sheets: vec![BaseSheet {
                    id: "sheet1".to_owned(),
                    name: label,
                    columns: vec![
                        BaseColumn {
                            width: Some(260),
                            is_primary: Some(true),
                            ..base_col("c_title", &t("server.base.starter.title", &[]), BaseColumnKind::Text)
                        },
                        BaseColumn {
                            options: Some(vec![
                                opt("todo", &t("server.base.starter.todo", &[]), "stone"),
                                opt("doing", &t("server.base.starter.doing", &[]), "amber"),
                                opt("done", &t("server.base.starter.done", &[]), "green"),
                            ]),
                            width: Some(140),
                            ..base_col("c_status", &t("server.base.starter.status", &[]), BaseColumnKind::Select)
                        },
                        BaseColumn {
                            width: Some(140),
                            ..base_col("c_issue", &t("server.base.starter.issue", &[]), BaseColumnKind::IssueRef)
                        },
                    ],
                    rows: vec![BaseRow {
                        id: "r1".to_owned(),
                        cells: starter_cells,
                        note_id: String::new(),
                        annotation_ref: None,
                        created_at: 0,
                        updated_at: 0,
                    }],
                    views: vec![
                        BaseViewConfig {
                            id: "v_table".to_owned(),
                            name: t("server.base.starter.table", &[]),
                            kind: BaseViewKind::Table,
                            ..Default::default()
                        },
                        BaseViewConfig {
                            id: "v_board".to_owned(),
                            name: "Board".to_owned(),
                            kind: BaseViewKind::Board,
                            group_by: Some("c_status".to_owned()),
                            ..Default::default()
                        },
                    ],
                    decoration: None,
                }],
            }
        }
        BaseTemplateKind::BookShelf => {
            let label = clean_title(title, "Personal Bookshelf");
            let mut r1 = BTreeMap::new();
            r1.insert(
                "c_title".to_owned(),
                BaseCellValue::Text {
                    value: "Designing Data-Intensive Applications".to_owned(),
                },
            );
            r1.insert(
                "c_author".to_owned(),
                BaseCellValue::Text {
                    value: "Martin Kleppmann".to_owned(),
                },
            );
            r1.insert("c_status".to_owned(), BaseCellValue::Text { value: "reading".to_owned() });
            r1.insert("c_rating".to_owned(), BaseCellValue::Number { value: JsNumber(5.0) });
            r1.insert(
                "c_progress".to_owned(),
                BaseCellValue::Progress {
                    current: JsNumber(340.0),
                    total: Some(JsNumber(610.0)),
                },
            );
            r1.insert(
                "c_tags".to_owned(),
                BaseCellValue::Strings {
                    items: vec!["systems".to_owned()],
                },
            );
            r1.insert(
                "c_link".to_owned(),
                BaseCellValue::Text {
                    value: "https://dataintensive.net".to_owned(),
                },
            );
            r1.insert(
                "c_read_at".to_owned(),
                BaseCellValue::Text {
                    value: "2026-11-10".to_owned(),
                },
            );

            let mut r2 = BTreeMap::new();
            r2.insert(
                "c_title".to_owned(),
                BaseCellValue::Text {
                    value: "The Design of Everyday Things".to_owned(),
                },
            );
            r2.insert(
                "c_author".to_owned(),
                BaseCellValue::Text {
                    value: "Don Norman".to_owned(),
                },
            );
            r2.insert("c_status".to_owned(), BaseCellValue::Text { value: "finished".to_owned() });
            r2.insert("c_rating".to_owned(), BaseCellValue::Number { value: JsNumber(5.0) });
            r2.insert(
                "c_progress".to_owned(),
                BaseCellValue::Progress {
                    current: JsNumber(368.0),
                    total: Some(JsNumber(368.0)),
                },
            );
            r2.insert(
                "c_tags".to_owned(),
                BaseCellValue::Strings {
                    items: vec!["design".to_owned()],
                },
            );
            r2.insert(
                "c_link".to_owned(),
                BaseCellValue::Text {
                    value: "https://book.douban.com/subject/26430183/".to_owned(),
                },
            );
            r2.insert(
                "c_read_at".to_owned(),
                BaseCellValue::Text {
                    value: "2026-10-18".to_owned(),
                },
            );

            BaseDocument {
                version: 1,
                sheets: vec![BaseSheet {
                    id: "sheet1".to_owned(),
                    name: label,
                    columns: vec![
                        BaseColumn {
                            width: Some(250),
                            is_primary: Some(true),
                            frozen: Some(true),
                            constraints: Some(BaseColumnConstraints {
                                required: Some(true),
                                ..Default::default()
                            }),
                            ..base_col("c_title", "书名", BaseColumnKind::Text)
                        },
                        BaseColumn {
                            width: Some(150),
                            ..base_col("c_author", "作者", BaseColumnKind::Text)
                        },
                        BaseColumn {
                            width: Some(110),
                            ..base_col("c_cover", "封面", BaseColumnKind::Media)
                        },
                        BaseColumn {
                            options: Some(vec![
                                opt("want", "想读", "stone"),
                                opt("reading", "在读", "amber"),
                                opt("finished", "已读", "green"),
                                opt("dropped", "搁置", "red"),
                            ]),
                            width: Some(110),
                            constraints: Some(BaseColumnConstraints {
                                strict_options: Some(true),
                                ..Default::default()
                            }),
                            ..base_col("c_status", "状态", BaseColumnKind::Select)
                        },
                        BaseColumn {
                            width: Some(120),
                            constraints: Some(BaseColumnConstraints {
                                rating_max: Some(5),
                                ..Default::default()
                            }),
                            ..base_col("c_rating", "评分", BaseColumnKind::Rating)
                        },
                        BaseColumn {
                            width: Some(150),
                            ..base_col("c_progress", "阅读进度", BaseColumnKind::Progress)
                        },
                        BaseColumn {
                            options: Some(vec![
                                opt("systems", "Systems", "blue"),
                                opt("design", "Design", "amber"),
                                opt("fiction", "Fiction", "green"),
                                opt("history", "History", "stone"),
                            ]),
                            width: Some(150),
                            constraints: Some(BaseColumnConstraints {
                                allow_create_option: Some(true),
                                ..Default::default()
                            }),
                            ..base_col("c_tags", "标签", BaseColumnKind::MultiSelect)
                        },
                        BaseColumn {
                            width: Some(190),
                            ..base_col("c_link", "豆瓣 / 链接", BaseColumnKind::Url)
                        },
                        BaseColumn {
                            width: Some(130),
                            ..base_col("c_read_at", "日期", BaseColumnKind::Date)
                        },
                    ],
                    rows: vec![
                        BaseRow {
                            id: "r1".to_owned(),
                            cells: r1,
                            note_id: String::new(),
                            annotation_ref: None,
                            created_at: 1,
                            updated_at: 1,
                        },
                        BaseRow {
                            id: "r2".to_owned(),
                            cells: r2,
                            note_id: String::new(),
                            annotation_ref: None,
                            created_at: 2,
                            updated_at: 2,
                        },
                    ],
                    views: vec![
                        BaseViewConfig {
                            id: "v_gallery".to_owned(),
                            name: "书架".to_owned(),
                            kind: BaseViewKind::Gallery,
                            gallery: Some(BaseGalleryConfig {
                                cover_column_id: Some("c_cover".to_owned()),
                                aspect_ratio: Some(BaseGalleryAspectRatio::Portrait2x3),
                                fit: Some(BaseGalleryFit::Cover),
                                card_size: Some(BaseGalleryCardSize::Md),
                                visible_columns: Some(vec![
                                    "c_author".to_owned(),
                                    "c_rating".to_owned(),
                                    "c_progress".to_owned(),
                                    "c_status".to_owned(),
                                ]),
                                show_subtitle: Some(true),
                            }),
                            ..Default::default()
                        },
                        BaseViewConfig {
                            id: "v_table".to_owned(),
                            name: "书目表".to_owned(),
                            kind: BaseViewKind::Table,
                            ..Default::default()
                        },
                        BaseViewConfig {
                            id: "v_board".to_owned(),
                            name: "按阅读状态".to_owned(),
                            kind: BaseViewKind::Board,
                            group_by: Some("c_status".to_owned()),
                            ..Default::default()
                        },
                    ],
                    decoration: Some(BaseDecoration {
                        cover_asset: Some("preset:morning".to_owned()),
                        cover_focal_y: Some(JsNumber(0.45)),
                        icon: Some("notes".to_owned()),
                        accent: Some("wheat".to_owned()),
                        subtitle: Some("Curated personal bookshelf — covers, reading progress, ratings & row notes".to_owned()),
                    }),
                }],
            }
        }
        BaseTemplateKind::GameLibrary => {
            let label = clean_title(title, "Game Collection");
            let mut r1 = BTreeMap::new();
            r1.insert(
                "c_title".to_owned(),
                BaseCellValue::Text {
                    value: "Hollow Knight".to_owned(),
                },
            );
            r1.insert("c_platform".to_owned(), BaseCellValue::Text { value: "pc".to_owned() });
            r1.insert("c_status".to_owned(), BaseCellValue::Text { value: "completed".to_owned() });
            r1.insert("c_rating".to_owned(), BaseCellValue::Number { value: JsNumber(5.0) });
            r1.insert(
                "c_progress".to_owned(),
                BaseCellValue::Progress {
                    current: JsNumber(100.0),
                    total: Some(JsNumber(100.0)),
                },
            );
            r1.insert("c_hours".to_owned(), BaseCellValue::Number { value: JsNumber(48.0) });
            r1.insert(
                "c_store".to_owned(),
                BaseCellValue::Text {
                    value: "https://store.steampowered.com/app/367520/".to_owned(),
                },
            );

            let mut r2 = BTreeMap::new();
            r2.insert("c_title".to_owned(), BaseCellValue::Text { value: "Balatro".to_owned() });
            r2.insert("c_platform".to_owned(), BaseCellValue::Text { value: "switch".to_owned() });
            r2.insert("c_status".to_owned(), BaseCellValue::Text { value: "playing".to_owned() });
            r2.insert("c_rating".to_owned(), BaseCellValue::Number { value: JsNumber(5.0) });
            r2.insert(
                "c_progress".to_owned(),
                BaseCellValue::Progress {
                    current: JsNumber(65.0),
                    total: Some(JsNumber(100.0)),
                },
            );
            r2.insert("c_hours".to_owned(), BaseCellValue::Number { value: JsNumber(32.0) });
            r2.insert(
                "c_store".to_owned(),
                BaseCellValue::Text {
                    value: "https://store.steampowered.com/app/2379780/".to_owned(),
                },
            );

            BaseDocument {
                version: 1,
                sheets: vec![BaseSheet {
                    id: "sheet1".to_owned(),
                    name: label,
                    columns: vec![
                        BaseColumn {
                            width: Some(240),
                            is_primary: Some(true),
                            frozen: Some(true),
                            constraints: Some(BaseColumnConstraints {
                                required: Some(true),
                                ..Default::default()
                            }),
                            ..base_col("c_title", "游戏名", BaseColumnKind::Text)
                        },
                        BaseColumn {
                            width: Some(120),
                            ..base_col("c_cover", "封面胶囊", BaseColumnKind::Media)
                        },
                        BaseColumn {
                            options: Some(vec![
                                opt("pc", "PC / Steam", "blue"),
                                opt("switch", "Switch", "red"),
                                opt("ps5", "PS5", "stone"),
                                opt("mac", "macOS", "green"),
                            ]),
                            width: Some(130),
                            constraints: Some(BaseColumnConstraints {
                                strict_options: Some(true),
                                ..Default::default()
                            }),
                            ..base_col("c_platform", "平台", BaseColumnKind::Select)
                        },
                        BaseColumn {
                            options: Some(vec![
                                opt("backlog", "待玩", "stone"),
                                opt("playing", "游玩中", "amber"),
                                opt("completed", "已通关", "green"),
                                opt("plat", "全成就", "wheat"),
                            ]),
                            width: Some(120),
                            constraints: Some(BaseColumnConstraints {
                                strict_options: Some(true),
                                ..Default::default()
                            }),
                            ..base_col("c_status", "状态", BaseColumnKind::Select)
                        },
                        BaseColumn {
                            width: Some(120),
                            constraints: Some(BaseColumnConstraints {
                                rating_max: Some(5),
                                ..Default::default()
                            }),
                            ..base_col("c_rating", "评分", BaseColumnKind::Rating)
                        },
                        BaseColumn {
                            width: Some(150),
                            ..base_col("c_progress", "完成度", BaseColumnKind::Progress)
                        },
                        BaseColumn {
                            width: Some(100),
                            constraints: Some(BaseColumnConstraints {
                                min: Some(JsNumber(0.0)),
                                ..Default::default()
                            }),
                            ..base_col("c_hours", "时长 (h)", BaseColumnKind::Number)
                        },
                        BaseColumn {
                            width: Some(200),
                            ..base_col("c_store", "Steam 商店", BaseColumnKind::Url)
                        },
                    ],
                    rows: vec![
                        BaseRow {
                            id: "r1".to_owned(),
                            cells: r1,
                            note_id: String::new(),
                            annotation_ref: None,
                            created_at: 1,
                            updated_at: 1,
                        },
                        BaseRow {
                            id: "r2".to_owned(),
                            cells: r2,
                            note_id: String::new(),
                            annotation_ref: None,
                            created_at: 2,
                            updated_at: 2,
                        },
                    ],
                    views: vec![
                        BaseViewConfig {
                            id: "v_gallery".to_owned(),
                            name: "游戏墙".to_owned(),
                            kind: BaseViewKind::Gallery,
                            gallery: Some(BaseGalleryConfig {
                                cover_column_id: Some("c_cover".to_owned()),
                                aspect_ratio: Some(BaseGalleryAspectRatio::Landscape16x9),
                                fit: Some(BaseGalleryFit::Cover),
                                card_size: Some(BaseGalleryCardSize::Md),
                                visible_columns: Some(vec![
                                    "c_platform".to_owned(),
                                    "c_rating".to_owned(),
                                    "c_progress".to_owned(),
                                    "c_hours".to_owned(),
                                ]),
                                show_subtitle: Some(true),
                            }),
                            ..Default::default()
                        },
                        BaseViewConfig {
                            id: "v_table".to_owned(),
                            name: "清单".to_owned(),
                            kind: BaseViewKind::Table,
                            ..Default::default()
                        },
                        BaseViewConfig {
                            id: "v_board".to_owned(),
                            name: "按游玩进度".to_owned(),
                            kind: BaseViewKind::Board,
                            group_by: Some("c_status".to_owned()),
                            ..Default::default()
                        },
                    ],
                    decoration: Some(BaseDecoration {
                        cover_asset: Some("preset:evening".to_owned()),
                        cover_focal_y: Some(JsNumber(0.5)),
                        icon: Some("farm".to_owned()),
                        accent: Some("water".to_owned()),
                        subtitle: Some("16:9 wide game capsules, platforms, playtime & Steam store links".to_owned()),
                    }),
                }],
            }
        }
        BaseTemplateKind::Watchlist => {
            let label = clean_title(title, "Watchlist");
            let mut r1 = BTreeMap::new();
            r1.insert(
                "c_title".to_owned(),
                BaseCellValue::Text {
                    value: "Spirited Away".to_owned(),
                },
            );
            r1.insert("c_kind".to_owned(), BaseCellValue::Text { value: "film".to_owned() });
            r1.insert("c_status".to_owned(), BaseCellValue::Text { value: "watched".to_owned() });
            r1.insert("c_rating".to_owned(), BaseCellValue::Number { value: JsNumber(5.0) });
            r1.insert(
                "c_progress".to_owned(),
                BaseCellValue::Progress {
                    current: JsNumber(100.0),
                    total: None,
                },
            );
            r1.insert(
                "c_url".to_owned(),
                BaseCellValue::Text {
                    value: "https://movie.douban.com/subject/1291561/".to_owned(),
                },
            );

            BaseDocument {
                version: 1,
                sheets: vec![BaseSheet {
                    id: "sheet1".to_owned(),
                    name: label,
                    columns: vec![
                        BaseColumn {
                            width: Some(240),
                            is_primary: Some(true),
                            frozen: Some(true),
                            constraints: Some(BaseColumnConstraints {
                                required: Some(true),
                                ..Default::default()
                            }),
                            ..base_col("c_title", "片名", BaseColumnKind::Text)
                        },
                        BaseColumn {
                            width: Some(110),
                            ..base_col("c_poster", "海报", BaseColumnKind::Media)
                        },
                        BaseColumn {
                            options: Some(vec![
                                opt("film", "Film", "berry"),
                                opt("series", "Series", "blue"),
                                opt("talk", "Talk", "amber"),
                            ]),
                            width: Some(110),
                            ..base_col("c_kind", "类别", BaseColumnKind::Select)
                        },
                        BaseColumn {
                            options: Some(vec![
                                opt("queue", "想看", "stone"),
                                opt("watching", "在看", "amber"),
                                opt("watched", "已看", "green"),
                            ]),
                            width: Some(110),
                            ..base_col("c_status", "状态", BaseColumnKind::Select)
                        },
                        BaseColumn {
                            width: Some(120),
                            ..base_col("c_rating", "评分", BaseColumnKind::Rating)
                        },
                        BaseColumn {
                            width: Some(140),
                            ..base_col("c_progress", "进度", BaseColumnKind::Progress)
                        },
                        BaseColumn {
                            width: Some(180),
                            ..base_col("c_url", "链接", BaseColumnKind::Url)
                        },
                    ],
                    rows: vec![BaseRow {
                        id: "r1".to_owned(),
                        cells: r1,
                        note_id: String::new(),
                        annotation_ref: None,
                        created_at: 1,
                        updated_at: 1,
                    }],
                    views: vec![
                        BaseViewConfig {
                            id: "v_gallery".to_owned(),
                            name: "海报墙".to_owned(),
                            kind: BaseViewKind::Gallery,
                            gallery: Some(BaseGalleryConfig {
                                cover_column_id: Some("c_poster".to_owned()),
                                aspect_ratio: Some(BaseGalleryAspectRatio::Portrait2x3),
                                fit: Some(BaseGalleryFit::Cover),
                                card_size: Some(BaseGalleryCardSize::Md),
                                show_subtitle: Some(true),
                                ..Default::default()
                            }),
                            ..Default::default()
                        },
                        BaseViewConfig {
                            id: "v_table".to_owned(),
                            name: "片单".to_owned(),
                            kind: BaseViewKind::Table,
                            ..Default::default()
                        },
                    ],
                    decoration: Some(BaseDecoration {
                        cover_asset: Some("preset:night".to_owned()),
                        cover_focal_y: Some(JsNumber(0.45)),
                        icon: Some("video".to_owned()),
                        accent: Some("berry".to_owned()),
                        subtitle: Some("Curated films, series & talks watchlist".to_owned()),
                    }),
                }],
            }
        }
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
            let mut cells = BTreeMap::new();
            cells.insert("c_title".to_owned(), BaseCellValue::Text { value: label.clone() });
            cells.insert("c_notes".to_owned(), BaseCellValue::Text { value: markdown.to_owned() });
            let mut sheet = BaseSheet {
                id: "sheet1".to_owned(),
                name: label,
                columns: vec![
                    BaseColumn {
                        width: Some(240),
                        ..base_col("c_title", &t("server.base.starter.title", &[]), BaseColumnKind::Text)
                    },
                    BaseColumn {
                        width: Some(360),
                        ..base_col("c_notes", &t("server.base.starter.notes", &[]), BaseColumnKind::Text)
                    },
                ],
                rows: vec![BaseRow {
                    id: "r1".to_owned(),
                    cells,
                    note_id: String::new(),
                    annotation_ref: None,
                    created_at: 0,
                    updated_at: 0,
                }],
                views: vec![BaseViewConfig {
                    id: "v_table".to_owned(),
                    name: t("server.base.starter.table", &[]),
                    kind: BaseViewKind::Table,
                    ..Default::default()
                }],
                decoration: None,
            };
            ensure_primary_column(&mut sheet);
            serialize_base_document(&BaseDocument {
                version: 1,
                sheets: vec![sheet],
            })
            .expect("markdown base serializes")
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
                        "c1": { "id": "c1", "type": "sticky", "x": 80, "y": 120, "w": 420, "h": 220, "label": label, "body": markdown }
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
    use crate::note::base::parse_base_document;
    use crate::note::doc::parse_doc_document;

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
