//! Typed errors for `v-pixel`.

use std::fmt;

/// Typed error returned by `v-pixel` operations.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DioramaError {
    InvalidViewport { width: u32, height: u32 },
    InvalidPlotIndex { index: usize, count: usize },
}

impl fmt::Display for DioramaError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidViewport { width, height } => write!(f, "invalid diorama viewport dimensions: {width}x{height}"),
            Self::InvalidPlotIndex { index, count } => write!(f, "plot index {index} out of bounds (count {count})"),
        }
    }
}

impl std::error::Error for DioramaError {}
