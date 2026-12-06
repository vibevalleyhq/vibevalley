//! Pure-Rust syntax highlighting powered by `vibevalley-shiki` (`vibevalley-onig`).
//!
//! Serves three consumers from one shared grammar/theme registry:
//! 1. `VvCodeBlock` (full color + font-style spans reacting to light/dark mode, with LRU cache).
//! 2. `nsh_base::editor` (`<Editor>` and `<DiffView>`) via [`ShikiEditorHighlighter`] registered
//!    in [`register_shiki_editor_highlighters`], keeping highlighting 100% functional even with
//!    `nsh-base/highlight` (`syntect`/`two-face`/`onig_sys`) disabled.
//! 3. Theme-independent line tokenization via [`tokenize_scopes`] for viewers that map scopes
//!    to palette tokens at render time.

use std::collections::BTreeMap;
use std::ops::Range;
use std::sync::{Arc, Mutex, OnceLock, RwLock};
use std::time::{Duration, Instant};

use nsh_base::editor::{EditorHighlighter, EditorText, EditorTextEdit, EditorToken, EditorTokens, register_highlighter, register_language};

use crate::engine::byte_cache::{digest_hash, digest_key};
use v_shiki::{
    EncodedTokenAttributes, FontStyle, Grammar, Highlighter, OnigEngine, RawGrammar, RawTheme, Rgba, ShikiError, StateStack, StyledSpan, Theme, is_plain_lang,
    normalize_theme, parse_grammar_json, parse_theme_json, split_lines,
};

use crate::grammars::{BUNDLED_GRAMMARS, MERMAID_LANGUAGE};
use crate::theme::{SHIKI_DARK_THEME, SHIKI_LIGHT_THEME, vv_shiki_dark_theme, vv_shiki_light_theme};

/// Per-line tokenization time cap so pathological inputs never stall the engine or editor thread.
const LINE_TIME_LIMIT: Duration = Duration::from_millis(250);
/// Save an incremental grammar `StateStack` checkpoint every N lines for fast local re-tokenization.
const CHECKPOINT_INTERVAL: usize = 64;
/// Maximum number of highlighted code blocks kept in the process-wide LRU cache.
const CODE_CACHE_CAPACITY: usize = 128;
/// Strict heap-byte ceiling (8 MiB) for the highlighted code-block cache.
const CODE_CACHE_MAX_BYTES: usize = 2 * 1024 * 1024;
/// Number of fallback background threads used when no ambient Tokio runtime is active.
const OFFLOAD_WORKERS: usize = 2;

type OffloadJob = Box<dyn FnOnce() + Send + 'static>;

fn offload_sender() -> &'static std::sync::mpsc::Sender<OffloadJob> {
    static SENDER: OnceLock<std::sync::mpsc::Sender<OffloadJob>> = OnceLock::new();
    SENDER.get_or_init(|| {
        let (tx, rx) = std::sync::mpsc::channel::<OffloadJob>();
        let rx = Arc::new(Mutex::new(rx));
        for _ in 0..OFFLOAD_WORKERS {
            let worker_rx = Arc::clone(&rx);
            std::thread::Builder::new()
                .name("vv-rich-offload".to_owned())
                .spawn(move || {
                    loop {
                        let job = {
                            let guard = worker_rx.lock().unwrap_or_else(|p| p.into_inner());
                            guard.recv()
                        };
                        match job {
                            Ok(job) => job(),
                            Err(_) => break,
                        }
                    }
                })
                .expect("spawn vv-rich-offload worker thread");
        }
        tx
    })
}

/// Runs `f` on a background worker thread without requiring an ambient Tokio runtime.
///
/// Uses `Handle::spawn_blocking` inside Tokio and otherwise dispatches onto the `"vv-rich-offload"`
/// OS thread pool awaited through a runtime-agnostic oneshot channel.
pub(crate) async fn run_offloaded<T: Send + 'static>(f: impl FnOnce() -> T + Send + 'static) -> T {
    if let Ok(handle) = tokio::runtime::Handle::try_current() {
        return handle.spawn_blocking(f).await.expect("vibevalley-rich offloaded task panicked");
    }

    let (tx, rx) = tokio::sync::oneshot::channel::<std::thread::Result<T>>();
    let job: OffloadJob = Box::new(move || {
        let result = std::panic::catch_unwind(std::panic::AssertUnwindSafe(f));
        let _ = tx.send(result);
    });
    offload_sender().send(job).expect("vv-rich-offload worker pool closed");
    match rx.await.expect("vv-rich-offload worker exited without completing task") {
        Ok(value) => value,
        Err(payload) => std::panic::resume_unwind(payload),
    }
}

/// Highlighted representation of a code block ready for `nsh_core::element::text` rendering.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HighlightedCode {
    /// Original line slices (without trailing line breaks) paired with their styled spans.
    pub lines: Vec<HighlightedLine>,
    /// Resolved theme name used to produce these spans.
    pub theme_name: String,
    /// Resolved default foreground color of the theme, if available.
    pub fg: Option<Rgba>,
    /// Resolved default background color of the theme, if available.
    pub bg: Option<Rgba>,
    /// Whether a grammar actively tokenized the block (false for plain text or unknown languages).
    pub highlighted: bool,
}

/// One line of highlighted code with UTF-8 byte-range spans.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HighlightedLine {
    pub text: String,
    pub spans: Vec<CodeSpan>,
}

/// A single styled byte range inside a [`HighlightedLine`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CodeSpan {
    pub range: Range<usize>,
    pub fg: Option<Rgba>,
    pub bg: Option<Rgba>,
    pub font_style: FontStyle,
}

impl From<StyledSpan> for CodeSpan {
    fn from(span: StyledSpan) -> Self {
        Self {
            range: span.range,
            fg: span.fg,
            bg: span.bg,
            font_style: span.font_style,
        }
    }
}

struct CompiledThemeCache {
    theme_name: String,
    theme: Arc<Theme>,
    colors: Vec<Option<Rgba>>,
    fg: Option<Rgba>,
    bg: Option<Rgba>,
}

impl CompiledThemeCache {
    fn from_raw(raw: &RawTheme, fallback_name: &str) -> Self {
        let resolved = normalize_theme(raw);
        let theme_name = if resolved.name.is_empty() {
            fallback_name.to_owned()
        } else {
            resolved.name.clone()
        };
        let fg = Rgba::from_hex(&resolved.fg);
        let bg = Rgba::from_hex(&resolved.bg);
        let theme = Arc::new(resolved.compile());
        let colors: Vec<Option<Rgba>> = theme.color_map().iter().map(|hex| Rgba::from_hex(hex)).collect();
        Self {
            theme_name,
            theme,
            colors,
            fg,
            bg,
        }
    }
}

struct ShikiEngine {
    highlighter: Highlighter<OnigEngine>,
    grammars: BTreeMap<String, Arc<Grammar<OnigEngine>>>,
    editor_theme: Arc<Theme>,
    light_compiled: Arc<CompiledThemeCache>,
    dark_compiled: Arc<CompiledThemeCache>,
}

impl ShikiEngine {
    fn new() -> Self {
        let mut highlighter = Highlighter::with_default_engine();
        let light_raw = vv_shiki_light_theme();
        let dark_raw = vv_shiki_dark_theme();
        let light_compiled = Arc::new(CompiledThemeCache::from_raw(&light_raw, SHIKI_LIGHT_THEME));
        let dark_compiled = Arc::new(CompiledThemeCache::from_raw(&dark_raw, SHIKI_DARK_THEME));
        let editor_theme = Arc::clone(&light_compiled.theme);
        highlighter.load_theme(light_raw);
        highlighter.load_theme(dark_raw);

        let mut engine = Self {
            highlighter,
            grammars: BTreeMap::new(),
            editor_theme,
            light_compiled,
            dark_compiled,
        };

        for bundled in BUNDLED_GRAMMARS {
            match parse_grammar_json(bundled.json) {
                Ok(raw) => {
                    if let Err(err) = engine.register_raw_grammar_inner(raw, bundled.aliases) {
                        eprintln!("vibevalley-rich: failed to compile bundled grammar {}: {err}", bundled.canonical);
                    }
                }
                Err(err) => {
                    eprintln!("vibevalley-rich: failed to parse bundled grammar {}: {err}", bundled.canonical);
                }
            }
        }
        engine
    }

    fn register_raw_grammar_inner(&mut self, raw: RawGrammar, aliases: &[&str]) -> Result<String, ShikiError> {
        let scope_name = raw.scope_name.clone();
        let canonical = self.highlighter.load_grammar_with_aliases(raw, aliases)?;
        let grammar = self.highlighter.registry_mut().load_grammar(&scope_name)?;
        self.grammars.insert(canonical.clone(), grammar);
        Ok(canonical)
    }

    fn resolve_grammar(&self, language: &str) -> Option<Arc<Grammar<OnigEngine>>> {
        let resolved = self.highlighter.resolve_lang_alias(language);
        if is_plain_lang(&resolved) {
            return None;
        }
        self.grammars.get(&resolved).cloned()
    }

    fn highlight_code(&self, code: &str, language: Option<&str>, dark: bool) -> HighlightedCode {
        let theme_name = if dark { SHIKI_DARK_THEME } else { SHIKI_LIGHT_THEME };
        let theme_meta = self.highlighter.get_theme(theme_name);
        let fg = theme_meta.and_then(|t| Rgba::from_hex(&t.fg));
        let bg = theme_meta.and_then(|t| Rgba::from_hex(&t.bg));

        let raw_lines = split_lines(code);
        let lang = language.unwrap_or("").trim();
        let resolved = self.highlighter.resolve_lang_alias(lang);

        if lang.is_empty() || is_plain_lang(&resolved) || !self.grammars.contains_key(&resolved) {
            let lines = raw_lines
                .into_iter()
                .map(|(line, _)| HighlightedLine {
                    text: line.to_owned(),
                    spans: Vec::new(),
                })
                .collect();
            return HighlightedCode {
                lines,
                theme_name: theme_name.to_owned(),
                fg,
                bg,
                highlighted: false,
            };
        }

        match self.highlighter.code_to_spans(code, &resolved, theme_name) {
            Ok(per_line_spans) => {
                let mut lines = Vec::with_capacity(raw_lines.len());
                for (idx, (line_str, _)) in raw_lines.into_iter().enumerate() {
                    let spans = per_line_spans
                        .get(idx)
                        .map(|line_spans| {
                            line_spans
                                .iter()
                                .filter(|s| {
                                    s.range.start < s.range.end
                                        && s.range.end <= line_str.len()
                                        && line_str.is_char_boundary(s.range.start)
                                        && line_str.is_char_boundary(s.range.end)
                                })
                                .cloned()
                                .map(CodeSpan::from)
                                .collect()
                        })
                        .unwrap_or_default();
                    lines.push(HighlightedLine {
                        text: line_str.to_owned(),
                        spans,
                    });
                }
                HighlightedCode {
                    lines,
                    theme_name: theme_name.to_owned(),
                    fg,
                    bg,
                    highlighted: true,
                }
            }
            Err(_) => {
                let lines = raw_lines
                    .into_iter()
                    .map(|(line, _)| HighlightedLine {
                        text: line.to_owned(),
                        spans: Vec::new(),
                    })
                    .collect();
                HighlightedCode {
                    lines,
                    theme_name: theme_name.to_owned(),
                    fg,
                    bg,
                    highlighted: false,
                }
            }
        }
    }
}

fn engine() -> &'static RwLock<ShikiEngine> {
    static ENGINE: OnceLock<RwLock<ShikiEngine>> = OnceLock::new();
    ENGINE.get_or_init(|| RwLock::new(ShikiEngine::new()))
}

#[derive(Clone, PartialEq, Eq, Hash)]
struct CodeCacheKey {
    dark: bool,
    language: String,
    code_len: usize,
    code_sha256: [u8; 32],
}

fn highlighted_code_bytes(code: &HighlightedCode) -> usize {
    let lines_bytes: usize = code
        .lines
        .iter()
        .map(|l| l.text.len() + l.spans.len() * std::mem::size_of::<CodeSpan>() + std::mem::size_of::<HighlightedLine>())
        .sum();
    std::mem::size_of::<HighlightedCode>() + code.theme_name.len() + lines_bytes + 64
}

crate::define_byte_cache! {
    cache: code_cache(CodeCacheKey, Arc<HighlightedCode>, CODE_CACHE_CAPACITY, CODE_CACHE_MAX_BYTES),
    stats: code_highlight_cache_stats,
    byte_stats: code_highlight_cache_byte_stats,
    clear: clear_code_highlight_cache,
}

/// Registers an additional or replacement TextMate grammar from JSON into the shared Shiki engine.
///
/// Clears the code-block highlight cache so subsequent renders pick up the newly registered grammar.
pub fn register_grammar_json(json: &str, aliases: &[&str]) -> Result<String, ShikiError> {
    let raw = parse_grammar_json(json)?;
    register_raw_grammar(raw, aliases)
}

/// Registers an additional or replacement [`RawGrammar`] into the shared Shiki engine.
pub fn register_raw_grammar(raw: RawGrammar, aliases: &[&str]) -> Result<String, ShikiError> {
    let canonical = engine().write().unwrap_or_else(|p| p.into_inner()).register_raw_grammar_inner(raw, aliases)?;
    clear_code_highlight_cache();
    Ok(canonical)
}

/// Registers a custom VS Code / TextMate theme JSON into the shared Shiki engine.
pub fn register_theme_json(json: &str) -> Result<String, ShikiError> {
    let raw = parse_theme_json(json)?;
    Ok(register_raw_theme(raw))
}

/// Registers a custom [`RawTheme`] into the shared Shiki engine.
pub fn register_raw_theme(raw: RawTheme) -> String {
    let name = engine().write().unwrap_or_else(|p| p.into_inner()).highlighter.load_theme(raw);
    clear_code_highlight_cache();
    name
}

/// Lists all canonical language names currently loaded in the shared Shiki engine.
pub fn loaded_languages() -> Vec<String> {
    engine().read().unwrap_or_else(|p| p.into_inner()).grammars.keys().cloned().collect()
}

fn code_cache_hash(code_len: usize, code_sha256: &[u8; 32], trimmed_lang: &str, dark: bool) -> u64 {
    let mut lang_hash: u64 = 0xcbf2_9ce4_8422_2325;
    for b in trimmed_lang.bytes() {
        lang_hash ^= u64::from(b.to_ascii_lowercase());
        lang_hash = lang_hash.wrapping_mul(0x0000_0100_0000_01b3);
    }
    digest_hash(code_len, code_sha256) ^ lang_hash.rotate_left(17) ^ u64::from(dark)
}

pub(crate) fn cached_highlight_code_arc(code: &str, language: Option<&str>, dark: bool) -> Option<Arc<HighlightedCode>> {
    let trimmed_lang = language.unwrap_or("").trim();
    let (code_len, code_sha256) = digest_key(code);
    let hash = code_cache_hash(code_len, &code_sha256, trimmed_lang, dark);
    code_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| {
        k.dark == dark && k.code_len == code_len && k.code_sha256 == code_sha256 && k.language.eq_ignore_ascii_case(trimmed_lang)
    })
}

pub(crate) fn insert_highlighted_code_cache(code: &str, language: Option<&str>, dark: bool, result: Arc<HighlightedCode>) {
    let trimmed_lang = language.unwrap_or("").trim();
    let (code_len, code_sha256) = digest_key(code);
    let hash = code_cache_hash(code_len, &code_sha256, trimmed_lang, dark);
    let weight = highlighted_code_bytes(&result) + trimmed_lang.len();
    let key = CodeCacheKey {
        dark,
        language: trimmed_lang.to_ascii_lowercase(),
        code_len,
        code_sha256,
    };
    code_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .insert_by(hash, key, result, weight, |k| {
            k.dark == dark && k.code_len == code_len && k.code_sha256 == code_sha256 && k.language.eq_ignore_ascii_case(trimmed_lang)
        });
}

pub(crate) fn highlight_code_arc(code: &str, language: Option<&str>, dark: bool) -> Arc<HighlightedCode> {
    let trimmed_lang = language.unwrap_or("").trim();
    let (code_len, code_sha256) = digest_key(code);
    let hash = code_cache_hash(code_len, &code_sha256, trimmed_lang, dark);
    if let Some(hit) = code_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| {
        k.dark == dark && k.code_len == code_len && k.code_sha256 == code_sha256 && k.language.eq_ignore_ascii_case(trimmed_lang)
    }) {
        return hit;
    }
    let result = Arc::new(engine().read().unwrap_or_else(|p| p.into_inner()).highlight_code(code, language, dark));
    insert_highlighted_code_cache(code, language, dark, Arc::clone(&result));
    result
}

/// Incremental `O(L)` line-frontier syntax highlighter for streaming code blocks.
///
/// Commits completed `\n`-terminated lines once and advances the TextMate [`StateStack`] frontier
/// forward without ever re-tokenizing earlier lines or writing intermediate prefixes into the
/// global LRU cache. On stream completion, [`Self::finish`] promotes the final `Arc<HighlightedCode>`
/// directly into the global cache with zero redundant tokenization.
pub struct IncrementalCodeHighlighter {
    language: Option<String>,
    dark: bool,
    grammar: Option<Arc<Grammar<OnigEngine>>>,
    theme: Arc<CompiledThemeCache>,
    committed_source: String,
    committed_lines: Vec<HighlightedLine>,
    frontier_state: StateStack,
    trailing_cache: Option<(String, HighlightedLine)>,
    total_lines_tokenized: usize,
}

impl IncrementalCodeHighlighter {
    pub fn new(language: Option<&str>, dark: bool) -> Self {
        let lang_owned = language.map(str::trim).filter(|s| !s.is_empty()).map(str::to_owned);
        let guard = engine().read().unwrap_or_else(|p| p.into_inner());
        let grammar = lang_owned.as_deref().and_then(|l| guard.resolve_grammar(l));
        let theme = if dark {
            Arc::clone(&guard.dark_compiled)
        } else {
            Arc::clone(&guard.light_compiled)
        };
        drop(guard);

        Self {
            language: lang_owned,
            dark,
            grammar,
            theme,
            committed_source: String::new(),
            committed_lines: Vec::new(),
            frontier_state: StateStack::initial(),
            trailing_cache: None,
            total_lines_tokenized: 0,
        }
    }

    /// Reconfigures language or theme mode, resetting line state only when they actually change.
    pub fn reconfigure(&mut self, language: Option<&str>, dark: bool) {
        let normalized = language.map(str::trim).filter(|s| !s.is_empty());
        if self.language.as_deref() == normalized && self.dark == dark {
            return;
        }
        *self = Self::new(normalized, dark);
    }

    /// Total number of individual lines tokenized across all streaming updates so far.
    pub fn total_lines_tokenized(&self) -> usize {
        self.total_lines_tokenized
    }

    /// Incrementally highlights `code`, tokenizing only newly appended lines past the committed frontier.
    /// Does not write to the global LRU cache.
    pub fn update(&mut self, code: &str) -> Arc<HighlightedCode> {
        self.update_with_tail_mode(code, true)
    }

    /// Incrementally highlights `code` while controlling whether the unfinished trailing line
    /// (not yet terminated by `\n`) is tokenized on this tick.
    ///
    /// During rapid burst arrival, passing `highlight_partial_tail = false` avoids re-running
    /// Oniguruma regexes multiple times on the same half-typed line while keeping every committed
    /// line 100% syntax-highlighted at `O(1)` per line.
    pub fn update_with_tail_mode(&mut self, code: &str, highlight_partial_tail: bool) -> Arc<HighlightedCode> {
        let normalized_owned;
        let text: &str = if code.contains('\r') {
            normalized_owned = code.replace("\r\n", "\n").replace('\r', "\n");
            &normalized_owned
        } else {
            code
        };

        // Reset only if the text stopped being an append-only extension of our committed prefix.
        if !text.starts_with(&self.committed_source) {
            self.committed_source.clear();
            self.committed_lines.clear();
            self.frontier_state = StateStack::initial();
            self.trailing_cache = None;
        }

        let rem = &text[self.committed_source.len()..];
        let mut consumed = 0usize;

        while let Some(rel_nl) = rem[consumed..].find('\n') {
            let line = &rem[consumed..consumed + rel_nl];
            let (hl_line, next_state) = self.tokenize_one_line(line, &self.frontier_state);
            self.committed_lines.push(hl_line);
            self.frontier_state = next_state;
            self.total_lines_tokenized += 1;
            consumed += rel_nl + 1;
        }

        if consumed > 0 {
            self.committed_source.push_str(&rem[..consumed]);
            self.trailing_cache = None;
        }

        let trailing = &rem[consumed..];
        let needs_empty_tail = trailing.is_empty() && (self.committed_lines.is_empty() || text.ends_with('\n'));
        let mut lines = Vec::with_capacity(self.committed_lines.len() + usize::from(!trailing.is_empty() || needs_empty_tail));
        lines.extend(self.committed_lines.iter().cloned());

        if !trailing.is_empty() {
            let hl_tail = if highlight_partial_tail {
                match &self.trailing_cache {
                    Some((cached_text, cached_line)) if cached_text == trailing => cached_line.clone(),
                    _ => {
                        let (hl_line, _) = self.tokenize_one_line(trailing, &self.frontier_state);
                        self.total_lines_tokenized += 1;
                        self.trailing_cache = Some((trailing.to_owned(), hl_line.clone()));
                        hl_line
                    }
                }
            } else {
                HighlightedLine {
                    text: trailing.to_owned(),
                    spans: Vec::new(),
                }
            };
            lines.push(hl_tail);
        } else if needs_empty_tail {
            lines.push(HighlightedLine {
                text: String::new(),
                spans: Vec::new(),
            });
        }

        Arc::new(HighlightedCode {
            lines,
            theme_name: self.theme.theme_name.clone(),
            fg: self.theme.fg,
            bg: self.theme.bg,
            highlighted: self.grammar.is_some(),
        })
    }

    /// Finalizes streaming highlighting and promotes the completed `Arc<HighlightedCode>` into
    /// the global LRU cache with zero duplicate tokenization.
    pub fn finish(&mut self, code: &str) -> Arc<HighlightedCode> {
        let result = self.update(code);
        insert_highlighted_code_cache(code, self.language.as_deref(), self.dark, Arc::clone(&result));
        result
    }

    fn tokenize_one_line(&self, line: &str, prev_state: &StateStack) -> (HighlightedLine, StateStack) {
        let Some(grammar) = &self.grammar else {
            return (
                HighlightedLine {
                    text: line.to_owned(),
                    spans: Vec::new(),
                },
                prev_state.clone(),
            );
        };
        let Ok(binary) = grammar.tokenize_line2_with_theme(line, Some(prev_state), &self.theme.theme, Some(LINE_TIME_LIMIT)) else {
            return (
                HighlightedLine {
                    text: line.to_owned(),
                    spans: Vec::new(),
                },
                prev_state.clone(),
            );
        };
        let token_count = binary.tokens.len() / 2;
        let mut spans = Vec::with_capacity(token_count);
        for j in 0..token_count {
            let start = binary.tokens[2 * j] as usize;
            let next_start = if j + 1 < token_count { binary.tokens[2 * j + 2] as usize } else { line.len() };
            if start >= next_start || start >= line.len() {
                continue;
            }
            let end = next_start.min(line.len());
            if !line.is_char_boundary(start) || !line.is_char_boundary(end) {
                continue;
            }
            let attrs = EncodedTokenAttributes(binary.tokens[2 * j + 1]);
            let fg = self.theme.colors.get(attrs.foreground() as usize).copied().flatten();
            spans.push(CodeSpan {
                range: start..end,
                fg,
                bg: None,
                font_style: attrs.font_style(),
            });
        }
        (HighlightedLine { text: line.to_owned(), spans }, binary.rule_stack)
    }
}

/// Looks up a previously highlighted code block in the LRU cache without running tokenization.
pub fn cached_highlight_code(code: &str, language: Option<&str>, dark: bool) -> Option<HighlightedCode> {
    cached_highlight_code_arc(code, language, dark).map(|arc| (*arc).clone())
}

/// Highlights `code` in `language` using VibeValley's warm light or dark Shiki theme (LRU-cached).
pub fn highlight_code(code: &str, language: Option<&str>, dark: bool) -> HighlightedCode {
    (*highlight_code_arc(code, language, dark)).clone()
}

/// Resolves the innermost TextMate scope stack into an `nsh_base::editor::EditorToken`.
pub fn editor_token_from_scopes(scopes: &[String]) -> Option<EditorToken> {
    scopes.iter().rev().find_map(|scope| EditorToken::from_scope(scope))
}

/// One tokenized byte range on a line, carrying its TextMate scope stack from outermost to innermost.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ScopedSpan {
    pub range: Range<usize>,
    pub scopes: Vec<String>,
}

/// Tokenizes `code` line-by-line in `language` (propagating TextMate state across lines)
/// and returns theme-independent scope stacks per line.
pub fn tokenize_scopes(code: &str, language: &str) -> Vec<Vec<ScopedSpan>> {
    let (grammar, theme) = {
        let guard = engine().read().unwrap_or_else(|p| p.into_inner());
        (guard.resolve_grammar(language), Arc::clone(&guard.editor_theme))
    };
    let Some(grammar) = grammar else {
        return Vec::new();
    };
    let mut state: Option<StateStack> = None;
    let mut out = Vec::new();
    for (line, _) in split_lines(code) {
        let Ok(res) = grammar.tokenize_line_with_theme(line, state.as_ref(), &theme, Some(LINE_TIME_LIMIT)) else {
            out.push(Vec::new());
            continue;
        };
        let content_len = line.len();
        let mut spans = Vec::with_capacity(res.tokens.len());
        for tok in res.tokens {
            let start = tok.start_index.min(content_len);
            let end = tok.end_index.min(content_len);
            if start >= end || !line.is_char_boundary(start) || !line.is_char_boundary(end) {
                continue;
            }
            spans.push(ScopedSpan {
                range: start..end,
                scopes: tok.scopes,
            });
        }
        out.push(spans);
        state = Some(res.rule_stack);
    }
    out
}

#[derive(Default)]
struct LineRecord {
    /// Byte length of this line including trailing `\n` (if present).
    len: usize,
    /// Whether this line has been tokenized since the last edit affecting it.
    done: bool,
    /// Saved `StateStack` at the start of this line (always present on line 0 and checkpoints).
    start: Option<StateStack>,
}

/// Incremental line-by-line [`EditorHighlighter`] backed by `vibevalley-shiki` and `vibevalley-onig`.
///
/// Works on `<Editor>` and `<DiffView>` off the engine thread with zero `syntect`/`onig_sys` dependency.
pub struct ShikiEditorHighlighter {
    grammar: Option<Arc<Grammar<OnigEngine>>>,
    theme: Arc<Theme>,
    lines: Vec<LineRecord>,
    parsed: usize,
    offset: usize,
    state: Option<StateStack>,
    line_buf: String,
}

impl ShikiEditorHighlighter {
    /// Builds an incremental editor highlighter for `language` (canonical name, alias, or extension).
    pub fn for_language(language: &str) -> Self {
        let guard = engine().read().unwrap_or_else(|p| p.into_inner());
        let grammar = guard.resolve_grammar(language);
        let theme = Arc::clone(&guard.editor_theme);
        drop(guard);

        let lines = vec![LineRecord {
            len: 0,
            done: false,
            start: Some(StateStack::initial()),
        }];

        Self {
            grammar,
            theme,
            lines,
            parsed: 0,
            offset: 0,
            state: None,
            line_buf: String::new(),
        }
    }

    /// Returns whether a TextMate grammar was resolved for this highlighter.
    pub fn has_grammar(&self) -> bool {
        self.grammar.is_some()
    }

    /// Tokenizes a single line (without trailing `\n`) into `(byte_range, EditorToken)` spans
    /// and returns the resulting end-of-line [`StateStack`].
    pub fn tokenize_single_line(&self, line_without_newline: &str, prev_state: Option<&StateStack>) -> (Vec<(Range<usize>, EditorToken)>, StateStack) {
        let Some(grammar) = &self.grammar else {
            return (Vec::new(), prev_state.cloned().unwrap_or_else(StateStack::initial));
        };
        let Ok(res) = grammar.tokenize_line_with_theme(line_without_newline, prev_state, &self.theme, Some(LINE_TIME_LIMIT)) else {
            return (Vec::new(), prev_state.cloned().unwrap_or_else(StateStack::initial));
        };
        let content_len = line_without_newline.len();
        let mut out = Vec::with_capacity(res.tokens.len());
        for tok in res.tokens {
            let start = tok.start_index.min(content_len);
            let end = tok.end_index.min(content_len);
            if start >= end || !line_without_newline.is_char_boundary(start) || !line_without_newline.is_char_boundary(end) {
                continue;
            }
            if let Some(kind) = editor_token_from_scopes(&tok.scopes) {
                out.push((start..end, kind));
            }
        }
        (out, res.rule_stack)
    }

    /// Tokenizes an entire multi-line string sequentially, propagating TextMate [`StateStack`]
    /// across lines (e.g. multi-line block comments and raw strings).
    pub fn tokenize_document(&self, text: &str) -> Vec<Vec<(Range<usize>, EditorToken)>> {
        let mut state: Option<StateStack> = None;
        let mut out = Vec::new();
        for (line, _) in split_lines(text) {
            let (tokens, next_state) = self.tokenize_single_line(line, state.as_ref());
            out.push(tokens);
            state = Some(next_state);
        }
        out
    }

    fn current(&self, last_line: usize) -> bool {
        self.parsed > last_line || self.parsed >= self.lines.len()
    }

    fn apply_line_edit(&mut self, first: usize, old_count: usize, new_count: usize) {
        if first >= self.lines.len() {
            return;
        }
        if self.parsed > first {
            let mut at = first;
            while at > 0 && self.lines[at].start.is_none() {
                at -= 1;
            }
            self.offset = if self.parsed - at < at {
                self.offset.saturating_sub(self.lines[at..self.parsed].iter().map(|l| l.len).sum::<usize>())
            } else {
                self.lines[..at].iter().map(|l| l.len).sum()
            };
            self.parsed = at;
            self.state = None;
        }

        let preserved_start = self.lines[first].start.take();
        let clamped_old = old_count.min(self.lines.len().saturating_sub(first));
        self.lines.splice(first..first + clamped_old, (0..new_count).map(|_| LineRecord::default()));
        if self.lines.len() == first {
            self.lines.push(LineRecord::default());
        }
        let line = &mut self.lines[first];
        line.start = preserved_start.or_else(|| (first == 0).then(StateStack::initial));
        line.done = false;
    }
}

impl EditorHighlighter for ShikiEditorHighlighter {
    fn edited(&mut self, edit: &EditorTextEdit) {
        self.apply_line_edit(edit.first_line, edit.old_line_count, edit.new_line_count);
    }

    fn highlight(&mut self, text: &EditorText, last_line: usize, budget: Duration, tokens: &mut EditorTokens) -> bool {
        if self.grammar.is_none() {
            return true;
        }
        let started = Instant::now();
        while self.parsed < self.lines.len() && self.parsed <= last_line {
            if self.offset > text.len() {
                self.lines.truncate(self.parsed.max(1));
                self.parsed = self.parsed.min(self.lines.len().saturating_sub(1));
                break;
            }
            let index = self.parsed;
            let has_newline = text.read_line(self.offset, &mut self.line_buf);
            let raw_len = self.line_buf.len();
            let content_len = raw_len.saturating_sub(usize::from(has_newline));
            let content = &self.line_buf[..content_len];

            let prev_state = match self.state.take() {
                Some(st) => st,
                None => self.lines[index].start.clone().unwrap_or_else(StateStack::initial),
            };
            let (line_tokens, next_state) = self.tokenize_single_line(content, Some(&prev_state));
            tokens.line(index, line_tokens);

            let record = &mut self.lines[index];
            record.done = true;
            record.len = raw_len;
            self.parsed = index + 1;
            self.offset += raw_len;

            if !has_newline {
                self.lines.truncate(index + 1);
                break;
            }

            let next = index + 1;
            if next == self.lines.len() {
                self.lines.push(LineRecord::default());
            }
            let next_record = &mut self.lines[next];
            if next_record.done && next_record.start.as_ref() == Some(&next_state) {
                while self.lines.get(self.parsed).is_some_and(|l| l.done) {
                    self.offset += self.lines[self.parsed].len;
                    self.parsed += 1;
                }
                if self.parsed < self.lines.len() {
                    while self.parsed > 0 && self.lines[self.parsed].start.is_none() {
                        self.parsed -= 1;
                        self.offset = self.offset.saturating_sub(self.lines[self.parsed].len);
                    }
                }
            } else {
                if next_record.start.is_some() || next.is_multiple_of(CHECKPOINT_INTERVAL) {
                    next_record.start = Some(next_state.clone());
                }
                self.state = Some(next_state);
            }

            if started.elapsed() >= budget {
                break;
            }
        }
        self.current(last_line)
    }

    fn frontier(&self) -> usize {
        self.parsed
    }

    fn guess(&mut self, text: &EditorText, first_line: usize, offset: usize, last_line: usize, tokens: &mut EditorTokens) -> bool {
        if self.grammar.is_none() {
            return false;
        }
        let mut state = StateStack::initial();
        let mut cursor = offset;
        for index in first_line..=last_line {
            if cursor > text.len() {
                break;
            }
            let has_newline = text.read_line(cursor, &mut self.line_buf);
            let raw_len = self.line_buf.len();
            let content_len = raw_len.saturating_sub(usize::from(has_newline));
            let content = &self.line_buf[..content_len];
            let (line_tokens, next_state) = self.tokenize_single_line(content, Some(&state));
            tokens.line(index, line_tokens);
            state = next_state;
            cursor += raw_len;
            if !has_newline {
                break;
            }
        }
        true
    }
}

/// Registers VibeValley's pure-Rust Shiki highlighters and custom languages into the current
/// `nsh` engine (`nsh_base::editor::register_language` + `register_highlighter`).
///
/// Called automatically by [`crate::registry`]'s `.setup(...)` hook when mounted in `apps/mac`
/// or in any `nsh_core::Core`.
pub fn register_shiki_editor_highlighters() {
    register_language(&MERMAID_LANGUAGE);

    for bundled in BUNDLED_GRAMMARS {
        let canonical = bundled.canonical;
        for &editor_name in bundled.editor_names {
            register_highlighter(editor_name, move || Box::new(ShikiEditorHighlighter::for_language(canonical)));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn block_on_without_tokio<F: std::future::Future>(future: F) -> F::Output {
        use std::pin::pin;
        use std::task::{Context, Poll, Wake, Waker};

        struct ThreadUnparker(std::thread::Thread);

        impl Wake for ThreadUnparker {
            fn wake(self: Arc<Self>) {
                self.0.unpark();
            }

            fn wake_by_ref(self: &Arc<Self>) {
                self.0.unpark();
            }
        }

        let waker = Waker::from(Arc::new(ThreadUnparker(std::thread::current())));
        let mut cx = Context::from_waker(&waker);
        let mut fut = pin!(future);

        loop {
            match fut.as_mut().poll(&mut cx) {
                Poll::Ready(out) => return out,
                Poll::Pending => std::thread::park(),
            }
        }
    }

    #[test]
    fn run_offloaded_executes_on_worker_thread_outside_tokio_runtime() {
        assert!(
            tokio::runtime::Handle::try_current().is_err(),
            "test must run outside any ambient Tokio runtime"
        );
        let caller_thread = std::thread::current().id();

        let (worker_thread, worker_name, highlighted) = block_on_without_tokio(run_offloaded(move || {
            let current = std::thread::current();
            let highlighted = highlight_code("pub fn offload_ok() -> u8 { 1 }", Some("rust"), false);
            (current.id(), current.name().map(str::to_owned), highlighted)
        }));

        assert_ne!(worker_thread, caller_thread, "run_offloaded must execute on a background thread");
        assert_eq!(worker_name.as_deref(), Some("vv-rich-offload"));
        assert!(highlighted.highlighted);
        assert_eq!(highlighted.lines.len(), 1);
    }

    #[test]
    fn run_offloaded_recovers_worker_pool_after_task_panic() {
        assert!(tokio::runtime::Handle::try_current().is_err());

        let panicked = std::panic::catch_unwind(|| {
            block_on_without_tokio(run_offloaded(|| -> usize {
                panic!("simulated worker panic");
            }))
        });
        assert!(panicked.is_err(), "panic in offloaded closure should propagate to caller");

        let caller_thread = std::thread::current().id();
        for i in 0..4 {
            let (worker_thread, val) = block_on_without_tokio(run_offloaded(move || (std::thread::current().id(), i * 2)));
            assert_ne!(worker_thread, caller_thread);
            assert_eq!(val, i * 2);
        }
    }

    #[test]
    fn code_highlight_cache_tracks_byte_budget_and_hits_without_cloning_source() {
        let sample = "pub fn byte_budget_probe() -> usize { 42 }\n".repeat(4);
        let first = highlight_code(&sample, Some("rust"), true);
        assert!(first.highlighted);

        let stats = code_highlight_cache_byte_stats();
        assert!(stats.current_bytes > 0);
        assert!(stats.current_bytes <= CODE_CACHE_MAX_BYTES);
        assert_eq!(stats.max_bytes, CODE_CACHE_MAX_BYTES);

        let cached = cached_highlight_code(&sample, Some("rust"), true).expect("cached hit");
        assert_eq!(cached, first);
    }

    #[test]
    fn incremental_code_highlighter_propagates_multiline_state_and_matches_full_highlight() {
        let code = "/* multi-line\n   block comment */\npub fn add(a: i32, b: i32) -> i32 {\n    a + b\n}\n";
        let mut inc = IncrementalCodeHighlighter::new(Some("rust"), false);

        for chunk_end in [10, 14, 30, 36, 55, code.len()] {
            let _ = inc.update(&code[..chunk_end]);
        }
        let streamed = inc.update(code);
        let full = highlight_code(code, Some("rust"), false);

        assert!(streamed.highlighted);
        assert_eq!(streamed.lines.len(), full.lines.len());
        for (idx, (a, b)) in streamed.lines.iter().zip(full.lines.iter()).enumerate() {
            assert_eq!(a.text, b.text, "line {idx} text mismatch");
            assert_eq!(a.spans, b.spans, "line {idx} spans mismatch (multiline state lost)");
        }
        assert!(
            inc.total_lines_tokenized() <= 10,
            "expected near-linear tokenized line count, got {}",
            inc.total_lines_tokenized()
        );
    }
}
