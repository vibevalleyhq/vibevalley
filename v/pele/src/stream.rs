//! Deterministic streaming prefix repair for Mermaid diagrams arriving token-by-token.
//!
//! Converts an incomplete Mermaid source prefix into a syntactically balanced prefix that
//! `v_pele::render` can lay out progressively without flashing parse errors or empty shells.

/// Repaired Mermaid prefix ready for progressive streaming layout.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StreamingMermaidPrefix {
    /// Complete-line balanced Mermaid source safe to feed into [`crate::render`].
    pub source: String,
    /// Number of complete input lines included (useful as a cheap throttle/change key).
    pub complete_lines: usize,
    /// Number of synthetic closing tokens (`end` or `}`) appended to balance open blocks.
    pub synthetic_closures: usize,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum OpenBlock {
    /// Closed by `end` (`subgraph`, `loop`, `alt`, `opt`, `par`, `critical`, `break`, `rect`, `box`).
    End,
    /// Closed by `}` (`class Foo {`, `state Foo {`, `ENTITY {`, `namespace Foo {`).
    Brace,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum HeaderFamily {
    Flowchart,
    Sequence,
    State,
    Class,
    Er,
    Other,
}

/// Repairs a streaming Mermaid source prefix up to the last complete `\n`-terminated line.
///
/// Returns `None` until the stream contains a valid diagram header plus at least one complete
/// body statement (and closed YAML frontmatter if `---` was opened).
pub fn repair_streaming_prefix(source: &str) -> Option<StreamingMermaidPrefix> {
    let last_nl = source.rfind('\n')?;
    let complete = &source[..last_nl];
    let mut lines: Vec<&str> = complete.lines().collect();

    // Trim trailing blank / comment-only lines.
    while lines.last().is_some_and(|l| is_blank_or_comment(l)) {
        lines.pop();
    }
    if lines.is_empty() {
        return None;
    }

    // Handle optional YAML frontmatter (`--- ... ---`): wait until closed.
    let mut body_start = 0usize;
    while body_start < lines.len() && is_blank_or_comment(lines[body_start]) {
        body_start += 1;
    }
    if lines.get(body_start).is_some_and(|l| l.trim() == "---") {
        let mut closed = None;
        for (i, l) in lines.iter().enumerate().skip(body_start + 1) {
            if l.trim() == "---" {
                closed = Some(i);
                break;
            }
        }
        let close_idx = closed?;
        body_start = close_idx + 1;
        while body_start < lines.len() && is_blank_or_comment(lines[body_start]) {
            body_start += 1;
        }
    }

    let header_line = *lines.get(body_start)?;
    let family = classify_header(header_line.trim())?;

    // Drop trailing dangling / empty-opener lines so we don't draw empty shells or broken edges.
    let mut kept_end = lines.len();
    for _ in 0..3 {
        while kept_end > body_start + 1 && is_blank_or_comment(lines[kept_end - 1]) {
            kept_end -= 1;
        }
        if kept_end <= body_start + 1 {
            break;
        }
        let tail = lines[kept_end - 1].trim();
        if is_dangling_tail(tail, family) {
            kept_end -= 1;
        } else {
            break;
        }
    }

    // Must have at least one non-comment body line after the header.
    let body_count = lines[body_start + 1..kept_end].iter().filter(|l| !is_blank_or_comment(l)).count();
    if body_count == 0 {
        return None;
    }

    let kept = &lines[..kept_end];

    // Walk kept body lines to track open keyword/brace blocks.
    let mut stack: Vec<OpenBlock> = Vec::new();
    for &raw_line in &kept[body_start + 1..] {
        let trimmed = raw_line.trim();
        if trimmed.is_empty() || trimmed.starts_with("%%") {
            continue;
        }
        update_block_stack(&mut stack, trimmed, family);
    }

    let mut out = String::with_capacity(complete.len() + stack.len() * 6 + 2);
    for (idx, line) in kept.iter().enumerate() {
        if idx > 0 {
            out.push('\n');
        }
        out.push_str(line);
    }

    let synthetic_closures = stack.len();
    for block in stack.into_iter().rev() {
        out.push('\n');
        match block {
            OpenBlock::End => out.push_str("end"),
            OpenBlock::Brace => out.push('}'),
        }
    }

    Some(StreamingMermaidPrefix {
        source: out,
        complete_lines: kept.len(),
        synthetic_closures,
    })
}

fn is_blank_or_comment(line: &str) -> bool {
    let t = line.trim();
    t.is_empty() || t.starts_with("%%")
}

fn classify_header(trimmed: &str) -> Option<HeaderFamily> {
    let first = trimmed.split_ascii_whitespace().next()?;
    let lower = first.to_ascii_lowercase();
    if matches!(lower.as_str(), "flowchart" | "flowchart-v2" | "graph") {
        Some(HeaderFamily::Flowchart)
    } else if lower == "sequencediagram" {
        Some(HeaderFamily::Sequence)
    } else if lower.starts_with("statediagram") {
        Some(HeaderFamily::State)
    } else if lower.starts_with("classdiagram") {
        Some(HeaderFamily::Class)
    } else if lower == "erdiagram" {
        Some(HeaderFamily::Er)
    } else if matches!(
        lower.as_str(),
        "gantt"
            | "timeline"
            | "kanban"
            | "gitgraph"
            | "mindmap"
            | "pie"
            | "quadrantchart"
            | "xychart-beta"
            | "xychart"
            | "journey"
            | "sankey-beta"
            | "block-beta"
            | "architecture-beta"
            | "c4context"
            | "c4container"
            | "c4component"
            | "c4dynamic"
            | "c4deployment"
            | "requirementdiagram"
            | "radar-beta"
            | "packet-beta"
            | "treemap-beta"
            | "venn"
            | "swimlane"
            | "agentflow"
    ) {
        Some(HeaderFamily::Other)
    } else {
        None
    }
}

fn first_keyword(trimmed: &str) -> &str {
    trimmed.split_ascii_whitespace().next().unwrap_or("")
}

fn opens_end_block(trimmed: &str, family: HeaderFamily) -> bool {
    let kw = first_keyword(trimmed).to_ascii_lowercase();
    match family {
        HeaderFamily::Flowchart => kw == "subgraph",
        HeaderFamily::Sequence => matches!(kw.as_str(), "loop" | "alt" | "opt" | "par" | "critical" | "break" | "rect" | "box"),
        HeaderFamily::State | HeaderFamily::Class | HeaderFamily::Er => kw == "subgraph",
        HeaderFamily::Other => kw == "subgraph",
    }
}

fn is_branch_divider(trimmed: &str, family: HeaderFamily) -> bool {
    if family != HeaderFamily::Sequence {
        return false;
    }
    let kw = first_keyword(trimmed).to_ascii_lowercase();
    matches!(kw.as_str(), "else" | "and" | "option")
}

fn line_brace_delta(trimmed: &str) -> (usize, usize) {
    let mut opens = 0usize;
    let mut closes = 0usize;
    let mut in_quotes = false;
    let mut prev_escape = false;
    for ch in trimmed.chars() {
        if prev_escape {
            prev_escape = false;
            continue;
        }
        if ch == '\\' && in_quotes {
            prev_escape = true;
            continue;
        }
        if ch == '"' {
            in_quotes = !in_quotes;
            continue;
        }
        if !in_quotes {
            if ch == '{' {
                opens += 1;
            } else if ch == '}' {
                closes += 1;
            }
        }
    }
    (opens, closes)
}

fn update_block_stack(stack: &mut Vec<OpenBlock>, trimmed: &str, family: HeaderFamily) {
    if trimmed.eq_ignore_ascii_case("end") {
        if let Some(pos) = stack.iter().rposition(|b| *b == OpenBlock::End) {
            stack.remove(pos);
        }
        return;
    }
    if opens_end_block(trimmed, family) {
        stack.push(OpenBlock::End);
        return;
    }
    if matches!(family, HeaderFamily::Class | HeaderFamily::Er | HeaderFamily::State) {
        let (opens, closes) = line_brace_delta(trimmed);
        // Ignore balanced single-line brace syntax like diamond nodes `A{Decision}` or `{foo}`.
        if opens > closes {
            for _ in 0..(opens - closes) {
                stack.push(OpenBlock::Brace);
            }
        } else if closes > opens {
            for _ in 0..(closes - opens) {
                if let Some(pos) = stack.iter().rposition(|b| *b == OpenBlock::Brace) {
                    stack.remove(pos);
                }
            }
        }
    }
}

fn has_unbalanced_quotes(trimmed: &str) -> bool {
    let mut in_quotes = false;
    let mut prev_escape = false;
    for ch in trimmed.chars() {
        if prev_escape {
            prev_escape = false;
            continue;
        }
        if ch == '\\' && in_quotes {
            prev_escape = true;
            continue;
        }
        if ch == '"' {
            in_quotes = !in_quotes;
        }
    }
    in_quotes
}

fn is_dangling_tail(trimmed: &str, family: HeaderFamily) -> bool {
    if opens_end_block(trimmed, family) || is_branch_divider(trimmed, family) {
        return true;
    }
    if matches!(family, HeaderFamily::Class | HeaderFamily::Er | HeaderFamily::State) && trimmed.ends_with('{') {
        return true;
    }
    if has_unbalanced_quotes(trimmed) {
        return true;
    }
    // Dangling edge connector without a destination node.
    if matches!(family, HeaderFamily::Flowchart | HeaderFamily::State | HeaderFamily::Class) {
        for suffix in ["-->", "---", "-.->", "==>", "-->|", "--->", "--x", "--o", "<-->", ":::", "direction"] {
            if trimmed.ends_with(suffix) {
                return true;
            }
        }
    }
    family == HeaderFamily::Sequence && trimmed.ends_with(':') && !trimmed.contains("->>") && !trimmed.contains("-->")
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{RenderOptions, render};

    #[test]
    fn flowchart_progressive_prefix_closes_subgraphs_and_renders_valid_svg() {
        let full = r#"flowchart LR
  subgraph Before["Before"]
    IP1["IssuesPage"] --> CD["CloseDialog"]
    CD --> CH["changes.ts"]
  end
  subgraph After["After"]
    IP2["Pulse Radar"] --> SM["sendMove"]
  end
"#;
        let mut rendered_frames = 0usize;
        for (idx, _) in full.match_indices('\n') {
            let prefix = &full[..=idx];
            if let Some(repaired) = repair_streaming_prefix(prefix) {
                let opts = RenderOptions {
                    auto_direction: Some(false),
                    ..RenderOptions::default()
                };
                let res = render(&repaired.source, &opts).expect("repaired streaming flowchart must render");
                assert!(res.width > 10.0 && res.height > 10.0);
                rendered_frames += 1;
            }
        }
        assert!(rendered_frames >= 4, "expected progressive frames, got {rendered_frames}");
    }

    #[test]
    fn sequence_diagram_closes_loop_and_alt_blocks_progressively() {
        let full = r#"sequenceDiagram
  participant A as Client
  participant B as Server
  A->>B: start
  loop Poll
    B-->>A: delta
    alt Open
      A->>A: repair
    else Closed
      A->>A: freeze
    end
  end
"#;
        let mut rendered_frames = 0usize;
        for (idx, _) in full.match_indices('\n') {
            let prefix = &full[..=idx];
            if let Some(repaired) = repair_streaming_prefix(prefix) {
                let res = render(&repaired.source, &RenderOptions::default()).expect("repaired sequence must render");
                assert!(res.width > 10.0 && res.height > 10.0);
                rendered_frames += 1;
            }
        }
        assert!(rendered_frames >= 5, "expected progressive sequence frames, got {rendered_frames}");
    }

    #[test]
    fn waits_for_frontmatter_and_first_body_line() {
        assert!(repair_streaming_prefix("flowchart LR\n").is_none());
        assert!(repair_streaming_prefix("flowchart LR\n  A --> B").is_none());
        assert!(repair_streaming_prefix("---\ntitle: Demo\n").is_none());
        let ok = repair_streaming_prefix("---\ntitle: Demo\n---\nflowchart LR\n  A --> B\n").expect("valid");
        assert_eq!(ok.synthetic_closures, 0);
    }

    #[test]
    fn closes_unterminated_class_and_er_brace_blocks() {
        let cls = "classDiagram\n  class StreamEngine {\n    +usize cursor\n";
        let repaired = repair_streaming_prefix(cls).expect("class repaired");
        assert_eq!(repaired.synthetic_closures, 1);
        assert!(repaired.source.ends_with("\n}"));
        render(&repaired.source, &RenderOptions::default()).expect("repaired classDiagram renders");
    }
}
