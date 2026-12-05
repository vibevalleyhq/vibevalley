//! Server-side adapter over the unified [`v_core::core::secret::Redactor`]:
//! adds `Setting` secret loading and `SessionEvent` scrubbing without duplicating redaction rules.

use std::ops::Deref;

use vibevalley_protocol::SessionEvent;

pub use v_core::core::secret::{REDACTED, contains_ascii_ci, is_sensitive_key};

use crate::setting::Setting;

#[derive(Debug, Clone, Default)]
pub struct Redactor(v_core::core::secret::Redactor);

impl Deref for Redactor {
    type Target = v_core::core::secret::Redactor;

    fn deref(&self) -> &Self::Target {
        &self.0
    }
}

impl Redactor {
    pub fn from_setting(setting: &Setting) -> Self {
        Self(v_core::core::secret::Redactor::with_secrets(setting.live_secrets()))
    }

    pub fn with_secrets(raw: impl IntoIterator<Item = String>) -> Self {
        Self(v_core::core::secret::Redactor::with_secrets(raw))
    }

    pub fn redact_session_event(&self, mut ev: SessionEvent, count: &mut u32) -> SessionEvent {
        ev.kind.redact_strings(|s| self.0.redact_owned(s, count));
        ev
    }
}
