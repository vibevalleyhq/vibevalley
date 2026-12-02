//! Pure bidirectional wikilink and issue-reference parser shared by `note`, `doc`, and `issue`.

use std::collections::HashSet;

use vibevalley_protocol::{EntityKind, NoteLinkRef, RelationKind, WikiSegment};

fn trim_code_and_extract(text: &str, out: &mut Vec<NoteLinkRef>) {
    let mut in_fence = false;
    for raw_line in text.lines() {
        let trimmed = raw_line.trim_start();
        if trimmed.starts_with("```") {
            in_fence = !in_fence;
            continue;
        }
        if in_fence {
            continue;
        }
        let cleaned = strip_inline_code(raw_line);
        extract_line_links(&cleaned, out);
    }
}

fn strip_inline_code(line: &str) -> String {
    let mut out = String::with_capacity(line.len());
    let mut in_code = false;
    for ch in line.chars() {
        if ch == '`' {
            in_code = !in_code;
            out.push(' ');
            continue;
        }
        if !in_code {
            out.push(ch);
        }
    }
    out
}

fn extract_line_links(line: &str, out: &mut Vec<NoteLinkRef>) {
    let bytes = line.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        // Check `![[...]]` embed or `[[...]]` link.
        let (is_embed, bracket_start) = if bytes[i..].starts_with(b"![[") {
            (true, i + 3)
        } else if bytes[i..].starts_with(b"[[") {
            (false, i + 2)
        } else {
            (false, usize::MAX)
        };

        if bracket_start != usize::MAX
            && let Some(rel_end) = line[bracket_start..].find("]]")
        {
            let inner = &line[bracket_start..bracket_start + rel_end];
            if let Some(link) = parse_wikilink_inner(inner, if is_embed { RelationKind::Embed } else { RelationKind::Link }) {
                out.push(link);
            }
            i = bracket_start + rel_end + 2;
            continue;
        }

        // Check standalone `#<digits>` issue numbers (e.g. `#128` at word boundary, never URL fragments `#L10` or `http://...#1`).
        if bytes[i] == b'#' {
            let prev_ok = i == 0 || matches!(bytes[i - 1], b' ' | b'\t' | b'(' | b'[' | b',' | b':' | b';');
            if prev_ok {
                let mut j = i + 1;
                while j < bytes.len() && bytes[j].is_ascii_digit() {
                    j += 1;
                }
                let next_ok = j == bytes.len() || !bytes[j].is_ascii_alphanumeric();
                if j > i + 1 && next_ok {
                    let digits = &line[i + 1..j];
                    out.push(NoteLinkRef {
                        kind: EntityKind::Issue,
                        id: digits.to_owned(),
                        relation: RelationKind::Link,
                        title: None,
                    });
                    i = j;
                    continue;
                }
            }
        }

        let ch_len = line[i..].chars().next().map_or(1, char::len_utf8);
        i += ch_len;
    }
}

fn parse_wikilink_inner(inner: &str, relation: RelationKind) -> Option<NoteLinkRef> {
    let (target_raw, alias) = match inner.split_once('|') {
        Some((left, right)) => (left.trim(), Some(right.trim()).filter(|s| !s.is_empty()).map(str::to_owned)),
        None => (inner.trim(), None),
    };
    if let Some(id) = target_raw.strip_prefix("note:").map(str::trim).filter(|s| !s.is_empty()) {
        return Some(NoteLinkRef {
            kind: EntityKind::Note,
            id: id.to_owned(),
            relation,
            title: alias,
        });
    }
    if let Some(id) = target_raw.strip_prefix("issue:").map(str::trim).filter(|s| !s.is_empty()) {
        return Some(NoteLinkRef {
            kind: EntityKind::Issue,
            id: id.trim_start_matches('#').to_owned(),
            relation,
            title: alias,
        });
    }
    if let Some(id) = target_raw.strip_prefix("channel:").map(str::trim).filter(|s| !s.is_empty()) {
        return Some(NoteLinkRef {
            kind: EntityKind::Channel,
            id: id.to_owned(),
            relation,
            title: alias,
        });
    }
    if let Some(id) = target_raw.strip_prefix("project:").map(str::trim).filter(|s| !s.is_empty()) {
        return Some(NoteLinkRef {
            kind: EntityKind::Project,
            id: id.to_owned(),
            relation,
            title: alias,
        });
    }
    None
}

/// Deduplicates extracted links while promoting `Link` to `Embed` if the same `(kind, id)` appears as both.
pub fn dedup_links(items: Vec<NoteLinkRef>) -> Vec<NoteLinkRef> {
    let mut seen: HashSet<(EntityKind, String)> = HashSet::new();
    let mut out: Vec<NoteLinkRef> = Vec::new();
    for item in items {
        let key = (item.kind, item.id.clone());
        if seen.insert(key) {
            out.push(item);
        } else if let Some(existing) = out.iter_mut().find(|x| x.kind == item.kind && x.id == item.id) {
            if item.relation == RelationKind::Embed {
                existing.relation = RelationKind::Embed;
            }
            if existing.title.is_none() && item.title.is_some() {
                existing.title = item.title;
            }
        }
    }
    out
}

/// Extracts `[[note:<id>]]`, `[[issue:<id>]]`, `![[...]]`, and standalone `#<num>` references
/// from Markdown / plain text outside fenced and inline code.
pub fn extract_markdown_links(text: &str) -> Vec<NoteLinkRef> {
    let mut raw = Vec::new();
    trim_code_and_extract(text, &mut raw);
    dedup_links(raw)
}

/// `text` cut at its wikilinks: `[[target|alias]]` and `![[…]]` become [`WikiSegment::Wiki`], everything else (fenced
/// and inline code included) stays text, so joining the segments' `text` / `raw` gives `text` back.
pub fn wikilink_segments(text: &str) -> Vec<WikiSegment> {
    let mut out: Vec<WikiSegment> = Vec::new();
    let mut plain = String::new();
    let mut in_fence = false;
    for line in text.split_inclusive('\n') {
        let trimmed = line.trim_start();
        if trimmed.starts_with("```") || trimmed.starts_with("~~~") {
            in_fence = !in_fence;
            plain.push_str(line);
            continue;
        }
        if in_fence || !line.contains("[[") {
            plain.push_str(line);
            continue;
        }
        let mut rest = line;
        while !rest.is_empty() {
            let code = rest.find('`');
            let wiki = rest.find("[[");
            match (code, wiki) {
                (Some(c), w) if w.is_none_or(|w| c < w) => {
                    // Inline code runs to the next backtick on the line; unclosed, the rest of the line is text.
                    let after = &rest[c + 1..];
                    let end = after.find('`').map_or(rest.len(), |e| c + 1 + e + 1);
                    plain.push_str(&rest[..end]);
                    rest = &rest[end..];
                }
                (_, Some(w)) => {
                    let embed = w > 0 && rest.as_bytes()[w - 1] == b'!';
                    let start = if embed { w - 1 } else { w };
                    let Some(close) = rest[w + 2..].find("]]") else {
                        plain.push_str(rest);
                        break;
                    };
                    let inner = &rest[w + 2..w + 2 + close];
                    if inner.contains('\n') || inner.contains("[[") {
                        plain.push_str(&rest[..w + 2]);
                        rest = &rest[w + 2..];
                        continue;
                    }
                    plain.push_str(&rest[..start]);
                    if !plain.is_empty() {
                        out.push(WikiSegment::Text {
                            text: std::mem::take(&mut plain),
                        });
                    }
                    let (target, alias) = match inner.split_once('|') {
                        Some((left, right)) => (left.trim(), Some(right.trim()).filter(|s| !s.is_empty()).map(str::to_owned)),
                        None => (inner.trim(), None),
                    };
                    let end = w + 2 + close + 2;
                    out.push(WikiSegment::Wiki {
                        raw: rest[start..end].to_owned(),
                        target: target.to_owned(),
                        alias,
                        embed,
                        link: parse_wikilink_inner(inner, if embed { RelationKind::Embed } else { RelationKind::Link }),
                    });
                    rest = &rest[end..];
                }
                (_, None) => {
                    plain.push_str(rest);
                    break;
                }
            }
        }
    }
    if !plain.is_empty() {
        out.push(WikiSegment::Text { text: plain });
    }
    out
}

#[cfg(test)]
mod tests {
    use vibevalley_protocol::WikiSegment;

    /// The inputs the pages' headless tests read through the wikilink stub (`apps/mac/ui/fixtures/wikilinks.ts`).
    const SHARED_INPUTS: &[&str] = &[
        "See [[note:note_xyz|Design Doc]], [[note:note_abc]], [[note:note_missing]], [[issue:i5]], and [[issue:iss_9]]",
        "Updated [[note:note-arch-93]] notes.",
        "See [[note:note-arch-93]] before implementing",
        "Plain text with no links.",
        "Code `[[note:a]]` stays, ![[note:b|Pic]] embeds, [[x|y]] and [[bare]].\n```\n[[note:in-fence]]\n```\n",
        "**Concise** spec referencing [[issue:i5]] and `tokens`.",
        "Open [[note:n1|Spec]], ![[issue:i2|Bug]], and #42 at https://x.dev/#99.",
        "请看 [[note:n1|规范]]，以及 #42。",
        "See [[note:note_long_uuid_1234567890|Spec]] end",
        "See [[note:note-ref-2|Design Guild Notes]] and #42 for details.",
        "Check [[note:note-ref-2|Design Guild Notes]] ",
    ];

    fn joined(segments: &[WikiSegment]) -> String {
        segments
            .iter()
            .map(|s| match s {
                WikiSegment::Text { text } => text.as_str(),
                WikiSegment::Wiki { raw, .. } => raw.as_str(),
            })
            .collect()
    }

    #[test]
    fn wikilink_segments_cut_at_links_outside_code_and_join_back_to_the_text() {
        for input in SHARED_INPUTS {
            assert_eq!(&joined(&super::wikilink_segments(input)), input);
        }
        let segs = super::wikilink_segments(SHARED_INPUTS[4]);
        let wikis: Vec<(&str, Option<&str>, bool, Option<EntityKind>)> = segs
            .iter()
            .filter_map(|s| match s {
                WikiSegment::Wiki {
                    target, alias, embed, link, ..
                } => Some((target.as_str(), alias.as_deref(), *embed, link.as_ref().map(|l| l.kind))),
                WikiSegment::Text { .. } => None,
            })
            .collect();
        assert_eq!(
            wikis,
            vec![
                ("note:b", Some("Pic"), true, Some(EntityKind::Note)),
                ("x", Some("y"), false, None),
                ("bare", None, false, None),
            ]
        );
        let issue = super::wikilink_segments("[[issue:#10]]");
        assert!(matches!(&issue[0], WikiSegment::Wiki { link: Some(l), .. } if l.id == "10"));
    }

    /// Pinned for the pages' headless tests, which cannot call Rust: `VIBEVALLEY_WRITE_GOLDENS=1` rewrites it.
    #[test]
    fn the_shared_wikilink_golden_is_current() {
        let path = format!("{}/../../apps/mac/ui/fixtures/wikilinks.golden.json", env!("CARGO_MANIFEST_DIR"));
        let golden: serde_json::Map<String, serde_json::Value> = SHARED_INPUTS
            .iter()
            .map(|input| {
                (
                    (*input).to_owned(),
                    serde_json::to_value(super::wikilink_segments(input)).expect("segments json"),
                )
            })
            .collect();
        let golden = serde_json::Value::Object(golden);
        if std::env::var_os("VIBEVALLEY_WRITE_GOLDENS").is_some() {
            std::fs::write(&path, format!("{}\n", serde_json::to_string_pretty(&golden).expect("golden json"))).expect("write golden");
        }
        let kept: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap_or_default()).unwrap_or_default();
        assert_eq!(kept, golden, "{path} is stale: rerun with VIBEVALLEY_WRITE_GOLDENS=1");
    }

    use super::*;

    #[test]
    fn extracts_note_issue_wikilinks_and_hash_refs_skipping_code() {
        let text = r#"
See [[note:note-42|Architecture]] and ![[issue:i9|Ship Base]].
Also tracks #128, (#42), and ignores `#999` plus https://example.com/#777.
```markdown
[[note:ignored-in-fence]] #555
```
Final ref: [[issue:#10]].
"#;
        let links = extract_markdown_links(text);
        assert_eq!(
            links,
            vec![
                NoteLinkRef {
                    kind: EntityKind::Note,
                    id: "note-42".to_owned(),
                    relation: RelationKind::Link,
                    title: Some("Architecture".to_owned()),
                },
                NoteLinkRef {
                    kind: EntityKind::Issue,
                    id: "i9".to_owned(),
                    relation: RelationKind::Embed,
                    title: Some("Ship Base".to_owned()),
                },
                NoteLinkRef {
                    kind: EntityKind::Issue,
                    id: "128".to_owned(),
                    relation: RelationKind::Link,
                    title: None,
                },
                NoteLinkRef {
                    kind: EntityKind::Issue,
                    id: "42".to_owned(),
                    relation: RelationKind::Link,
                    title: None,
                },
                NoteLinkRef {
                    kind: EntityKind::Issue,
                    id: "10".to_owned(),
                    relation: RelationKind::Link,
                    title: None,
                },
            ]
        );
    }
}
