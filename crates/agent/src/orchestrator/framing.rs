//! Pure prompt and situation-delta framing helpers for orchestrator turns.

struct Line {
    head: String,
    line: String,
}

fn situation_lines(text: &str) -> Vec<Line> {
    let mut out = Vec::new();
    let mut at = String::new();
    for l in text.split('\n') {
        if l.starts_with("- ") || l.starts_with(' ') {
            out.push(Line {
                head: at.clone(),
                line: l.into(),
            });
            continue;
        }
        at = l.into();
        out.push(Line {
            head: String::new(),
            line: l.into(),
        });
    }
    out
}

/// Computes a line-by-line delta between two situation snapshots.
///
/// - Returns an empty string when nothing changed.
/// - Falls back to the full `now` snapshot when more than half of the lines changed.
/// - Otherwise prefixes the delta with `delta_head` and groups `+ ` / `− ` lines under their section headers.
pub fn situation_delta(before: &str, now: &str, delta_head: &str) -> String {
    let was = situation_lines(before);
    let is = situation_lines(now);
    let has = |all: &[Line], l: &Line| all.iter().any(|x| x.head == l.head && x.line == l.line);
    let changes: Vec<(&Line, &str)> = is
        .iter()
        .filter(|l| !has(&was, l))
        .map(|l| (l, "+ "))
        .chain(was.iter().filter(|l| !has(&is, l)).map(|l| (l, "− ")))
        .collect();
    if changes.is_empty() {
        return String::new();
    }
    if changes.len() * 2 > is.len() {
        return now.to_string();
    }
    let mut out = vec![delta_head.to_string()];
    let mut at = String::new();
    for (c, mark) in changes {
        if c.head.is_empty() {
            at = c.line.clone();
        } else if c.head != at {
            out.push(c.head.clone());
            at = c.head.clone();
        }
        out.push(format!("{mark}{}", c.line));
    }
    out.join("\n")
}

/// Assembles the full turn prompt from non-empty sections: timestamp, situation (or delta),
/// passive news, and batched inputs.
pub fn compose_turn_input(now_line: &str, shown_situation: &str, news: &str, asked: &[String]) -> String {
    let asked_joined = asked.join("\n\n");
    [now_line, shown_situation, news, asked_joined.as_str()]
        .into_iter()
        .filter(|p| !p.is_empty())
        .collect::<Vec<_>>()
        .join("\n\n")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn situation_delta_empty_when_unchanged() {
        let s = "Agents\n- alice: idle\n- bob: idle\nChannels\n- #general";
        assert_eq!(situation_delta(s, s, "Changes:"), "");
    }

    #[test]
    fn situation_delta_emits_compact_diff_under_section_header() {
        let before = "Agents\n- alice: idle\n- bob: idle\nChannels\n- #general\n- #dev\nRepos\n- app";
        let now = "Agents\n- alice: working\n- bob: idle\nChannels\n- #general\n- #dev\nRepos\n- app";
        let diff = situation_delta(before, now, "Changes:");
        assert!(diff.starts_with("Changes:\nAgents\n"));
        assert!(diff.contains("+ - alice: working"));
        assert!(diff.contains("− - alice: idle"));
        assert!(!diff.contains("bob: idle"));
    }

    #[test]
    fn situation_delta_falls_back_to_full_snapshot_on_large_change() {
        let before = "A\n- 1\n- 2";
        let now = "B\n- 3\n- 4";
        assert_eq!(situation_delta(before, now, "Changes:"), now);
    }

    #[test]
    fn compose_turn_input_skips_empty_sections() {
        let out = compose_turn_input("Now: 12:00", "", "News: build green", &["User: hi".into()]);
        assert_eq!(out, "Now: 12:00\n\nNews: build green\n\nUser: hi");
    }
}
