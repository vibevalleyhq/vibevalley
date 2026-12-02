//! Multi-Dimensional Database Base kernel (`#32`, `#38`, `#40`):
//! - [`BaseDocument`] stored in `structure/base.json`
//! - Pure view projection [`project_base_view`] (filter, sort, group_by, summary ops)
//! - Row upsert & Agent Action prompt template substitution

use std::cmp::Ordering;
use std::collections::{BTreeMap, HashMap};

use regex::Regex;
use serde::{Deserialize, Serialize};
use url::Url;
use vibevalley_protocol::{
    BaseCellValue, BaseColumn, BaseColumnKind, BaseDateBounds, BaseFilterConjunction, BaseFilterGroup, BaseFilterOp, BaseFilterRule, BaseGroupSnapshot,
    BaseRatingRange, BaseRow, BaseSheet, BaseSheetMeta, BaseSortRule, BaseSummaryConfig, BaseSummaryOp, BaseSummaryResult, BaseTimeline, BaseTimelineBar,
    BaseTimelineSpan, BaseTimelineTick, BaseUpsertRowRequest, BaseViewConfig, BaseViewKind, BaseViewRequest, BaseViewSnapshot, EntityKind, JsNumber,
    NoteLinkRef, RelationKind,
};

use crate::links::{dedup_links, extract_markdown_links};

/// Current `structure/base.json` schema version.
pub const BASE_SCHEMA_VERSION: u32 = 1;

/// On-disk JSON shape of `structure/base.json`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct BaseDocument {
    pub version: u32,
    pub sheets: Vec<BaseSheet>,
}

impl Default for BaseDocument {
    fn default() -> Self {
        Self {
            version: BASE_SCHEMA_VERSION,
            sheets: Vec::new(),
        }
    }
}

pub fn parse_base_document(raw: &str) -> Result<BaseDocument, String> {
    let mut doc: BaseDocument = serde_json::from_str(raw).map_err(|e| format!("invalid base.json: {e}"))?;
    if doc.version == 0 {
        doc.version = BASE_SCHEMA_VERSION;
    }
    Ok(doc)
}

pub fn serialize_base_document(doc: &BaseDocument) -> Result<String, String> {
    let mut out = serde_json::to_string_pretty(doc).map_err(|e| e.to_string())?;
    out.push('\n');
    Ok(out)
}

/// Structured field-level validation diagnostic returned when row cells violate column schema or constraints.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct BaseValidationError {
    pub column_id: String,
    pub column_name: String,
    pub message: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub allowed_values: Option<Vec<String>>,
}

impl std::fmt::Display for BaseValidationError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "[{} ({})]: {}", self.column_id, self.column_name, self.message)?;
        if let Some(allowed) = &self.allowed_values
            && !allowed.is_empty()
        {
            write!(f, " (allowed: {})", allowed.join(", "))?;
        }
        Ok(())
    }
}

impl std::error::Error for BaseValidationError {}

impl vibevalley_kit::core::fault::Reportable for BaseValidationError {
    fn error_class(&self) -> vibevalley_kit::core::fault::ErrorClass {
        vibevalley_kit::core::fault::ErrorClass::InvalidInput
    }
}

impl From<BaseValidationError> for vibevalley_protocol::ApiError {
    fn from(err: BaseValidationError) -> Self {
        Self::new(vibevalley_protocol::BizCode::InvalidInput, err.to_string())
    }
}

pub fn format_validation_errors(errors: &[BaseValidationError]) -> String {
    errors.iter().map(ToString::to_string).collect::<Vec<_>>().join("; ")
}

/// Returns the primary display column of `sheet`, falling back to the first `text` column or first column.
pub fn primary_column(sheet: &BaseSheet) -> Option<&BaseColumn> {
    sheet
        .columns
        .iter()
        .find(|c| c.is_primary == Some(true))
        .or_else(|| sheet.columns.iter().find(|c| c.kind == BaseColumnKind::Text))
        .or_else(|| sheet.columns.first())
}

/// Ensures `sheet` has exactly one primary column (`is_primary = Some(true)`), defaulting to the first `text` column.
pub fn ensure_primary_column(sheet: &mut BaseSheet) {
    if sheet.columns.is_empty() {
        return;
    }
    let primary_idx = sheet
        .columns
        .iter()
        .position(|c| c.is_primary == Some(true))
        .or_else(|| sheet.columns.iter().position(|c| c.kind == BaseColumnKind::Text))
        .unwrap_or(0);
    for (idx, col) in sheet.columns.iter_mut().enumerate() {
        col.is_primary = if idx == primary_idx { Some(true) } else { None };
    }
}

fn cell_title(row: &BaseRow, column_id: &str) -> Option<String> {
    let text = cell_as_text(row.cells.get(column_id)?).trim().to_owned();
    (!text.is_empty()).then_some(text)
}

/// Extracts the non-empty primary column title of `row`, if present.
pub fn row_primary_title(sheet: &BaseSheet, row: &BaseRow) -> Option<String> {
    cell_title(row, &primary_column(sheet)?.id)
}

/// A row's name in a view: its cell in the title column (`BaseViewSnapshot.primary_column_id`), else its id.
pub fn row_title(row: &BaseRow, title_column_id: Option<&str>) -> String {
    title_column_id.and_then(|id| cell_title(row, id)).unwrap_or_else(|| row.id.clone())
}

fn cell_tag_name(cell: &BaseCellValue) -> &'static str {
    match cell {
        BaseCellValue::Text { .. } => "text",
        BaseCellValue::Number { .. } => "number",
        BaseCellValue::Bool { .. } => "bool",
        BaseCellValue::Strings { .. } => "strings",
        BaseCellValue::Progress { .. } => "progress",
        BaseCellValue::DateRange { .. } => "dateRange",
        BaseCellValue::IssueRef { .. } => "issueRef",
        BaseCellValue::NoteRef { .. } => "noteRef",
        BaseCellValue::AgentRef { .. } => "agentRef",
        BaseCellValue::AgentRun { .. } => "agentRun",
        BaseCellValue::Compare { .. } => "compare",
    }
}

fn is_compatible_cell(kind: BaseColumnKind, cell: &BaseCellValue) -> bool {
    match kind {
        BaseColumnKind::Text | BaseColumnKind::Select | BaseColumnKind::Url => matches!(cell, BaseCellValue::Text { .. }),
        BaseColumnKind::Number | BaseColumnKind::Rating => matches!(cell, BaseCellValue::Number { .. }),
        BaseColumnKind::MultiSelect => matches!(cell, BaseCellValue::Strings { .. }),
        BaseColumnKind::Date => matches!(cell, BaseCellValue::Text { .. } | BaseCellValue::DateRange { .. }),
        BaseColumnKind::Checkbox => matches!(cell, BaseCellValue::Bool { .. }),
        BaseColumnKind::Media => matches!(cell, BaseCellValue::Text { .. } | BaseCellValue::Strings { .. }),
        BaseColumnKind::IssueRef => matches!(cell, BaseCellValue::IssueRef { .. }),
        BaseColumnKind::AgentRef => matches!(cell, BaseCellValue::AgentRef { .. }),
        BaseColumnKind::AgentAction => matches!(cell, BaseCellValue::AgentRun { .. }),
        BaseColumnKind::NoteRef => matches!(cell, BaseCellValue::NoteRef { .. }),
        BaseColumnKind::Progress => matches!(cell, BaseCellValue::Progress { .. } | BaseCellValue::Number { .. }),
        BaseColumnKind::Compare => matches!(cell, BaseCellValue::Compare { .. }),
        BaseColumnKind::Formula => true,
    }
}

fn date_prefix(raw: &str) -> Option<&str> {
    let trimmed = raw.trim();
    // `get` returns None when byte 10 falls inside a multi-byte character, which is not a date either.
    if let Some(day) = trimmed.get(..10) {
        let b = day.as_bytes();
        if b[0..4].iter().all(u8::is_ascii_digit)
            && b[4] == b'-'
            && b[5..7].iter().all(u8::is_ascii_digit)
            && b[7] == b'-'
            && b[8..10].iter().all(u8::is_ascii_digit)
        {
            let m: u32 = day[5..7].parse().ok()?;
            let d: u32 = day[8..10].parse().ok()?;
            if (1..=12).contains(&m) && (1..=31).contains(&d) {
                return Some(day);
            }
        }
    }
    None
}

fn parse_date_bounds(cell: &BaseCellValue) -> Result<(Option<String>, Option<String>), String> {
    match cell {
        BaseCellValue::DateRange { start, end } => {
            let s = start.trim();
            if !s.is_empty() && date_prefix(s).is_none() {
                return Err(format!("invalid ISO date '{s}'"));
            }
            if let Some(e) = end.as_deref().map(str::trim).filter(|v| !v.is_empty()) {
                if date_prefix(e).is_none() {
                    return Err(format!("invalid ISO end date '{e}'"));
                }
                if !s.is_empty() && e < s {
                    return Err(format!("date range end '{e}' is before start '{s}'"));
                }
                return Ok(((!s.is_empty()).then(|| s.to_owned()), Some(e.to_owned())));
            }
            Ok(((!s.is_empty()).then(|| s.to_owned()), None))
        }
        BaseCellValue::Text { value } => {
            let t = value.trim();
            if t.is_empty() {
                return Ok((None, None));
            }
            if let Some((a, b)) = split_date_range(t) {
                let sa = a.trim();
                let sb = b.trim();
                if !sa.is_empty() && date_prefix(sa).is_none() {
                    return Err(format!("invalid ISO date '{sa}'"));
                }
                if !sb.is_empty() && date_prefix(sb).is_none() {
                    return Err(format!("invalid ISO end date '{sb}'"));
                }
                if !sa.is_empty() && !sb.is_empty() && sb < sa {
                    return Err(format!("date range end '{sb}' is before start '{sa}'"));
                }
                return Ok(((!sa.is_empty()).then(|| sa.to_owned()), (!sb.is_empty()).then(|| sb.to_owned())));
            }
            if date_prefix(t).is_none() {
                return Err(format!("invalid ISO date '{t}' (expected YYYY-MM-DD)"));
            }
            Ok((Some(t.to_owned()), None))
        }
        _ => Err("expected date text or dateRange".to_owned()),
    }
}

/// A rating column's range of stars: `ratingMax`, else `max`, else 5; from `min`, else 0.
pub fn rating_range(constraints: Option<&vibevalley_protocol::BaseColumnConstraints>) -> BaseRatingRange {
    let max = constraints
        .and_then(|c| c.rating_max)
        .map(f64::from)
        .or_else(|| constraints.and_then(|c| c.max).map(|m| m.0))
        .unwrap_or(5.0);
    let min = constraints.and_then(|c| c.min).map(|m| m.0).unwrap_or(0.0);
    BaseRatingRange {
        min: JsNumber(min),
        max: JsNumber(max),
    }
}

/// Validates a complete or merged row `cells` map against `sheet.columns` constraints and uniqueness across `existing_rows`.
pub fn validate_row_cells(
    sheet: &BaseSheet,
    row_id: Option<&str>,
    cells: &BTreeMap<String, BaseCellValue>,
    existing_rows: &[BaseRow],
) -> Result<(), Vec<BaseValidationError>> {
    let mut errors = Vec::new();
    let cols_by_id: HashMap<&str, &BaseColumn> = sheet.columns.iter().map(|c| (c.id.as_str(), c)).collect();

    for col_id in cells.keys() {
        if !cols_by_id.contains_key(col_id.as_str()) {
            errors.push(BaseValidationError {
                column_id: col_id.clone(),
                column_name: col_id.clone(),
                message: format!("unknown column '{col_id}'"),
                allowed_values: None,
            });
        }
    }

    for col in &sheet.columns {
        if col.kind == BaseColumnKind::Formula {
            continue;
        }
        let cell = cells.get(&col.id);
        let constraints = col.constraints.as_ref();

        if constraints.and_then(|c| c.required) == Some(true) && cell_is_empty(cell) {
            errors.push(BaseValidationError {
                column_id: col.id.clone(),
                column_name: col.name.clone(),
                message: "field is required".to_owned(),
                allowed_values: None,
            });
            continue;
        }

        let Some(val) = cell else {
            continue;
        };

        if !is_compatible_cell(col.kind, val) {
            errors.push(BaseValidationError {
                column_id: col.id.clone(),
                column_name: col.name.clone(),
                message: format!("cell tag '{}' is incompatible with column kind '{:?}'", cell_tag_name(val), col.kind),
                allowed_values: None,
            });
            continue;
        }

        if constraints.and_then(|c| c.unique) == Some(true) && !cell_is_empty(Some(val)) {
            let needle = cell_as_text(val).trim().to_ascii_lowercase();
            let dup = existing_rows.iter().any(|other| {
                if row_id.is_some_and(|rid| other.id == rid) {
                    return false;
                }
                other
                    .cells
                    .get(&col.id)
                    .map(|c| cell_as_text(c).trim().to_ascii_lowercase() == needle)
                    .unwrap_or(false)
            });
            if dup {
                errors.push(BaseValidationError {
                    column_id: col.id.clone(),
                    column_name: col.name.clone(),
                    message: format!("value '{}' must be unique", cell_as_text(val).trim()),
                    allowed_values: None,
                });
            }
        }

        match col.kind {
            BaseColumnKind::Select => {
                if let BaseCellValue::Text { value } = val
                    && !value.trim().is_empty()
                    && let Some(opts) = &col.options
                    && !opts.is_empty()
                {
                    let allow_create = constraints.and_then(|c| c.allow_create_option) == Some(true);
                    let strict = constraints.and_then(|c| c.strict_options).unwrap_or(!allow_create);
                    if strict && !opts.iter().any(|o| o.value == value.trim()) {
                        let allowed: Vec<String> = opts.iter().map(|o| o.value.clone()).collect();
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: format!("option '{}' is not in allowed options", value.trim()),
                            allowed_values: Some(allowed),
                        });
                    }
                }
            }
            BaseColumnKind::MultiSelect => {
                if let BaseCellValue::Strings { items } = val {
                    if let Some(max_sel) = constraints.and_then(|c| c.max_selected)
                        && items.len() > max_sel as usize
                    {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: format!("selected {} options, max allowed is {max_sel}", items.len()),
                            allowed_values: None,
                        });
                    }
                    if let Some(opts) = &col.options
                        && !opts.is_empty()
                    {
                        let allow_create = constraints.and_then(|c| c.allow_create_option) == Some(true);
                        let strict = constraints.and_then(|c| c.strict_options).unwrap_or(!allow_create);
                        if strict {
                            let bad: Vec<String> = items
                                .iter()
                                .filter(|item| !item.trim().is_empty() && !opts.iter().any(|o| o.value == item.trim()))
                                .cloned()
                                .collect();
                            if !bad.is_empty() {
                                let allowed: Vec<String> = opts.iter().map(|o| o.value.clone()).collect();
                                errors.push(BaseValidationError {
                                    column_id: col.id.clone(),
                                    column_name: col.name.clone(),
                                    message: format!("invalid multiSelect option(s): {}", bad.join(", ")),
                                    allowed_values: Some(allowed),
                                });
                            }
                        }
                    }
                }
            }
            BaseColumnKind::Number => {
                if let BaseCellValue::Number { value } = val {
                    let n = value.0;
                    if !n.is_finite() {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: "number must be finite".to_owned(),
                            allowed_values: None,
                        });
                    } else {
                        if let Some(min) = constraints.and_then(|c| c.min)
                            && n < min.0
                        {
                            errors.push(BaseValidationError {
                                column_id: col.id.clone(),
                                column_name: col.name.clone(),
                                message: format!("value {n} is below minimum {}", min.0),
                                allowed_values: None,
                            });
                        }
                        if let Some(max) = constraints.and_then(|c| c.max)
                            && n > max.0
                        {
                            errors.push(BaseValidationError {
                                column_id: col.id.clone(),
                                column_name: col.name.clone(),
                                message: format!("value {n} exceeds maximum {}", max.0),
                                allowed_values: None,
                            });
                        }
                        if let Some(prec) = constraints.and_then(|c| c.precision) {
                            let factor = 10_f64.powi(prec.min(10) as i32);
                            let scaled = n * factor;
                            if (scaled - scaled.round()).abs() > 1e-6 {
                                errors.push(BaseValidationError {
                                    column_id: col.id.clone(),
                                    column_name: col.name.clone(),
                                    message: format!("value {n} exceeds {prec} decimal places"),
                                    allowed_values: None,
                                });
                            }
                        }
                    }
                }
            }
            BaseColumnKind::Rating => {
                if let BaseCellValue::Number { value } = val {
                    let n = value.0;
                    let BaseRatingRange {
                        min: JsNumber(min_stars),
                        max: JsNumber(max_stars),
                    } = rating_range(constraints);
                    if !n.is_finite() || n < min_stars || n > max_stars {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: format!("rating {n} must be between {min_stars} and {max_stars}"),
                            allowed_values: None,
                        });
                    }
                }
            }
            BaseColumnKind::Progress => match val {
                BaseCellValue::Progress { current, total } => {
                    let cur = current.0;
                    if !cur.is_finite() || cur < 0.0 {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: "progress current value must be >= 0".to_owned(),
                            allowed_values: None,
                        });
                    } else if let Some(tot) = total {
                        if !tot.0.is_finite() || tot.0 <= 0.0 || cur > tot.0 {
                            errors.push(BaseValidationError {
                                column_id: col.id.clone(),
                                column_name: col.name.clone(),
                                message: format!("progress {cur} / {} is out of bounds", tot.0),
                                allowed_values: None,
                            });
                        }
                    } else if cur > 100.0 {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: format!("percentage progress {cur} cannot exceed 100"),
                            allowed_values: None,
                        });
                    }
                }
                BaseCellValue::Number { value } if !value.0.is_finite() || value.0 < 0.0 || value.0 > 100.0 => {
                    errors.push(BaseValidationError {
                        column_id: col.id.clone(),
                        column_name: col.name.clone(),
                        message: format!("progress {} must be between 0 and 100", value.0),
                        allowed_values: None,
                    });
                }
                _ => {}
            },
            BaseColumnKind::Text | BaseColumnKind::Url => {
                if let BaseCellValue::Text { value } = val {
                    let char_len = value.chars().count();
                    if let Some(min_len) = constraints.and_then(|c| c.min_len)
                        && !value.is_empty()
                        && char_len < min_len as usize
                    {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: format!("length {char_len} is shorter than minimum {min_len}"),
                            allowed_values: None,
                        });
                    }
                    if let Some(max_len) = constraints.and_then(|c| c.max_len)
                        && char_len > max_len as usize
                    {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: format!("length {char_len} exceeds maximum {max_len}"),
                            allowed_values: None,
                        });
                    }
                    if let Some(pat) = constraints.and_then(|c| c.pattern.as_deref()).filter(|p| !p.trim().is_empty())
                        && !value.is_empty()
                    {
                        match Regex::new(pat) {
                            Ok(re) => {
                                if !re.is_match(value) {
                                    errors.push(BaseValidationError {
                                        column_id: col.id.clone(),
                                        column_name: col.name.clone(),
                                        message: format!("value does not match pattern '{pat}'"),
                                        allowed_values: None,
                                    });
                                }
                            }
                            Err(e) => {
                                errors.push(BaseValidationError {
                                    column_id: col.id.clone(),
                                    column_name: col.name.clone(),
                                    message: format!("invalid column regex pattern '{pat}': {e}"),
                                    allowed_values: None,
                                });
                            }
                        }
                    }
                    if col.kind == BaseColumnKind::Url && !value.trim().is_empty() {
                        match Url::parse(value.trim()) {
                            Ok(parsed) if matches!(parsed.scheme(), "http" | "https") => {}
                            Ok(parsed) => {
                                errors.push(BaseValidationError {
                                    column_id: col.id.clone(),
                                    column_name: col.name.clone(),
                                    message: format!("URL scheme '{}' is not allowed (use http or https)", parsed.scheme()),
                                    allowed_values: None,
                                });
                            }
                            Err(e) => {
                                errors.push(BaseValidationError {
                                    column_id: col.id.clone(),
                                    column_name: col.name.clone(),
                                    message: format!("invalid URL: {e}"),
                                    allowed_values: None,
                                });
                            }
                        }
                    }
                }
            }
            BaseColumnKind::Date => match parse_date_bounds(val) {
                Ok((start, end)) => {
                    if let Some(min_d) = constraints.and_then(|c| c.min_date.as_deref()).and_then(date_prefix)
                        && let Some(s) = start.as_deref().and_then(date_prefix)
                        && s < min_d
                    {
                        errors.push(BaseValidationError {
                            column_id: col.id.clone(),
                            column_name: col.name.clone(),
                            message: format!("date {s} is before minimum {min_d}"),
                            allowed_values: None,
                        });
                    }
                    if let Some(max_d) = constraints.and_then(|c| c.max_date.as_deref()).and_then(date_prefix) {
                        let check_d = end.as_deref().or(start.as_deref()).and_then(date_prefix);
                        if let Some(d) = check_d
                            && d > max_d
                        {
                            errors.push(BaseValidationError {
                                column_id: col.id.clone(),
                                column_name: col.name.clone(),
                                message: format!("date {d} exceeds maximum {max_d}"),
                                allowed_values: None,
                            });
                        }
                    }
                }
                Err(msg) => {
                    errors.push(BaseValidationError {
                        column_id: col.id.clone(),
                        column_name: col.name.clone(),
                        message: msg,
                        allowed_values: None,
                    });
                }
            },
            BaseColumnKind::Checkbox
            | BaseColumnKind::Media
            | BaseColumnKind::IssueRef
            | BaseColumnKind::AgentRef
            | BaseColumnKind::AgentAction
            | BaseColumnKind::NoteRef
            | BaseColumnKind::Compare
            | BaseColumnKind::Formula => {}
        }
    }

    if errors.is_empty() { Ok(()) } else { Err(errors) }
}

/// Formats any [`BaseCellValue`] into a compact display string for previews, sorting, and prompt substitution.
pub fn cell_as_text(cell: &BaseCellValue) -> String {
    match cell {
        BaseCellValue::Text { value } => value.clone(),
        BaseCellValue::Number { value } => format_js_number(value.0),
        BaseCellValue::Bool { value } => if *value { "true" } else { "false" }.to_owned(),
        BaseCellValue::Strings { items } => items.join(", "),
        BaseCellValue::Progress { current, total } => match total {
            Some(t) if t.0 > 0.0 => format!("{} / {}", format_js_number(current.0), format_js_number(t.0)),
            _ => format!("{}%", format_js_number(current.0)),
        },
        BaseCellValue::DateRange { start, end } => match end {
            Some(e) if !e.is_empty() && e != start => format!("{start} -> {e}"),
            _ => start.clone(),
        },
        BaseCellValue::IssueRef { issue_id } => issue_id.clone(),
        BaseCellValue::NoteRef { note_id } => note_id.clone(),
        BaseCellValue::AgentRef { agent_id } => agent_id.clone(),
        BaseCellValue::AgentRun { summary, status, .. } => summary.clone().unwrap_or_else(|| status.clone()),
        BaseCellValue::Compare { shots } => shots.iter().map(|p| p.label.as_str()).collect::<Vec<_>>().join(", "),
    }
}

fn format_js_number(n: f64) -> String {
    if (n - n.round()).abs() < 1e-9 && n.abs() < 1e15 {
        format!("{}", n.round() as i64)
    } else {
        let s = format!("{n:.4}");
        s.trim_end_matches('0').trim_end_matches('.').to_owned()
    }
}

/// A cell as a number: a progress cell as its percent, a text cell parsed, a bool as 1 or 0; other cells are none.
pub fn cell_as_number(cell: &BaseCellValue) -> Option<f64> {
    match cell {
        BaseCellValue::Number { value } => Some(value.0),
        BaseCellValue::Progress { current, total } => match total {
            Some(t) if t.0 > 0.0 => Some((current.0 / t.0) * 100.0),
            _ => Some(current.0),
        },
        BaseCellValue::Text { value } => value.trim().parse::<f64>().ok(),
        BaseCellValue::Bool { value } => Some(if *value { 1.0 } else { 0.0 }),
        BaseCellValue::Strings { .. }
        | BaseCellValue::DateRange { .. }
        | BaseCellValue::IssueRef { .. }
        | BaseCellValue::NoteRef { .. }
        | BaseCellValue::AgentRef { .. }
        | BaseCellValue::AgentRun { .. }
        | BaseCellValue::Compare { .. } => None,
    }
}

/// The values a multi-value cell holds: a strings cell's non-empty items, or a text cell split at commas, except that a
/// `data:` URI stays one value whatever commas its payload holds.
pub fn cell_items(cell: &BaseCellValue) -> Vec<String> {
    match cell {
        BaseCellValue::Strings { items } => items.iter().map(|s| s.trim()).filter(|s| !s.is_empty()).map(str::to_owned).collect(),
        BaseCellValue::Text { value } => {
            let trimmed = value.trim();
            if trimmed.is_empty() {
                Vec::new()
            } else if trimmed.get(..5).is_some_and(|p| p.eq_ignore_ascii_case("data:")) {
                vec![trimmed.to_owned()]
            } else {
                trimmed.split(',').map(str::trim).filter(|s| !s.is_empty()).map(str::to_owned).collect()
            }
        }
        BaseCellValue::Number { .. }
        | BaseCellValue::Bool { .. }
        | BaseCellValue::Progress { .. }
        | BaseCellValue::DateRange { .. }
        | BaseCellValue::IssueRef { .. }
        | BaseCellValue::NoteRef { .. }
        | BaseCellValue::AgentRef { .. }
        | BaseCellValue::AgentRun { .. } => Vec::new(),
        BaseCellValue::Compare { shots } => shots
            .iter()
            .flat_map(|p| p.before.iter().chain(std::iter::once(&p.after)))
            .map(|s| s.trim())
            .filter(|s| !s.is_empty())
            .map(str::to_owned)
            .collect(),
    }
}

/// The days a date cell's text names, as [`split_date_range`] and [`date_prefix`] read them on save.
pub fn date_bounds(text: &str) -> BaseDateBounds {
    let trimmed = text.trim();
    let day = |raw: &str| date_prefix(raw).map(str::to_owned);
    if trimmed.is_empty() {
        return BaseDateBounds::default();
    }
    match split_date_range(trimmed) {
        Some((start, end)) => BaseDateBounds {
            is_range: true,
            start: day(start),
            end: day(end),
        },
        None => BaseDateBounds {
            is_range: false,
            start: day(trimmed),
            end: None,
        },
    }
}

/// Whether a board or gallery card has anything to draw for the cell: not empty, and not an unticked checkbox or an
/// unrated rating, which a card would only draw as blank marks.
pub fn card_shows_cell(kind: BaseColumnKind, cell: Option<&BaseCellValue>) -> bool {
    if cell_is_empty(cell) {
        return false;
    }
    match (kind, cell) {
        (BaseColumnKind::Checkbox, Some(BaseCellValue::Bool { value })) => *value,
        (BaseColumnKind::Rating, Some(BaseCellValue::Number { value })) => value.0 > 0.0,
        _ => true,
    }
}

fn cell_is_empty(cell: Option<&BaseCellValue>) -> bool {
    match cell {
        None => true,
        Some(BaseCellValue::Text { value }) => value.trim().is_empty(),
        Some(BaseCellValue::Strings { items }) => items.is_empty(),
        Some(BaseCellValue::DateRange { start, end }) => start.trim().is_empty() && end.as_deref().is_none_or(|e| e.trim().is_empty()),
        Some(BaseCellValue::IssueRef { issue_id }) => issue_id.trim().is_empty(),
        Some(BaseCellValue::NoteRef { note_id }) => note_id.trim().is_empty(),
        Some(BaseCellValue::AgentRef { agent_id }) => agent_id.trim().is_empty(),
        Some(BaseCellValue::Compare { shots }) => shots.is_empty(),
        Some(BaseCellValue::Number { .. } | BaseCellValue::Bool { .. } | BaseCellValue::Progress { .. } | BaseCellValue::AgentRun { .. }) => false,
    }
}

fn matches_filter(row: &BaseRow, rule: &BaseFilterRule) -> bool {
    let cell = row.cells.get(&rule.column_id);
    let needle = rule.value.as_deref().unwrap_or("");
    let text = cell.map(cell_as_text).unwrap_or_default();
    match rule.op {
        BaseFilterOp::Empty => cell_is_empty(cell),
        BaseFilterOp::NotEmpty => !cell_is_empty(cell),
        BaseFilterOp::Eq => match cell {
            Some(BaseCellValue::Strings { items }) => {
                text.eq_ignore_ascii_case(needle) || items.iter().any(|item| item.trim().eq_ignore_ascii_case(needle.trim()))
            }
            _ => text.eq_ignore_ascii_case(needle),
        },
        BaseFilterOp::Neq => match cell {
            Some(BaseCellValue::Strings { items }) => {
                !text.eq_ignore_ascii_case(needle) && !items.iter().any(|item| item.trim().eq_ignore_ascii_case(needle.trim()))
            }
            _ => !text.eq_ignore_ascii_case(needle),
        },
        BaseFilterOp::Contains => text.to_ascii_lowercase().contains(&needle.to_ascii_lowercase()),
        BaseFilterOp::NotContains => !text.to_ascii_lowercase().contains(&needle.to_ascii_lowercase()),
        BaseFilterOp::StartsWith => text.to_ascii_lowercase().starts_with(&needle.to_ascii_lowercase()),
        BaseFilterOp::Gt | BaseFilterOp::Gte | BaseFilterOp::Lt | BaseFilterOp::Lte => {
            if let (Some(a), Ok(b)) = (cell.and_then(cell_as_number), needle.trim().parse::<f64>()) {
                match rule.op {
                    BaseFilterOp::Gt => a > b,
                    BaseFilterOp::Gte => a >= b,
                    BaseFilterOp::Lt => a < b,
                    BaseFilterOp::Lte => a <= b,
                    _ => false,
                }
            } else {
                false
            }
        }
        BaseFilterOp::IsAnyOf | BaseFilterOp::IsNoneOf => {
            let candidates = rule.values.as_deref().unwrap_or(&[]);
            let hit = match cell {
                Some(BaseCellValue::Strings { items }) => items.iter().any(|item| candidates.iter().any(|c| c.trim().eq_ignore_ascii_case(item.trim()))),
                _ => {
                    let trimmed = text.trim();
                    !trimmed.is_empty() && candidates.iter().any(|c| c.trim().eq_ignore_ascii_case(trimmed))
                }
            };
            if rule.op == BaseFilterOp::IsAnyOf { hit } else { !hit }
        }
        BaseFilterOp::Before => {
            let lhs = match cell {
                Some(BaseCellValue::DateRange { start, .. }) => start.as_str(),
                _ => text.as_str(),
            };
            !lhs.trim().is_empty() && lhs.trim() < needle.trim()
        }
        BaseFilterOp::After => {
            let lhs = match cell {
                Some(BaseCellValue::DateRange { start, .. }) => start.as_str(),
                _ => text.as_str(),
            };
            !lhs.trim().is_empty() && lhs.trim() > needle.trim()
        }
        BaseFilterOp::IsBetween => {
            let vals = rule.values.as_deref().unwrap_or(&[]);
            if let (Some(lo), Some(hi)) = (vals.first(), vals.get(1)) {
                if let (Some(a), Ok(n_lo), Ok(n_hi)) = (cell.and_then(cell_as_number), lo.trim().parse::<f64>(), hi.trim().parse::<f64>()) {
                    a >= n_lo && a <= n_hi
                } else {
                    let lhs = match cell {
                        Some(BaseCellValue::DateRange { start, .. }) => start.trim(),
                        _ => text.trim(),
                    };
                    !lhs.is_empty() && lhs >= lo.trim() && lhs <= hi.trim()
                }
            } else {
                false
            }
        }
    }
}

fn matches_filter_group(row: &BaseRow, group: &BaseFilterGroup) -> bool {
    let sub_groups = group.groups.as_deref().unwrap_or(&[]);
    if group.rules.is_empty() && sub_groups.is_empty() {
        return true;
    }
    match group.conjunction {
        BaseFilterConjunction::And => group.rules.iter().all(|r| matches_filter(row, r)) && sub_groups.iter().all(|g| matches_filter_group(row, g)),
        BaseFilterConjunction::Or => group.rules.iter().any(|r| matches_filter(row, r)) || sub_groups.iter().any(|g| matches_filter_group(row, g)),
    }
}

fn compare_rows(a: &BaseRow, b: &BaseRow, sorts: &[BaseSortRule]) -> Ordering {
    for sort in sorts {
        let ca = a.cells.get(&sort.column_id);
        let cb = b.cells.get(&sort.column_id);
        let ord = match (ca.and_then(cell_as_number), cb.and_then(cell_as_number)) {
            (Some(na), Some(nb)) => na.partial_cmp(&nb).unwrap_or(Ordering::Equal),
            _ => {
                let sa = ca.map(cell_as_text).unwrap_or_default();
                let sb = cb.map(cell_as_text).unwrap_or_default();
                sa.to_ascii_lowercase().cmp(&sb.to_ascii_lowercase())
            }
        };
        if ord != Ordering::Equal {
            return if sort.desc { ord.reverse() } else { ord };
        }
    }
    a.created_at.cmp(&b.created_at).then_with(|| a.id.cmp(&b.id))
}

/// The lanes of `rows` grouped by `group_col_id`: one per option in option order, then the values met in rows, then
/// the rows without a value (`uncategorized`, kept only when it has rows). A multi-select row sits in the lane of
/// each of its items. Each lane carries the cell a row dropped on it takes (see [`BaseGroupSnapshot`]).
pub fn build_base_groups(columns: &[BaseColumn], rows: &[BaseRow], group_col_id: Option<&str>, hide_empty: bool) -> Vec<BaseGroupSnapshot> {
    let Some(col_id) = group_col_id else {
        return Vec::new();
    };
    let col = columns.iter().find(|c| c.id == col_id);
    let kind = col.map(|c| c.kind);
    let mut buckets: HashMap<String, Vec<String>> = HashMap::new();
    let mut order: Vec<String> = Vec::new();
    let mut label_map: HashMap<String, String> = HashMap::new();

    if let Some(options) = col.and_then(|c| c.options.as_ref()) {
        for opt in options {
            order.push(opt.value.clone());
            label_map.insert(opt.value.clone(), opt.label.clone().unwrap_or_else(|| opt.value.clone()));
            buckets.entry(opt.value.clone()).or_default();
        }
    }

    for row in rows {
        for key in lane_keys(kind, row.cells.get(col_id)) {
            if !buckets.contains_key(&key) {
                order.push(key.clone());
            }
            buckets.entry(key).or_default().push(row.id.clone());
        }
    }

    order
        .into_iter()
        .filter_map(|key| {
            let row_ids = buckets.remove(&key)?;
            let uncategorized = key.is_empty();
            if row_ids.is_empty() && (uncategorized || hide_empty) {
                return None;
            }
            let label = if uncategorized {
                String::new()
            } else {
                label_map.get(&key).cloned().unwrap_or_else(|| key.clone())
            };
            let cell = if uncategorized { None } else { lane_cell(kind, &key) };
            let count = row_ids.len() as u32;
            Some(BaseGroupSnapshot {
                key,
                label,
                row_ids,
                count,
                cell,
                uncategorized,
            })
        })
        .collect()
}

/// The lanes a cell puts its row in: each item of a multi-select, else the cell's text; `""` (uncategorized) when empty.
fn lane_keys(kind: Option<BaseColumnKind>, cell: Option<&BaseCellValue>) -> Vec<String> {
    let mut keys: Vec<String> = match (kind, cell) {
        (Some(BaseColumnKind::MultiSelect), Some(BaseCellValue::Strings { items })) => {
            let mut seen = Vec::new();
            for item in items.iter().map(|s| s.trim()).filter(|s| !s.is_empty()) {
                if !seen.iter().any(|s: &String| s == item) {
                    seen.push(item.to_owned());
                }
            }
            seen
        }
        (_, Some(cell)) => Some(cell_as_text(cell).trim().to_owned()).filter(|s| !s.is_empty()).into_iter().collect(),
        (_, None) => Vec::new(),
    };
    if keys.is_empty() {
        keys.push(String::new());
    }
    keys
}

/// The cell that puts a row in lane `key`, for the column kinds a drag can set.
fn lane_cell(kind: Option<BaseColumnKind>, key: &str) -> Option<BaseCellValue> {
    match kind? {
        BaseColumnKind::Text | BaseColumnKind::Select | BaseColumnKind::Url => Some(text_cell(key)),
        BaseColumnKind::MultiSelect => Some(BaseCellValue::Strings { items: vec![key.to_owned()] }),
        BaseColumnKind::AgentRef => Some(BaseCellValue::AgentRef { agent_id: key.to_owned() }),
        _ => None,
    }
}

/// Computes canonical column summary aggregations (`count`, `count_empty`, `count_filled`, `percent_filled`, `unique`, `sum`, `avg`, `min`, `max`).
pub fn compute_base_summaries(rows: &[BaseRow], summaries: &[BaseSummaryConfig]) -> Vec<BaseSummaryResult> {
    summaries
        .iter()
        .map(|cfg| {
            let value = match cfg.op {
                BaseSummaryOp::Count => {
                    let count = rows.iter().filter(|r| !cell_is_empty(r.cells.get(&cfg.column_id))).count();
                    count.to_string()
                }
                BaseSummaryOp::CountEmpty => {
                    let count = rows.iter().filter(|r| cell_is_empty(r.cells.get(&cfg.column_id))).count();
                    count.to_string()
                }
                BaseSummaryOp::CountFilled => {
                    let count = rows.iter().filter(|r| !cell_is_empty(r.cells.get(&cfg.column_id))).count();
                    count.to_string()
                }
                BaseSummaryOp::PercentFilled => {
                    if rows.is_empty() {
                        "0%".to_owned()
                    } else {
                        let count = rows.iter().filter(|r| !cell_is_empty(r.cells.get(&cfg.column_id))).count();
                        format!("{}%", (count * 100) / rows.len())
                    }
                }
                BaseSummaryOp::Unique => {
                    let unique: std::collections::HashSet<String> = rows
                        .iter()
                        .filter_map(|r| r.cells.get(&cfg.column_id))
                        .map(cell_as_text)
                        .filter(|s| !s.trim().is_empty())
                        .collect();
                    unique.len().to_string()
                }
                BaseSummaryOp::Sum | BaseSummaryOp::Avg | BaseSummaryOp::Min | BaseSummaryOp::Max => {
                    let nums: Vec<f64> = rows.iter().filter_map(|r| r.cells.get(&cfg.column_id).and_then(cell_as_number)).collect();
                    if nums.is_empty() {
                        "—".to_owned()
                    } else {
                        let agg = match cfg.op {
                            BaseSummaryOp::Sum => nums.iter().sum(),
                            BaseSummaryOp::Avg => nums.iter().sum::<f64>() / (nums.len() as f64),
                            BaseSummaryOp::Min => nums.iter().copied().fold(f64::INFINITY, f64::min),
                            BaseSummaryOp::Max => nums.iter().copied().fold(f64::NEG_INFINITY, f64::max),
                            _ => unreachable!(),
                        };
                        format_js_number(agg)
                    }
                }
            };
            BaseSummaryResult {
                column_id: cfg.column_id.clone(),
                op: cfg.op,
                value,
            }
        })
        .collect()
}

pub const BASE_TIMELINE_DAY_MS: i64 = 86_400_000;
const BASE_TIMELINE_FALLBACK_START_MS: i64 = 1_767_225_600_000; // 2026-01-01T00:00:00Z

/// Scale granularity for canonical Base timeline span projection.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum BaseTimelineScale {
    Week,
    Month,
}

fn days_from_civil(year: i64, month: i64, day: i64) -> i64 {
    let y = year - i64::from(month <= 2);
    let era = y.div_euclid(400);
    let yoe = y.rem_euclid(400);
    let doy = (153 * (month + if month > 2 { -3 } else { 9 }) + 2) / 5 + day - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    era * 146_097 + doe - 719_468
}

fn civil_from_days(days: i64) -> (i64, u32, u32) {
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z.rem_euclid(146_097);
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let y = yoe + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = mp + if mp < 10 { 3 } else { -9 };
    (y + i64::from(m <= 2), m as u32, d as u32)
}

/// Parses a leading `YYYY-MM-DD` token into UTC midnight milliseconds (matching JS `Date.UTC`).
pub fn parse_iso_day_ms(raw: &str) -> Option<i64> {
    let s = raw.trim();
    if s.len() < 10 || !s.is_char_boundary(10) {
        return None;
    }
    let bytes = s.as_bytes();
    if bytes[4] != b'-' || bytes[7] != b'-' {
        return None;
    }
    let year: i64 = s[0..4].parse().ok()?;
    let month: i64 = s[5..7].parse().ok()?;
    let day: i64 = s[8..10].parse().ok()?;
    if !(1..=12).contains(&month) || !(1..=31).contains(&day) {
        return None;
    }
    Some(days_from_civil(year, month, day) * BASE_TIMELINE_DAY_MS)
}

/// The UTC day of `ms` as `YYYY-MM-DD`, the form a date cell stores.
pub fn iso_day(ms: i64) -> String {
    let (year, month, day) = civil_from_days(ms.div_euclid(BASE_TIMELINE_DAY_MS));
    format!("{year:04}-{month:02}-{day:02}")
}

fn format_short_utc_date(ms: i64) -> String {
    let (_, month, day) = civil_from_days(ms.div_euclid(BASE_TIMELINE_DAY_MS));
    format!("{month}/{day}")
}

/// The two days of a text date range, split at the first [`BASE_DATE_RANGE_SEPARATORS`] it holds.
fn split_date_range(text: &str) -> Option<(&str, &str)> {
    vibevalley_protocol::BASE_DATE_RANGE_SEPARATORS.iter().find_map(|sep| text.split_once(sep))
}

/// Projects `rows` into canonical timeline span ticks and percentage bar positions.
pub fn project_base_timeline(rows: &[BaseRow], columns: &[BaseColumn], scale: BaseTimelineScale) -> BaseTimelineSpan {
    let date_col = columns.iter().find(|c| c.kind == BaseColumnKind::Date);
    let date_column_id = date_col.map(|c| c.id.clone());

    if rows.is_empty() {
        return BaseTimelineSpan {
            date_column_id,
            min_ms: 0,
            max_ms: BASE_TIMELINE_DAY_MS * 7,
            ticks: Vec::new(),
            bars: Vec::new(),
        };
    }

    let mut raw_spans: Vec<(&str, i64, i64)> = Vec::with_capacity(rows.len());
    for row in rows {
        let raw_date = date_col
            .and_then(|c| row.cells.get(&c.id))
            .map(cell_as_text)
            .map(|s| s.trim().to_owned())
            .unwrap_or_default();
        let (start_ms, end_ms) = if raw_date.is_empty() {
            (None, None)
        } else {
            let (first, second) = split_date_range(&raw_date).map_or((raw_date.as_str(), ""), |(a, b)| (a.trim(), b.trim()));
            let s = parse_iso_day_ms(first);
            let e = if second.is_empty() { s } else { parse_iso_day_ms(second) };
            (s, e)
        };
        let fallback_start = if row.created_at > 0 {
            row.created_at
        } else {
            BASE_TIMELINE_FALLBACK_START_MS
        };
        let s = start_ms.unwrap_or(fallback_start);
        let e = (s + BASE_TIMELINE_DAY_MS).max(end_ms.unwrap_or(s) + BASE_TIMELINE_DAY_MS);
        raw_spans.push((row.id.as_str(), s, e));
    }

    let min_ms = raw_spans.iter().map(|(_, s, _)| *s).min().unwrap_or(0);
    let raw_max = raw_spans.iter().map(|(_, _, e)| *e).max().unwrap_or(min_ms);
    let min_window = match scale {
        BaseTimelineScale::Week => BASE_TIMELINE_DAY_MS * 7,
        BaseTimelineScale::Month => BASE_TIMELINE_DAY_MS * 28,
    };
    let span_ms = min_window.max(raw_max - min_ms);
    let max_ms = min_ms + span_ms;

    let tick_count: usize = match scale {
        BaseTimelineScale::Week => 7,
        BaseTimelineScale::Month => 4,
    };
    let ticks = (0..tick_count)
        .map(|i| {
            let t_ms = min_ms + (((span_ms as f64) * (i as f64)) / (tick_count as f64)) as i64;
            BaseTimelineTick {
                key: format!("tick-{i}"),
                label: format_short_utc_date(t_ms),
                left_pct: ((i as f64) / (tick_count as f64)) * 100.0,
            }
        })
        .collect();

    let bars = raw_spans
        .into_iter()
        .map(|(row_id, s, e)| {
            let left_pct = (((s - min_ms) as f64 / span_ms as f64) * 100.0).clamp(0.0, 96.0);
            let width_pct = (((e - s) as f64 / span_ms as f64) * 100.0).clamp(4.0, 100.0 - left_pct);
            BaseTimelineBar {
                row_id: row_id.to_owned(),
                start_ms: s,
                end_ms: e,
                left_pct,
                width_pct,
            }
        })
        .collect();

    BaseTimelineSpan {
        date_column_id,
        min_ms,
        max_ms,
        ticks,
        bars,
    }
}

fn parse_view_kind(raw: &str) -> Option<BaseViewKind> {
    match raw {
        "table" => Some(BaseViewKind::Table),
        "board" => Some(BaseViewKind::Board),
        "gallery" => Some(BaseViewKind::Gallery),
        "timeline" => Some(BaseViewKind::Timeline),
        _ => None,
    }
}

/// Projects `structure/base.json` into a [`BaseViewSnapshot`] with filters, sorts, groups, and summaries.
pub fn project_base_view(note_id: &str, files: &BTreeMap<String, Vec<u8>>, req: &BaseViewRequest) -> Result<BaseViewSnapshot, String> {
    let raw = files
        .get("structure/base.json")
        .and_then(|b| std::str::from_utf8(b).ok())
        .ok_or_else(|| "missing structure/base.json".to_owned())?;
    let doc = parse_base_document(raw)?;

    let sheets: Vec<BaseSheetMeta> = doc
        .sheets
        .iter()
        .map(|s| BaseSheetMeta {
            id: s.id.clone(),
            name: s.name.clone(),
            row_count: s.rows.len() as u32,
        })
        .collect();

    let sheet = match req.sheet_id.as_deref() {
        Some(sid) => doc.sheets.iter().find(|s| s.id == sid).ok_or_else(|| format!("sheet {sid} not found"))?,
        None => doc.sheets.first().ok_or_else(|| "base has no sheets".to_owned())?,
    };

    let fallback_view = BaseViewConfig {
        id: "default".to_owned(),
        name: "Table".to_owned(),
        kind: BaseViewKind::Table,
        ..Default::default()
    };
    let resolved_owned: BaseViewConfig;
    let view = match req.view_id.as_deref().map(str::trim).filter(|v| !v.is_empty()) {
        Some(vid) => {
            if let Some(exact) = sheet.views.iter().find(|v| v.id == vid) {
                exact
            } else if let Some(requested_kind) = parse_view_kind(vid) {
                if let Some(by_kind) = sheet.views.iter().find(|v| v.kind == requested_kind) {
                    by_kind
                } else {
                    let base_cfg = sheet.views.first().unwrap_or(&fallback_view);
                    let default_group_by = if requested_kind == BaseViewKind::Board {
                        sheet
                            .views
                            .iter()
                            .find_map(|v| v.group_by.clone())
                            .or_else(|| default_board_group_column(&sheet.columns))
                    } else {
                        base_cfg.group_by.clone()
                    };
                    resolved_owned = BaseViewConfig {
                        id: vid.to_owned(),
                        name: base_cfg.name.clone(),
                        kind: requested_kind,
                        group_by: default_group_by,
                        hidden_columns: base_cfg.hidden_columns.clone(),
                        column_order: base_cfg.column_order.clone(),
                        hide_empty_groups: base_cfg.hide_empty_groups,
                        filters: base_cfg.filters.clone(),
                        filter_group: base_cfg.filter_group.clone(),
                        sorts: base_cfg.sorts.clone(),
                        summaries: base_cfg.summaries.clone(),
                        gallery: base_cfg.gallery.clone(),
                        decoration: base_cfg.decoration.clone(),
                        row_density: base_cfg.row_density,
                        show_empty_fields: base_cfg.show_empty_fields,
                    };
                    &resolved_owned
                }
            } else {
                return Err(format!("view {vid} not found"));
            }
        }
        None => sheet.views.first().unwrap_or(&fallback_view),
    };

    let hidden: Vec<&str> = view.hidden_columns.as_deref().unwrap_or(&[]).iter().map(String::as_str).collect();
    let mut columns: Vec<BaseColumn> = sheet.columns.iter().filter(|c| !hidden.contains(&c.id.as_str())).cloned().collect();
    if let Some(order) = view.column_order.as_deref().filter(|o| !o.is_empty()) {
        let pos_map: HashMap<&str, usize> = order.iter().enumerate().map(|(i, id)| (id.as_str(), i)).collect();
        columns.sort_by_key(|c| pos_map.get(c.id.as_str()).copied().unwrap_or(usize::MAX));
    }

    // Rating columns go out with their range resolved, so the page draws the stars the server accepts.
    for col in columns.iter_mut().filter(|c| c.kind == BaseColumnKind::Rating) {
        let BaseRatingRange {
            min: JsNumber(min),
            max: JsNumber(max),
        } = rating_range(col.constraints.as_ref());
        let constraints = col.constraints.get_or_insert_with(Default::default);
        constraints.rating_max = Some(max.round().clamp(0.0, f64::from(u8::MAX)) as u8);
        constraints.min = Some(JsNumber(min));
    }

    let lookup = ColumnLookup::new(&sheet.columns);
    let compiled = CompiledSheetFormulas::compile(&sheet.columns);
    let filters = view.filters.as_deref().unwrap_or(&[]);
    let filter_group = view.filter_group.as_ref();
    let mut rows: Vec<BaseRow> = sheet
        .rows
        .iter()
        .map(|row| evaluate_row_formulas_compiled(&compiled, &lookup, row))
        .filter(|row| filters.iter().all(|rule| matches_filter(row, rule)) && filter_group.is_none_or(|fg| matches_filter_group(row, fg)))
        .filter(|row| matches_query(row, &columns, req.query.as_deref()))
        .collect();
    let sorts = view.sorts.as_deref().unwrap_or(&[]);
    if !sorts.is_empty() {
        rows.sort_by(|a, b| compare_rows(a, b, sorts));
    }

    let group_column_id = view
        .group_by
        .clone()
        .filter(|id| sheet.columns.iter().any(|c| &c.id == id))
        .or_else(|| (view.kind == BaseViewKind::Board).then(|| default_board_group_column(&sheet.columns)).flatten());
    let groups = build_base_groups(&sheet.columns, &rows, group_column_id.as_deref(), view.hide_empty_groups.unwrap_or(false));
    let summaries = compute_base_summaries(&rows, view.summaries.as_deref().unwrap_or(&[]));
    let total_rows = rows.len() as u32;
    let timeline = (view.kind == BaseViewKind::Timeline).then(|| BaseTimeline {
        week: project_base_timeline(&rows, &columns, BaseTimelineScale::Week),
        month: project_base_timeline(&rows, &columns, BaseTimelineScale::Month),
    });

    Ok(BaseViewSnapshot {
        note_id: note_id.to_owned(),
        sheets,
        active_sheet_id: sheet.id.clone(),
        active_view_id: view.id.clone(),
        active_view_kind: view.kind,
        active_view: view.clone(),
        views: sheet.views.clone(),
        decoration: view.decoration.clone().or_else(|| sheet.decoration.clone()),
        columns,
        primary_column_id: primary_column(sheet).map(|c| c.id.clone()),
        rows,
        group_column_id,
        groups,
        summaries,
        total_rows,
        timeline,
    })
}

/// Whether every word of `query` is in one of the row's shown cells, ignoring case; no query keeps every row.
fn matches_query(row: &BaseRow, shown: &[BaseColumn], query: Option<&str>) -> bool {
    let words: Vec<String> = query.unwrap_or_default().split_whitespace().map(str::to_lowercase).collect();
    if words.is_empty() {
        return true;
    }
    let texts: Vec<String> = shown
        .iter()
        .filter_map(|c| row.cells.get(&c.id))
        .map(|cell| cell_as_text(cell).to_lowercase())
        .collect();
    words.iter().all(|w| texts.iter().any(|t| t.contains(w.as_str())))
}

/// The lanes a board without a `groupBy` is drawn in: its first select column, else its first agent column.
fn default_board_group_column(columns: &[BaseColumn]) -> Option<String> {
    columns
        .iter()
        .find(|c| c.kind == BaseColumnKind::Select)
        .or_else(|| columns.iter().find(|c| c.kind == BaseColumnKind::AgentRef))
        .map(|c| c.id.clone())
}

/// Evaluates all [`BaseColumnKind::Formula`] columns in `columns` against `row`
/// without panicking, populating computed cells on a cloned [`BaseRow`].
pub fn evaluate_row_formulas(columns: &[BaseColumn], row: &BaseRow) -> BaseRow {
    let lookup = ColumnLookup::new(columns);
    let compiled = CompiledSheetFormulas::compile(columns);
    evaluate_row_formulas_compiled(&compiled, &lookup, row)
}

fn evaluate_row_formulas_compiled(compiled: &CompiledSheetFormulas<'_>, lookup: &ColumnLookup<'_>, row: &BaseRow) -> BaseRow {
    if compiled.entries.is_empty() {
        return row.clone();
    }
    let mut out = row.clone();
    for (col_id, compiled_expr) in &compiled.entries {
        let val = match compiled_expr {
            Ok(Some(expr)) => match eval_expr_indexed(expr, lookup, &out) {
                Ok(v) => formula_val_to_cell(v),
                Err(_) => BaseCellValue::Text { value: "—".to_owned() },
            },
            Ok(None) => BaseCellValue::Text { value: String::new() },
            Err(_) => BaseCellValue::Text { value: "—".to_owned() },
        };
        out.cells.insert((*col_id).to_owned(), val);
    }
    out
}

fn formula_val_to_cell(val: FormulaVal) -> BaseCellValue {
    match val {
        FormulaVal::Number(n) if n.is_finite() => BaseCellValue::Number { value: JsNumber(n) },
        FormulaVal::Bool(b) => BaseCellValue::Bool { value: b },
        FormulaVal::Text(s) => BaseCellValue::Text { value: s },
        FormulaVal::List(items) => BaseCellValue::Strings { items },
        FormulaVal::Empty => BaseCellValue::Text { value: String::new() },
        FormulaVal::Number(_) => BaseCellValue::Text { value: "—".to_owned() },
    }
}

/// Evaluates a single deterministic Base formula expression against `columns` and `row`.
/// Returns a clean fallback string [`BaseCellValue::Text`] on syntax or runtime errors.
pub fn evaluate_formula(formula: &str, columns: &[BaseColumn], row: &BaseRow) -> BaseCellValue {
    let trimmed = formula.trim();
    if trimmed.is_empty() {
        return BaseCellValue::Text { value: String::new() };
    }
    let lookup = ColumnLookup::new(columns);
    match compile_formula(trimmed).and_then(|opt| match opt {
        Some(expr) => eval_expr_indexed(&expr, &lookup, row),
        None => Ok(FormulaVal::Empty),
    }) {
        Ok(v) => formula_val_to_cell(v),
        Err(_) => BaseCellValue::Text { value: "—".to_owned() },
    }
}

/// Extracts outgoing note and issue links from `structure/base.json`:
/// `page_note_id` row pages, `NoteRef` / `IssueRef` / `AgentRun.spawned_issue_id` cells,
/// and markdown wikilinks inside text cells.
pub fn extract_base_links(files: &BTreeMap<String, Vec<u8>>) -> Vec<NoteLinkRef> {
    let Some(raw) = files.get("structure/base.json").and_then(|b| std::str::from_utf8(b).ok()) else {
        return Vec::new();
    };
    let Ok(doc) = parse_base_document(raw) else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for sheet in &doc.sheets {
        for row in &sheet.rows {
            if !row.note_id.trim().is_empty() {
                out.push(NoteLinkRef {
                    kind: EntityKind::Note,
                    id: row.note_id.trim().to_owned(),
                    relation: RelationKind::Link,
                    title: None,
                });
            }
            if let Some(aref) = &row.annotation_ref
                && !aref.note_id.trim().is_empty()
            {
                out.push(NoteLinkRef {
                    kind: EntityKind::Note,
                    id: aref.note_id.trim().to_owned(),
                    relation: RelationKind::Link,
                    title: None,
                });
            }
            for cell in row.cells.values() {
                match cell {
                    BaseCellValue::NoteRef { note_id } if !note_id.trim().is_empty() => out.push(NoteLinkRef {
                        kind: EntityKind::Note,
                        id: note_id.trim().to_owned(),
                        relation: RelationKind::Link,
                        title: None,
                    }),
                    BaseCellValue::IssueRef { issue_id } if !issue_id.trim().is_empty() => out.push(NoteLinkRef {
                        kind: EntityKind::Issue,
                        id: issue_id.trim().to_owned(),
                        relation: RelationKind::Link,
                        title: None,
                    }),
                    BaseCellValue::AgentRun {
                        spawned_issue_id: Some(issue_id),
                        ..
                    } if !issue_id.trim().is_empty() => out.push(NoteLinkRef {
                        kind: EntityKind::Issue,
                        id: issue_id.trim().to_owned(),
                        relation: RelationKind::Link,
                        title: None,
                    }),
                    BaseCellValue::Text { value } => out.extend(extract_markdown_links(value)),
                    BaseCellValue::Strings { items } => {
                        for item in items {
                            out.extend(extract_markdown_links(item));
                        }
                    }
                    BaseCellValue::Number { .. }
                    | BaseCellValue::Bool { .. }
                    | BaseCellValue::Progress { .. }
                    | BaseCellValue::DateRange { .. }
                    | BaseCellValue::NoteRef { .. }
                    | BaseCellValue::IssueRef { .. }
                    | BaseCellValue::AgentRef { .. }
                    | BaseCellValue::AgentRun { .. }
                    | BaseCellValue::Compare { .. } => {}
                }
            }
        }
    }
    dedup_links(out)
}

#[derive(Debug, Clone)]
enum FormulaVal {
    Number(f64),
    Bool(bool),
    Text(String),
    List(Vec<String>),
    Empty,
}

impl FormulaVal {
    fn from_cell(cell: Option<&BaseCellValue>) -> Self {
        match cell {
            None => Self::Empty,
            Some(BaseCellValue::Number { value }) => Self::Number(value.0),
            Some(BaseCellValue::Bool { value }) => Self::Bool(*value),
            Some(BaseCellValue::Progress { current, total }) => Self::Number(match total {
                Some(t) if t.0 > 0.0 => (current.0 / t.0) * 100.0,
                _ => current.0,
            }),
            Some(BaseCellValue::DateRange { start, end }) => Self::Text(match end {
                Some(e) if !e.is_empty() && e != start => format!("{start} -> {e}"),
                _ => start.clone(),
            }),
            Some(BaseCellValue::Text { value }) => Self::Text(value.clone()),
            Some(BaseCellValue::Strings { items }) => Self::List(items.clone()),
            Some(BaseCellValue::IssueRef { issue_id }) => Self::Text(issue_id.clone()),
            Some(BaseCellValue::NoteRef { note_id }) => Self::Text(note_id.clone()),
            Some(BaseCellValue::AgentRef { agent_id }) => Self::Text(agent_id.clone()),
            Some(BaseCellValue::AgentRun { summary, status, .. }) => Self::Text(summary.clone().unwrap_or_else(|| status.clone())),
            Some(BaseCellValue::Compare { shots }) => Self::List(shots.iter().map(|p| p.label.clone()).collect()),
        }
    }

    fn as_number(&self) -> Result<f64, String> {
        match self {
            Self::Number(n) => Ok(*n),
            Self::Bool(b) => Ok(if *b { 1.0 } else { 0.0 }),
            Self::Empty => Ok(0.0),
            Self::Text(s) => {
                let t = s.trim();
                if t.is_empty() {
                    Ok(0.0)
                } else {
                    t.parse::<f64>().map_err(|_| format!("non-numeric text: {s}"))
                }
            }
            Self::List(_) => Err("list value is not numeric".to_owned()),
        }
    }

    fn as_bool(&self) -> bool {
        match self {
            Self::Bool(b) => *b,
            Self::Number(n) => *n != 0.0 && !n.is_nan(),
            Self::Text(s) => !s.trim().is_empty(),
            Self::List(items) => !items.is_empty(),
            Self::Empty => false,
        }
    }

    fn into_text(self) -> String {
        match self {
            Self::Text(s) => s,
            Self::Number(n) => format_js_number(n),
            Self::Bool(b) => if b { "true" } else { "false" }.to_owned(),
            Self::List(items) => items.join(", "),
            Self::Empty => String::new(),
        }
    }

    fn count_units(&self) -> usize {
        match self {
            Self::Empty => 0,
            Self::List(items) => items.len(),
            Self::Text(s) => usize::from(!s.trim().is_empty()),
            Self::Number(_) | Self::Bool(_) => 1,
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
enum Token {
    Num(f64),
    Str(String),
    Bool(bool),
    Ref(String),
    Ident(String),
    Plus,
    Minus,
    Star,
    Slash,
    Bang,
    Eq,
    Neq,
    Lt,
    Le,
    Gt,
    Ge,
    And,
    Or,
    LParen,
    RParen,
    Comma,
}

fn tokenize(input: &str) -> Result<Vec<Token>, String> {
    let bytes = input.as_bytes();
    let mut i = 0;
    let mut out = Vec::new();
    while i < bytes.len() {
        let b = bytes[i];
        if b.is_ascii_whitespace() {
            i += 1;
            continue;
        }
        if b == b'{' {
            let start = i + 1;
            let Some(rel_end) = input[start..].find('}') else {
                return Err("unclosed '{' reference".to_owned());
            };
            let name = input[start..start + rel_end].trim().to_owned();
            if name.is_empty() {
                return Err("empty '{}' reference".to_owned());
            }
            out.push(Token::Ref(name));
            i = start + rel_end + 1;
            continue;
        }
        if b == b'"' || b == b'\'' {
            let quote = b as char;
            let mut chars = input[i + 1..].char_indices();
            let mut s = String::new();
            let mut closed_at = None;
            while let Some((idx, ch)) = chars.next() {
                if ch == '\\' {
                    let Some((_, esc)) = chars.next() else {
                        return Err("unterminated escape in string".to_owned());
                    };
                    match esc {
                        'n' => s.push('\n'),
                        't' => s.push('\t'),
                        'r' => s.push('\r'),
                        other => s.push(other),
                    }
                } else if ch == quote {
                    closed_at = Some(i + 1 + idx + ch.len_utf8());
                    break;
                } else {
                    s.push(ch);
                }
            }
            let Some(next_i) = closed_at else {
                return Err("unterminated string literal".to_owned());
            };
            out.push(Token::Str(s));
            i = next_i;
            continue;
        }
        if b.is_ascii_digit() || (b == b'.' && bytes.get(i + 1).is_some_and(u8::is_ascii_digit)) {
            let start = i;
            let mut seen_dot = false;
            while i < bytes.len() {
                if bytes[i].is_ascii_digit() {
                    i += 1;
                } else if bytes[i] == b'.' && !seen_dot {
                    seen_dot = true;
                    i += 1;
                } else {
                    break;
                }
            }
            let num: f64 = input[start..i].parse().map_err(|_| "invalid number".to_owned())?;
            out.push(Token::Num(num));
            continue;
        }
        if b.is_ascii_alphabetic() || b == b'_' {
            let start = i;
            while i < bytes.len() && (bytes[i].is_ascii_alphanumeric() || bytes[i] == b'_') {
                i += 1;
            }
            let ident = &input[start..i];
            if ident.eq_ignore_ascii_case("true") {
                out.push(Token::Bool(true));
            } else if ident.eq_ignore_ascii_case("false") {
                out.push(Token::Bool(false));
            } else {
                out.push(Token::Ident(ident.to_owned()));
            }
            continue;
        }
        if bytes[i..].starts_with(b"==") {
            out.push(Token::Eq);
            i += 2;
        } else if bytes[i..].starts_with(b"!=") || bytes[i..].starts_with(b"<>") {
            out.push(Token::Neq);
            i += 2;
        } else if bytes[i..].starts_with(b"<=") {
            out.push(Token::Le);
            i += 2;
        } else if bytes[i..].starts_with(b">=") {
            out.push(Token::Ge);
            i += 2;
        } else if bytes[i..].starts_with(b"&&") {
            out.push(Token::And);
            i += 2;
        } else if bytes[i..].starts_with(b"||") {
            out.push(Token::Or);
            i += 2;
        } else {
            let tok = match b {
                b'+' => Token::Plus,
                b'-' => Token::Minus,
                b'*' => Token::Star,
                b'/' => Token::Slash,
                b'!' => Token::Bang,
                b'=' => Token::Eq,
                b'<' => Token::Lt,
                b'>' => Token::Gt,
                b'(' => Token::LParen,
                b')' => Token::RParen,
                b',' => Token::Comma,
                other => return Err(format!("unexpected character '{}'", other as char)),
            };
            out.push(tok);
            i += 1;
        }
    }
    Ok(out)
}

#[derive(Debug, Clone)]
enum Expr {
    Num(f64),
    Str(String),
    Bool(bool),
    Ref(String),
    Neg(Box<Expr>),
    Not(Box<Expr>),
    Bin(BinOp, Box<Expr>, Box<Expr>),
    Call(String, Vec<Expr>),
}

#[derive(Debug, Clone, Copy)]
enum BinOp {
    Or,
    And,
    Eq,
    Neq,
    Lt,
    Le,
    Gt,
    Ge,
    Add,
    Sub,
    Mul,
    Div,
}

struct Parser<'a> {
    tokens: &'a [Token],
    pos: usize,
    depth: usize,
}

impl<'a> Parser<'a> {
    fn peek(&self) -> Option<&Token> {
        self.tokens.get(self.pos)
    }

    fn next(&mut self) -> Option<&Token> {
        let tok = self.tokens.get(self.pos)?;
        self.pos += 1;
        Some(tok)
    }

    fn enter(&mut self) -> Result<(), String> {
        self.depth += 1;
        if self.depth > 64 {
            return Err("formula nesting too deep".to_owned());
        }
        Ok(())
    }

    fn leave(&mut self) {
        self.depth = self.depth.saturating_sub(1);
    }

    fn parse_expr(&mut self) -> Result<Expr, String> {
        self.enter()?;
        let res = self.parse_or();
        self.leave();
        res
    }

    fn parse_or(&mut self) -> Result<Expr, String> {
        let mut lhs = self.parse_and()?;
        while matches!(self.peek(), Some(Token::Or)) {
            self.next();
            let rhs = self.parse_and()?;
            lhs = Expr::Bin(BinOp::Or, Box::new(lhs), Box::new(rhs));
        }
        Ok(lhs)
    }

    fn parse_and(&mut self) -> Result<Expr, String> {
        let mut lhs = self.parse_cmp()?;
        while matches!(self.peek(), Some(Token::And)) {
            self.next();
            let rhs = self.parse_cmp()?;
            lhs = Expr::Bin(BinOp::And, Box::new(lhs), Box::new(rhs));
        }
        Ok(lhs)
    }

    fn parse_cmp(&mut self) -> Result<Expr, String> {
        let mut lhs = self.parse_add()?;
        while let Some(op) = match self.peek() {
            Some(Token::Eq) => Some(BinOp::Eq),
            Some(Token::Neq) => Some(BinOp::Neq),
            Some(Token::Lt) => Some(BinOp::Lt),
            Some(Token::Le) => Some(BinOp::Le),
            Some(Token::Gt) => Some(BinOp::Gt),
            Some(Token::Ge) => Some(BinOp::Ge),
            _ => None,
        } {
            self.next();
            let rhs = self.parse_add()?;
            lhs = Expr::Bin(op, Box::new(lhs), Box::new(rhs));
        }
        Ok(lhs)
    }

    fn parse_add(&mut self) -> Result<Expr, String> {
        let mut lhs = self.parse_mul()?;
        while let Some(op) = match self.peek() {
            Some(Token::Plus) => Some(BinOp::Add),
            Some(Token::Minus) => Some(BinOp::Sub),
            _ => None,
        } {
            self.next();
            let rhs = self.parse_mul()?;
            lhs = Expr::Bin(op, Box::new(lhs), Box::new(rhs));
        }
        Ok(lhs)
    }

    fn parse_mul(&mut self) -> Result<Expr, String> {
        let mut lhs = self.parse_unary()?;
        while let Some(op) = match self.peek() {
            Some(Token::Star) => Some(BinOp::Mul),
            Some(Token::Slash) => Some(BinOp::Div),
            _ => None,
        } {
            self.next();
            let rhs = self.parse_unary()?;
            lhs = Expr::Bin(op, Box::new(lhs), Box::new(rhs));
        }
        Ok(lhs)
    }

    fn parse_unary(&mut self) -> Result<Expr, String> {
        match self.peek() {
            Some(Token::Minus) => {
                self.next();
                Ok(Expr::Neg(Box::new(self.parse_unary()?)))
            }
            Some(Token::Plus) => {
                self.next();
                self.parse_unary()
            }
            Some(Token::Bang) => {
                self.next();
                Ok(Expr::Not(Box::new(self.parse_unary()?)))
            }
            _ => self.parse_primary(),
        }
    }

    fn parse_primary(&mut self) -> Result<Expr, String> {
        let tok = self.next().cloned().ok_or_else(|| "unexpected end of formula".to_owned())?;
        match tok {
            Token::Num(n) => Ok(Expr::Num(n)),
            Token::Str(s) => Ok(Expr::Str(s)),
            Token::Bool(b) => Ok(Expr::Bool(b)),
            Token::Ref(r) => Ok(Expr::Ref(r)),
            Token::Ident(name) => {
                if !matches!(self.peek(), Some(Token::LParen)) {
                    return Err(format!("unexpected identifier '{name}'"));
                }
                self.next();
                let mut args = Vec::new();
                if !matches!(self.peek(), Some(Token::RParen)) {
                    loop {
                        args.push(self.parse_expr()?);
                        if matches!(self.peek(), Some(Token::Comma)) {
                            self.next();
                        } else {
                            break;
                        }
                    }
                }
                if !matches!(self.next(), Some(Token::RParen)) {
                    return Err("expected ')' after function arguments".to_owned());
                }
                Ok(Expr::Call(name, args))
            }
            Token::LParen => {
                let inner = self.parse_expr()?;
                if !matches!(self.next(), Some(Token::RParen)) {
                    return Err("expected ')'".to_owned());
                }
                Ok(inner)
            }
            other => Err(format!("unexpected token {other:?}")),
        }
    }
}

fn compile_formula(formula: &str) -> Result<Option<Expr>, String> {
    let trimmed = formula.trim();
    if trimmed.is_empty() {
        return Ok(None);
    }
    let tokens = tokenize(trimmed)?;
    if tokens.is_empty() {
        return Ok(None);
    }
    let mut parser = Parser {
        tokens: &tokens,
        pos: 0,
        depth: 0,
    };
    let expr = parser.parse_expr()?;
    if parser.pos != tokens.len() {
        return Err("unexpected trailing tokens".to_owned());
    }
    Ok(Some(expr))
}

struct ColumnLookup<'a> {
    by_id: HashMap<&'a str, &'a str>,
    by_name: HashMap<&'a str, &'a str>,
    by_lower_name: HashMap<String, &'a str>,
}

impl<'a> ColumnLookup<'a> {
    fn new(columns: &'a [BaseColumn]) -> Self {
        let mut by_id = HashMap::with_capacity(columns.len());
        let mut by_name = HashMap::with_capacity(columns.len());
        let mut by_lower_name = HashMap::with_capacity(columns.len());
        for col in columns {
            by_id.insert(col.id.as_str(), col.id.as_str());
            by_name.entry(col.name.as_str()).or_insert(col.id.as_str());
            by_lower_name.entry(col.name.to_ascii_lowercase()).or_insert(col.id.as_str());
        }
        Self { by_id, by_name, by_lower_name }
    }

    fn resolve_cell<'b>(&self, key: &'b str, row: &'b BaseRow) -> FormulaVal {
        let col_id = self
            .by_id
            .get(key)
            .copied()
            .or_else(|| self.by_name.get(key).copied())
            .or_else(|| self.by_lower_name.get(&key.to_ascii_lowercase()).copied());
        let cell = col_id.and_then(|cid| row.cells.get(cid)).or_else(|| row.cells.get(key));
        FormulaVal::from_cell(cell)
    }
}

struct CompiledSheetFormulas<'a> {
    entries: Vec<(&'a str, Result<Option<Expr>, String>)>,
}

impl<'a> CompiledSheetFormulas<'a> {
    fn compile(columns: &'a [BaseColumn]) -> Self {
        let entries = columns
            .iter()
            .filter(|col| col.kind == BaseColumnKind::Formula)
            .map(|col| {
                let compiled = match col.formula.as_deref() {
                    Some(expr) => compile_formula(expr),
                    None => Ok(None),
                };
                (col.id.as_str(), compiled)
            })
            .collect();
        Self { entries }
    }
}

fn compare_values(lhs: FormulaVal, rhs: FormulaVal) -> Ordering {
    match (&lhs, &rhs) {
        (FormulaVal::Empty, FormulaVal::Empty) => Ordering::Equal,
        (FormulaVal::Number(a), _) | (_, FormulaVal::Number(a)) => {
            let _ = a;
            if let (Ok(na), Ok(nb)) = (lhs.as_number(), rhs.as_number()) {
                return na.partial_cmp(&nb).unwrap_or(Ordering::Equal);
            }
            lhs.into_text().cmp(&rhs.into_text())
        }
        (FormulaVal::Bool(a), FormulaVal::Bool(b)) => a.cmp(b),
        _ => lhs.into_text().cmp(&rhs.into_text()),
    }
}

fn eval_expr_indexed(expr: &Expr, lookup: &ColumnLookup<'_>, row: &BaseRow) -> Result<FormulaVal, String> {
    match expr {
        Expr::Num(n) => Ok(FormulaVal::Number(*n)),
        Expr::Str(s) => Ok(FormulaVal::Text(s.clone())),
        Expr::Bool(b) => Ok(FormulaVal::Bool(*b)),
        Expr::Ref(key) => Ok(lookup.resolve_cell(key, row)),
        Expr::Neg(inner) => {
            let n = eval_expr_indexed(inner, lookup, row)?.as_number()?;
            Ok(FormulaVal::Number(-n))
        }
        Expr::Not(inner) => {
            let b = eval_expr_indexed(inner, lookup, row)?.as_bool();
            Ok(FormulaVal::Bool(!b))
        }
        Expr::Bin(op, lhs_expr, rhs_expr) => match op {
            BinOp::Or => {
                let l = eval_expr_indexed(lhs_expr, lookup, row)?;
                if l.as_bool() {
                    Ok(FormulaVal::Bool(true))
                } else {
                    Ok(FormulaVal::Bool(eval_expr_indexed(rhs_expr, lookup, row)?.as_bool()))
                }
            }
            BinOp::And => {
                let l = eval_expr_indexed(lhs_expr, lookup, row)?;
                if !l.as_bool() {
                    Ok(FormulaVal::Bool(false))
                } else {
                    Ok(FormulaVal::Bool(eval_expr_indexed(rhs_expr, lookup, row)?.as_bool()))
                }
            }
            BinOp::Add | BinOp::Sub | BinOp::Mul | BinOp::Div => {
                let a = eval_expr_indexed(lhs_expr, lookup, row)?.as_number()?;
                let b = eval_expr_indexed(rhs_expr, lookup, row)?.as_number()?;
                let res = match op {
                    BinOp::Add => a + b,
                    BinOp::Sub => a - b,
                    BinOp::Mul => a * b,
                    BinOp::Div => {
                        if b == 0.0 {
                            return Err("division by zero".to_owned());
                        }
                        a / b
                    }
                    _ => unreachable!(),
                };
                if !res.is_finite() {
                    return Err("non-finite arithmetic result".to_owned());
                }
                Ok(FormulaVal::Number(res))
            }
            BinOp::Eq | BinOp::Neq | BinOp::Lt | BinOp::Le | BinOp::Gt | BinOp::Ge => {
                let l = eval_expr_indexed(lhs_expr, lookup, row)?;
                let r = eval_expr_indexed(rhs_expr, lookup, row)?;
                let ord = compare_values(l, r);
                let matched = match op {
                    BinOp::Eq => ord == Ordering::Equal,
                    BinOp::Neq => ord != Ordering::Equal,
                    BinOp::Lt => ord == Ordering::Less,
                    BinOp::Le => ord != Ordering::Greater,
                    BinOp::Gt => ord == Ordering::Greater,
                    BinOp::Ge => ord != Ordering::Less,
                    _ => unreachable!(),
                };
                Ok(FormulaVal::Bool(matched))
            }
        },
        Expr::Call(name, args) => match name.to_ascii_lowercase().as_str() {
            "concat" => {
                let mut out = String::new();
                for arg in args {
                    out.push_str(&eval_expr_indexed(arg, lookup, row)?.into_text());
                }
                Ok(FormulaVal::Text(out))
            }
            "count" => {
                let mut total = 0usize;
                for arg in args {
                    total += eval_expr_indexed(arg, lookup, row)?.count_units();
                }
                Ok(FormulaVal::Number(total as f64))
            }
            "if" => {
                if args.len() != 3 {
                    return Err("if(cond, a, b) requires 3 arguments".to_owned());
                }
                let cond = eval_expr_indexed(&args[0], lookup, row)?.as_bool();
                eval_expr_indexed(if cond { &args[1] } else { &args[2] }, lookup, row)
            }
            _ => Err(format!("unknown function '{name}'")),
        },
    }
}

/// Inserts or updates a row in `doc` and returns `(sheet_id, row_id)`.
pub fn upsert_row(doc: &mut BaseDocument, req: &BaseUpsertRowRequest, now: i64, generated_row_id: &str) -> Result<(String, String), String> {
    let sheet = match req.sheet_id.as_deref() {
        Some(sid) => doc.sheets.iter_mut().find(|s| s.id == sid).ok_or_else(|| format!("sheet {sid} not found"))?,
        None => doc.sheets.first_mut().ok_or_else(|| "base has no sheets".to_owned())?,
    };
    let sheet_id = sheet.id.clone();
    let row_id = req
        .row_id
        .clone()
        .filter(|s| !s.trim().is_empty())
        .unwrap_or_else(|| generated_row_id.to_owned());

    if let Some(existing) = sheet.rows.iter_mut().find(|r| r.id == row_id) {
        for (col_id, val) in &req.cells {
            existing.cells.insert(col_id.clone(), val.clone());
        }
        for col_id in &req.clear_cells {
            existing.cells.remove(col_id);
        }
        existing.updated_at = now;
    } else {
        let mut cells = BTreeMap::new();
        for col in &sheet.columns {
            if let Some(def_val) = &col.default_value {
                cells.insert(col.id.clone(), def_val.clone());
            }
        }
        for (col_id, val) in &req.cells {
            cells.insert(col_id.clone(), val.clone());
        }
        for col_id in &req.clear_cells {
            cells.remove(col_id);
        }
        sheet.rows.push(BaseRow {
            id: row_id.clone(),
            cells,
            note_id: String::new(),
            annotation_ref: None,
            created_at: now,
            updated_at: now,
        });
    }
    Ok((sheet_id, row_id))
}

/// Renders an Agent Action column's `prompt_template` against a [`BaseRow`],
/// substituting `{{column_id}}`, `{{Column Name}}`, and `{{row_id}}`.
pub fn format_agent_prompt(template: &str, sheet: &BaseSheet, row: &BaseRow) -> String {
    let mut rendered = template.replace("{{row_id}}", &row.id);
    for col in &sheet.columns {
        let text = row.cells.get(&col.id).map(cell_as_text).unwrap_or_default();
        rendered = rendered.replace(&format!("{{{{{}}}}}", col.id), &text);
        rendered = rendered.replace(&format!("{{{{{}}}}}", col.name), &text);
    }
    rendered
}

/// Convenience helper for converting JSON scalar into [`BaseCellValue`].
pub fn text_cell(v: impl Into<String>) -> BaseCellValue {
    BaseCellValue::Text { value: v.into() }
}

pub fn number_cell(v: f64) -> BaseCellValue {
    BaseCellValue::Number { value: JsNumber(v) }
}

#[cfg(test)]
mod tests {
    #[test]
    fn regression_cards_skip_empty_cells_unticked_checkboxes_and_unrated_ratings() {
        use super::card_shows_cell;
        let text = |v: &str| BaseCellValue::Text { value: v.into() };
        assert!(!card_shows_cell(BaseColumnKind::Text, None));
        assert!(!card_shows_cell(BaseColumnKind::Text, Some(&text("  "))));
        assert!(card_shows_cell(BaseColumnKind::Text, Some(&text("a"))));
        assert!(!card_shows_cell(BaseColumnKind::Checkbox, Some(&BaseCellValue::Bool { value: false })));
        assert!(card_shows_cell(BaseColumnKind::Checkbox, Some(&BaseCellValue::Bool { value: true })));
        assert!(!card_shows_cell(BaseColumnKind::Rating, Some(&BaseCellValue::Number { value: JsNumber(0.0) })));
        assert!(card_shows_cell(BaseColumnKind::Rating, Some(&BaseCellValue::Number { value: JsNumber(3.0) })));
        assert!(card_shows_cell(BaseColumnKind::Number, Some(&BaseCellValue::Number { value: JsNumber(0.0) })));
    }

    use super::*;
    use vibevalley_protocol::BaseColumnConstraints;

    #[test]
    fn regression_date_bounds_read_text_whose_tenth_byte_is_inside_a_cjk_character() {
        // Byte 10 of 「2026-11-3发布」 falls inside 「发」 (bytes 9..12); slicing there panicked in the native binding and blanked the page.
        assert_eq!(date_bounds("2026-11-3发布"), BaseDateBounds::default());
        assert_eq!(date_bounds("2026-11-30 发布").start.as_deref(), Some("2026-11-30"));
    }

    #[test]
    fn regression_cell_items_keep_data_image_uris_whole_without_splitting_at_payload_commas() {
        let data_uri = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJ";
        assert_eq!(cell_items(&text_cell(data_uri)), [data_uri]);
        assert_eq!(cell_items(&text_cell("asset/a.png, asset/b.png")), ["asset/a.png", "asset/b.png"]);
        assert_eq!(
            cell_items(&BaseCellValue::Strings {
                items: vec![data_uri.to_owned(), String::new()]
            }),
            [data_uri]
        );
    }

    #[test]
    fn cell_coercions_read_items_date_bounds_and_row_titles() {
        let data_uri = "data:image/png;base64,AAA,BBB";
        assert_eq!(cell_items(&text_cell(data_uri)), [data_uri]);
        assert_eq!(cell_items(&text_cell(" a.png, ,b.png ")), ["a.png", "b.png"]);
        assert_eq!(
            cell_items(&BaseCellValue::Strings {
                items: vec![" x ".to_owned(), String::new()]
            }),
            ["x"]
        );

        let range = date_bounds("2026-11-23 -> 2026-11-26");
        assert!(range.is_range);
        assert_eq!((range.start.as_deref(), range.end.as_deref()), (Some("2026-11-23"), Some("2026-11-26")));
        assert_eq!(date_bounds("2026-11-23 .. bad").end, None);
        assert!(!date_bounds("2026-11-23 → 2026-11-26").is_range);
        assert_eq!(date_bounds("  "), BaseDateBounds::default());

        let mut cells = BTreeMap::new();
        cells.insert("c_title".to_owned(), text_cell("  Alpha "));
        let row = BaseRow {
            id: "r1".to_owned(),
            cells,
            note_id: String::new(),
            annotation_ref: None,
            created_at: 0,
            updated_at: 0,
        };
        assert_eq!(row_title(&row, Some("c_title")), "Alpha");
        assert_eq!(row_title(&row, Some("c_missing")), "r1");
        assert_eq!(row_title(&row, None), "r1");
    }

    fn sample_base_doc() -> BaseDocument {
        let mut r1 = BTreeMap::new();
        r1.insert("c_title".to_owned(), text_cell("Alpha"));
        r1.insert("c_score".to_owned(), number_cell(10.0));
        r1.insert("c_status".to_owned(), text_cell("todo"));

        let mut r2 = BTreeMap::new();
        r2.insert("c_title".to_owned(), text_cell("Beta"));
        r2.insert("c_score".to_owned(), number_cell(30.0));
        r2.insert("c_status".to_owned(), text_cell("done"));

        BaseDocument {
            version: 1,
            sheets: vec![BaseSheet {
                id: "s1".to_owned(),
                name: "Metrics".to_owned(),
                columns: vec![
                    BaseColumn {
                        id: "c_title".to_owned(),
                        name: "Title".to_owned(),
                        kind: vibevalley_protocol::BaseColumnKind::Text,
                        options: None,
                        agent_config: None,
                        formula: None,
                        width: None,
                        is_primary: Some(true),
                        description: None,
                        default_value: None,
                        constraints: None,
                        frozen: None,
                    },
                    BaseColumn {
                        id: "c_score".to_owned(),
                        name: "Score".to_owned(),
                        kind: vibevalley_protocol::BaseColumnKind::Number,
                        options: None,
                        agent_config: None,
                        formula: None,
                        width: None,
                        is_primary: None,
                        description: None,
                        default_value: None,
                        constraints: None,
                        frozen: None,
                    },
                    BaseColumn {
                        id: "c_status".to_owned(),
                        name: "Status".to_owned(),
                        kind: vibevalley_protocol::BaseColumnKind::Select,
                        options: None,
                        agent_config: None,
                        formula: None,
                        width: None,
                        is_primary: None,
                        description: None,
                        default_value: None,
                        constraints: None,
                        frozen: None,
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
                views: vec![BaseViewConfig {
                    id: "v1".to_owned(),
                    name: "Board".to_owned(),
                    kind: BaseViewKind::Board,
                    group_by: Some("c_status".to_owned()),
                    hidden_columns: None,
                    filters: Some(vec![BaseFilterRule {
                        column_id: "c_title".to_owned(),
                        op: BaseFilterOp::NotEmpty,
                        value: None,
                        values: None,
                    }]),
                    sorts: Some(vec![BaseSortRule {
                        column_id: "c_score".to_owned(),
                        desc: true,
                    }]),
                    summaries: Some(vec![
                        BaseSummaryConfig {
                            column_id: "c_score".to_owned(),
                            op: BaseSummaryOp::Sum,
                        },
                        BaseSummaryConfig {
                            column_id: "c_score".to_owned(),
                            op: BaseSummaryOp::Avg,
                        },
                    ]),
                    ..Default::default()
                }],
                decoration: None,
            }],
        }
    }

    #[test]
    fn regression_a_search_narrows_rows_groups_and_summaries_together() {
        // The page once filtered rows itself after the server had grouped and summed them all, so a search left
        // the lanes and the totals counting rows no longer shown.
        let doc = sample_base_doc();
        let mut files = BTreeMap::new();
        files.insert("structure/base.json".to_owned(), serialize_base_document(&doc).unwrap().into_bytes());
        let view = |query: Option<&str>| {
            project_base_view(
                "n_base",
                &files,
                &BaseViewRequest {
                    id: "n_base".to_owned(),
                    sheet_id: None,
                    view_id: None,
                    query: query.map(str::to_owned),
                },
            )
            .unwrap()
        };
        let all = view(None);
        let found = view(Some("  ALPHA "));
        assert_eq!(found.rows.iter().map(|r| r.id.as_str()).collect::<Vec<_>>(), vec!["r1"]);
        assert_eq!(found.total_rows, 1);
        assert_eq!(found.groups.iter().map(|g| g.count).sum::<u32>(), 1);
        assert_ne!(found.summaries, all.summaries);
        assert_eq!(found.summaries[0].value, "10");
        assert!(view(Some("alpha nothing-like-this")).rows.is_empty(), "every word must match");
    }

    #[test]
    fn a_timeline_view_carries_its_projection_at_both_scales() {
        let doc = sample_base_doc();
        let mut files = BTreeMap::new();
        files.insert("structure/base.json".to_owned(), serialize_base_document(&doc).unwrap().into_bytes());
        let view = |view_id: &str| {
            project_base_view(
                "n_base",
                &files,
                &BaseViewRequest {
                    id: "n_base".to_owned(),
                    sheet_id: None,
                    view_id: Some(view_id.to_owned()),
                    query: None,
                },
            )
            .unwrap()
        };
        let timeline = view("timeline").timeline.expect("a timeline view carries its projection");
        let rows = view("timeline").rows;
        for span in [&timeline.week, &timeline.month] {
            assert_eq!(
                span.bars.iter().map(|b| b.row_id.as_str()).collect::<Vec<_>>(),
                rows.iter().map(|r| r.id.as_str()).collect::<Vec<_>>()
            );
        }
        assert_eq!(timeline.week.ticks.len(), 7);
        assert_eq!(timeline.month.ticks.len(), 4);
        assert!(view("table").timeline.is_none(), "other views do not pay for it");
    }

    #[test]
    fn projects_filtered_sorted_grouped_and_summarized_snapshot() {
        let doc = sample_base_doc();
        let mut files = BTreeMap::new();
        files.insert("structure/base.json".to_owned(), serialize_base_document(&doc).unwrap().into_bytes());
        let snap = project_base_view(
            "n_base",
            &files,
            &BaseViewRequest {
                query: None,
                id: "n_base".to_owned(),
                sheet_id: None,
                view_id: None,
            },
        )
        .unwrap();
        assert_eq!(snap.rows[0].id, "r2");
        assert_eq!(snap.primary_column_id.as_deref(), Some("c_title"));
        assert_eq!(snap.groups.len(), 2);
        assert_eq!(snap.summaries[0].value, "40");
        assert_eq!(snap.summaries[1].value, "20");

        let prompt = format_agent_prompt("Evaluate {{Title}} ({{c_score}})", &doc.sheets[0], &doc.sheets[0].rows[0]);
        assert_eq!(prompt, "Evaluate Alpha (10)");
    }

    #[test]
    fn compiled_sheet_formulas_match_single_row_eval_across_500_rows() {
        let mk_col = |id: &str, name: &str, kind: BaseColumnKind, formula: Option<&str>| BaseColumn {
            id: id.to_owned(),
            name: name.to_owned(),
            kind,
            options: None,
            agent_config: None,
            formula: formula.map(str::to_owned),
            width: None,
            is_primary: None,
            description: None,
            default_value: None,
            constraints: None,
            frozen: None,
        };
        let columns = vec![
            mk_col("c_title", "Title", BaseColumnKind::Text, None),
            mk_col("c_qty", "Qty", BaseColumnKind::Number, None),
            mk_col("c_price", "Unit Price", BaseColumnKind::Number, None),
            mk_col("f_total", "Total", BaseColumnKind::Formula, Some("({c_qty} + 1) * {Unit Price} - 2.5")),
            mk_col("f_label", "Label", BaseColumnKind::Formula, Some("concat({Title}, \":\", {f_total})")),
            mk_col("f_bad", "Bad", BaseColumnKind::Formula, Some("1 / 0")),
        ];
        let rows: Vec<BaseRow> = (0..500)
            .map(|i| {
                let mut cells = BTreeMap::new();
                cells.insert("c_title".to_owned(), text_cell(format!("Item {i}")));
                cells.insert("c_qty".to_owned(), number_cell(i as f64));
                cells.insert("c_price".to_owned(), number_cell(2.5));
                BaseRow {
                    id: format!("r_{i}"),
                    cells,
                    note_id: String::new(),
                    annotation_ref: None,
                    created_at: i,
                    updated_at: i,
                }
            })
            .collect();
        let doc = BaseDocument {
            version: 1,
            sheets: vec![BaseSheet {
                id: "s1".to_owned(),
                name: "Bench".to_owned(),
                columns: columns.clone(),
                rows: rows.clone(),
                views: vec![],
                decoration: None,
            }],
        };
        let mut files = BTreeMap::new();
        files.insert("structure/base.json".to_owned(), serialize_base_document(&doc).unwrap().into_bytes());
        let snap = project_base_view(
            "n_bench",
            &files,
            &BaseViewRequest {
                query: None,
                id: "n_bench".to_owned(),
                sheet_id: None,
                view_id: None,
            },
        )
        .unwrap();
        assert_eq!(snap.rows.len(), 500);
        for (projected, raw) in snap.rows.iter().zip(rows.iter()) {
            let direct = evaluate_row_formulas(&columns, raw);
            assert_eq!(projected.cells, direct.cells);
        }
    }

    #[test]
    fn evaluates_formulas_noteref_and_page_note_id_links_without_panics() {
        let mut r1_cells = BTreeMap::new();
        r1_cells.insert("c_title".to_owned(), text_cell("Spec Alpha"));
        r1_cells.insert("c_qty".to_owned(), number_cell(4.0));
        r1_cells.insert("c_price".to_owned(), number_cell(12.5));
        r1_cells.insert(
            "c_tags".to_owned(),
            BaseCellValue::Strings {
                items: vec!["a".into(), "b".into()],
            },
        );
        r1_cells.insert("c_ref".to_owned(), BaseCellValue::NoteRef { note_id: "n_linked".into() });

        let mut r2_cells = BTreeMap::new();
        r2_cells.insert("c_title".to_owned(), text_cell("Zero Denom"));
        r2_cells.insert("c_qty".to_owned(), number_cell(0.0));
        r2_cells.insert("c_price".to_owned(), number_cell(5.0));

        let mk_col = |id: &str, name: &str, kind: BaseColumnKind, formula: Option<&str>| BaseColumn {
            id: id.to_owned(),
            name: name.to_owned(),
            kind,
            options: None,
            agent_config: None,
            formula: formula.map(str::to_owned),
            width: None,
            is_primary: None,
            description: None,
            default_value: None,
            constraints: None,
            frozen: None,
        };

        let doc = BaseDocument {
            version: 1,
            sheets: vec![BaseSheet {
                id: "s1".to_owned(),
                name: "Formulas".to_owned(),
                columns: vec![
                    mk_col("c_title", "Title", BaseColumnKind::Text, None),
                    mk_col("c_qty", "Qty", BaseColumnKind::Number, None),
                    mk_col("c_price", "Unit Price", BaseColumnKind::Number, None),
                    mk_col("c_tags", "Tags", BaseColumnKind::MultiSelect, None),
                    mk_col("c_ref", "Ref Note", BaseColumnKind::NoteRef, None),
                    mk_col("f_total", "Total", BaseColumnKind::Formula, Some("({c_qty} + 1) * {Unit Price} - 2.5")),
                    mk_col("f_label", "Label", BaseColumnKind::Formula, Some("concat({Title}, \" -> \", {f_total})")),
                    mk_col("f_count", "Tag Count", BaseColumnKind::Formula, Some("count({Tags}, {Ref Note})")),
                    mk_col(
                        "f_safe_div",
                        "Safe Div",
                        BaseColumnKind::Formula,
                        Some("if({Qty} == 0, \"none\", {Unit Price} / {Qty})"),
                    ),
                    mk_col("f_bad", "Bad", BaseColumnKind::Formula, Some("1 / 0 + unknownFn(")),
                ],
                rows: vec![
                    BaseRow {
                        id: "r1".to_owned(),
                        cells: r1_cells,
                        note_id: "n_child_page".to_owned(),
                        annotation_ref: None,
                        created_at: 1,
                        updated_at: 1,
                    },
                    BaseRow {
                        id: "r2".to_owned(),
                        cells: r2_cells,
                        note_id: String::new(),
                        annotation_ref: None,
                        created_at: 2,
                        updated_at: 2,
                    },
                ],
                views: vec![BaseViewConfig {
                    id: "v1".to_owned(),
                    name: "Table".to_owned(),
                    kind: BaseViewKind::Table,
                    summaries: Some(vec![BaseSummaryConfig {
                        column_id: "f_total".to_owned(),
                        op: BaseSummaryOp::Sum,
                    }]),
                    ..Default::default()
                }],
                decoration: None,
            }],
        };

        let mut files = BTreeMap::new();
        files.insert("structure/base.json".to_owned(), serialize_base_document(&doc).unwrap().into_bytes());

        let snap = project_base_view(
            "n_base",
            &files,
            &BaseViewRequest {
                query: None,
                id: "n_base".to_owned(),
                sheet_id: None,
                view_id: None,
            },
        )
        .unwrap();

        let r1 = snap.rows.iter().find(|r| r.id == "r1").unwrap();
        assert_eq!(r1.note_id, "n_child_page");
        assert_eq!(cell_as_text(&r1.cells["c_ref"]), "n_linked");
        assert!(!cell_is_empty(r1.cells.get("c_ref")));
        assert_eq!(cell_as_text(&r1.cells["f_total"]), "60");
        assert_eq!(cell_as_text(&r1.cells["f_label"]), "Spec Alpha -> 60");
        assert_eq!(cell_as_text(&r1.cells["f_count"]), "3");
        assert_eq!(cell_as_text(&r1.cells["f_safe_div"]), "3.125");
        assert_eq!(cell_as_text(&r1.cells["f_bad"]), "—");

        let r2 = snap.rows.iter().find(|r| r.id == "r2").unwrap();
        assert_eq!(cell_as_text(&r2.cells["f_total"]), "2.5");
        assert_eq!(cell_as_text(&r2.cells["f_safe_div"]), "none");
        assert_eq!(snap.summaries[0].value, "62.5");

        let links = extract_base_links(&files);
        assert!(links.iter().any(|l| l.kind == EntityKind::Note && l.id == "n_child_page"));
        assert!(links.iter().any(|l| l.kind == EntityKind::Note && l.id == "n_linked"));
    }

    #[test]
    fn validates_constraints_and_projects_and_or_filters_and_column_order() {
        let mut sheet = BaseSheet {
            id: "s1".to_owned(),
            name: "Shelf".to_owned(),
            columns: vec![
                BaseColumn {
                    id: "c_title".to_owned(),
                    name: "Title".to_owned(),
                    kind: BaseColumnKind::Text,
                    options: None,
                    agent_config: None,
                    formula: None,
                    width: None,
                    is_primary: Some(true),
                    description: None,
                    default_value: None,
                    constraints: Some(BaseColumnConstraints {
                        required: Some(true),
                        unique: Some(true),
                        min_len: Some(2),
                        ..Default::default()
                    }),
                    frozen: Some(true),
                },
                BaseColumn {
                    id: "c_status".to_owned(),
                    name: "Status".to_owned(),
                    kind: BaseColumnKind::Select,
                    options: Some(vec![
                        vibevalley_protocol::BaseSelectOption {
                            value: "reading".to_owned(),
                            label: Some("Reading".to_owned()),
                            color: Some("amber".to_owned()),
                        },
                        vibevalley_protocol::BaseSelectOption {
                            value: "done".to_owned(),
                            label: Some("Done".to_owned()),
                            color: Some("green".to_owned()),
                        },
                    ]),
                    agent_config: None,
                    formula: None,
                    width: None,
                    is_primary: None,
                    description: None,
                    default_value: None,
                    constraints: None,
                    frozen: None,
                },
                BaseColumn {
                    id: "c_rating".to_owned(),
                    name: "Rating".to_owned(),
                    kind: BaseColumnKind::Rating,
                    options: None,
                    agent_config: None,
                    formula: None,
                    width: None,
                    is_primary: None,
                    description: None,
                    default_value: None,
                    constraints: Some(BaseColumnConstraints {
                        rating_max: Some(5),
                        ..Default::default()
                    }),
                    frozen: None,
                },
                BaseColumn {
                    id: "c_url".to_owned(),
                    name: "URL".to_owned(),
                    kind: BaseColumnKind::Url,
                    options: None,
                    agent_config: None,
                    formula: None,
                    width: None,
                    is_primary: None,
                    description: None,
                    default_value: None,
                    constraints: None,
                    frozen: None,
                },
            ],
            rows: vec![BaseRow {
                id: "r1".to_owned(),
                cells: BTreeMap::from([
                    ("c_title".to_owned(), text_cell("Dune")),
                    ("c_status".to_owned(), text_cell("done")),
                    ("c_rating".to_owned(), number_cell(5.0)),
                    ("c_url".to_owned(), text_cell("https://example.com/dune")),
                ]),
                note_id: String::new(),
                annotation_ref: None,
                created_at: 1,
                updated_at: 1,
            }],
            views: vec![BaseViewConfig {
                id: "v1".to_owned(),
                name: "Filtered".to_owned(),
                kind: BaseViewKind::Board,
                group_by: Some("c_status".to_owned()),
                hide_empty_groups: Some(true),
                column_order: Some(vec!["c_rating".to_owned(), "c_title".to_owned()]),
                filter_group: Some(BaseFilterGroup {
                    conjunction: BaseFilterConjunction::Or,
                    rules: vec![
                        BaseFilterRule {
                            column_id: "c_rating".to_owned(),
                            op: BaseFilterOp::Gte,
                            value: Some("5".to_owned()),
                            values: None,
                        },
                        BaseFilterRule {
                            column_id: "c_status".to_owned(),
                            op: BaseFilterOp::Eq,
                            value: Some("reading".to_owned()),
                            values: None,
                        },
                    ],
                    groups: None,
                }),
                ..Default::default()
            }],
            decoration: None,
        };

        // Bad strict option + out-of-range rating + bad url + duplicate unique title
        let bad = BTreeMap::from([
            ("c_title".to_owned(), text_cell("Dune")),
            ("c_status".to_owned(), text_cell("archived")),
            ("c_rating".to_owned(), number_cell(7.0)),
            ("c_url".to_owned(), text_cell("ftp://bad.example")),
        ]);
        let errs = validate_row_cells(&sheet, Some("r2"), &bad, &sheet.rows).unwrap_err();
        assert_eq!(errs.len(), 4, "{errs:?}");
        assert!(errs.iter().any(|e| e.column_id == "c_status" && e.allowed_values.is_some()));

        // Valid row passes
        let good = BTreeMap::from([
            ("c_title".to_owned(), text_cell("Neuromancer")),
            ("c_status".to_owned(), text_cell("reading")),
            ("c_rating".to_owned(), number_cell(4.0)),
            ("c_url".to_owned(), text_cell("https://example.com/neuro")),
        ]);
        assert!(validate_row_cells(&sheet, Some("r2"), &good, &sheet.rows).is_ok());

        // Projection respects column_order, OR filter_group, and hide_empty_groups
        sheet.rows.push(BaseRow {
            id: "r2".to_owned(),
            cells: good,
            note_id: String::new(),
            annotation_ref: None,
            created_at: 2,
            updated_at: 2,
        });
        let doc = BaseDocument {
            version: 1,
            sheets: vec![sheet],
        };
        let mut files = BTreeMap::new();
        files.insert("structure/base.json".to_owned(), serialize_base_document(&doc).unwrap().into_bytes());
        let snap = project_base_view(
            "n1",
            &files,
            &BaseViewRequest {
                query: None,
                id: "n1".to_owned(),
                sheet_id: None,
                view_id: Some("v1".to_owned()),
            },
        )
        .unwrap();
        assert_eq!(snap.columns[0].id, "c_rating");
        assert_eq!(snap.columns[1].id, "c_title");
        assert_eq!(snap.total_rows, 2);
        assert_eq!(snap.groups.len(), 2);
    }

    #[test]
    fn regression_project_base_view_resolves_view_kinds_and_empty_view_id_without_dropping_rows() {
        let mut cells = BTreeMap::new();
        cells.insert("c_title".to_owned(), BaseCellValue::Text { value: "Item 1".to_owned() });
        cells.insert("c_status".to_owned(), BaseCellValue::Text { value: "doing".to_owned() });

        let doc = BaseDocument {
            version: 1,
            sheets: vec![BaseSheet {
                id: "s1".to_owned(),
                name: "Tasks".to_owned(),
                columns: vec![
                    BaseColumn {
                        id: "c_title".to_owned(),
                        name: "Title".to_owned(),
                        kind: BaseColumnKind::Text,
                        options: None,
                        agent_config: None,
                        formula: None,
                        width: None,
                        is_primary: Some(true),
                        description: None,
                        default_value: None,
                        constraints: None,
                        frozen: None,
                    },
                    BaseColumn {
                        id: "c_status".to_owned(),
                        name: "Status".to_owned(),
                        kind: BaseColumnKind::Select,
                        options: Some(vec![
                            vibevalley_protocol::BaseSelectOption {
                                value: "todo".to_owned(),
                                label: Some("Todo".to_owned()),
                                color: Some("stone".to_owned()),
                            },
                            vibevalley_protocol::BaseSelectOption {
                                value: "doing".to_owned(),
                                label: Some("Doing".to_owned()),
                                color: Some("amber".to_owned()),
                            },
                        ]),
                        agent_config: None,
                        formula: None,
                        width: None,
                        is_primary: None,
                        description: None,
                        default_value: None,
                        constraints: None,
                        frozen: None,
                    },
                ],
                rows: vec![BaseRow {
                    id: "r1".to_owned(),
                    cells,
                    note_id: String::new(),
                    annotation_ref: None,
                    created_at: 1,
                    updated_at: 1,
                }],
                views: vec![
                    BaseViewConfig {
                        id: "v_table".to_owned(),
                        name: "Table".to_owned(),
                        kind: BaseViewKind::Table,
                        show_empty_fields: Some(true),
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
        };

        let mut files = BTreeMap::new();
        files.insert("structure/base.json".to_owned(), serialize_base_document(&doc).unwrap().into_bytes());

        let board_by_kind = project_base_view(
            "n_base",
            &files,
            &BaseViewRequest {
                query: None,
                id: "n_base".to_owned(),
                sheet_id: Some("s1".to_owned()),
                view_id: Some("board".to_owned()),
            },
        )
        .unwrap();
        assert_eq!(board_by_kind.active_view_id, "v_board");
        assert_eq!(board_by_kind.active_view_kind, BaseViewKind::Board);
        assert_eq!(board_by_kind.rows.len(), 1);
        assert_eq!(board_by_kind.groups.len(), 2);

        let gallery_fallback = project_base_view(
            "n_base",
            &files,
            &BaseViewRequest {
                query: None,
                id: "n_base".to_owned(),
                sheet_id: Some("s1".to_owned()),
                view_id: Some("gallery".to_owned()),
            },
        )
        .unwrap();
        assert_eq!(gallery_fallback.active_view_kind, BaseViewKind::Gallery);
        assert_eq!(gallery_fallback.rows.len(), 1);
        assert_eq!(
            gallery_fallback.active_view.show_empty_fields,
            Some(true),
            "a kind fallback keeps the first view's card fields"
        );

        let empty_view = project_base_view(
            "n_base",
            &files,
            &BaseViewRequest {
                query: None,
                id: "n_base".to_owned(),
                sheet_id: Some("s1".to_owned()),
                view_id: Some(String::new()),
            },
        )
        .unwrap();
        assert_eq!(empty_view.active_view_id, "v_table");
        assert_eq!(empty_view.rows.len(), 1);
    }

    #[derive(Deserialize)]
    #[serde(rename_all = "camelCase")]
    struct BaseGoldenFixture {
        columns: Vec<BaseColumn>,
        rows: Vec<BaseRow>,
        groups_keep_empty: Vec<BaseGroupSnapshot>,
        groups_hide_empty: Vec<BaseGroupSnapshot>,
        summary_configs: Vec<BaseSummaryConfig>,
        summaries: Vec<BaseSummaryResult>,
        timeline_week: BaseTimelineSpan,
        timeline_month: BaseTimelineSpan,
    }

    #[test]
    fn regression_board_lanes_carry_the_cell_a_drop_writes_for_every_groupable_kind() {
        // The board once wrote `{_tag:"text"}` into whatever column it grouped by, and lost drops on the ""
        // uncategorized lane: agent and multi-select columns refused the text, and that lane ignored the drop.
        let columns: Vec<BaseColumn> = serde_json::from_value(serde_json::json!([
            { "id": "title", "name": "Title", "kind": "text", "isPrimary": true },
            { "id": "tags", "name": "Tags", "kind": "multiSelect", "options": [{ "value": "ui" }, { "value": "api" }] },
            { "id": "owner", "name": "Owner", "kind": "agentRef" },
            { "id": "points", "name": "Points", "kind": "number" }
        ]))
        .expect("columns");
        let row = |id: &str, cells: serde_json::Value| BaseRow {
            id: id.to_owned(),
            cells: serde_json::from_value(cells).expect("cells"),
            ..Default::default()
        };
        let rows = vec![
            row(
                "r1",
                serde_json::json!({ "tags": { "_tag": "strings", "items": ["ui", "api"] }, "owner": { "_tag": "agentRef", "agentId": "laozhou" } }),
            ),
            row("r2", serde_json::json!({ "points": { "_tag": "number", "value": 3 } })),
        ];

        let tags = build_base_groups(&columns, &rows, Some("tags"), false);
        let lane = |groups: &[BaseGroupSnapshot], key: &str| groups.iter().find(|g| g.key == key).cloned().expect(key);
        assert_eq!(lane(&tags, "ui").row_ids, vec!["r1"], "a multi-select row sits in the lane of each item");
        assert_eq!(lane(&tags, "api").row_ids, vec!["r1"]);
        assert_eq!(lane(&tags, "ui").cell, Some(BaseCellValue::Strings { items: vec!["ui".to_owned()] }));
        let none = lane(&tags, "");
        assert!(
            none.uncategorized && none.cell.is_none() && none.label.is_empty(),
            "the uncategorized lane clears the cell"
        );
        assert_eq!(none.row_ids, vec!["r2"]);

        let owners = build_base_groups(&columns, &rows, Some("owner"), false);
        assert_eq!(
            lane(&owners, "laozhou").cell,
            Some(BaseCellValue::AgentRef {
                agent_id: "laozhou".to_owned()
            })
        );

        let points = build_base_groups(&columns, &rows, Some("points"), false);
        let three = lane(&points, "3");
        assert!(three.cell.is_none() && !three.uncategorized, "a number lane is not a drop target");
    }

    #[test]
    fn upsert_row_clears_the_listed_cells_after_setting_the_others() {
        let mut doc = parse_base_document(r#"{"version":1,"sheets":[{"id":"s1","name":"S","columns":[],"rows":[],"views":[]}]}"#).expect("doc");
        let sheet_id = "s1".to_owned();
        let set = |cells: serde_json::Value, clear: &[&str]| BaseUpsertRowRequest {
            id: "n1".to_owned(),
            sheet_id: Some(sheet_id.clone()),
            row_id: Some("r1".to_owned()),
            cells: serde_json::from_value(cells).expect("cells"),
            clear_cells: clear.iter().map(|s| (*s).to_owned()).collect(),
            origin: None,
        };
        upsert_row(
            &mut doc,
            &set(
                serde_json::json!({ "a": { "_tag": "text", "value": "x" }, "b": { "_tag": "text", "value": "y" } }),
                &[],
            ),
            1,
            "r1",
        )
        .expect("insert");
        upsert_row(&mut doc, &set(serde_json::json!({ "c": { "_tag": "text", "value": "z" } }), &["a"]), 2, "r1").expect("update");
        let row = &doc.sheets[0].rows[0];
        assert_eq!(row.cells.keys().map(String::as_str).collect::<Vec<_>>(), vec!["b", "c"]);
    }

    #[test]
    fn a_board_without_group_by_is_drawn_in_its_first_select_then_agent_column() {
        let columns: Vec<BaseColumn> = serde_json::from_value(serde_json::json!([
            { "id": "title", "name": "Title", "kind": "text" },
            { "id": "owner", "name": "Owner", "kind": "agentRef" }
        ]))
        .expect("columns");
        assert_eq!(default_board_group_column(&columns).as_deref(), Some("owner"));
        let mut with_select = columns.clone();
        with_select.push(serde_json::from_value(serde_json::json!({ "id": "status", "name": "Status", "kind": "select" })).expect("col"));
        assert_eq!(default_board_group_column(&with_select).as_deref(), Some("status"));
    }

    #[test]
    fn multi_view_rules_match_shared_rust_ts_golden_fixture() {
        let raw = include_str!("base.golden.json");
        let fixture: BaseGoldenFixture = serde_json::from_str(raw).expect("parse base.golden.json");

        assert_eq!(
            build_base_groups(&fixture.columns, &fixture.rows, Some("status"), false),
            fixture.groups_keep_empty
        );
        assert_eq!(
            build_base_groups(&fixture.columns, &fixture.rows, Some("status"), true),
            fixture.groups_hide_empty
        );
        assert!(build_base_groups(&fixture.columns, &fixture.rows, None, false).is_empty());

        assert_eq!(compute_base_summaries(&fixture.rows, &fixture.summary_configs), fixture.summaries);

        for (scale, expected) in [
            (BaseTimelineScale::Week, &fixture.timeline_week),
            (BaseTimelineScale::Month, &fixture.timeline_month),
        ] {
            let actual = project_base_timeline(&fixture.rows, &fixture.columns, scale);
            assert_eq!(actual.date_column_id, expected.date_column_id);
            assert_eq!(actual.min_ms, expected.min_ms);
            assert_eq!(actual.max_ms, expected.max_ms);
            assert_eq!(actual.ticks.len(), expected.ticks.len());
            for (a, e) in actual.ticks.iter().zip(&expected.ticks) {
                assert_eq!(a.key, e.key);
                assert_eq!(a.label, e.label);
                assert!((a.left_pct - e.left_pct).abs() < 1e-6);
            }
            assert_eq!(actual.bars.len(), expected.bars.len());
            for (a, e) in actual.bars.iter().zip(&expected.bars) {
                assert_eq!(a.row_id, e.row_id);
                assert_eq!(a.start_ms, e.start_ms);
                assert_eq!(a.end_ms, e.end_ms);
                assert!((a.left_pct - e.left_pct).abs() < 1e-6);
                assert!((a.width_pct - e.width_pct).abs() < 1e-6);
            }
        }
    }
}
