//! Pure-Rust Shiki syntax highlighting to Typst `#text(...)` runs and LaTeX-to-Typst math helper.

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::sync::{Mutex, OnceLock};

use vibevalley_shiki::{HighlightOptions, Highlighter, OnigEngine, RawTheme, RawThemeSetting, RawTokenSettings, ScopePatternList, ThemeInput, ThemeType};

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

/// Renders a code block into Typst content with Shiki syntax colors inside `#text(...)` spans.
pub(crate) fn render_code_to_typst(language: Option<&str>, code: &str) -> String {
    let lang = language.unwrap_or("plaintext").trim();
    let theme = ThemeInput::Named(PRINT_THEME_NAME.to_owned());
    let hl_opts = HighlightOptions::single(lang, theme.clone());
    let lines = {
        let hl = shiki_highlighter().lock().unwrap_or_else(|p| p.into_inner());
        hl.code_to_tokens_base(code, lang, &theme, &hl_opts).map(|(lines, _)| lines).ok()
    };

    let mut body = String::new();
    match lines {
        Some(token_lines) => {
            for (idx, line) in token_lines.iter().enumerate() {
                if idx > 0 {
                    body.push_str("\\\n");
                }
                if line.is_empty() {
                    body.push(' ');
                    continue;
                }
                for tok in line {
                    let escaped = escape_typst_raw_text(&tok.content);
                    if let Some(color) = tok.color.as_deref() {
                        let _ = write!(body, "#text(fill: rgb(\"{color}\"))[{escaped}]");
                    } else {
                        body.push_str(&escaped);
                    }
                }
            }
        }
        None => {
            for (idx, line) in code.split('\n').enumerate() {
                if idx > 0 {
                    body.push_str("\\\n");
                }
                if line.is_empty() {
                    body.push(' ');
                } else {
                    body.push_str(&escape_typst_raw_text(line));
                }
            }
        }
    }

    let lang_badge = if lang.is_empty() || lang.eq_ignore_ascii_case("plaintext") {
        String::new()
    } else {
        format!(
            "#align(right)[#text(size: 7.5pt, fill: rgb(\"#7A7067\"), font: (\"Menlo\", \"Courier New\"))[{}]]\n#v(-4pt)\n",
            escape_typst_raw_text(lang),
        )
    };

    format!(
        "#block(width: 100%, fill: rgb(\"#F6F4F0\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 9pt, radius: 4pt, breakable: true)[{lang_badge}#set text(font: (\"Menlo\", \"SF Mono\", \"Courier New\"), size: 8.5pt, fill: rgb(\"#1F1914\"))\n{body}]"
    )
}

fn escape_typst_raw_text(input: &str) -> String {
    let mut out = String::with_capacity(input.len());
    for ch in input.chars() {
        match ch {
            '\\' | '#' | '$' | '@' | '<' | '>' | '*' | '_' | '[' | ']' | '`' | '~' => {
                out.push('\\');
                out.push(ch);
            }
            ' ' => out.push('\u{00A0}'),
            '\t' => out.push_str("\u{00A0}\u{00A0}"),
            c => out.push(c),
        }
    }
    out
}

/// Converts common LaTeX math syntax (`\frac`, `\sum`, `\int`, `\sqrt`, Greek symbols, `^{}`, `_{}`) to Typst math.
pub(crate) fn latex_to_typst_math(expr: &str) -> String {
    let mut s = expr.trim().to_owned();
    s = replace_latex_frac(&s);
    s = replace_latex_cmd_arg(&s, "\\sqrt", "sqrt");
    s = replace_latex_cmd_arg(&s, "\\mathbf", "bold");
    s = replace_latex_cmd_arg(&s, "\\mathrm", "upright");
    s = replace_latex_cmd_arg(&s, "\\mathbb", "bb");
    s = replace_latex_text(&s);

    const REPLACEMENTS: [(&str, &str); 39] = [
        ("\\left(", "("),
        ("\\right)", ")"),
        ("\\left[", "["),
        ("\\right]", "]"),
        ("\\left\\{", "{"),
        ("\\right\\}", "}"),
        ("\\left|", "|"),
        ("\\right|", "|"),
        ("\\infty", "infinity"),
        ("\\Rightarrow", "=>"),
        ("\\rightarrow", "->"),
        ("\\leftarrow", "<-"),
        ("\\to", "->"),
        ("\\leq", "<="),
        ("\\geq", ">="),
        ("\\neq", "!="),
        ("\\approx", "approx"),
        ("\\times", "times"),
        ("\\cdot", "dot"),
        ("\\pm", "plus.minus"),
        ("\\partial", "partial"),
        ("\\nabla", "nabla"),
        ("\\forall", "forall"),
        ("\\exists", "exists"),
        ("\\in", "in"),
        ("\\sum", "sum"),
        ("\\prod", "product"),
        ("\\int", "integral"),
        ("\\alpha", "alpha"),
        ("\\beta", "beta"),
        ("\\gamma", "gamma"),
        ("\\delta", "delta"),
        ("\\theta", "theta"),
        ("\\lambda", "lambda"),
        ("\\mu", "mu"),
        ("\\pi", "pi"),
        ("\\sigma", "sigma"),
        ("\\omega", "omega"),
        ("\\Omega", "Omega"),
    ];
    for (from, to) in REPLACEMENTS {
        s = s.replace(from, to);
    }

    s = s.replace("\\,", " ").replace("\\;", " ").replace("\\!", "");
    s = convert_brace_scripts(&s);
    s
}

fn replace_latex_frac(input: &str) -> String {
    let mut out = input.to_owned();
    while let Some(idx) = out.find("\\frac") {
        let rest = &out[idx + 5..];
        let Some((num, after_num)) = take_braced_group(rest) else {
            break;
        };
        let Some((den, after_den)) = take_braced_group(after_num) else {
            break;
        };
        let num_t = replace_latex_frac(num);
        let den_t = replace_latex_frac(den);
        let replacement = format!("({num_t}) / ({den_t})");
        out = format!("{}{}{}", &out[..idx], replacement, after_den);
    }
    out
}

fn replace_latex_cmd_arg(input: &str, cmd: &str, typst_fn: &str) -> String {
    let mut out = input.to_owned();
    while let Some(idx) = out.find(cmd) {
        let rest = &out[idx + cmd.len()..];
        let Some((arg, tail)) = take_braced_group(rest) else {
            break;
        };
        let replacement = format!("{typst_fn}({arg})");
        out = format!("{}{}{}", &out[..idx], replacement, tail);
    }
    out
}

fn replace_latex_text(input: &str) -> String {
    let mut out = input.to_owned();
    while let Some(idx) = out.find("\\text") {
        let rest = &out[idx + 5..];
        let Some((arg, tail)) = take_braced_group(rest) else {
            break;
        };
        let quoted = format!("\"{}\"", arg.replace('"', "\\\""));
        out = format!("{}{}{}", &out[..idx], quoted, tail);
    }
    out
}

fn convert_brace_scripts(input: &str) -> String {
    let chars: Vec<char> = input.chars().collect();
    let mut out = String::with_capacity(input.len());
    let mut i = 0;
    while i < chars.len() {
        if (chars[i] == '^' || chars[i] == '_') && i + 1 < chars.len() && chars[i + 1] == '{' {
            out.push(chars[i]);
            i += 2;
            let mut depth = 1usize;
            out.push('(');
            while i < chars.len() && depth > 0 {
                match chars[i] {
                    '{' => {
                        depth += 1;
                        out.push('(');
                    }
                    '}' => {
                        depth -= 1;
                        out.push(')');
                    }
                    c => out.push(c),
                }
                i += 1;
            }
            continue;
        }
        out.push(chars[i]);
        i += 1;
    }
    out
}

fn take_braced_group(input: &str) -> Option<(&str, &str)> {
    let trimmed = input.trim_start();
    let bytes = trimmed.as_bytes();
    if bytes.first().copied() != Some(b'{') {
        return None;
    }
    let mut depth = 0usize;
    for (idx, ch) in trimmed.char_indices() {
        match ch {
            '{' => depth += 1,
            '}' => {
                depth -= 1;
                if depth == 0 {
                    return Some((&trimmed[1..idx], &trimmed[idx + 1..]));
                }
            }
            _ => {}
        }
    }
    None
}

pub(crate) fn escape_typst_string(input: &str) -> String {
    input.replace('\\', "\\\\").replace('"', "\\\"")
}

pub(crate) fn escape_typst_content(input: &str) -> String {
    let mut out = String::with_capacity(input.len());
    for ch in input.chars() {
        match ch {
            '\\' | '#' | '$' | '@' | '<' | '>' | '*' | '_' | '[' | ']' | '`' | '~' => {
                out.push('\\');
                out.push(ch);
            }
            c => out.push(c),
        }
    }
    out
}

pub(crate) fn markdown_inline_to_typst(input: &str) -> String {
    let chars: Vec<char> = input.chars().collect();
    let mut out = String::with_capacity(input.len());
    let mut i = 0;

    while i < chars.len() {
        if chars[i] == '`'
            && let Some(end) = chars[i + 1..].iter().position(|&c| c == '`')
        {
            let code: String = chars[i + 1..i + 1 + end].iter().collect();
            let _ = write!(out, "#raw(\"{}\")", escape_typst_string(&code));
            i += end + 2;
            continue;
        }
        if i + 1 < chars.len()
            && chars[i] == '*'
            && chars[i + 1] == '*'
            && let Some(end) = find_double_star(&chars, i + 2)
        {
            let inner: String = chars[i + 2..end].iter().collect();
            let _ = write!(out, "#strong[{}]", escape_typst_content(&inner));
            i = end + 2;
            continue;
        }
        if chars[i] == '['
            && !(i + 1 < chars.len() && chars[i + 1] == '[')
            && let Some((label, url, next_idx)) = parse_md_link(&chars, i)
        {
            let _ = write!(out, "#link(\"{}\")[{}]", escape_typst_string(&url), escape_typst_content(&label));
            i = next_idx;
            continue;
        }
        let ch = chars[i];
        match ch {
            '\\' | '#' | '$' | '@' | '<' | '>' | '*' | '_' | '[' | ']' | '`' | '~' => {
                out.push('\\');
                out.push(ch);
            }
            c => out.push(c),
        }
        i += 1;
    }
    out
}

fn find_double_star(chars: &[char], start: usize) -> Option<usize> {
    let mut i = start;
    while i + 1 < chars.len() {
        if chars[i] == '*' && chars[i + 1] == '*' {
            return Some(i);
        }
        i += 1;
    }
    None
}

fn parse_md_link(chars: &[char], start: usize) -> Option<(String, String, usize)> {
    let close_bracket = chars[start + 1..].iter().position(|&c| c == ']')? + start + 1;
    if close_bracket + 1 >= chars.len() || chars[close_bracket + 1] != '(' {
        return None;
    }
    let close_paren = chars[close_bracket + 2..].iter().position(|&c| c == ')')? + close_bracket + 2;
    let label: String = chars[start + 1..close_bracket].iter().collect();
    let url: String = chars[close_bracket + 2..close_paren].iter().collect();
    if url.starts_with("http://") || url.starts_with("https://") {
        Some((label, url, close_paren + 1))
    } else {
        None
    }
}
