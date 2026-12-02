//! Contract-driven `Op` execution, table/KV/list formatting, file I/O, and input helpers.

use std::path::Path;

use serde::Serialize;
use serde::de::DeserializeOwned;
use vibevalley_protocol::Op;

use crate::client::Client;
use vibevalley_cli::{Done, Failure, exit};
pub use vibevalley_cli::{Output, out};

macro_rules! subcommand_group {
    ($($cmd:ident => $action:ident),* $(,)?) => {
        $(
            #[derive(Debug, clap::Args)]
            #[command(arg_required_else_help = true, subcommand_required = true)]
            pub struct $cmd {
                #[command(subcommand)]
                pub action: $action,
            }
        )*
    };
}
pub(crate) use subcommand_group;

pub async fn call_op<O: Op>(client: &Client, input: &O::Input, format: impl FnOnce(&O::Result) -> String) -> Done {
    let result = client.ask::<O>(input).await?;
    client.output.show(&result, format);
    Ok(())
}

pub async fn call_op_empty<O: Op<Input = ()>>(client: &Client, format: impl FnOnce(&O::Result) -> String) -> Done {
    call_op::<O>(client, &(), format).await
}

pub async fn list_op<O, T>(client: &Client, input: &O::Input, empty: &str, row: impl Fn(&T) -> String) -> Done
where
    O: Op<Result = Vec<T>>,
    T: Serialize,
{
    call_op::<O>(client, input, |items| format_list(items, empty, &row)).await
}

pub async fn list_op_empty<O, T>(client: &Client, empty: &str, row: impl Fn(&T) -> String) -> Done
where
    O: Op<Input = (), Result = Vec<T>>,
    T: Serialize,
{
    list_op::<O, T>(client, &(), empty, row).await
}

pub async fn mutate_op<O: Op>(client: &Client, command: &str, input: &O::Input, format: impl FnOnce(&O::Result) -> String) -> Done {
    client.mutate::<O>(command, input, format).await
}

pub async fn mutate_msg<O: Op>(client: &Client, command: &str, input: &O::Input, message: impl Into<String>) -> Done {
    let msg = message.into();
    client.mutate::<O>(command, input, move |_| msg).await
}

pub fn one_line(text: &str) -> String {
    text.split_whitespace().collect::<Vec<_>>().join(" ")
}

pub fn line(parts: &[&str]) -> String {
    parts.iter().filter(|p| !p.is_empty()).copied().collect::<Vec<_>>().join("  ")
}

pub fn lines_of<T>(items: &[T], row: impl Fn(&T) -> String) -> String {
    items.iter().map(row).collect::<Vec<_>>().join("\n")
}

pub fn format_list<T>(items: &[T], empty: &str, row: impl Fn(&T) -> String) -> String {
    if items.is_empty() { empty.to_string() } else { lines_of(items, row) }
}

pub fn format_table(rows: &[Vec<String>]) -> String {
    if rows.is_empty() {
        return String::new();
    }
    let mut widths = vec![0usize; rows.iter().map(Vec::len).max().unwrap_or(0)];
    for row in rows {
        for (idx, cell) in row.iter().enumerate() {
            widths[idx] = widths[idx].max(cell.chars().count());
        }
    }
    rows.iter()
        .map(|row| {
            let last = row.iter().rposition(|c| !c.is_empty()).unwrap_or(0);
            row.iter()
                .take(last + 1)
                .enumerate()
                .map(|(idx, cell)| {
                    if idx == last {
                        cell.clone()
                    } else {
                        format!("{cell}{}", " ".repeat(widths[idx].saturating_sub(cell.chars().count())))
                    }
                })
                .collect::<Vec<_>>()
                .join("  ")
        })
        .collect::<Vec<_>>()
        .join("\n")
}

pub fn kv_lines(rows: &[(&str, &str)]) -> String {
    rows.iter()
        .filter(|(_, val)| !val.is_empty())
        .map(|(key, val)| line(&[key, val]))
        .collect::<Vec<_>>()
        .join("\n")
}

pub fn pretty_json<T: Serialize>(value: &T) -> String {
    serde_json::to_string_pretty(value).unwrap_or_else(|_| "null".into())
}

pub fn non_empty_opt(raw: Option<String>, flag: &str) -> Result<Option<String>, Failure> {
    match raw {
        None => Ok(None),
        Some(value) => {
            let trimmed = value.trim();
            if trimmed.is_empty() {
                return Err(Failure::usage("InvalidValue", format!("{flag} must not be empty")));
            }
            Ok(Some(trimmed.to_string()))
        }
    }
}

pub fn issue_ref(raw: &str) -> String {
    raw.trim_start_matches('#').to_string()
}

pub fn url_segment(raw: &str) -> String {
    let mut encoded = String::with_capacity(raw.len());
    for byte in raw.bytes() {
        if byte.is_ascii_alphanumeric() || matches!(byte, b'-' | b'_' | b'.' | b'~') {
            encoded.push(char::from(byte));
        } else {
            encoded.push_str(&format!("%{byte:02X}"));
        }
    }
    encoded
}

pub fn stdin_text() -> String {
    let mut buf = String::new();
    let _ = std::io::Read::read_to_string(&mut std::io::stdin(), &mut buf);
    buf
}

pub fn read_text_input(raw: &str) -> Result<String, Failure> {
    if raw == "-" {
        return Ok(stdin_text());
    }
    if let Some(path) = raw.strip_prefix('@') {
        return std::fs::read_to_string(path).map_err(|e| Failure::new(exit::OTHER, "File", format!("failed to read {path}: {e}")));
    }
    Ok(raw.to_string())
}

pub fn read_json_input<T: DeserializeOwned>(raw: &str) -> Result<T, Failure> {
    serde_json::from_str(&read_text_input(raw)?).map_err(|e| Failure::usage("InvalidValue", format!("invalid JSON: {e}")))
}

pub fn read_file_bytes(path: &Path) -> Result<Vec<u8>, Failure> {
    std::fs::read(path).map_err(|e| Failure::new(exit::OTHER, "File", format!("failed to read {}: {e}", path.display())))
}

pub fn write_file_bytes(path: &Path, bytes: &[u8]) -> Result<(), Failure> {
    if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
        std::fs::create_dir_all(parent).map_err(|e| Failure::new(exit::OTHER, "File", format!("failed to create directory {}: {e}", parent.display())))?;
    }
    std::fs::write(path, bytes).map_err(|e| Failure::new(exit::OTHER, "File", format!("failed to write {}: {e}", path.display())))
}

pub async fn wait_for_shutdown_signal() {
    #[cfg(unix)]
    {
        use tokio::signal::unix::{SignalKind, signal};
        let mut sigterm = signal(SignalKind::terminate()).ok();
        tokio::select! {
            _ = tokio::signal::ctrl_c() => {}
            _ = async {
                if let Some(ref mut term) = sigterm {
                    term.recv().await;
                } else {
                    std::future::pending::<()>().await;
                }
            } => {}
        }
    }
    #[cfg(not(unix))]
    {
        let _ = tokio::signal::ctrl_c().await;
    }
}

pub fn minute_of(at: i64) -> String {
    jiff::Timestamp::from_millisecond(at)
        .map(|ts| ts.strftime("%Y-%m-%d %H:%M").to_string())
        .unwrap_or_default()
}

pub fn guess_mime(path: &Path) -> &'static str {
    vibevalley_note::infer_mime(&path.to_string_lossy())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn list_and_table_helpers_format_rows_and_empty_states() {
        let empty: Vec<i32> = Vec::new();
        assert_eq!(format_list(&empty, "No items", |x| x.to_string()), "No items");
        assert_eq!(format_list(&[1, 2], "No items", |x| format!("#{x}")), "#1\n#2");

        let table = format_table(&[
            vec!["id".into(), "status".into(), "title".into()],
            vec!["iss-1".into(), "open".into(), "First".into()],
            vec!["iss-200".into(), "closed".into(), "Second".into()],
        ]);
        assert_eq!(table, "id       status  title\niss-1    open    First\niss-200  closed  Second");
        assert_eq!(
            kv_lines(&[("server", "http://127.0.0.1:8790"), ("empty", ""), ("mode", "json")]),
            "server  http://127.0.0.1:8790\nmode  json"
        );
    }
}
