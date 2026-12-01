//! The issue acceptance table: a `Base` whose fixed columns hold each standard, how it is verified, the verdict and its
//! evidence. Every issue owns one; dispatch briefs render its rows, `issue_report` writes verdicts by row id, and the
//! board shows its tally. The UI review preset adds before/after compare shots, module, severity and turning a finding
//! into an issue.

use std::collections::{BTreeMap, BTreeSet};

use vibevalley_i18n::t;
use vibevalley_protocol::{
    AcceptanceCheck, AcceptancePreset, AcceptanceProgress, AcceptanceResult, BaseAgentColumnConfig, BaseCellValue, BaseColumn, BaseColumnKind, BaseRow,
    BaseSelectOption, BaseSheet, BaseSummaryConfig, BaseSummaryOp, BaseViewConfig, BaseViewKind, BlockKind, ComparePair, DocBlock, EvidenceSide, NoteType,
};

use crate::note::base::{BaseDocument, cell_as_text, iso_day, parse_base_document, text_cell};

pub const ACCEPTANCE_SHEET: &str = "sheet1";
pub const ACC_COL_STANDARD: &str = "c_standard";
pub const ACC_COL_KIND: &str = "c_kind";
pub const ACC_COL_METHOD: &str = "c_method";
pub const ACC_COL_RESULT: &str = "c_result";
pub const ACC_COL_PROOF: &str = "c_proof";
pub const ACC_COL_COMPARE: &str = "c_compare";
pub const ACC_COL_MEDIA: &str = "c_media";
pub const ACC_COL_MODULE: &str = "c_module";
pub const ACC_COL_SEVERITY: &str = "c_severity";
pub const ACC_COL_VERIFIER: &str = "c_verifier";
pub const ACC_COL_VERIFIED_AT: &str = "c_verified_at";
pub const ACC_COL_TO_ISSUE: &str = "c_to_issue";

/// What a row is: a standard set before dispatch, a standard added after it, or something found while reviewing.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AcceptanceRowKind {
    Standard,
    Supplement,
    Finding,
}

impl AcceptanceRowKind {
    pub const ALL: [AcceptanceRowKind; 3] = [AcceptanceRowKind::Standard, AcceptanceRowKind::Supplement, AcceptanceRowKind::Finding];

    pub fn as_str(self) -> &'static str {
        match self {
            AcceptanceRowKind::Standard => "standard",
            AcceptanceRowKind::Supplement => "supplement",
            AcceptanceRowKind::Finding => "finding",
        }
    }

    pub fn parse(raw: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|k| k.as_str() == raw.trim())
    }
}

/// How a row is verified.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum VerifyMethod {
    Test,
    Vdp,
    Manual,
}

impl VerifyMethod {
    pub const ALL: [VerifyMethod; 3] = [VerifyMethod::Test, VerifyMethod::Vdp, VerifyMethod::Manual];

    pub fn as_str(self) -> &'static str {
        match self {
            VerifyMethod::Test => "test",
            VerifyMethod::Vdp => "vdp",
            VerifyMethod::Manual => "manual",
        }
    }
}

/// One row of an acceptance table, read for briefs, rubrics and tools.
#[derive(Debug, Clone, PartialEq)]
pub struct AcceptanceRow {
    pub id: String,
    pub standard: String,
    pub kind: AcceptanceRowKind,
    pub method: Option<String>,
    pub result: AcceptanceResult,
    pub proof: String,
    pub compare: Vec<ComparePair>,
}

/// Why an edit to a dispatched issue's acceptance table is refused.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum AcceptanceEditError {
    /// A dispatched standard's text changed.
    StandardLocked { row: String },
    /// A dispatched standard was deleted.
    StandardRemoved { row: String },
    /// The 标准 column was deleted or retyped.
    StandardColumn,
}

impl AcceptanceEditError {
    pub fn message(&self) -> String {
        match self {
            AcceptanceEditError::StandardLocked { row } => t("server.acceptance.locked", &[("row", row.clone().into())]),
            AcceptanceEditError::StandardRemoved { row } => t("server.acceptance.removed", &[("row", row.clone().into())]),
            AcceptanceEditError::StandardColumn => t("server.acceptance.standardColumn", &[]),
        }
    }
}

fn col(id: &str, key: &str, kind: BaseColumnKind, width: u32) -> BaseColumn {
    BaseColumn {
        id: id.to_owned(),
        name: t(&format!("server.acceptance.col.{key}"), &[]),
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

fn select(id: &str, key: &str, width: u32, options: Vec<BaseSelectOption>, default: Option<&str>) -> BaseColumn {
    BaseColumn {
        options: Some(options),
        default_value: default.map(text_cell),
        ..col(id, key, BaseColumnKind::Select, width)
    }
}

fn option(group: &str, value: &str, color: &str) -> BaseSelectOption {
    BaseSelectOption {
        value: value.to_owned(),
        label: Some(t(&format!("server.acceptance.{group}.{value}"), &[])),
        color: Some(color.to_owned()),
    }
}

fn plain_option(value: &str, label: &str, color: &str) -> BaseSelectOption {
    BaseSelectOption {
        value: value.to_owned(),
        label: Some(label.to_owned()),
        color: Some(color.to_owned()),
    }
}

fn result_option(result: AcceptanceResult, color: &str) -> BaseSelectOption {
    option("result", result.as_str(), color)
}

fn columns(preset: AcceptancePreset, spawn_issue_repo: Option<&str>) -> Vec<BaseColumn> {
    let ui = preset == AcceptancePreset::UiReview;
    let mut out = vec![
        BaseColumn {
            is_primary: Some(true),
            ..col(ACC_COL_STANDARD, "standard", BaseColumnKind::Text, 280)
        },
        select(
            ACC_COL_KIND,
            "kind",
            110,
            vec![
                option("kind", AcceptanceRowKind::Standard.as_str(), "water"),
                option("kind", AcceptanceRowKind::Supplement.as_str(), "stone"),
                option("kind", AcceptanceRowKind::Finding.as_str(), "amber"),
            ],
            Some(AcceptanceRowKind::Standard.as_str()),
        ),
        select(
            ACC_COL_METHOD,
            "method",
            110,
            VerifyMethod::ALL
                .iter()
                .zip(["green", "water", "stone"])
                .map(|(m, color)| option("method", m.as_str(), color))
                .collect(),
            None,
        ),
        select(
            ACC_COL_RESULT,
            "result",
            100,
            vec![
                result_option(AcceptanceResult::Pending, "stone"),
                result_option(AcceptanceResult::Pass, "green"),
                result_option(AcceptanceResult::Fail, "berry"),
                result_option(AcceptanceResult::NotApplicable, "water"),
            ],
            Some(AcceptanceResult::Pending.as_str()),
        ),
        col(ACC_COL_PROOF, "proof", BaseColumnKind::Text, 240),
    ];
    if ui {
        out.push(col(ACC_COL_COMPARE, "compare", BaseColumnKind::Compare, 200));
    }
    out.push(col(ACC_COL_MEDIA, "media", BaseColumnKind::Media, 140));
    if ui {
        out.push(col(ACC_COL_MODULE, "module", BaseColumnKind::Text, 120));
        out.push(select(
            ACC_COL_SEVERITY,
            "severity",
            100,
            vec![
                plain_option("p0", "P0", "berry"),
                plain_option("p1", "P1", "amber"),
                plain_option("p2", "P2", "water"),
                plain_option("ux", "UX", "stone"),
            ],
            None,
        ));
    }
    out.push(col(ACC_COL_VERIFIER, "verifier", BaseColumnKind::Text, 110));
    out.push(col(ACC_COL_VERIFIED_AT, "verifiedAt", BaseColumnKind::Date, 120));
    if ui {
        out.push(BaseColumn {
            agent_config: Some(BaseAgentColumnConfig {
                agent_id: None,
                prompt_template: format!(
                    "修复走查发现（{{{{row_id}}}}）：{{{{{ACC_COL_STANDARD}}}}} [{{{{{ACC_COL_SEVERITY}}}}}]，模块 {{{{{ACC_COL_MODULE}}}}}；证据：{{{{{ACC_COL_PROOF}}}}}"
                ),
                target_column_id: None,
                spawn_issue_repo: spawn_issue_repo.map(str::trim).filter(|s| !s.is_empty()).map(str::to_owned),
            }),
            ..col(ACC_COL_TO_ISSUE, "toIssue", BaseColumnKind::AgentAction, 160)
        });
    }
    out
}

fn views(preset: AcceptancePreset) -> Vec<BaseViewConfig> {
    let table = BaseViewConfig {
        id: "v_table".to_owned(),
        name: t("server.acceptance.view.table", &[]),
        kind: BaseViewKind::Table,
        summaries: Some(vec![BaseSummaryConfig {
            column_id: ACC_COL_STANDARD.to_owned(),
            op: BaseSummaryOp::Count,
        }]),
        ..Default::default()
    };
    let board = BaseViewConfig {
        id: "v_board".to_owned(),
        name: t("server.acceptance.view.board", &[]),
        kind: BaseViewKind::Board,
        group_by: Some(ACC_COL_RESULT.to_owned()),
        ..Default::default()
    };
    match preset {
        AcceptancePreset::General => vec![table, board],
        AcceptancePreset::UiReview => vec![
            BaseViewConfig {
                id: "v_gallery".to_owned(),
                name: t("server.acceptance.view.gallery", &[]),
                kind: BaseViewKind::Gallery,
                gallery: Some(vibevalley_protocol::BaseGalleryConfig {
                    cover_column_id: Some(ACC_COL_COMPARE.to_owned()),
                    ..Default::default()
                }),
                ..Default::default()
            },
            table,
            board,
        ],
    }
}

fn standard_row(id: String, standard: &str, kind: AcceptanceRowKind, now: i64) -> BaseRow {
    let mut cells = BTreeMap::new();
    cells.insert(ACC_COL_STANDARD.to_owned(), text_cell(standard.trim()));
    cells.insert(ACC_COL_KIND.to_owned(), text_cell(kind.as_str()));
    cells.insert(ACC_COL_RESULT.to_owned(), text_cell(AcceptanceResult::Pending.as_str()));
    BaseRow {
        id,
        cells,
        note_id: String::new(),
        annotation_ref: None,
        created_at: now,
        updated_at: now,
    }
}

/// The next free `rN` row id: short, so a brief can name it and a worker can echo it back.
pub fn next_row_id(sheet: &BaseSheet) -> String {
    let taken: BTreeSet<&str> = sheet.rows.iter().map(|r| r.id.as_str()).collect();
    (1..).map(|n| format!("r{n}")).find(|id| !taken.contains(id.as_str())).expect("unbounded ids")
}

/// A fresh acceptance table with one pending 标准 row per non-empty `standards` line.
pub fn acceptance_base_document(preset: AcceptancePreset, standards: &[String], spawn_issue_repo: Option<&str>, now: i64) -> BaseDocument {
    let mut sheet = BaseSheet {
        id: ACCEPTANCE_SHEET.to_owned(),
        name: t("server.acceptance.sheet", &[]),
        columns: columns(preset, spawn_issue_repo),
        rows: Vec::new(),
        views: views(preset),
        decoration: None,
    };
    for standard in standards.iter().map(|s| s.trim()).filter(|s| !s.is_empty()) {
        let id = next_row_id(&sheet);
        sheet.rows.push(standard_row(id, standard, AcceptanceRowKind::Standard, now));
    }
    BaseDocument {
        version: 1,
        sheets: vec![sheet],
    }
}

fn sheet_of(doc: &BaseDocument) -> Option<&BaseSheet> {
    doc.sheets.iter().find(|s| s.id == ACCEPTANCE_SHEET).or_else(|| doc.sheets.first())
}

fn sheet_of_mut(doc: &mut BaseDocument) -> Option<&mut BaseSheet> {
    let idx = doc.sheets.iter().position(|s| s.id == ACCEPTANCE_SHEET).unwrap_or(0);
    doc.sheets.get_mut(idx)
}

/// Whether a Base is an acceptance table: its sheet has the fixed 标准 and 结果 columns.
pub fn is_acceptance_table(doc: &BaseDocument) -> bool {
    sheet_of(doc).is_some_and(|s| {
        s.columns.iter().any(|c| c.id == ACC_COL_STANDARD && c.kind == BaseColumnKind::Text) && s.columns.iter().any(|c| c.id == ACC_COL_RESULT)
    })
}

fn text_of(row: &BaseRow, col: &str) -> String {
    row.cells.get(col).map(cell_as_text).unwrap_or_default().trim().to_owned()
}

fn kind_of(row: &BaseRow) -> AcceptanceRowKind {
    AcceptanceRowKind::parse(&text_of(row, ACC_COL_KIND)).unwrap_or(AcceptanceRowKind::Standard)
}

fn result_of(row: &BaseRow) -> AcceptanceResult {
    AcceptanceResult::parse(&text_of(row, ACC_COL_RESULT)).unwrap_or_default()
}

fn compare_of(row: &BaseRow) -> Vec<ComparePair> {
    match row.cells.get(ACC_COL_COMPARE) {
        Some(BaseCellValue::Compare { shots }) => shots.clone(),
        _ => Vec::new(),
    }
}

/// The table's rows that say something, in table order.
pub fn acceptance_rows(doc: &BaseDocument) -> Vec<AcceptanceRow> {
    let Some(sheet) = sheet_of(doc) else {
        return Vec::new();
    };
    sheet
        .rows
        .iter()
        .filter(|r| !text_of(r, ACC_COL_STANDARD).is_empty())
        .map(|r| AcceptanceRow {
            id: r.id.clone(),
            standard: text_of(r, ACC_COL_STANDARD),
            kind: kind_of(r),
            method: Some(text_of(r, ACC_COL_METHOD)).filter(|m| !m.is_empty()),
            result: result_of(r),
            proof: text_of(r, ACC_COL_PROOF),
            compare: compare_of(r),
        })
        .collect()
}

/// The tally of the table's rows by 结果.
pub fn acceptance_progress(doc: &BaseDocument) -> AcceptanceProgress {
    let mut p = AcceptanceProgress::default();
    for row in acceptance_rows(doc) {
        p.total += 1;
        match row.result {
            AcceptanceResult::Pending => p.pending += 1,
            AcceptanceResult::Pass => p.passed += 1,
            AcceptanceResult::Fail => p.failed += 1,
            AcceptanceResult::NotApplicable => p.not_applicable += 1,
        }
    }
    p
}

/// The tally of a note's files when they hold an acceptance table; none for any other note.
pub fn acceptance_progress_of_files(ty: NoteType, files: &BTreeMap<String, Vec<u8>>) -> Option<AcceptanceProgress> {
    if ty != NoteType::Base {
        return None;
    }
    let raw = std::str::from_utf8(files.get("structure/base.json")?).ok()?;
    let doc = parse_base_document(raw).ok()?;
    is_acceptance_table(&doc).then(|| acceptance_progress(&doc))
}

/// Replaces the 标准 rows with `standards` before dispatch: a row whose text is kept keeps its id and verdict, findings
/// and supplements stay where they are.
pub fn replace_standards(doc: &mut BaseDocument, standards: &[String], now: i64) {
    let Some(sheet) = sheet_of_mut(doc) else {
        return;
    };
    let mut old: Vec<BaseRow> = Vec::new();
    let mut others: Vec<BaseRow> = Vec::new();
    for row in sheet.rows.drain(..) {
        if kind_of(&row) == AcceptanceRowKind::Standard {
            old.push(row);
        } else {
            others.push(row);
        }
    }
    let mut kept: Vec<BaseRow> = Vec::new();
    let mut fresh: Vec<String> = Vec::new();
    for standard in standards.iter().map(|s| s.trim()).filter(|s| !s.is_empty()) {
        match old.iter().position(|r| text_of(r, ACC_COL_STANDARD) == standard) {
            Some(idx) => kept.push(old.remove(idx)),
            None => {
                fresh.push(standard.to_owned());
                kept.push(standard_row(String::new(), standard, AcceptanceRowKind::Standard, now));
            }
        }
    }
    sheet.rows = others;
    let mut rows = Vec::with_capacity(kept.len() + sheet.rows.len());
    for mut row in kept {
        if row.id.is_empty() {
            let probe = BaseSheet {
                rows: rows.iter().chain(sheet.rows.iter()).cloned().collect(),
                ..sheet.clone()
            };
            row.id = next_row_id(&probe);
        }
        rows.push(row);
    }
    rows.append(&mut sheet.rows);
    sheet.rows = rows;
}

/// Settles an edit of an acceptance table: after dispatch a standard's text and existence are locked and new rows
/// counted as standards become supplements; a row whose verdict changed records who verified it and when.
pub fn settle_acceptance_edit(before: &BaseDocument, after: &mut BaseDocument, dispatched: bool, verifier: &str, now: i64) -> Result<(), AcceptanceEditError> {
    let Some(old_sheet) = sheet_of(before) else {
        return Ok(());
    };
    let is_standard = |r: &&BaseRow| kind_of(r) == AcceptanceRowKind::Standard && !text_of(r, ACC_COL_STANDARD).is_empty();
    let Some(new_sheet) = sheet_of_mut(after) else {
        return match old_sheet.rows.iter().find(is_standard) {
            Some(row) if dispatched => Err(AcceptanceEditError::StandardRemoved { row: row.id.clone() }),
            _ => Ok(()),
        };
    };
    if dispatched && !new_sheet.columns.iter().any(|c| c.id == ACC_COL_STANDARD && c.kind == BaseColumnKind::Text) {
        return Err(AcceptanceEditError::StandardColumn);
    }
    let old_rows: BTreeMap<&str, &BaseRow> = old_sheet.rows.iter().map(|r| (r.id.as_str(), r)).collect();
    if dispatched {
        for old in old_sheet.rows.iter().filter(is_standard) {
            match new_sheet.rows.iter().find(|r| r.id == old.id) {
                None => return Err(AcceptanceEditError::StandardRemoved { row: old.id.clone() }),
                Some(new) if text_of(new, ACC_COL_STANDARD) != text_of(old, ACC_COL_STANDARD) || kind_of(new) != AcceptanceRowKind::Standard => {
                    return Err(AcceptanceEditError::StandardLocked { row: old.id.clone() });
                }
                Some(_) => {}
            }
        }
    }
    let has_verifier = new_sheet.columns.iter().any(|c| c.id == ACC_COL_VERIFIER);
    let has_verified_at = new_sheet.columns.iter().any(|c| c.id == ACC_COL_VERIFIED_AT);
    for row in &mut new_sheet.rows {
        let old = old_rows.get(row.id.as_str());
        if old.is_none() && dispatched && kind_of(row) == AcceptanceRowKind::Standard {
            row.cells.insert(ACC_COL_KIND.to_owned(), text_cell(AcceptanceRowKind::Supplement.as_str()));
        }
        let verdict_changed = match old {
            Some(old) => result_of(old) != result_of(row),
            None => result_of(row) != AcceptanceResult::Pending,
        };
        if verdict_changed {
            if has_verifier && !verifier.trim().is_empty() {
                row.cells.insert(ACC_COL_VERIFIER.to_owned(), text_cell(verifier.trim()));
            }
            if has_verified_at {
                row.cells.insert(ACC_COL_VERIFIED_AT.to_owned(), text_cell(iso_day(now)));
            }
        }
    }
    Ok(())
}

/// Puts `pair` into `shots`, replacing the pair with the same label.
pub fn merge_compare_pair(shots: &mut Vec<ComparePair>, pair: ComparePair) {
    match shots.iter_mut().find(|p| p.label == pair.label) {
        Some(slot) => *slot = pair,
        None => shots.push(pair),
    }
}

fn row_mut<'a>(doc: &'a mut BaseDocument, row_id: &str) -> Result<&'a mut BaseRow, String> {
    sheet_of_mut(doc)
        .and_then(|s| s.rows.iter_mut().find(|r| r.id == row_id.trim()))
        .ok_or_else(|| t("server.acceptance.noRow", &[("row", row_id.trim().to_owned().into())]))
}

/// Writes a worker's verdict into its row: 结果, 证据, and the compare pairs it brings.
pub fn apply_acceptance_check(doc: &mut BaseDocument, check: &AcceptanceCheck, now: i64) -> Result<(), String> {
    let row = row_mut(doc, &check.row)?;
    row.cells.insert(ACC_COL_RESULT.to_owned(), text_cell(check.result.as_str()));
    if !check.proof.trim().is_empty() {
        row.cells.insert(ACC_COL_PROOF.to_owned(), text_cell(check.proof.trim()));
    }
    if !check.compare.is_empty() {
        let mut shots = compare_of(row);
        for pair in &check.compare {
            merge_compare_pair(&mut shots, pair.clone());
        }
        row.cells.insert(ACC_COL_COMPARE.to_owned(), BaseCellValue::Compare { shots });
    }
    row.updated_at = now;
    Ok(())
}

/// Puts `asset` on one side of the row's pair named `label` (else its first pair, else a new default pair) and returns
/// the row's pairs. A before image needs the pair to exist or the row to have no pairs yet; a pair with only a before
/// waits for its after, so it keeps `after` empty until one comes.
pub fn attach_compare_evidence(
    doc: &mut BaseDocument,
    row_id: &str,
    side: EvidenceSide,
    label: Option<&str>,
    asset: &str,
    now: i64,
) -> Result<Vec<ComparePair>, String> {
    let row = row_mut(doc, row_id)?;
    let mut shots = compare_of(row);
    let label = label
        .map(str::trim)
        .filter(|l| !l.is_empty())
        .map(str::to_owned)
        .or_else(|| shots.first().map(|p| p.label.clone()))
        .unwrap_or_else(|| t("server.acceptance.defaultLabel", &[]));
    let idx = match shots.iter().position(|p| p.label == label) {
        Some(idx) => idx,
        None => {
            shots.push(ComparePair {
                label,
                before: None,
                after: String::new(),
                annotations: Vec::new(),
            });
            shots.len() - 1
        }
    };
    match side {
        EvidenceSide::Before => shots[idx].before = Some(asset.to_owned()),
        EvidenceSide::After => shots[idx].after = asset.to_owned(),
    }
    row.cells.insert(ACC_COL_COMPARE.to_owned(), BaseCellValue::Compare { shots: shots.clone() });
    row.updated_at = now;
    Ok(shots)
}

/// Makes sure the table has the 对比 column, so evidence can land on a general table too.
pub fn ensure_compare_column(doc: &mut BaseDocument) {
    let Some(sheet) = sheet_of_mut(doc) else {
        return;
    };
    if sheet.columns.iter().any(|c| c.id == ACC_COL_COMPARE) {
        return;
    }
    let at = sheet.columns.iter().position(|c| c.id == ACC_COL_PROOF).map_or(sheet.columns.len(), |i| i + 1);
    sheet.columns.insert(at, col(ACC_COL_COMPARE, "compare", BaseColumnKind::Compare, 200));
}

/// Sets one row's verdict as a person reviewing it, keeping everything else.
pub fn set_row_result(doc: &mut BaseDocument, row_id: &str, result: AcceptanceResult, now: i64) -> Result<(), String> {
    let row = row_mut(doc, row_id)?;
    row.cells.insert(ACC_COL_RESULT.to_owned(), text_cell(result.as_str()));
    row.updated_at = now;
    Ok(())
}

/// A new 走查发现 row, found while reviewing after dispatch or before it.
pub fn add_finding_row(doc: &mut BaseDocument, standard: &str, now: i64) -> Option<String> {
    let sheet = sheet_of_mut(doc)?;
    let id = next_row_id(sheet);
    let mut row = standard_row(id.clone(), standard, AcceptanceRowKind::Finding, now);
    row.cells.insert(ACC_COL_RESULT.to_owned(), text_cell(AcceptanceResult::Fail.as_str()));
    sheet.rows.push(row);
    Some(id)
}

fn embeds(block: &DocBlock, note_id: &str) -> bool {
    matches!(&block.kind, BlockKind::BaseEmbed { note_id: id, .. } if id == note_id)
        || block.children.as_deref().is_some_and(|c| c.iter().any(|b| embeds(b, note_id)))
}

fn free_block_id(blocks: &[DocBlock], n: &mut usize) -> String {
    fn taken(blocks: &[DocBlock], id: &str) -> bool {
        blocks.iter().any(|b| b.id == id || b.children.as_deref().is_some_and(|c| taken(c, id)))
    }
    loop {
        let id = format!("b_acc{n}");
        *n += 1;
        if !taken(blocks, &id) {
            return id;
        }
    }
}

/// Makes an issue body embed its acceptance table: a `![[note:id]]` line that came back from Markdown turns back into
/// the embed, and a body without one gets a 验收标准 section holding it.
pub fn ensure_acceptance_embed(blocks: &mut Vec<DocBlock>, note_id: &str) {
    let line = format!("![[note:{note_id}]]");
    for block in blocks.iter_mut() {
        if matches!(&block.kind, BlockKind::Prose { text } if text.trim() == line) {
            block.kind = BlockKind::BaseEmbed {
                note_id: note_id.to_owned(),
                sheet_id: None,
                view_id: None,
            };
        }
    }
    if blocks.iter().any(|b| embeds(b, note_id)) {
        return;
    }
    let mut n = 1;
    let heading = free_block_id(blocks, &mut n);
    let embed = free_block_id(blocks, &mut n);
    blocks.push(DocBlock {
        id: heading,
        kind: BlockKind::Heading {
            level: 2,
            text: t("server.acceptance.heading", &[]),
        },
        collapsed: None,
        children: None,
    });
    blocks.push(DocBlock {
        id: embed,
        kind: BlockKind::BaseEmbed {
            note_id: note_id.to_owned(),
            sheet_id: None,
            view_id: None,
        },
        collapsed: None,
        children: None,
    });
}

/// The body without its acceptance section, for prompts that list the table's rows themselves.
pub fn drop_acceptance_embed(blocks: &mut Vec<DocBlock>, note_id: &str) {
    let heading = t("server.acceptance.heading", &[]);
    let line = format!("![[note:{note_id}]]");
    let is_embed = |b: &DocBlock| embeds(b, note_id) || matches!(&b.kind, BlockKind::Prose { text } if text.trim() == line);
    let mut out: Vec<DocBlock> = Vec::with_capacity(blocks.len());
    for block in blocks.drain(..) {
        if is_embed(&block) {
            if out
                .last()
                .is_some_and(|prev| matches!(&prev.kind, BlockKind::Heading { text, .. } if text.trim() == heading))
            {
                out.pop();
            }
            continue;
        }
        out.push(block);
    }
    *blocks = out;
}

#[cfg(test)]
mod tests {
    use super::*;

    fn standards(items: &[&str]) -> Vec<String> {
        items.iter().map(|s| (*s).to_owned()).collect()
    }

    #[test]
    fn presets_seed_pending_standard_rows_with_short_ids() {
        let doc = acceptance_base_document(AcceptancePreset::General, &standards(&["跑通测试", " ", "页面能打开"]), None, 5);
        let rows = acceptance_rows(&doc);
        assert_eq!(rows.iter().map(|r| r.id.as_str()).collect::<Vec<_>>(), ["r1", "r2"]);
        assert!(
            rows.iter()
                .all(|r| r.kind == AcceptanceRowKind::Standard && r.result == AcceptanceResult::Pending)
        );
        assert!(is_acceptance_table(&doc));
        assert!(!doc.sheets[0].columns.iter().any(|c| c.kind == BaseColumnKind::Compare));

        let ui = acceptance_base_document(AcceptancePreset::UiReview, &[], Some("vibevalley"), 5);
        let ids: Vec<&str> = ui.sheets[0].columns.iter().map(|c| c.id.as_str()).collect();
        for want in [ACC_COL_COMPARE, ACC_COL_MODULE, ACC_COL_SEVERITY, ACC_COL_TO_ISSUE] {
            assert!(ids.contains(&want), "{want} in {ids:?}");
        }
        assert_eq!(ui.sheets[0].views[0].kind, BaseViewKind::Gallery);
    }

    #[test]
    fn progress_counts_rows_by_result() {
        let mut doc = acceptance_base_document(AcceptancePreset::General, &standards(&["a", "b", "c", "d"]), None, 1);
        set_row_result(&mut doc, "r1", AcceptanceResult::Pass, 2).unwrap();
        set_row_result(&mut doc, "r2", AcceptanceResult::Fail, 2).unwrap();
        set_row_result(&mut doc, "r3", AcceptanceResult::NotApplicable, 2).unwrap();
        assert_eq!(
            acceptance_progress(&doc),
            AcceptanceProgress {
                passed: 1,
                failed: 1,
                pending: 1,
                not_applicable: 1,
                total: 4
            }
        );
        let mut files = BTreeMap::new();
        files.insert(
            "structure/base.json".to_owned(),
            crate::note::base::serialize_base_document(&doc).unwrap().into_bytes(),
        );
        assert_eq!(acceptance_progress_of_files(NoteType::Base, &files).map(|p| p.total), Some(4));
        assert_eq!(acceptance_progress_of_files(NoteType::Doc, &files), None);
    }

    #[test]
    fn standards_lock_after_dispatch_and_new_rows_become_supplements() {
        let before = acceptance_base_document(AcceptancePreset::General, &standards(&["a", "b"]), None, 1);

        let mut edited = before.clone();
        edited.sheets[0].rows[0].cells.insert(ACC_COL_STANDARD.to_owned(), text_cell("a, changed"));
        assert!(settle_acceptance_edit(&before, &mut edited.clone(), false, "user", 2).is_ok());
        assert_eq!(
            settle_acceptance_edit(&before, &mut edited, true, "user", 2),
            Err(AcceptanceEditError::StandardLocked { row: "r1".into() })
        );

        let mut removed = before.clone();
        removed.sheets[0].rows.remove(1);
        assert_eq!(
            settle_acceptance_edit(&before, &mut removed, true, "user", 2),
            Err(AcceptanceEditError::StandardRemoved { row: "r2".into() })
        );

        let mut emptied = BaseDocument {
            version: 1,
            sheets: Vec::new(),
        };
        assert_eq!(
            settle_acceptance_edit(&before, &mut emptied, true, "user", 2),
            Err(AcceptanceEditError::StandardRemoved { row: "r1".into() }),
            "dropping the sheet drops its standards"
        );

        let mut added = before.clone();
        added.sheets[0].rows.push(standard_row("r3".into(), "c", AcceptanceRowKind::Standard, 2));
        set_row_result(&mut added, "r1", AcceptanceResult::Pass, 2).unwrap();
        settle_acceptance_edit(&before, &mut added, true, "Ada", 86_400_000).unwrap();
        let rows = acceptance_rows(&added);
        assert_eq!(rows[2].kind, AcceptanceRowKind::Supplement);
        let r1 = &added.sheets[0].rows[0];
        assert_eq!(text_of(r1, ACC_COL_VERIFIER), "Ada");
        assert_eq!(text_of(r1, ACC_COL_VERIFIED_AT), "1970-01-02");
        assert_eq!(text_of(&added.sheets[0].rows[1], ACC_COL_VERIFIER), "");
    }

    #[test]
    fn checks_write_by_row_id_and_merge_compare_pairs_by_label() {
        let mut doc = acceptance_base_document(AcceptancePreset::UiReview, &standards(&["a"]), None, 1);
        let pair = |label: &str, after: &str| ComparePair {
            label: label.into(),
            before: Some("asset/before.png".into()),
            after: after.into(),
            annotations: vec![],
        };
        let check = AcceptanceCheck {
            row: "r1".into(),
            result: AcceptanceResult::Pass,
            proof: "cargo test ok".into(),
            compare: vec![pair("浅色", "asset/a1.png")],
        };
        apply_acceptance_check(&mut doc, &check, 3).unwrap();
        apply_acceptance_check(
            &mut doc,
            &AcceptanceCheck {
                compare: vec![pair("浅色", "asset/a2.png"), pair("深色", "asset/d.png")],
                ..check.clone()
            },
            4,
        )
        .unwrap();
        let row = &acceptance_rows(&doc)[0];
        assert_eq!((row.result, row.proof.as_str()), (AcceptanceResult::Pass, "cargo test ok"));
        assert_eq!(
            row.compare.iter().map(|p| (p.label.as_str(), p.after.as_str())).collect::<Vec<_>>(),
            [("浅色", "asset/a2.png"), ("深色", "asset/d.png")]
        );
        assert!(apply_acceptance_check(&mut doc, &AcceptanceCheck { row: "r9".into(), ..check }, 5).is_err());

        let shots = attach_compare_evidence(&mut doc, "r1", EvidenceSide::Before, Some("窄屏"), "asset/n0.png", 6).unwrap();
        assert_eq!(shots[2].before.as_deref(), Some("asset/n0.png"));
        assert_eq!(shots[2].after, "");
        let shots = attach_compare_evidence(&mut doc, "r1", EvidenceSide::After, None, "asset/first.png", 6).unwrap();
        assert_eq!(shots[0].after, "asset/first.png");
    }

    #[test]
    fn bodies_embed_the_table_once_even_after_a_markdown_round_trip() {
        let mut blocks = crate::note::doc::markdown_to_blocks("做个按钮");
        ensure_acceptance_embed(&mut blocks, "n_acc");
        ensure_acceptance_embed(&mut blocks, "n_acc");
        assert_eq!(blocks.iter().filter(|b| embeds(b, "n_acc")).count(), 1);
        let md = crate::note::doc::blocks_to_markdown(&blocks);
        let mut again = crate::note::doc::markdown_to_blocks(&md);
        ensure_acceptance_embed(&mut again, "n_acc");
        assert_eq!(again.iter().filter(|b| embeds(b, "n_acc")).count(), 1);
        assert_eq!(again.len(), blocks.len());
        drop_acceptance_embed(&mut again, "n_acc");
        assert_eq!(crate::note::doc::blocks_to_markdown(&again).trim(), "做个按钮");
    }

    #[test]
    fn replacing_standards_keeps_matching_rows_and_findings() {
        let mut doc = acceptance_base_document(AcceptancePreset::General, &standards(&["a", "b"]), None, 1);
        set_row_result(&mut doc, "r2", AcceptanceResult::Pass, 2).unwrap();
        add_finding_row(&mut doc, "按钮错位", 2);
        replace_standards(&mut doc, &standards(&["b", "c"]), 3);
        let rows = acceptance_rows(&doc);
        assert_eq!(
            rows.iter().map(|r| (r.id.as_str(), r.standard.as_str(), r.result)).collect::<Vec<_>>(),
            [
                ("r2", "b", AcceptanceResult::Pass),
                ("r1", "c", AcceptanceResult::Pending),
                ("r3", "按钮错位", AcceptanceResult::Fail)
            ]
        );
    }
}
