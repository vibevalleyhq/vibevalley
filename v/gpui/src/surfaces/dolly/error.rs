//! Typed error for the Dolly Studio GPUI surface (`v_gpui::dolly`).

use std::error::Error;
use std::fmt;
use std::io;

use v_dolly::DollyError;

/// Typed errors produced by the Dolly Studio GPUI surface, playback engine, media decoders, and
/// `dolly.*` RPC host handlers.
#[derive(Debug)]
pub enum DollySurfaceError {
    /// Underlying `v-dolly` engine, project, or runtime error.
    Dolly(DollyError),
    /// Image decode or PNG encoding/save error with context.
    Image { context: String, source: image::ImageError },
    /// Local filesystem or OS subprocess I/O error with context.
    Io { context: String, source: io::Error },
    /// JSON serialization or deserialization error with context.
    Json { context: String, source: serde_json::Error },
    /// Preview audio player initialization failure.
    Audio(String),
    /// Invalid frame or poster pixel dimensions or buffer layout.
    Frame(String),
    /// Playback state, timeline argument, or environment error.
    Playback(String),
    /// Missing or invalid `dolly.*` host RPC request argument or command exit status.
    Host(String),
}

impl DollySurfaceError {
    /// Wraps an [`image::ImageError`] with operation context.
    pub fn image(context: impl Into<String>, source: image::ImageError) -> Self {
        Self::Image {
            context: context.into(),
            source,
        }
    }

    /// Wraps an [`io::Error`] with operation context.
    pub fn io(context: impl Into<String>, source: io::Error) -> Self {
        Self::Io {
            context: context.into(),
            source,
        }
    }

    /// Wraps a [`serde_json::Error`] with operation context.
    pub fn json(context: impl Into<String>, source: serde_json::Error) -> Self {
        Self::Json {
            context: context.into(),
            source,
        }
    }
}

impl fmt::Display for DollySurfaceError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Dolly(err) => fmt::Display::fmt(err, f),
            Self::Image { context, source } => write!(f, "{context}: {source}"),
            Self::Io { context, source } => write!(f, "{context}: {source}"),
            Self::Json { context, source } => write!(f, "{context}: {source}"),
            Self::Audio(msg) | Self::Frame(msg) | Self::Playback(msg) | Self::Host(msg) => f.write_str(msg),
        }
    }
}

impl Error for DollySurfaceError {
    fn source(&self) -> Option<&(dyn Error + 'static)> {
        match self {
            Self::Dolly(err) => Some(err),
            Self::Image { source, .. } => Some(source),
            Self::Io { source, .. } => Some(source),
            Self::Json { source, .. } => Some(source),
            Self::Audio(_) | Self::Frame(_) | Self::Playback(_) | Self::Host(_) => None,
        }
    }
}

impl From<DollyError> for DollySurfaceError {
    fn from(err: DollyError) -> Self {
        Self::Dolly(err)
    }
}
