//! Unified typed error for `v-dolly` (poster, QuickJS runtime, project I/O, native Metal C ABI
//! engine, frame scheduler, and video decode broker).

use std::error::Error;
use std::ffi::NulError;
use std::fmt;
use std::io;
use std::sync::Arc;

/// Unified domain error returned across `v-dolly`.
#[derive(Debug, Clone)]
pub enum DollyError {
    /// Dolly scene source string is empty.
    EmptySource,
    /// A 3D/Metal-only construct was rejected by the 2D + SVG poster subset validator.
    Unsupported3dOrMetal(String),
    /// Invalid declarative Dolly 2D scene specification.
    InvalidSpec(String),
    /// Invalid embedded SVG markup inside a Dolly scene.
    InvalidSvg(String),
    /// Filesystem or OS I/O error with operation context.
    Io { context: Option<String>, source: Arc<io::Error> },
    /// JSON serialization or deserialization error with operation context.
    Json { context: Option<String>, source: Arc<serde_json::Error> },
    /// Interior NUL byte encountered while preparing a C ABI string.
    NulByte { context: String, source: NulError },
    /// Audio encoding or DSP graph error from `v-audio`.
    Audio(Arc<v_audio::AudioError>),
    /// QuickJS-JIT runtime initialization or binding failure.
    QuickJs { context: Option<&'static str>, detail: String },
    /// JavaScript scene evaluation error or invalid return value.
    Script(String),
    /// Native `libDollyEngine.dylib` checkout was not found.
    EngineNotFound(String),
    /// Dynamic library resolution, `dlopen`, or `dlsym` failure.
    DylibLoad(String),
    /// In-process native Metal `DollyEngine` bridge error.
    Engine(String),
    /// Local project directory validation or confinement error.
    Project(String),
    /// Multi-worker [`crate::core::frame_order::FrameOrder`] failure or stop signal.
    FrameOrder(String),
    /// Video decode broker or decoder stream failure.
    Video(String),
}

impl DollyError {
    /// Wraps a [`std::io::Error`] with human-readable operation context.
    pub fn io(context: impl Into<String>, source: io::Error) -> Self {
        Self::Io {
            context: Some(context.into()),
            source: Arc::new(source),
        }
    }

    /// Wraps a [`serde_json::Error`] with human-readable operation context.
    pub fn json(context: impl Into<String>, source: serde_json::Error) -> Self {
        Self::Json {
            context: Some(context.into()),
            source: Arc::new(source),
        }
    }

    /// Wraps a [`std::ffi::NulError`] with human-readable operation context.
    pub fn nul(context: impl Into<String>, source: NulError) -> Self {
        Self::NulByte {
            context: context.into(),
            source,
        }
    }

    /// Wraps an [`rquickjs::Error`] with static initialization context.
    pub fn quickjs(context: &'static str, err: rquickjs::Error) -> Self {
        Self::QuickJs {
            context: Some(context),
            detail: err.to_string(),
        }
    }
}

impl fmt::Display for DollyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptySource => f.write_str("dolly scene source is empty"),
            Self::Unsupported3dOrMetal(tok) => {
                write!(f, "only 2D + SVG subset is supported; 3D/Metal construct `{tok}` is blocked")
            }
            Self::InvalidSpec(msg) => write!(f, "invalid dolly 2D scene spec: {msg}"),
            Self::InvalidSvg(msg) => write!(f, "invalid embedded SVG in dolly scene: {msg}"),
            Self::Io { context: Some(ctx), source } => write!(f, "{ctx}: {source}"),
            Self::Io { context: None, source } => fmt::Display::fmt(source, f),
            Self::Json { context: Some(ctx), source } => write!(f, "{ctx}: {source}"),
            Self::Json { context: None, source } => fmt::Display::fmt(source, f),
            Self::NulByte { context, source } => write!(f, "{context}: {source}"),
            Self::Audio(err) => fmt::Display::fmt(err, f),
            Self::QuickJs { context: Some(ctx), detail } => write!(f, "{ctx}: {detail}"),
            Self::QuickJs { context: None, detail } => f.write_str(detail),
            Self::Script(msg)
            | Self::EngineNotFound(msg)
            | Self::DylibLoad(msg)
            | Self::Engine(msg)
            | Self::Project(msg)
            | Self::FrameOrder(msg)
            | Self::Video(msg) => f.write_str(msg),
        }
    }
}

impl Error for DollyError {
    fn source(&self) -> Option<&(dyn Error + 'static)> {
        match self {
            Self::Io { source, .. } => Some(source.as_ref()),
            Self::Json { source, .. } => Some(source.as_ref()),
            Self::NulByte { source, .. } => Some(source),
            Self::Audio(source) => Some(source.as_ref()),
            Self::EmptySource
            | Self::Unsupported3dOrMetal(_)
            | Self::InvalidSpec(_)
            | Self::InvalidSvg(_)
            | Self::QuickJs { .. }
            | Self::Script(_)
            | Self::EngineNotFound(_)
            | Self::DylibLoad(_)
            | Self::Engine(_)
            | Self::Project(_)
            | Self::FrameOrder(_)
            | Self::Video(_) => None,
        }
    }
}

impl From<io::Error> for DollyError {
    fn from(source: io::Error) -> Self {
        Self::Io {
            context: None,
            source: Arc::new(source),
        }
    }
}

impl From<serde_json::Error> for DollyError {
    fn from(source: serde_json::Error) -> Self {
        Self::Json {
            context: None,
            source: Arc::new(source),
        }
    }
}

impl From<v_audio::AudioError> for DollyError {
    fn from(source: v_audio::AudioError) -> Self {
        Self::Audio(Arc::new(source))
    }
}

impl From<rquickjs::Error> for DollyError {
    fn from(err: rquickjs::Error) -> Self {
        Self::QuickJs {
            context: None,
            detail: err.to_string(),
        }
    }
}

impl From<roxmltree::Error> for DollyError {
    fn from(err: roxmltree::Error) -> Self {
        Self::InvalidSvg(err.to_string())
    }
}
