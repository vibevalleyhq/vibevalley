use std::error::Error;
use std::fmt;
use std::io;
use std::num::{ParseFloatError, ParseIntError};
use std::path::PathBuf;
use std::str::Utf8Error;

/// Typed error for WAV encoding/writing and multi-stem project sound parsing & rendering.
#[derive(Debug)]
pub enum AudioError {
    /// Generic I/O failure.
    Io(io::Error),
    /// Failed to write the 44-byte RIFF/WAVE header.
    WavHeaderWrite(io::Error),
    /// WAV header field overflow or 4 GiB RIFF limit exceeded.
    WavLimit(&'static str),
    /// Failed while creating or writing a WAV file at `path`.
    WriteFile { path: PathBuf, source: io::Error },
    /// Failed while writing a WAV header to `path`.
    WriteFileHeader { path: PathBuf, source: Box<AudioError> },
    /// Failed while flushing a WAV file at `path`.
    FlushFile { path: PathBuf, source: io::Error },
    /// Failed to create an output directory for sound rendering.
    CreateDir { path: PathBuf, source: io::Error },
    /// Missing drawn events stereo source buffer.
    MissingDrawnEvents,
    /// Missing drawn clip stereo source buffer for draw index.
    MissingDrawnClip(i64),
    /// Missing file stereo source buffer for `src`.
    MissingSourceFile(String),
    /// Project sound spec declared no clips or events to render.
    EmptyProjectSound,
    /// A background stem writer thread panicked.
    StemWriterPanicked,
    /// Invalid UTF-8 encountered while parsing JSON.
    InvalidUtf8 { context: &'static str, source: Utf8Error },
    /// Invalid hexadecimal digits in a `\uXXXX` escape sequence.
    InvalidHex { text: String, source: ParseIntError },
    /// Invalid JSON numeric literal.
    InvalidNumber { text: String, source: ParseFloatError },
    /// Invalid JSON syntax while parsing a `ProjectSoundSpec`.
    JsonSyntax(String),
    /// Invalid or missing field in a `ProjectSoundSpec`.
    InvalidSpec(String),
}

impl fmt::Display for AudioError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Io(err) => write!(f, "{err}"),
            Self::WavHeaderWrite(err) => write!(f, "failed to write WAV header: {err}"),
            Self::WavLimit(msg) => f.write_str(msg),
            Self::WriteFile { path, source } => write!(f, "sound: cannot write {}: {source}", path.display()),
            Self::WriteFileHeader { path, source } => write!(f, "sound: {}: {source}", path.display()),
            Self::FlushFile { path, source } => write!(f, "sound: cannot flush {}: {source}", path.display()),
            Self::CreateDir { path, source } => write!(f, "sound: cannot create {}: {source}", path.display()),
            Self::MissingDrawnEvents => f.write_str("sound: missing drawn events buffer"),
            Self::MissingDrawnClip(idx) => write!(f, "sound: missing drawn clip buffer {idx}"),
            Self::MissingSourceFile(src) => write!(f, "sound: no file {src}"),
            Self::EmptyProjectSound => f.write_str("sound: the project declares a sound with nothing in it"),
            Self::StemWriterPanicked => f.write_str("sound: stem writer thread panicked"),
            Self::InvalidUtf8 { context, .. } => write!(f, "invalid UTF-8 in {context}"),
            Self::InvalidHex { text, .. } => write!(f, "invalid hex in \\u{text}"),
            Self::InvalidNumber { text, .. } => write!(f, "invalid JSON number '{text}'"),
            Self::JsonSyntax(msg) | Self::InvalidSpec(msg) => f.write_str(msg),
        }
    }
}

impl Error for AudioError {
    fn source(&self) -> Option<&(dyn Error + 'static)> {
        match self {
            Self::Io(err)
            | Self::WavHeaderWrite(err)
            | Self::WriteFile { source: err, .. }
            | Self::FlushFile { source: err, .. }
            | Self::CreateDir { source: err, .. } => Some(err),
            Self::WriteFileHeader { source, .. } => Some(source.as_ref()),
            Self::InvalidUtf8 { source, .. } => Some(source),
            Self::InvalidHex { source, .. } => Some(source),
            Self::InvalidNumber { source, .. } => Some(source),
            Self::WavLimit(_)
            | Self::MissingDrawnEvents
            | Self::MissingDrawnClip(_)
            | Self::MissingSourceFile(_)
            | Self::EmptyProjectSound
            | Self::StemWriterPanicked
            | Self::JsonSyntax(_)
            | Self::InvalidSpec(_) => None,
        }
    }
}

impl From<io::Error> for AudioError {
    fn from(err: io::Error) -> Self {
        Self::Io(err)
    }
}
