//! Pure-Rust `O(n)` top-level Markdown block boundary scanner and `O(delta)` open-fence cursor.
//!
//! Enables incremental Markdown engines to freeze completed prefix blocks once and track live
//! unclosed fenced code blocks (`mermaid`, `rust`, `chart`, `genui`, etc.) without re-scanning
//! or re-parsing earlier tokens.

/// Metadata for a fenced block whose opening fence arrived at `fence_start` and is currently open.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TrailingOpenFence {
    /// Byte offset of the opening fence in the full Markdown source (stable key for this block).
    pub fence_start: usize,
    /// Normalized fence info language (first whitespace-delimited token, lowercase), if any.
    pub language: Option<String>,
    /// Current body text inside the open fence (excluding opening line and any partial closer).
    pub body: String,
}

/// Result of advancing an [`ActiveFenceCursor`] over newly appended bytes.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum FenceAdvance {
    /// The fence is still open; contains the latest body snapshot.
    StillOpen(TrailingOpenFence),
    /// A valid closing fence line arrived; caller should fall through to normal boundary commit.
    Closed,
}

/// Cursor tracking an active unclosed fenced block so subsequent appended chunks scan only
/// bytes past `scan_pos` (`O(delta)`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ActiveFenceCursor {
    fence_char: u8,
    fence_len: usize,
    fence_start: usize,
    body_start: usize,
    /// Byte offset inside the full normalized source where the last complete `\n` inside this fence ended.
    scan_pos: usize,
    language: Option<String>,
}

impl ActiveFenceCursor {
    /// Byte offset where incremental line scanning will resume on the next append.
    pub fn scan_pos(&self) -> usize {
        self.scan_pos
    }

    /// Byte offset of the opening fence line.
    pub fn fence_start(&self) -> usize {
        self.fence_start
    }

    /// Scans only bytes at or after `self.scan_pos` in `text` to check whether the fence closed.
    pub fn advance(&mut self, text: &str) -> FenceAdvance {
        let mut pos = self.scan_pos;
        while pos < text.len() {
            match text[pos..].find('\n') {
                Some(rel_nl) => {
                    let line = &text[pos..pos + rel_nl];
                    if is_closing_fence(line, self.fence_char, self.fence_len) {
                        return FenceAdvance::Closed;
                    }
                    pos += rel_nl + 1;
                }
                None => {
                    let line = &text[pos..];
                    let body_end = if is_partial_closing_fence(line, self.fence_char, self.fence_len) {
                        pos
                    } else {
                        text.len()
                    };
                    self.scan_pos = pos;
                    return FenceAdvance::StillOpen(TrailingOpenFence {
                        fence_start: self.fence_start,
                        language: self.language.clone(),
                        body: text[self.body_start.min(body_end)..body_end].to_owned(),
                    });
                }
            }
        }
        self.scan_pos = pos;
        FenceAdvance::StillOpen(TrailingOpenFence {
            fence_start: self.fence_start,
            language: self.language.clone(),
            body: text[self.body_start.min(text.len())..].to_owned(),
        })
    }
}

/// Output of [`scan_safe_boundary`] over the uncommitted tail of a Markdown stream.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BoundaryScan {
    /// Relative byte offset inside `rem` up to which content is safely complete and freezeable.
    pub commit_rel: usize,
    /// Present when `rem` ends inside an unclosed top-level fenced code block.
    pub open_fence: Option<(TrailingOpenFence, ActiveFenceCursor)>,
}

/// Scans `rem` (which starts at absolute offset `base_offset`) to find the furthest safe
/// top-level block commit boundary and detect any trailing unclosed fenced block.
pub fn scan_safe_boundary(rem: &str, base_offset: usize) -> BoundaryScan {
    let mut commit_rel = 0usize;
    let mut pos = 0usize;
    let mut in_fence: Option<(u8, usize, usize, usize, Option<String>)> = None; // (ch, len, fence_start_rel, body_start_rel, lang)
    let mut in_math = false;
    let mut in_block = false;
    let mut pending_blank_end: Option<usize> = None;

    while pos < rem.len() {
        let rel_nl = rem[pos..].find('\n');
        let (line_end, next_pos, has_nl) = match rel_nl {
            Some(nl) => (pos + nl, pos + nl + 1, true),
            None => (rem.len(), rem.len(), false),
        };
        let line = &rem[pos..line_end];

        if let Some((fch, flen, fstart, body_start, ref lang)) = in_fence {
            if has_nl && is_closing_fence(line, fch, flen) {
                in_fence = None;
                in_block = false;
                pending_blank_end = None;
                commit_rel = next_pos;
            } else if !has_nl {
                // Reached EOF inside an unclosed fence.
                let body_end = if is_partial_closing_fence(line, fch, flen) { pos } else { rem.len() };
                let body = rem[body_start.min(body_end)..body_end].to_owned();
                let cursor = ActiveFenceCursor {
                    fence_char: fch,
                    fence_len: flen,
                    fence_start: base_offset + fstart,
                    body_start: base_offset + body_start,
                    scan_pos: base_offset + pos,
                    language: lang.clone(),
                };
                return BoundaryScan {
                    commit_rel: commit_rel.max(fstart),
                    open_fence: Some((
                        TrailingOpenFence {
                            fence_start: base_offset + fstart,
                            language: lang.clone(),
                            body,
                        },
                        cursor,
                    )),
                };
            }
            pos = next_pos;
            continue;
        }

        if in_math {
            if has_nl && line.trim() == "$$" {
                in_math = false;
                in_block = false;
                pending_blank_end = None;
                commit_rel = next_pos;
            }
            pos = next_pos;
            continue;
        }

        // Check blank line.
        if line.trim().is_empty() {
            if has_nl && in_block {
                pending_blank_end = Some(next_pos);
            } else if has_nl && !in_block {
                // Leading blank lines between blocks can advance commit_rel safely.
                commit_rel = next_pos;
            }
            pos = next_pos;
            continue;
        }

        // Check opening display math `$$`.
        if has_nl && line.trim() == "$$" {
            if let Some(blank_end) = pending_blank_end.take() {
                commit_rel = blank_end;
            } else if in_block {
                commit_rel = pos;
            }
            in_math = true;
            in_block = true;
            pos = next_pos;
            continue;
        }

        // Check opening fenced code block (0-3 leading spaces + >=3 backticks or tildes).
        if let Some((fch, flen, lang)) = parse_opening_fence(line) {
            if !has_nl {
                // Opening fence line itself is still being typed; hold it in tail without creating an open fence yet.
                if let Some(blank_end) = pending_blank_end.take() {
                    commit_rel = blank_end;
                }
                break;
            }
            if let Some(blank_end) = pending_blank_end.take() {
                commit_rel = blank_end;
            } else if in_block {
                commit_rel = pos;
            }
            in_fence = Some((fch, flen, pos, next_pos, lang));
            in_block = true;
            pos = next_pos;
            continue;
        }

        // A blank line followed by a non-continuation top-level line commits everything before the blank line.
        if let Some(blank_end) = pending_blank_end.take() {
            if !could_continue_previous_block(line) {
                commit_rel = blank_end;
            }
        } else if in_block && has_nl && is_atx_heading(line) {
            // ATX heading cleanly terminates a preceding paragraph/table/blockquote/list.
            commit_rel = pos;
        }

        in_block = true;
        pos = next_pos;
    }

    // If loop finished on `\n` while inside an open fence (e.g. ` ```mermaid\n `).
    if let Some((fch, flen, fstart, body_start, lang)) = in_fence {
        let body = rem[body_start.min(rem.len())..].to_owned();
        let cursor = ActiveFenceCursor {
            fence_char: fch,
            fence_len: flen,
            fence_start: base_offset + fstart,
            body_start: base_offset + body_start,
            scan_pos: base_offset + rem.len(),
            language: lang.clone(),
        };
        return BoundaryScan {
            commit_rel: commit_rel.max(fstart),
            open_fence: Some((
                TrailingOpenFence {
                    fence_start: base_offset + fstart,
                    language: lang,
                    body,
                },
                cursor,
            )),
        };
    }

    BoundaryScan { commit_rel, open_fence: None }
}

fn leading_spaces(line: &str) -> (usize, &str) {
    let bytes = line.as_bytes();
    let mut n = 0usize;
    while n < bytes.len() && bytes[n] == b' ' {
        n += 1;
    }
    (n, &line[n..])
}

/// Parses an opening Markdown fenced code block delimiter line (0-3 leading spaces + >=3 `` ` `` or `~`).
pub fn parse_opening_fence(line: &str) -> Option<(u8, usize, Option<String>)> {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 {
        return None;
    }
    let first = *rest.as_bytes().first()?;
    if first != b'`' && first != b'~' {
        return None;
    }
    let len = rest.bytes().take_while(|&b| b == first).count();
    if len < 3 {
        return None;
    }
    let info = rest[len..].trim();
    // Per CommonMark, backtick info strings cannot contain backticks.
    if first == b'`' && info.contains('`') {
        return None;
    }
    let lang = info.split_ascii_whitespace().next().filter(|s| !s.is_empty()).map(|s| s.to_ascii_lowercase());
    Some((first, len, lang))
}

/// Returns whether `line` is a valid closing fence for `(ch, min_len)`.
pub fn is_closing_fence(line: &str, ch: u8, min_len: usize) -> bool {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 {
        return false;
    }
    let count = rest.bytes().take_while(|&b| b == ch).count();
    count >= min_len && rest[count..].trim().is_empty()
}

/// Returns whether an incomplete trailing line looks like a partial closing fence (e.g. `` `` ``).
pub fn is_partial_closing_fence(line: &str, ch: u8, min_len: usize) -> bool {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 || rest.is_empty() {
        return false;
    }
    let count = rest.bytes().take_while(|&b| b == ch).count();
    count > 0 && count <= min_len && rest[count..].is_empty()
}

fn is_atx_heading(line: &str) -> bool {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 {
        return false;
    }
    let hashes = rest.bytes().take_while(|&b| b == b'#').count();
    (1..=6).contains(&hashes) && rest.as_bytes().get(hashes).is_none_or(|b| *b == b' ' || *b == b'\t')
}

fn could_continue_previous_block(line: &str) -> bool {
    let bytes = line.as_bytes();
    if bytes.is_empty() {
        return true;
    }
    // Indented continuation of a list item or indented code block.
    if bytes[0] == b' ' || bytes[0] == b'\t' {
        return true;
    }
    // List markers (`- `, `* `, `+ `, `1. `, `1) `), blockquotes (`>`), table rows (`|`), setext underlines (`===`/`---`).
    if matches!(bytes[0], b'-' | b'*' | b'+' | b'>' | b'|' | b'=') {
        return true;
    }
    // Ordered list marker `digits.` or `digits)`
    let digits = bytes.iter().take_while(|b| b.is_ascii_digit()).count();
    if digits > 0 && bytes.get(digits).is_some_and(|b| *b == b'.' || *b == b')') {
        return true;
    }
    // Reference link or footnote definition.
    if bytes[0] == b'[' {
        return true;
    }
    false
}

/// Returns whether `slice` contains a Markdown link reference or footnote definition (`[id]: ...`).
pub fn contains_deferred_ref_def(slice: &str) -> bool {
    for line in slice.lines() {
        let (indent, rest) = leading_spaces(line);
        if indent <= 3
            && rest.starts_with('[')
            && let Some(close) = rest.find("]:")
            && close > 1
        {
            return true;
        }
    }
    false
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn scan_commits_before_open_fence_and_advances_cursor_in_o_delta() {
        let prefix = "# Heading\n\nIntro paragraph.\n\n```mermaid\nflowchart LR\n  A --> B";
        let scan = scan_safe_boundary(prefix, 0);
        let (fence, mut cursor) = scan.open_fence.expect("open mermaid fence");
        assert_eq!(fence.language.as_deref(), Some("mermaid"));
        assert_eq!(fence.body, "flowchart LR\n  A --> B");
        assert_eq!(&prefix[..scan.commit_rel], "# Heading\n\nIntro paragraph.\n\n");

        let grown = format!("{prefix}\n  B --> C\n``");
        match cursor.advance(&grown) {
            FenceAdvance::StillOpen(f) => {
                // Partial closing backticks must not leak into body.
                assert_eq!(f.body, "flowchart LR\n  A --> B\n  B --> C\n");
            }
            FenceAdvance::Closed => panic!("partial closer must not close fence"),
        }

        let closed = format!("{prefix}\n  B --> C\n```\nAfter");
        assert_eq!(cursor.advance(&closed), FenceAdvance::Closed);
    }

    #[test]
    fn detects_deferred_link_reference_definitions() {
        assert!(contains_deferred_ref_def("[vv]: https://vibevalley.dev"));
        assert!(!contains_deferred_ref_def("Normal paragraph [not a ref]."));
    }
}
