//! Best-effort partial-JSON repairer for streaming rich blocks (`kpi`, `callout`, `chart`, `canvas`).

/// Closes open string quotes, strips incomplete trailing keys/commas/colons, and balances open
/// `{` / `[` delimiters so `serde_json::from_str` can progressively render valid partial values.
pub fn repair_partial_json(raw: &str) -> Option<String> {
    let trimmed = raw.trim_start();
    if trimmed.is_empty() || (!trimmed.starts_with('{') && !trimmed.starts_with('[')) {
        return None;
    }

    // Fast path: already valid JSON.
    if serde_json::from_str::<serde_json::Value>(trimmed).is_ok() {
        return Some(trimmed.to_owned());
    }

    let mut out = String::with_capacity(trimmed.len() + 16);
    let mut stack: Vec<u8> = Vec::new();
    let mut in_string = false;
    let mut escaped = false;

    for ch in trimmed.chars() {
        out.push(ch);
        if in_string {
            if escaped {
                escaped = false;
            } else if ch == '\\' {
                escaped = true;
            } else if ch == '"' {
                in_string = false;
            }
        } else {
            match ch {
                '"' => in_string = true,
                '{' => stack.push(b'}'),
                '[' => stack.push(b']'),
                '}' | ']' if stack.last() == Some(&(ch as u8)) => {
                    stack.pop();
                }
                _ => {}
            }
        }
    }

    if in_string {
        if escaped {
            out.pop();
        }
        out.push('"');
    }

    // Repeatedly trim dangling tokens at the tail (`:`, `,`, trailing partial literal/key without value).
    for _ in 0..8 {
        let candidate = close_json_stack(&out, &stack);
        if serde_json::from_str::<serde_json::Value>(&candidate).is_ok() {
            return Some(candidate);
        }
        if !trim_incomplete_json_tail(&mut out, &mut stack) {
            break;
        }
    }

    let final_candidate = close_json_stack(&out, &stack);
    serde_json::from_str::<serde_json::Value>(&final_candidate).ok().map(|_| final_candidate)
}

fn close_json_stack(prefix: &str, stack: &[u8]) -> String {
    let mut s = prefix.trim_end().to_owned();
    while s.ends_with(',') {
        s.pop();
        s = s.trim_end().to_owned();
    }
    for &close in stack.iter().rev() {
        s.push(close as char);
    }
    s
}

fn trim_incomplete_json_tail(buf: &mut String, stack: &mut Vec<u8>) -> bool {
    let trimmed_len = buf.trim_end().len();
    buf.truncate(trimmed_len);
    if buf.is_empty() {
        return false;
    }

    // Drop trailing comma or colon.
    if buf.ends_with(',') || buf.ends_with(':') {
        buf.pop();
        return true;
    }

    // Drop a dangling `"key"` directly inside an object (after `{` or `,`) that has no `: value`.
    if stack.last() == Some(&b'}')
        && buf.ends_with('"')
        && let Some(open_q) = find_matching_quote_backwards(buf)
    {
        let before = buf[..open_q].trim_end();
        if before.ends_with('{') || before.ends_with(',') {
            buf.truncate(before.len());
            if buf.ends_with(',') {
                buf.pop();
            }
            return true;
        }
    }

    // Drop a partial bare token (`tr`, `fal`, `nu`, `12.`, `-`) or lone opener `{`/`[`.
    let last = buf.as_bytes()[buf.len() - 1];
    if last == b'{' && stack.last() == Some(&b'}') {
        buf.pop();
        stack.pop();
        return true;
    }
    if last == b'[' && stack.last() == Some(&b']') {
        buf.pop();
        stack.pop();
        return true;
    }
    if last.is_ascii_alphanumeric() || matches!(last, b'-' | b'+' | b'.') {
        while let Some(b) = buf.as_bytes().last().copied() {
            if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'+' | b'.') {
                buf.pop();
            } else {
                break;
            }
        }
        return true;
    }
    false
}

fn find_matching_quote_backwards(s: &str) -> Option<usize> {
    let bytes = s.as_bytes();
    if bytes.len() < 2 || bytes[bytes.len() - 1] != b'"' {
        return None;
    }
    let mut i = bytes.len() - 1;
    while i > 0 {
        i -= 1;
        if bytes[i] == b'"' {
            let mut backslashes = 0usize;
            let mut j = i;
            while j > 0 && bytes[j - 1] == b'\\' {
                backslashes += 1;
                j -= 1;
            }
            if backslashes.is_multiple_of(2) {
                return Some(i);
            }
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn repair_partial_json_progressively_recovers_kpi_and_chart_prefixes() {
        let kpi = r#"{"items":[{"label":"Latency","value":"12ms","tone":"leaf"},{"label":"Cache","val"#;
        let repaired = repair_partial_json(kpi).expect("repaired kpi");
        let parsed: serde_json::Value = serde_json::from_str(&repaired).expect("valid json");
        assert_eq!(parsed["items"][0]["label"], "Latency");
        assert_eq!(parsed["items"][1]["label"], "Cache");

        let chart = r#"{"type":"bar","title":"Cost","labels":["Parse","Code"],"series":[{"name":"Before","data":[1800, 24"#;
        let repaired_chart = repair_partial_json(chart).expect("repaired chart");
        let parsed_chart: serde_json::Value = serde_json::from_str(&repaired_chart).expect("valid chart json");
        assert_eq!(parsed_chart["type"], "bar");
        assert_eq!(parsed_chart["series"][0]["data"][0], 1800);
    }
}
