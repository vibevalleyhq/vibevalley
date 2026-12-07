//! Pure VT state machine & terminal semantics (`v-term-vt`):
//! - Immutable viewport [`Snapshot`], [`Row`], [`Run`], [`CellStyle`], [`Theme`]
//! - [`engine::TermEngine`] wrapping `alacritty_terminal::Term`
//! - [`screen::Builder`] grid-to-snapshot projector
//! - [`input::Input`] key/mouse/paste ANSI encoder
//! - [`selection::SelectionState`] cell/word/line selection engine
//! - [`osc::OscScanner`] OSC 7 CWD & OSC 133 command-block mark scanner
//! - [`links`] URL, file:line, and OSC 8 hyperlink detection
//! - [`status`] and [`title`] terminal activity, coding-agent, and OSC title heuristics
//!
//! Zero OS PTY, process spawning, or `libc` dependencies.

pub mod engine;
pub mod input;
pub mod links;
pub mod osc;
pub mod screen;
pub mod selection;
pub mod status;
pub mod title;

use std::path::PathBuf;
use std::sync::Arc;

pub use links::{LinkMatch, LinkResolveContext, LinkSpan, LinkTarget, link_at, link_at_rows, link_at_rows_with, link_at_with};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct TermSize {
    pub cols: u16,
    pub rows: u16,
    pub cell_width_px: u16,
    pub cell_height_px: u16,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, serde::Serialize, serde::Deserialize)]
pub struct Rgb(pub u8, pub u8, pub u8);

/// Colors the backend resolves palette indices and defaults against.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct Theme {
    pub foreground: Rgb,
    pub background: Rgb,
    pub cursor: Rgb,
    pub selection: Rgb,
    /// The 16 ANSI colors.
    pub ansi: [Rgb; 16],
}

/// All colors are already resolved to RGB; `inverse` is already applied.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CellStyle {
    pub fg: Rgb,
    /// `None` = theme background (lets the view skip painting it).
    pub bg: Option<Rgb>,
    pub bold: bool,
    pub italic: bool,
    pub dim: bool,
    pub underline: bool,
    pub strikethrough: bool,
}

/// A run of consecutive cells sharing one style. `text` holds the graphemes;
/// `cols` is the number of grid columns the run covers (wide chars count 2).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Run {
    pub start_col: u16,
    pub cols: u16,
    pub text: String,
    pub style: CellStyle,
    pub hyperlink: Option<Arc<str>>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Row {
    pub runs: Vec<Run>,
    /// True when this row soft-wraps into the next one.
    pub wrapped: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CursorShape {
    Block,
    Bar,
    Underline,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Cursor {
    pub col: u16,
    pub row: u16,
    pub visible: bool,
    pub shape: CursorShape,
    pub blinking: bool,
}

/// A point in the visible viewport.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub struct Point {
    pub row: u16,
    pub col: u16,
}

/// Immutable picture of the visible viewport. Rows are `Arc`ed so unchanged
/// rows are shared between consecutive snapshots.
#[derive(Debug, Clone)]
pub struct Snapshot {
    /// Increases every time the visible content changes.
    pub seq: u64,
    pub size: TermSize,
    pub rows: Vec<Arc<Row>>,
    pub cursor: Cursor,
    pub title: Option<String>,
    /// Lines scrolled up from the bottom (0 = following output).
    pub scroll_offset: usize,
    pub scrollback_len: usize,
    /// Normalized so `start <= end`, in viewport coordinates.
    pub selection: Option<(Point, Point)>,
    pub alt_screen: bool,
    /// The running program asked for mouse events.
    pub mouse_reporting: bool,
    /// On the alternate screen with alternate scroll on (DEC 1007) and no
    /// mouse reporting: the wheel should send cursor Up/Down keys.
    pub alternate_scroll: bool,
}

/// One shell command delimited by OSC 133 shell-integration marks.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CommandBlock {
    pub id: u64,
    pub command: String,
    pub exit_code: Option<i32>,
    pub duration_ms: Option<u64>,
}

#[derive(Debug, Clone)]
pub enum TermEvent {
    /// A newer snapshot is available. Coalesced: at most one pending.
    Dirty,
    TitleChanged(String),
    CwdChanged(PathBuf),
    Bell,
    CommandStarted(CommandBlock),
    CommandFinished(CommandBlock),
    Exited {
        code: Option<i32>,
    },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct Mods {
    pub shift: bool,
    pub ctrl: bool,
    pub alt: bool,
    pub cmd: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Key {
    /// A printable key; the string is the unmodified character.
    Char(String),
    Enter,
    Tab,
    Backspace,
    Escape,
    Delete,
    Insert,
    Up,
    Down,
    Left,
    Right,
    Home,
    End,
    PageUp,
    PageDown,
    F(u8),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct KeyInput {
    pub key: Key,
    pub mods: Mods,
    /// Text the platform produced for this key press, if any.
    pub text: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum MouseButton {
    Left,
    Middle,
    Right,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum MouseKind {
    Press(MouseButton),
    Release(MouseButton),
    Move,
    /// Positive = up.
    Wheel {
        lines: i32,
    },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct MouseInput {
    pub kind: MouseKind,
    pub at: Point,
    pub mods: Mods,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SelectionMode {
    Cell,
    Word,
    Line,
}
