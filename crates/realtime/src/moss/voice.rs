//! Voices: the account's list (`GET /audio/voices`) and cloning one from a sample (`POST /audio/voices`).

use serde::Deserialize;

use super::error::Limit;

pub const PAGE_MAX: u32 = 150;
pub const SAMPLE_BYTES: usize = 10 * 1024 * 1024;

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Voice {
    /// Use as `voice_id` in synthesis and as `voice_name` in MOSS Live `change_voice`.
    pub id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub created_at: i64,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VoicePage {
    pub voices: Vec<Voice>,
    pub has_more: bool,
    /// Pass as [`VoiceQuery::after`] for the next page.
    pub next_cursor: Option<String>,
}

#[derive(Deserialize)]
pub(crate) struct PageWire {
    data: Vec<Voice>,
    #[serde(default)]
    has_more: bool,
    #[serde(default)]
    next_cursor: Option<String>,
}

impl From<PageWire> for VoicePage {
    fn from(w: PageWire) -> Self {
        Self {
            voices: w.data,
            has_more: w.has_more,
            next_cursor: w.next_cursor.filter(|c| !c.is_empty()),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VoiceQuery {
    pub limit: u32,
    pub after: Option<String>,
}

impl Default for VoiceQuery {
    fn default() -> Self {
        Self { limit: 20, after: None }
    }
}

impl VoiceQuery {
    pub(crate) fn path(&self) -> Result<String, Limit> {
        Limit::range("voice page size", self.limit, 1, PAGE_MAX)?;
        let mut q = url::form_urlencoded::Serializer::new(String::new());
        q.append_pair("limit", &self.limit.to_string());
        if let Some(after) = &self.after {
            q.append_pair("after", after);
        }
        Ok(format!("/audio/voices?{}", q.finish()))
    }
}

/// At most 10 MB and 30 seconds of wav, mp3, m4a or flac.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VoiceSample {
    pub audio: Vec<u8>,
    pub filename: String,
    pub name: Option<String>,
}

impl VoiceSample {
    pub(crate) fn check(&self) -> Result<(), Limit> {
        Limit::count("voice sample bytes", self.audio.len(), 1, SAMPLE_BYTES)?;
        let ext = self.filename.rsplit_once('.').map(|(_, e)| e.to_ascii_lowercase()).unwrap_or_default();
        Limit::one_of("voice sample type", ext.as_str(), &["wav", "mp3", "m4a", "flac"])
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn pages_carry_the_cursor_and_samples_their_type() {
        let q = VoiceQuery {
            limit: 5,
            after: Some("c 1".into()),
        };
        assert_eq!(q.path().unwrap(), "/audio/voices?limit=5&after=c+1");
        assert!(VoiceQuery { limit: 151, after: None }.path().is_err());
        let sample = |name: &str| VoiceSample {
            audio: vec![1],
            filename: name.into(),
            name: None,
        };
        assert!(sample("me.WAV").check().is_ok());
        assert!(sample("me.ogg").check().is_err());
    }
}
