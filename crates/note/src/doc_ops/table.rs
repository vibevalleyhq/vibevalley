//! Block Doc table layout, column-width distribution, sorting, cell navigation, and row/column mutations.

use vibevalley_core::rules::plain_text;
use vibevalley_protocol::{BlockKind, ColumnAlign, DocBlock};

pub const DEFAULT_TABLE_COL_WIDTH: i32 = 180;
pub const MIN_TABLE_COL_WIDTH: i32 = 96;
pub const DEFAULT_TABLE_ROW_HEIGHT: u32 = 34;
pub const MIN_TABLE_ROW_HEIGHT: u32 = 28;

/// Next focused cell computed for table keyboard navigation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct TableCellNavTarget {
    pub row: i32,
    pub col: i32,
    pub add_row: bool,
}

fn is_cjk_wide(ch: char) -> bool {
    matches!(
        ch as u32,
        0x2E80..=0x9FFF | 0xAC00..=0xD7AF | 0xF900..=0xFAFF | 0xFF00..=0xFFEF
    )
}

fn table_cell_read_length(raw: &str) -> u32 {
    let text = plain_text(raw);
    text.chars().map(|ch| if is_cjk_wide(ch) { 2 } else { 1 }).sum()
}

/// Proportional content weights per table column, clamped to `[4, 40]`.
pub fn table_content_weights(headers: &[String], rows: &[Vec<String>]) -> Vec<u32> {
    headers
        .iter()
        .enumerate()
        .map(|(col, header)| {
            let mut longest = table_cell_read_length(header);
            for row in rows {
                if let Some(cell) = row.get(col) {
                    longest = longest.max(table_cell_read_length(cell));
                }
            }
            longest.clamp(4, 40)
        })
        .collect()
}

/// Parses a formatted table cell number (optional sign, currency symbol, thousands commas, or unit suffix).
pub fn parse_sortable_number(raw: &str) -> Option<f64> {
    let trimmed = raw.trim();
    if trimmed.is_empty() || trimmed == "-" || trimmed == "—" {
        return None;
    }
    let mut s = trimmed.to_owned();
    if let Some(rest) = s.strip_prefix('−') {
        s = format!("-{rest}");
    }
    let sign = if let Some(rest) = s.strip_prefix('+') {
        s = rest.to_owned();
        "+"
    } else if let Some(rest) = s.strip_prefix('-') {
        s = rest.to_owned();
        "-"
    } else {
        ""
    };
    for sym in ['$', '€', '¥', '£'] {
        if let Some(rest) = s.strip_prefix(sym) {
            s = rest.to_owned();
            break;
        }
    }
    let cleaned = s.replace(',', "");
    let trimmed_body = cleaned.trim();
    let num_end = trimmed_body.find(|c: char| !c.is_ascii_digit() && c != '.').unwrap_or(trimmed_body.len());
    let num_part = &trimmed_body[..num_end];
    if num_part.is_empty() || !num_part.chars().next().is_some_and(|c| c.is_ascii_digit()) {
        return None;
    }
    let suffix = trimmed_body[num_end..].trim();
    let scale = match suffix {
        "" | "%" | "ms" | "s" | "h" | "x" | "×" => 1.0,
        "k" | "K" => 1_000.0,
        "m" | "M" => 1_000_000.0,
        "b" | "B" => 1_000_000_000.0,
        _ => return None,
    };
    let full = format!("{sign}{num_part}");
    let val = full.parse::<f64>().ok()?;
    val.is_finite().then_some(val * scale)
}

/// True when every non-empty body cell in `col` parses as a table number.
pub fn is_numeric_table_column(rows: &[Vec<String>], col: usize) -> bool {
    let mut filled = 0usize;
    for row in rows {
        let cell = row.get(col).map(String::as_str).unwrap_or("").trim();
        if cell.is_empty() {
            continue;
        }
        if parse_sortable_number(cell).is_none() {
            return false;
        }
        filled += 1;
    }
    filled > 0
}

pub fn effective_table_alignment(align: Option<ColumnAlign>, numeric: bool) -> ColumnAlign {
    match align {
        Some(ColumnAlign::Center) => ColumnAlign::Center,
        Some(ColumnAlign::Right) => ColumnAlign::Right,
        _ if numeric => ColumnAlign::Right,
        _ => ColumnAlign::Left,
    }
}

fn distribute_proportional_widths(weights: &[f64], target_total: i32, min_col_width: i32) -> Vec<i32> {
    let count = weights.len();
    if count == 0 {
        return Vec::new();
    }
    let effective_min = if target_total >= (count as i32) * min_col_width {
        min_col_width
    } else {
        (target_total / (count as i32)).max(1)
    };
    let raw_sum: f64 = weights.iter().sum();
    if raw_sum <= 0.0 {
        let base = target_total / (count as i32);
        let rem = target_total - base * (count as i32);
        return (0..count).map(|i| base + i32::from((i as i32) < rem)).collect();
    }

    let mut locked: Vec<Option<i32>> = vec![None; count];
    let mut remaining_budget = target_total as f64;
    let mut unlocked_sum = raw_sum;
    loop {
        let mut newly_locked = false;
        for i in 0..count {
            if locked[i].is_some() {
                continue;
            }
            let w = weights[i];
            let share = (w / unlocked_sum) * remaining_budget;
            if share < effective_min as f64 {
                locked[i] = Some(effective_min);
                remaining_budget -= effective_min as f64;
                unlocked_sum -= w;
                newly_locked = true;
            }
        }
        if !newly_locked || unlocked_sum <= 0.0 {
            break;
        }
    }

    let mut out = vec![0i32; count];
    let mut remainders: Vec<(usize, f64)> = Vec::new();
    let mut allocated = 0i32;
    for i in 0..count {
        if let Some(fixed) = locked[i] {
            out[i] = fixed;
            allocated += fixed;
        } else {
            let exact = if unlocked_sum > 0.0 {
                (weights[i] / unlocked_sum) * remaining_budget
            } else {
                effective_min as f64
            };
            let floored = (exact.floor() as i32).max(effective_min);
            out[i] = floored;
            allocated += floored;
            remainders.push((i, exact - (floored as f64)));
        }
    }

    let mut leftover = target_total - allocated;
    remainders.sort_by(|a, b| b.1.total_cmp(&a.1));
    if leftover > 0 && !remainders.is_empty() {
        for k in 0..(leftover as usize) {
            let target_idx = remainders[k % remainders.len()].0;
            out[target_idx] += 1;
        }
    } else if leftover < 0 {
        for i in (0..count).rev() {
            if leftover >= 0 {
                break;
            }
            let can_drop = (out[i] - effective_min).max(0);
            let drop = can_drop.min(-leftover);
            out[i] -= drop;
            leftover += drop;
        }
    }
    out
}

pub fn compute_table_column_widths(
    col_count: usize,
    explicit_widths: Option<&[f64]>,
    container_width: f64,
    min_col_width: i32,
    default_col_width: i32,
    content_weights: Option<&[f64]>,
) -> Vec<i32> {
    if col_count == 0 {
        return Vec::new();
    }
    let base_widths: Vec<i32> = (0..col_count)
        .map(|idx| match explicit_widths.and_then(|w| w.get(idx)).copied() {
            Some(w) if w.is_finite() && w >= min_col_width as f64 => w.round() as i32,
            _ => default_col_width,
        })
        .collect();
    let avail = container_width.round() as i32;
    if avail <= 0 {
        return base_widths;
    }
    let has_explicit = explicit_widths.is_some_and(|w| !w.is_empty());
    let raw_total: i32 = base_widths.iter().sum();
    if has_explicit && raw_total > avail {
        return base_widths;
    }
    let min_total = (col_count as i32) * min_col_width;
    if avail < min_total {
        return if has_explicit {
            base_widths.into_iter().map(|w| w.max(min_col_width)).collect()
        } else {
            vec![min_col_width; col_count]
        };
    }
    let weights: Vec<f64> = if has_explicit {
        base_widths.iter().map(|&w| w as f64).collect()
    } else {
        (0..col_count)
            .map(|idx| content_weights.and_then(|cw| cw.get(idx)).copied().unwrap_or(1.0))
            .collect()
    };
    distribute_proportional_widths(&weights, avail, min_col_width)
}

pub fn compute_table_dragged_column_widths(displayed_widths: &[f64], col_idx: usize, delta_x: f64, container_width: f64, min_col_width: i32) -> Vec<i32> {
    let count = displayed_widths.len();
    if col_idx >= count {
        return displayed_widths.iter().map(|w| w.round() as i32).collect();
    }
    let rounded: Vec<i32> = displayed_widths.iter().map(|w| (w.round() as i32).max(min_col_width)).collect();
    let current_total: i32 = rounded.iter().sum();
    let avail = container_width.round() as i32;
    let left_base = rounded[col_idx];
    let next_left = (((left_base as f64) + delta_x).round() as i32).max(min_col_width);

    if avail > 0 && current_total <= avail + 1 && col_idx + 1 < count {
        let right_base = rounded[col_idx + 1];
        let actual_delta = next_left - left_base;
        let next_right = (right_base - actual_delta).max(min_col_width);
        let mut out = rounded;
        out[col_idx] = next_left;
        out[col_idx + 1] = next_right;
        return out;
    }

    let mut out = rounded;
    out[col_idx] = next_left;
    out
}

fn natural_cmp_ci(a: &str, b: &str) -> std::cmp::Ordering {
    let mut ai = a.chars().peekable();
    let mut bi = b.chars().peekable();
    loop {
        match (ai.peek(), bi.peek()) {
            (None, None) => return std::cmp::Ordering::Equal,
            (None, Some(_)) => return std::cmp::Ordering::Less,
            (Some(_), None) => return std::cmp::Ordering::Greater,
            (Some(&ac), Some(&bc)) if ac.is_ascii_digit() && bc.is_ascii_digit() => {
                let mut an = 0u128;
                while let Some(&d) = ai.peek().filter(|c| c.is_ascii_digit()) {
                    an = an.saturating_mul(10).saturating_add((d as u8 - b'0') as u128);
                    ai.next();
                }
                let mut bn = 0u128;
                while let Some(&d) = bi.peek().filter(|c| c.is_ascii_digit()) {
                    bn = bn.saturating_mul(10).saturating_add((d as u8 - b'0') as u128);
                    bi.next();
                }
                if an != bn {
                    return an.cmp(&bn);
                }
            }
            (Some(_), Some(_)) => {
                let ac = ai.next().unwrap().to_lowercase();
                let bc = bi.next().unwrap().to_lowercase();
                let ord = ac.cmp(bc);
                if ord != std::cmp::Ordering::Equal {
                    return ord;
                }
            }
        }
    }
}

/// Computes displayed-to-source row index mapping for a sorted table column.
pub fn resolve_table_row_order(rows: &[Vec<String>], col_count: usize, sort_col: Option<usize>, descending: bool) -> Vec<u32> {
    let mut indices: Vec<u32> = (0..rows.len() as u32).collect();
    let Some(col_idx) = sort_col.filter(|&c| c < col_count) else {
        return indices;
    };
    let numeric = is_numeric_table_column(rows, col_idx);
    indices.sort_by(|&a_idx, &b_idx| {
        let a_raw = rows[a_idx as usize].get(col_idx).map(String::as_str).unwrap_or("").trim();
        let b_raw = rows[b_idx as usize].get(col_idx).map(String::as_str).unwrap_or("").trim();
        if a_raw.is_empty() && b_raw.is_empty() {
            return a_idx.cmp(&b_idx);
        }
        if a_raw.is_empty() {
            return std::cmp::Ordering::Greater;
        }
        if b_raw.is_empty() {
            return std::cmp::Ordering::Less;
        }
        if numeric
            && let (Some(an), Some(bn)) = (parse_sortable_number(a_raw), parse_sortable_number(b_raw))
            && (an - bn).abs() > f64::EPSILON
        {
            let ord = an.total_cmp(&bn);
            return if descending { ord.reverse() } else { ord };
        }
        let ord = natural_cmp_ci(a_raw, b_raw);
        if ord != std::cmp::Ordering::Equal {
            if descending { ord.reverse() } else { ord }
        } else {
            a_idx.cmp(&b_idx)
        }
    });
    indices
}

pub fn next_table_cell_target(row_count: i32, col_count: i32, row: i32, col: i32, dir: &str) -> Option<TableCellNavTarget> {
    if col_count <= 0 || row_count <= 0 {
        return None;
    }
    match dir {
        "next" => {
            if col + 1 < col_count {
                Some(TableCellNavTarget {
                    row,
                    col: col + 1,
                    add_row: false,
                })
            } else if row + 1 < row_count {
                Some(TableCellNavTarget {
                    row: row + 1,
                    col: 0,
                    add_row: false,
                })
            } else {
                Some(TableCellNavTarget {
                    row: row_count,
                    col: 0,
                    add_row: true,
                })
            }
        }
        "prev" => {
            if col > 0 {
                Some(TableCellNavTarget {
                    row,
                    col: col - 1,
                    add_row: false,
                })
            } else if row > 0 {
                Some(TableCellNavTarget {
                    row: row - 1,
                    col: col_count - 1,
                    add_row: false,
                })
            } else {
                None
            }
        }
        "down" => {
            if row + 1 < row_count {
                Some(TableCellNavTarget {
                    row: row + 1,
                    col,
                    add_row: false,
                })
            } else {
                Some(TableCellNavTarget {
                    row: row_count,
                    col,
                    add_row: true,
                })
            }
        }
        "up" => (row > 0).then_some(TableCellNavTarget {
            row: row - 1,
            col,
            add_row: false,
        }),
        _ => None,
    }
}

fn normalized_row_heights(rows_len: usize, row_heights: Option<&[u32]>) -> Option<Vec<u32>> {
    let rh = row_heights?;
    let header_h = rh.first().copied().filter(|&h| h >= MIN_TABLE_ROW_HEIGHT).unwrap_or(DEFAULT_TABLE_ROW_HEIGHT);
    let mut out = Vec::with_capacity(rows_len + 1);
    out.push(header_h);
    for idx in 0..rows_len {
        let h = rh
            .get(idx + 1)
            .copied()
            .filter(|&h| h >= MIN_TABLE_ROW_HEIGHT)
            .unwrap_or(DEFAULT_TABLE_ROW_HEIGHT);
        out.push(h);
    }
    Some(out)
}

fn reorder_vec<T: Clone>(items: &[T], from: usize, to: usize) -> Vec<T> {
    let mut next = items.to_vec();
    if from < next.len() && to < next.len() && from != to {
        let moved = next.remove(from);
        next.insert(to, moved);
    }
    next
}

/// Pure table block structural mutations dispatched by op tag.
pub fn mutate_table_block(block: &DocBlock, op: &str, a: i32, b: i32, text: Option<&str>) -> DocBlock {
    let mut next = block.clone();
    let BlockKind::Table {
        headers,
        rows,
        alignments,
        column_widths,
        row_heights,
    } = &mut next.kind
    else {
        return next;
    };
    let col_count = headers.len();
    match op {
        "addRow" => {
            let mut heights = normalized_row_heights(rows.len(), row_heights.as_deref());
            rows.push(vec![String::new(); col_count]);
            if let Some(h) = &mut heights {
                h.push(DEFAULT_TABLE_ROW_HEIGHT);
            }
            *row_heights = heights;
        }
        "insertRowAt" => {
            let clamped = (a.max(0) as usize).min(rows.len());
            let mut heights = normalized_row_heights(rows.len(), row_heights.as_deref());
            rows.insert(clamped, vec![String::new(); col_count]);
            if let Some(h) = &mut heights {
                h.insert(clamped + 1, DEFAULT_TABLE_ROW_HEIGHT);
            }
            *row_heights = heights;
        }
        "moveRow" => {
            let (from, to) = (a, b);
            if from != to && from >= 0 && to >= 0 && (from as usize) < rows.len() && (to as usize) < rows.len() {
                let (f, t) = (from as usize, to as usize);
                let mut heights = normalized_row_heights(rows.len(), row_heights.as_deref());
                *rows = reorder_vec(rows, f, t);
                if let Some(h) = &mut heights {
                    let body = reorder_vec(&h[1..], f, t);
                    let mut rebuilt = Vec::with_capacity(body.len() + 1);
                    rebuilt.push(h[0]);
                    rebuilt.extend(body);
                    *h = rebuilt;
                }
                *row_heights = heights;
            }
        }
        "removeRow" => {
            if rows.len() > 1 && a >= 0 && (a as usize) < rows.len() {
                let idx = a as usize;
                let mut heights = normalized_row_heights(rows.len(), row_heights.as_deref());
                rows.remove(idx);
                if let Some(h) = &mut heights {
                    h.remove(idx + 1);
                }
                *row_heights = heights;
            }
        }
        "addColumn" => {
            let col_num = col_count + 1;
            headers.push(format!("Column {col_num}"));
            for row in rows.iter_mut() {
                row.push(String::new());
            }
            let mut aligns = alignments.clone().unwrap_or_else(|| vec![ColumnAlign::Left; col_count]);
            aligns.push(ColumnAlign::Left);
            *alignments = Some(aligns);
            if let Some(widths) = column_widths {
                widths.push(DEFAULT_TABLE_COL_WIDTH as u32);
            }
        }
        "insertColumnAt" => {
            let clamped = (a.max(0) as usize).min(col_count);
            let col_num = col_count + 1;
            headers.insert(clamped, format!("Column {col_num}"));
            for row in rows.iter_mut() {
                if clamped <= row.len() {
                    row.insert(clamped, String::new());
                } else {
                    row.push(String::new());
                }
            }
            let mut aligns: Vec<ColumnAlign> = (0..col_count)
                .map(|i| alignments.as_ref().and_then(|al| al.get(i).copied()).unwrap_or(ColumnAlign::Left))
                .collect();
            aligns.insert(clamped, ColumnAlign::Left);
            *alignments = Some(aligns);
            if let Some(widths) = column_widths {
                widths.insert(clamped.min(widths.len()), DEFAULT_TABLE_COL_WIDTH as u32);
            }
        }
        "moveColumn" => {
            if a != b && a >= 0 && b >= 0 && (a as usize) < col_count && (b as usize) < col_count {
                let (f, t) = (a as usize, b as usize);
                *headers = reorder_vec(headers, f, t);
                for row in rows.iter_mut() {
                    *row = reorder_vec(row, f, t);
                }
                let base_aligns: Vec<ColumnAlign> = (0..col_count)
                    .map(|i| alignments.as_ref().and_then(|al| al.get(i).copied()).unwrap_or(ColumnAlign::Left))
                    .collect();
                *alignments = Some(reorder_vec(&base_aligns, f, t));
                if let Some(widths) = column_widths {
                    let base_w: Vec<u32> = (0..col_count)
                        .map(|i| widths.get(i).copied().unwrap_or(DEFAULT_TABLE_COL_WIDTH as u32))
                        .collect();
                    *widths = reorder_vec(&base_w, f, t);
                }
            }
        }
        "removeColumn" => {
            if col_count > 1 && a >= 0 && (a as usize) < col_count {
                let idx = a as usize;
                headers.remove(idx);
                for row in rows.iter_mut() {
                    if idx < row.len() {
                        row.remove(idx);
                    }
                }
                if let Some(aligns) = alignments
                    && idx < aligns.len()
                {
                    aligns.remove(idx);
                }
                if let Some(widths) = column_widths
                    && idx < widths.len()
                {
                    widths.remove(idx);
                }
            }
        }
        "updateHeader" => {
            if a >= 0
                && let Some(h) = headers.get_mut(a as usize)
            {
                *h = text.unwrap_or("").to_owned();
            }
        }
        "updateCell" => {
            if a >= 0
                && b >= 0
                && let Some(row) = rows.get_mut(a as usize)
                && let Some(cell) = row.get_mut(b as usize)
            {
                *cell = text.unwrap_or("").to_owned();
            }
        }
        "cycleAlignment" if a >= 0 && (a as usize) < col_count => {
            let idx = a as usize;
            let mut base: Vec<ColumnAlign> = (0..col_count)
                .map(|i| alignments.as_ref().and_then(|al| al.get(i).copied()).unwrap_or(ColumnAlign::Left))
                .collect();
            base[idx] = match base[idx] {
                ColumnAlign::Left => ColumnAlign::Center,
                ColumnAlign::Center => ColumnAlign::Right,
                ColumnAlign::Right => ColumnAlign::Left,
            };
            *alignments = Some(base);
        }
        _ => {}
    }
    next
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn table_numeric_detection_sorting_and_width_distribution() {
        let rows = vec![
            vec!["Task B".into(), "$12k".into()],
            vec!["Task A".into(), "$900".into()],
            vec!["Task C".into(), "".into()],
        ];
        assert!(!is_numeric_table_column(&rows, 0));
        assert!(is_numeric_table_column(&rows, 1));
        assert_eq!(resolve_table_row_order(&rows, 2, Some(1), false), vec![1, 0, 2]);
        assert_eq!(resolve_table_row_order(&rows, 2, Some(1), true), vec![0, 1, 2]);

        let widths = compute_table_column_widths(3, None, 600.0, 96, 180, Some(&[4.0, 20.0, 10.0]));
        assert_eq!(widths.iter().sum::<i32>(), 600);
        assert!(widths.iter().all(|&w| w >= 96));
    }
}
