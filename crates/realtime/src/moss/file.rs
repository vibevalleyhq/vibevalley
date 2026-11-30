//! Hosted files (`/files`): inputs for transcription and MOSS Live sandbox delegation.

use std::io::Read;

use serde::Deserialize;

use super::error::Limit;

/// Upload cap MOSS documents (512 MB), counted in decimal bytes to stay under it.
pub const FILE_BYTES: usize = 512_000_000;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FilePurpose {
    Audio,
    Image,
    Video,
}

impl FilePurpose {
    pub(crate) fn as_str(self) -> &'static str {
        match self {
            Self::Audio => "audio",
            Self::Image => "image",
            Self::Video => "video",
        }
    }
}

/// Streams `body`; `size` is checked before sending and against MOSS's answer.
pub struct Upload {
    pub body: Box<dyn Read + Send>,
    pub size: u64,
    pub filename: String,
    pub purpose: FilePurpose,
}

impl Upload {
    pub(crate) fn check(&self) -> Result<(), Limit> {
        Limit::count("upload bytes", usize::try_from(self.size).unwrap_or(usize::MAX), 1, FILE_BYTES)?;
        Limit::chars("upload file name", &self.filename, 1, 256)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum FileStatus {
    Processed,
    Active,
    Failed,
    #[default]
    #[serde(other)]
    Unknown,
}

impl FileStatus {
    pub fn ready(self) -> bool {
        matches!(self, Self::Processed | Self::Active)
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct File {
    pub id: String,
    #[serde(default)]
    pub bytes: u64,
    #[serde(default)]
    pub filename: String,
    #[serde(default)]
    pub purpose: String,
    #[serde(default)]
    pub status: FileStatus,
    #[serde(default)]
    pub created_at: i64,
}

#[derive(Deserialize)]
pub(crate) struct Deleted {
    pub id: String,
    pub deleted: bool,
}

/// Ids go into the request path.
pub(crate) fn file_id_ok(id: &str) -> bool {
    !id.is_empty() && id.len() <= 256 && id != "." && id != ".." && !id.chars().any(|c| c.is_whitespace() || c.is_control() || "/\\?#%".contains(c))
}
