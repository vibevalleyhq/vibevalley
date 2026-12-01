//! Which fenced blocks a chat message may carry, and how the doc-only ones read as plain Markdown there.
//!
//! The chat renderer draws only [`CHAT_FENCES`]. A model that writes a doc block (`kpi`, `callout`, ...) into a
//! reply would otherwise show a grey code box with raw JSON, so the reply is lowered before it is posted.

use serde::Deserialize;

/// Fenced languages the chat draws as blocks; anything else is a code sample.
pub const CHAT_FENCES: &[&str] = &["mermaid", "chart", "canvas", "compare", "genui", "widget"];

/// Doc block types a model may still write as a fence; they become Markdown the chat reads.
pub const DOC_ONLY_FENCES: &[&str] = &["kpi", "callout", "toggle", "issueCard", "baseEmbed"];

#[derive(Deserialize)]
struct Kpi {
    #[serde(default)]
    items: Vec<KpiItem>,
}

#[derive(Deserialize)]
#[serde(untagged)]
enum KpiBody {
    Wrapped(Kpi),
    Items(Vec<KpiItem>),
}

#[derive(Deserialize)]
struct KpiItem {
    label: String,
    value: serde_json::Value,
    #[serde(default)]
    delta: Option<serde_json::Value>,
}

#[derive(Deserialize)]
struct Callout {
    #[serde(default)]
    tone: Option<String>,
    #[serde(default)]
    title: Option<String>,
    #[serde(default)]
    text: String,
}

#[derive(Deserialize)]
struct Toggle {
    #[serde(default)]
    title: Option<String>,
    #[serde(default)]
    text: Option<String>,
}

fn scalar(v: &serde_json::Value) -> String {
    match v {
        serde_json::Value::String(s) => s.clone(),
        other => other.to_string(),
    }
}

fn cell(s: &str) -> String {
    s.replace('|', "\\|").replace('\n', " ")
}

fn lower_kpi(body: &str) -> Option<String> {
    let items = match serde_json::from_str::<KpiBody>(body).ok()? {
        KpiBody::Wrapped(k) => k.items,
        KpiBody::Items(items) => items,
    };
    if items.is_empty() {
        return None;
    }
    let mut out = String::from("| | |\n|---|---|\n");
    for item in items {
        let mut value = format!("**{}**", cell(&scalar(&item.value)));
        if let Some(delta) = item.delta.as_ref().map(scalar).filter(|d| !d.is_empty()) {
            value.push_str(&format!(" ({})", cell(&delta)));
        }
        out.push_str(&format!("| {} | {} |\n", cell(&item.label), value));
    }
    Some(out)
}

fn lower_callout(body: &str) -> Option<String> {
    let c: Callout = serde_json::from_str(body).ok()?;
    let kind = match c.tone.as_deref() {
        Some("warn") => "WARNING",
        Some("bad") => "CAUTION",
        Some("ok") => "TIP",
        _ => "NOTE",
    };
    let mut out = format!("> [!{kind}]\n");
    if let Some(title) = c.title.filter(|t| !t.trim().is_empty()) {
        out.push_str(&format!("> **{}**\n", title.trim()));
    }
    for line in c.text.lines() {
        out.push_str(&format!("> {line}\n"));
    }
    Some(out)
}

fn lower_toggle(body: &str) -> Option<String> {
    let t: Toggle = serde_json::from_str(body).ok()?;
    let mut out = String::new();
    if let Some(title) = t.title.filter(|x| !x.trim().is_empty()) {
        out.push_str(&format!("**{}**\n\n", title.trim()));
    }
    if let Some(text) = t.text {
        out.push_str(&text);
        out.push('\n');
    }
    (!out.is_empty()).then_some(out)
}

/// One doc-only fence as Markdown; a body it cannot read stays as its text rather than a code box.
fn lower(lang: &str, body: &str) -> String {
    let read = match lang {
        "kpi" => lower_kpi(body),
        "callout" => lower_callout(body),
        "toggle" => lower_toggle(body),
        _ => None,
    };
    read.unwrap_or_else(|| {
        let mut plain = body.to_string();
        if !plain.ends_with('\n') {
            plain.push('\n');
        }
        plain
    })
}

/// Rewrites every doc-only fence in `text` ([`DOC_ONLY_FENCES`]) as Markdown; other text is kept byte for byte.
pub fn lower_doc_fences(text: &str) -> String {
    if !DOC_ONLY_FENCES.iter().any(|lang| text.contains(&format!("```{lang}"))) {
        return text.to_string();
    }
    let mut out = String::with_capacity(text.len());
    let mut lines = text.split_inclusive('\n');
    while let Some(line) = lines.next() {
        let trimmed = line.trim_end();
        let lang = trimmed.strip_prefix("```").map(str::trim);
        match lang {
            Some(lang) if DOC_ONLY_FENCES.contains(&lang) => {
                let mut body = String::new();
                let mut closed = false;
                for inner in lines.by_ref() {
                    if inner.trim_end() == "```" {
                        closed = true;
                        break;
                    }
                    body.push_str(inner);
                }
                if closed {
                    out.push_str(&lower(lang, &body));
                } else {
                    // An unclosed fence is kept as written: there is nothing safe to lower.
                    out.push_str(line);
                    out.push_str(&body);
                }
            }
            Some(_) => {
                // A fence the chat draws or a code sample: copy it through untouched, closing line included.
                out.push_str(line);
                for inner in lines.by_ref() {
                    out.push_str(inner);
                    if inner.trim_end() == "```" {
                        break;
                    }
                }
            }
            None => out.push_str(line),
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn regression_kpi_and_callout_fences_read_as_markdown_not_code() {
        let text = "本周进度：\n```kpi\n{\"items\":[{\"label\":\"完成\",\"value\":12,\"delta\":\"+3\"},{\"label\":\"阻塞\",\"value\":\"1\"}]}\n```\n```callout\n{\"tone\":\"warn\",\"title\":\"等你拍板\",\"text\":\"#12 要不要合\"}\n```\n";
        let out = lower_doc_fences(text);
        assert!(!out.contains("```"), "{out}");
        assert!(out.contains("| 完成 | **12** (+3) |"), "{out}");
        assert!(out.contains("> [!WARNING]\n> **等你拍板**\n> #12 要不要合"), "{out}");
    }

    #[test]
    fn fences_the_chat_draws_and_code_samples_are_kept() {
        let text = "```chart\n{\"type\":\"bar\"}\n```\n```rust\nlet kpi = 1;\n```\n```kpi\nnot json\n```\n";
        let out = lower_doc_fences(text);
        assert!(out.starts_with("```chart\n{\"type\":\"bar\"}\n```\n```rust\nlet kpi = 1;\n```\n"), "{out}");
        assert!(out.ends_with("not json\n"), "{out}");
        assert_eq!(lower_doc_fences("plain"), "plain");
    }

    #[test]
    fn chat_and_doc_only_fences_do_not_overlap() {
        assert!(CHAT_FENCES.iter().all(|f| !DOC_ONLY_FENCES.contains(f)));
    }
}
