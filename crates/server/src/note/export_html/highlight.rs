// Code blocks colored by pure-Rust Shiki with a light print theme, as HTML spans.

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::sync::{Mutex, OnceLock};

use v_shiki::{HighlightOptions, Highlighter, OnigEngine, RawTheme, RawThemeSetting, RawTokenSettings, ScopePatternList, ThemeInput, ThemeType};

const PRINT_THEME_NAME: &str = "vv-print-light";

const RUST_TM: &str = r##"{
  "name": "rust",
  "scopeName": "source.rust",
  "patterns": [
    { "name": "comment.line.double-slash.rust", "match": "//.*$" },
    { "name": "comment.block.rust", "begin": "/\\*", "end": "\\*/" },
    { "name": "string.quoted.double.rust", "begin": "\"", "end": "\"", "patterns": [{ "name": "constant.character.escape.rust", "match": "\\\\." }] },
    { "name": "meta.attribute.rust", "match": "#!?\\[[^\\]]*\\]" },
    { "name": "constant.language.rust", "match": "\\b(?:true|false|Some|None|Ok|Err)\\b" },
    { "name": "keyword.control.rust", "match": "\\b(?:as|async|await|break|continue|else|for|if|in|loop|match|move|return|try|unsafe|where|while|yield)\\b" },
    { "name": "storage.type.rust", "match": "\\b(?:const|dyn|enum|extern|fn|impl|let|mod|mut|pub|ref|static|struct|trait|type|use)\\b" },
    { "name": "entity.name.function.rust", "match": "\\b[a-z_][a-zA-Z0-9_]*(?=\\s*(?:::<[^>]*>)?\\s*\\()" },
    { "name": "entity.name.type.rust", "match": "\\b[A-Z][a-zA-Z0-9_]*\\b" },
    { "name": "constant.numeric.rust", "match": "\\b(?:0x[0-9a-fA-F_]+|[0-9][0-9_]*(?:\\.[0-9_]+)?)\\b" }
  ]
}"##;

const TS_TM: &str = r##"{
  "name": "typescript",
  "scopeName": "source.ts",
  "patterns": [
    { "name": "comment.line.double-slash.ts", "match": "//.*$" },
    { "name": "comment.block.ts", "begin": "/\\*", "end": "\\*/" },
    { "name": "string.quoted.double.ts", "begin": "\"", "end": "\"", "patterns": [{ "name": "constant.character.escape.ts", "match": "\\\\." }] },
    { "name": "string.quoted.single.ts", "begin": "'", "end": "'", "patterns": [{ "name": "constant.character.escape.ts", "match": "\\\\." }] },
    { "name": "constant.language.ts", "match": "\\b(?:true|false|null|undefined)\\b" },
    { "name": "keyword.control.ts", "match": "\\b(?:as|async|await|break|case|catch|continue|default|else|export|finally|for|from|if|import|in|new|of|return|switch|throw|try|typeof|while)\\b" },
    { "name": "storage.type.ts", "match": "\\b(?:class|const|enum|function|interface|let|readonly|type|var)\\b" },
    { "name": "entity.name.function.ts", "match": "\\b[a-zA-Z_$][a-zA-Z0-9_$]*(?=\\s*\\()" },
    { "name": "entity.name.type.ts", "match": "\\b[A-Z][a-zA-Z0-9_]*\\b" },
    { "name": "constant.numeric.ts", "match": "\\b[0-9]+(?:\\.[0-9]+)?\\b" }
  ]
}"##;

const PY_TM: &str = r##"{
  "name": "python",
  "scopeName": "source.python",
  "patterns": [
    { "name": "comment.line.number-sign.python", "match": "#.*$" },
    { "name": "string.quoted.double.python", "begin": "\"", "end": "\"", "patterns": [{ "name": "constant.character.escape.python", "match": "\\\\." }] },
    { "name": "string.quoted.single.python", "begin": "'", "end": "'", "patterns": [{ "name": "constant.character.escape.python", "match": "\\\\." }] },
    { "name": "constant.language.python", "match": "\\b(?:True|False|None)\\b" },
    { "name": "keyword.control.python", "match": "\\b(?:and|as|assert|async|await|break|continue|elif|else|except|finally|for|from|if|import|in|is|not|or|pass|raise|return|try|while|with|yield)\\b" },
    { "name": "storage.type.python", "match": "\\b(?:class|def|lambda)\\b" },
    { "name": "entity.name.function.python", "match": "\\b[a-zA-Z_][a-zA-Z0-9_]*(?=\\s*\\()" },
    { "name": "constant.numeric.python", "match": "\\b[0-9]+(?:\\.[0-9]+)?\\b" }
  ]
}"##;

const JSON_TM: &str = r##"{
  "name": "json",
  "scopeName": "source.json",
  "patterns": [
    { "name": "support.type.property-name.json", "match": "\"(?:\\\\.|[^\"\\\\])*\"(?=\\s*:)" },
    { "name": "string.quoted.double.json", "begin": "\"", "end": "\"", "patterns": [{ "name": "constant.character.escape.json", "match": "\\\\." }] },
    { "name": "constant.language.json", "match": "\\b(?:true|false|null)\\b" },
    { "name": "constant.numeric.json", "match": "-?\\b[0-9]+(?:\\.[0-9]+)?\\b" }
  ]
}"##;

fn theme_rule(scopes: &[&str], fg: &str, style: Option<&str>) -> RawThemeSetting {
    RawThemeSetting {
        name: None,
        scope: Some(ScopePatternList::Multiple(scopes.iter().map(|s| (*s).to_owned()).collect())),
        settings: Some(RawTokenSettings {
            foreground: Some(fg.to_owned()),
            font_style: style.map(str::to_owned),
            ..RawTokenSettings::default()
        }),
    }
}

fn print_light_theme() -> RawTheme {
    let mut colors = BTreeMap::new();
    colors.insert("editor.foreground".to_owned(), "#1F1914".to_owned());
    colors.insert("editor.background".to_owned(), "#F6F4F0".to_owned());
    RawTheme {
        name: Some(PRINT_THEME_NAME.to_owned()),
        display_name: Some("VibeValley Print Light".to_owned()),
        theme_type: Some(ThemeType::Light),
        colors,
        token_colors: Some(vec![
            theme_rule(&["comment"], "#7A7067", Some("italic")),
            theme_rule(&["keyword", "storage"], "#A83A2C", None),
            theme_rule(&["string"], "#3B6E24", None),
            theme_rule(&["constant"], "#9A5B13", None),
            theme_rule(&["entity.name.function"], "#2C6AA3", None),
            theme_rule(&["entity.name.type", "support.type"], "#6E56CF", None),
            theme_rule(&["meta.attribute"], "#7A7067", None),
        ]),
        ..RawTheme::default()
    }
}

fn shiki_highlighter() -> &'static Mutex<Highlighter<OnigEngine>> {
    static HL: OnceLock<Mutex<Highlighter<OnigEngine>>> = OnceLock::new();
    HL.get_or_init(|| {
        let mut hl = Highlighter::with_default_engine();
        hl.load_theme(print_light_theme());
        let _ = hl.load_grammar_json(RUST_TM, &["rs"]);
        let _ = hl.load_grammar_json(TS_TM, &["ts", "tsx", "js", "jsx", "javascript"]);
        let _ = hl.load_grammar_json(PY_TM, &["py", "python3"]);
        let _ = hl.load_grammar_json(JSON_TM, &["jsonc"]);
        Mutex::new(hl)
    })
}

/// A code block as `<pre class="code">` with each token colored inline; unknown languages stay plain text.
pub(crate) fn code_html(language: Option<&str>, code: &str) -> String {
    let lang = language.unwrap_or("plaintext").trim();
    let theme = ThemeInput::Named(PRINT_THEME_NAME.to_owned());
    let options = HighlightOptions::single(lang, theme.clone());
    let lines = {
        let hl = shiki_highlighter().lock().unwrap_or_else(|p| p.into_inner());
        hl.code_to_tokens_base(code, lang, &theme, &options).map(|(lines, _)| lines).ok()
    };

    let mut out = String::from(r#"<pre class="code">"#);
    if !lang.is_empty() && !lang.eq_ignore_ascii_case("plaintext") {
        let _ = write!(out, r#"<span class="lang">{}</span>"#, crate::note::export_html::html::esc(lang));
    }
    out.push_str("<code>");
    match lines {
        Some(token_lines) => {
            for (index, line) in token_lines.iter().enumerate() {
                if index > 0 {
                    out.push('\n');
                }
                for token in line {
                    let text = crate::note::export_html::html::esc(&token.content);
                    match token.color.as_deref() {
                        Some(color) => {
                            let _ = write!(out, r#"<span style="color:{color}">{text}</span>"#);
                        }
                        None => out.push_str(&text),
                    }
                }
            }
        }
        None => out.push_str(&crate::note::export_html::html::esc(code)),
    }
    out.push_str("</code></pre>");
    out
}
