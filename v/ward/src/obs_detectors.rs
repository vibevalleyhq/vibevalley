//! Precision line detectors for observability and error-handling shrink-only ratchets.

pub(crate) fn line_has_result_string(line: &str) -> bool {
    let bytes = line.as_bytes();
    let mut offset = 0usize;
    while let Some(rel) = line[offset..].find("Result") {
        let pos = offset + rel;
        let prev_ok = pos == 0 || !is_ident_char(bytes[pos - 1]);
        let after = pos + 6;
        offset = after;
        if !prev_ok {
            continue;
        }
        let rest = line[after..].trim_start();
        let Some(inner) = rest.strip_prefix('<') else {
            continue;
        };
        let mut angle_depth = 1usize;
        let mut paren_depth = 0usize;
        let mut comma_at = None;
        let mut end_at = None;
        let b = inner.as_bytes();
        let mut i = 0usize;
        while i < b.len() {
            match b[i] {
                b'<' => angle_depth += 1,
                b'>' if i > 0 && b[i - 1] == b'-' => {}
                b'>' => {
                    angle_depth -= 1;
                    if angle_depth == 0 {
                        end_at = Some(i);
                        break;
                    }
                }
                b'(' | b'[' => paren_depth += 1,
                b')' | b']' => paren_depth = paren_depth.saturating_sub(1),
                b',' if angle_depth == 1 && paren_depth == 0 && comma_at.is_none() => comma_at = Some(i),
                _ => {}
            }
            i += 1;
        }
        if let (Some(c), Some(end)) = (comma_at, end_at) {
            let err_ty = inner[c + 1..end].trim();
            if err_ty == "String" || err_ty == "std::string::String" {
                return true;
            }
        }
    }
    false
}

pub(crate) fn line_has_map_err_stringify(line: &str) -> bool {
    let mut offset = 0usize;
    while let Some(rel) = line[offset..].find(".map_err(") {
        let start = offset + rel + ".map_err(".len();
        offset = start;
        let rest = line[start..].trim_start();
        if rest.starts_with("String::from)") || rest.starts_with("ToString::to_string)") {
            return true;
        }
        let Some(after_pipe) = rest.strip_prefix('|') else {
            continue;
        };
        let Some(close_pipe) = after_pipe.find('|') else {
            continue;
        };
        let body = after_pipe[close_pipe + 1..].trim_start();
        if body.starts_with("format!(") {
            return true;
        }
        if let Some(ts_pos) = body.find(".to_string()") {
            let prefix = body[..ts_pos].trim();
            if !prefix.contains('(') && !prefix.contains('{') && !prefix.contains("::") {
                return true;
            }
        }
    }
    false
}

pub(crate) fn line_has_tracing_noncanonical_field(line: &str) -> bool {
    const MACROS: &[&str] = &["tracing::error!(", "tracing::warn!(", "tracing::info!(", "tracing::debug!(", "tracing::trace!("];
    const BAD_KEYS: &[&str] = &["err", "why", "elapsed_ms", "duration_ms", "session"];

    let Some(args_start) = MACROS.iter().find_map(|m| line.find(m).map(|pos| pos + m.len())) else {
        return false;
    };
    let rest = &line[args_start..];
    let mut depth = 0usize;
    let mut seg_start = 0usize;
    let bytes = rest.as_bytes();
    for i in 0..=bytes.len() {
        let is_end = i == bytes.len();
        let ch = if is_end { b',' } else { bytes[i] };
        match ch {
            b'(' | b'[' | b'{' => depth += 1,
            b')' if depth == 0 => {
                if check_tracing_arg(&rest[seg_start..i], BAD_KEYS) {
                    return true;
                }
                break;
            }
            b')' | b']' | b'}' => depth = depth.saturating_sub(1),
            b',' if depth == 0 => {
                if check_tracing_arg(&rest[seg_start..i], BAD_KEYS) {
                    return true;
                }
                seg_start = i + 1;
            }
            _ => {}
        }
    }
    false
}

fn check_tracing_arg(raw_arg: &str, bad_keys: &[&str]) -> bool {
    let arg = raw_arg.trim();
    if arg.is_empty() || arg.starts_with("target:") {
        return false;
    }
    let key = if let Some((lhs, _)) = arg.split_once('=') {
        lhs.trim()
    } else {
        arg.trim_start_matches(['%', '?']).trim()
    };
    bad_keys.contains(&key)
}

fn is_ident_char(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_'
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn result_string_detector_is_angle_depth_aware() {
        assert!(line_has_result_string("pub fn load() -> Result<Foo, String> {"));
        assert!(line_has_result_string("async fn run() -> std::result::Result<(usize, String), String> {"));
        assert!(line_has_result_string("rx: oneshot::Receiver<Result<HostImage, String>>,"));
        assert!(!line_has_result_string("fn ok() -> Result<Vec<(usize, String)>, MyError> {"));
        assert!(!line_has_result_string("fn map() -> HashMap<String, String> {"));
        assert!(!line_has_result_string("fn plain() -> Result<String> {"));
    }

    #[test]
    fn map_err_stringify_ignores_typed_error_wrappers() {
        assert!(line_has_map_err_stringify("read(p).map_err(|e| e.to_string())?"));
        assert!(line_has_map_err_stringify("read(p).map_err(|e| format!(      ))?"));
        assert!(line_has_map_err_stringify("read(p).map_err(String::from)?"));
        assert!(line_has_map_err_stringify("read(p).map_err(|_|     .to_string())?"));
        assert!(!line_has_map_err_stringify("read(p).map_err(|e| VdpError::internal(format!(      )))?"));
        assert!(!line_has_map_err_stringify(
            "read(p).map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?"
        ));
    }

    #[test]
    fn tracing_noncanonical_field_checks_keys_not_rhs() {
        assert!(line_has_tracing_noncanonical_field("tracing::warn!(%err,      );"));
        assert!(line_has_tracing_noncanonical_field("tracing::warn!(target:     , why = %why,     );"));
        assert!(line_has_tracing_noncanonical_field("tracing::info!(elapsed_ms = t,     );"));
        assert!(line_has_tracing_noncanonical_field("tracing::info!(duration_ms = d,     );"));
        assert!(!line_has_tracing_noncanonical_field("tracing::warn!(path = %p, error = %err,     );"));
        assert!(!line_has_tracing_noncanonical_field("tracing::error!(error = ?why, duration_us = d,     );"));
    }
}
