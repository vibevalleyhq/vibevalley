//! Pure-Rust issue board graph eligibility, multi-dimensional grouping/sorting,
//! and UTC timeline/calendar grid & drag computations (`#379`).

use std::collections::{HashMap, HashSet};

use jiff::Timestamp;
use jiff::civil::Date;
use vibevalley_protocol::{DAY_MS, Issue, IssueScheduleSpan, Priority};

fn compare_text(a: &str, b: &str) -> std::cmp::Ordering {
    a.to_lowercase().cmp(&b.to_lowercase()).then_with(|| a.cmp(b))
}

/// One lightweight issue-card grouping/sorting key passed from the board view.
#[derive(Debug, Clone)]
pub struct IssueRowSortKey {
    pub priority: Option<Priority>,
    pub created_at: i64,
    pub updated_at: i64,
    pub repo: Option<String>,
    pub owner: Option<String>,
    pub agent: Option<String>,
    pub parent: Option<String>,
}

/// One grouped bucket of indices into the caller's card slice.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct IssueGroupBucket {
    pub key: String,
    pub indices: Vec<u32>,
}

/// One tick along the timeline horizontal axis.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TimelineTickData {
    pub day_ms: i64,
    pub date_key: String,
    pub day_of_month: u32,
    pub weekday_index: u32,
    pub is_monday: bool,
    pub is_weekend: bool,
    pub is_today: bool,
    pub is_first_of_month: bool,
}

/// One month header band spanning consecutive timeline ticks.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TimelineMonthBandData {
    pub key: String,
    pub year: i32,
    pub month: u32,
    pub start_index: u32,
    pub span_days: u32,
}

/// Computed timeline axis range, daily ticks, and month bands.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TimelineAxisData {
    pub range_start_ms: i64,
    pub range_end_ms: i64,
    pub total_days: u32,
    pub ticks: Vec<TimelineTickData>,
    pub months: Vec<TimelineMonthBandData>,
}

/// One calendar cell inside a Mon–Sun month grid.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MonthCellData {
    pub day_ms: i64,
    pub date_key: String,
    pub year: i32,
    pub month: u32,
    pub day: u32,
    pub weekday_index: u32,
    pub in_month: bool,
    pub is_today: bool,
    pub is_weekend: bool,
}

/// Complete Mon–Sun calendar month grid (`cells.len()` is always a multiple of 7).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MonthGridData {
    pub year: i32,
    pub month: u32,
    pub start_ms: i64,
    pub end_ms: i64,
    pub today_day_ms: i64,
    pub cells: Vec<MonthCellData>,
}

/// Result of dragging or resizing a timeline bar by `delta_days`.
#[derive(Debug, Clone, PartialEq)]
pub struct TimelineDragOutcome {
    pub start_ms: i64,
    pub end_ms: i64,
    pub duration_days: i64,
    pub start_at: Option<i64>,
    pub due_at: Option<i64>,
    pub span: IssueScheduleSpan,
}

fn priority_rank(p: Option<Priority>) -> u8 {
    match p {
        Some(Priority::Urgent) => 0,
        Some(Priority::High) => 1,
        Some(Priority::Medium) => 2,
        Some(Priority::Low) => 3,
        None => 4,
    }
}

fn parse_priority_key(k: &str) -> Option<Priority> {
    match k {
        "urgent" => Some(Priority::Urgent),
        "high" => Some(Priority::High),
        "medium" => Some(Priority::Medium),
        "low" => Some(Priority::Low),
        _ => None,
    }
}

fn owner_group_rank(key: &str) -> u8 {
    if key.is_empty() {
        3
    } else if key == "user:self" {
        0
    } else if key.starts_with("user:") {
        1
    } else {
        2
    }
}

/// Eligible parent issue IDs for `issue_id`: excludes self and all transitive descendants, sorted by number ascending.
pub fn eligible_parent_ids(issue_id: &str, all_issues: &[Issue]) -> Vec<String> {
    let mut by_parent: HashMap<&str, Vec<&str>> = HashMap::new();
    for item in all_issues {
        if let Some(parent) = item.parent.as_deref() {
            by_parent.entry(parent).or_default().push(item.id.as_str());
        }
    }
    let mut excluded = HashSet::from([issue_id]);
    let mut stack = vec![issue_id];
    while let Some(curr) = stack.pop() {
        if let Some(children) = by_parent.get(curr) {
            for &child in children {
                if excluded.insert(child) {
                    stack.push(child);
                }
            }
        }
    }
    let mut kept: Vec<&Issue> = all_issues.iter().filter(|i| !excluded.contains(i.id.as_str())).collect();
    kept.sort_by_key(|i| i.number);
    kept.into_iter().map(|i| i.id.clone()).collect()
}

/// Eligible blocker issue IDs for `issue_id`: excludes self and any issue that would form a dependency cycle.
pub fn eligible_blocker_ids(issue_id: &str, all_issues: &[Issue]) -> Vec<String> {
    let mut edges: HashMap<&str, Vec<&str>> = HashMap::new();
    for item in all_issues {
        for blocker in &item.blocked_by {
            edges.entry(item.id.as_str()).or_default().push(blocker.as_str());
        }
        if let Some(parent) = item.parent.as_deref() {
            edges.entry(parent).or_default().push(item.id.as_str());
        }
    }
    let reaches = |start: &str| -> bool {
        if issue_id.is_empty() {
            return false;
        }
        let mut visited = HashSet::from([start]);
        let mut stack = vec![start];
        while let Some(curr) = stack.pop() {
            if curr == issue_id {
                return true;
            }
            if let Some(nexts) = edges.get(curr) {
                for &n in nexts {
                    if visited.insert(n) {
                        stack.push(n);
                    }
                }
            }
        }
        false
    };
    let mut kept: Vec<&Issue> = all_issues.iter().filter(|i| i.id != issue_id && !reaches(i.id.as_str())).collect();
    kept.sort_by_key(|i| i.number);
    kept.into_iter().map(|i| i.id.clone()).collect()
}

/// Eligible non-blocking relation issue IDs for `issue_id`: excludes self, sorted by number ascending.
pub fn eligible_relation_ids(issue_id: &str, all_issues: &[Issue]) -> Vec<String> {
    let mut kept: Vec<&Issue> = all_issues.iter().filter(|i| i.id != issue_id).collect();
    kept.sort_by_key(|i| i.number);
    kept.into_iter().map(|i| i.id.clone()).collect()
}

/// Groups card indices by `group_by` (`none`, `repo`, `owner`, `agent`, `priority`, `parent`) in canonical display order.
pub fn group_card_indices(entries: &[IssueRowSortKey], group_by: &str, parent_numbers: &HashMap<String, i64>) -> Vec<IssueGroupBucket> {
    if group_by == "none" {
        return vec![IssueGroupBucket {
            key: String::new(),
            indices: (0..entries.len() as u32).collect(),
        }];
    }
    let mut by_key: HashMap<String, Vec<u32>> = HashMap::new();
    for (idx, row) in entries.iter().enumerate() {
        let key = match group_by {
            "repo" => row.repo.clone().unwrap_or_default(),
            "owner" => row.owner.clone().unwrap_or_default(),
            "agent" => row.agent.clone().unwrap_or_default(),
            "priority" => row.priority.map(|p| p.as_str().to_owned()).unwrap_or_default(),
            "parent" => row.parent.clone().unwrap_or_default(),
            _ => String::new(),
        };
        by_key.entry(key).or_default().push(idx as u32);
    }
    let mut buckets: Vec<IssueGroupBucket> = by_key.into_iter().map(|(key, indices)| IssueGroupBucket { key, indices }).collect();
    buckets.sort_by(|a, b| match group_by {
        "priority" => priority_rank(parse_priority_key(&a.key)).cmp(&priority_rank(parse_priority_key(&b.key))),
        "owner" => owner_group_rank(&a.key)
            .cmp(&owner_group_rank(&b.key))
            .then_with(|| compare_text(&a.key, &b.key)),
        "parent" => a
            .key
            .is_empty()
            .cmp(&b.key.is_empty())
            .then_with(|| match (parent_numbers.get(&a.key), parent_numbers.get(&b.key)) {
                (Some(na), Some(nb)) => na.cmp(nb),
                _ => compare_text(&a.key, &b.key),
            }),
        _ => a.key.is_empty().cmp(&b.key.is_empty()).then_with(|| compare_text(&a.key, &b.key)),
    });
    buckets
}

/// Stable ordering of row indices by `ordering` (`manual`, `priority`, `updated`, `created`).
pub fn order_row_indices(entries: &[IssueRowSortKey], ordering: &str) -> Vec<u32> {
    let mut indices: Vec<u32> = (0..entries.len() as u32).collect();
    if ordering == "manual" {
        return indices;
    }
    indices.sort_by(|&ai, &bi| {
        let a = &entries[ai as usize];
        let b = &entries[bi as usize];
        let ord = match ordering {
            "priority" => priority_rank(a.priority).cmp(&priority_rank(b.priority)),
            "updated" => b.updated_at.cmp(&a.updated_at),
            "created" => b.created_at.cmp(&a.created_at),
            _ => std::cmp::Ordering::Equal,
        };
        ord.then_with(|| ai.cmp(&bi))
    });
    indices
}

fn utc_date_from_ms(ms: i64) -> Option<Date> {
    let ts = Timestamp::from_millisecond(ms).ok()?;
    Some(ts.to_zoned_datetime(jiff::tz::TimeZone::UTC).date())
}

fn ms_from_utc_date(date: Date) -> i64 {
    date.at(0, 0, 0, 0)
        .to_zoned_datetime(jiff::tz::TimeZone::UTC)
        .map(|z| z.timestamp().as_millisecond())
        .unwrap_or(0)
}

fn format_date(date: Date) -> String {
    format!("{:04}-{:02}-{:02}", date.year(), date.month(), date.day())
}

/// Formats UTC milliseconds as `YYYY-MM-DD`, or `""` when `ms <= 0`.
pub fn format_iso_date(ms: i64) -> String {
    if ms <= 0 {
        return String::new();
    }
    utc_date_from_ms(ms).map(format_date).unwrap_or_default()
}

fn mon_sun_index(date: Date) -> u32 {
    date.weekday().to_monday_zero_offset() as u32
}

/// Builds the timeline horizontal axis (range bounds, daily ticks, and month bands) for `scale` (`week`, `month`, `quarter`).
pub fn build_timeline_axis(scale: &str, min_day_ms: i64, max_day_ms: i64, today_day_ms: i64) -> TimelineAxisData {
    let (min_days, pad_before, pad_after) = match scale {
        "week" => (28i64, 7i64, 21i64),
        "quarter" => (98i64, 14i64, 60i64),
        _ => (45i64, 10i64, 30i64),
    };
    let mut range_start_ms = min_day_ms - pad_before * DAY_MS;
    if scale != "week"
        && let Some(d) = utc_date_from_ms(range_start_ms)
    {
        range_start_ms -= i64::from(mon_sun_index(d)) * DAY_MS;
    }
    let range_end_ms = (max_day_ms + pad_after * DAY_MS).max(range_start_ms + (min_days - 1) * DAY_MS);
    let total_days = (((range_end_ms - range_start_ms) / DAY_MS) + 1).max(0) as u32;

    let mut ticks = Vec::with_capacity(total_days as usize);
    let mut months: Vec<TimelineMonthBandData> = Vec::new();
    for i in 0..total_days {
        let day_ms = range_start_ms + i64::from(i) * DAY_MS;
        let date = utc_date_from_ms(day_ms).unwrap_or(Date::constant(1970, 1, 1));
        let year = i32::from(date.year());
        let month = date.month() as u32;
        let day_of_month = date.day() as u32;
        let weekday_index = mon_sun_index(date);
        ticks.push(TimelineTickData {
            day_ms,
            date_key: format_date(date),
            day_of_month,
            weekday_index,
            is_monday: weekday_index == 0,
            is_weekend: weekday_index >= 5,
            is_today: day_ms == today_day_ms,
            is_first_of_month: day_of_month == 1,
        });
        if let Some(last) = months.last_mut()
            && last.year == year
            && last.month == month
        {
            last.span_days += 1;
        } else {
            months.push(TimelineMonthBandData {
                key: format!("{year}-{month}"),
                year,
                month,
                start_index: i,
                span_days: 1,
            });
        }
    }

    TimelineAxisData {
        range_start_ms,
        range_end_ms,
        total_days,
        ticks,
        months,
    }
}

/// Builds a Mon–Sun UTC calendar grid for `(year, month)` (1-based month, normalized across year overflow/underflow).
pub fn build_month_grid(year: i32, month: i32, today_day_ms: i64) -> MonthGridData {
    let total_months = year * 12 + (month - 1);
    let target_year = total_months.div_euclid(12);
    let target_month = total_months.rem_euclid(12) + 1;
    let first_date = Date::new(target_year as i16, target_month as i8, 1).unwrap_or(Date::constant(1970, 1, 1));
    let days_in_month = i32::from(first_date.days_in_month());
    let first_day_ms = ms_from_utc_date(first_date);
    let leading = mon_sun_index(first_date) as i32;
    let total_cells = ((leading + days_in_month + 6) / 7) * 7;
    let grid_start_ms = first_day_ms - i64::from(leading) * DAY_MS;
    let grid_end_ms = grid_start_ms + i64::from(total_cells - 1) * DAY_MS;

    let mut cells = Vec::with_capacity(total_cells as usize);
    for i in 0..total_cells {
        let day_ms = grid_start_ms + i64::from(i) * DAY_MS;
        let date = utc_date_from_ms(day_ms).unwrap_or(first_date);
        let cell_year = i32::from(date.year());
        let cell_month = date.month() as u32;
        let cell_day = date.day() as u32;
        let weekday_index = mon_sun_index(date);
        cells.push(MonthCellData {
            day_ms,
            date_key: format_date(date),
            year: cell_year,
            month: cell_month,
            day: cell_day,
            weekday_index,
            in_month: cell_year == target_year && cell_month == target_month as u32,
            is_today: day_ms == today_day_ms,
            is_weekend: weekday_index >= 5,
        });
    }

    MonthGridData {
        year: target_year,
        month: target_month as u32,
        start_ms: grid_start_ms,
        end_ms: grid_end_ms,
        today_day_ms,
        cells,
    }
}

/// Computes snapped `[start_ms, end_ms]` and API date patch for timeline bar drag/resize (`move`, `resize-start`, `resize-end`).
pub fn compute_timeline_drag(span: &IssueScheduleSpan, mode: &str, delta_days: i64) -> TimelineDragOutcome {
    let shift = delta_days * DAY_MS;
    let build = |start_ms: i64, end_ms: i64, start_at: Option<i64>, due_at: Option<i64>| {
        let duration_days = (((end_ms - start_ms) / DAY_MS) + 1).max(1);
        let has_explicit_start = span.has_explicit_start || start_at.is_some();
        let has_explicit_due = span.has_explicit_due || due_at.is_some();
        let next_span = IssueScheduleSpan {
            start_ms,
            end_ms,
            duration_days,
            has_explicit_start,
            has_explicit_due,
            rolled_up: span.rolled_up && !has_explicit_start && !has_explicit_due,
            overdue: span.overdue,
        };
        TimelineDragOutcome {
            start_ms,
            end_ms,
            duration_days,
            start_at,
            due_at,
            span: next_span,
        }
    };
    match mode {
        "resize-start" => {
            let start_ms = span.end_ms.min(span.start_ms + shift);
            let keeps_due = span.has_explicit_due || span.end_ms != start_ms;
            build(start_ms, span.end_ms, Some(start_ms), keeps_due.then_some(span.end_ms))
        }
        "resize-end" => {
            let end_ms = span.start_ms.max(span.end_ms + shift);
            let keeps_start = span.has_explicit_start || end_ms != span.start_ms;
            build(span.start_ms, end_ms, keeps_start.then_some(span.start_ms), Some(end_ms))
        }
        _ => {
            let both = !span.has_explicit_start && !span.has_explicit_due;
            let start_ms = span.start_ms + shift;
            let end_ms = span.end_ms + shift;
            build(
                start_ms,
                end_ms,
                (both || span.has_explicit_start).then_some(start_ms),
                (both || span.has_explicit_due).then_some(end_ms),
            )
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn eligible_parent_and_blocker_reject_cycles() {
        let mut a = Issue::new("a", 1, "Parent", 1);
        let mut b = Issue::new("b", 2, "Child", 2);
        b.parent = Some("a".into());
        let mut c = Issue::new("c", 3, "Other", 3);
        c.blocked_by = vec!["b".into()];
        a.blocked_by = vec![];
        let all = vec![a, b, c];

        assert_eq!(eligible_parent_ids("a", &all), vec!["c"]);
        assert_eq!(eligible_blocker_ids("b", &all), Vec::<String>::new());
        assert_eq!(eligible_relation_ids("a", &all), vec!["b", "c"]);
    }

    #[test]
    fn month_grid_and_timeline_drag_clamp_properly() {
        let grid = build_month_grid(2026, 2, 0);
        assert_eq!(grid.year, 2026);
        assert_eq!(grid.month, 2);
        assert_eq!(grid.cells.len() % 7, 0);
        assert_eq!(grid.cells.iter().filter(|c| c.in_month).count(), 28);

        let span = IssueScheduleSpan {
            start_ms: 10 * DAY_MS,
            end_ms: 12 * DAY_MS,
            duration_days: 3,
            has_explicit_start: true,
            has_explicit_due: true,
            rolled_up: false,
            overdue: false,
        };
        let dragged = compute_timeline_drag(&span, "resize-start", 10);
        assert_eq!(dragged.start_ms, 12 * DAY_MS);
        assert_eq!(dragged.end_ms, 12 * DAY_MS);
        assert_eq!(dragged.duration_days, 1);
    }
}
