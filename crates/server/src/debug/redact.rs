//! Server-side adapter over the unified [`vibevalley_kit::core::secret::Redactor`]:
//! adds `Setting` secret loading and `SessionEvent` scrubbing without duplicating redaction rules.

use std::ops::Deref;

use vibevalley_protocol::SessionEvent;

pub use vibevalley_kit::core::secret::{REDACTED, contains_ascii_ci, is_sensitive_key};

use crate::setting::Setting;

#[derive(Debug, Clone, Default)]
pub struct Redactor(vibevalley_kit::core::secret::Redactor);

impl Deref for Redactor {
    type Target = vibevalley_kit::core::secret::Redactor;

    fn deref(&self) -> &Self::Target {
        &self.0
    }
}

impl Redactor {
    pub fn from_setting(setting: &Setting) -> Self {
        Self(vibevalley_kit::core::secret::Redactor::with_secrets(setting.live_secrets()))
    }

    pub fn with_secrets(raw: impl IntoIterator<Item = String>) -> Self {
        Self(vibevalley_kit::core::secret::Redactor::with_secrets(raw))
    }

    pub fn redact_session_event(&self, mut ev: SessionEvent, count: &mut u32) -> SessionEvent {
        ev.text = self.0.redact_owned(ev.text, count);
        ev.input = self.0.redact_opt_str(ev.input, count);
        ev.output = self.0.redact_opt_str(ev.output, count);
        if let Some(perm) = &mut ev.permission {
            perm.summary = self.0.redact_owned(std::mem::take(&mut perm.summary), count);
            perm.input = self.0.redact_opt_str(perm.input.take(), count);
        }
        if let Some(interaction) = &mut ev.interaction {
            interaction.question = self.0.redact_owned(std::mem::take(&mut interaction.question), count);
            for opt in &mut interaction.options {
                opt.label = self.0.redact_owned(std::mem::take(&mut opt.label), count);
                opt.description = self.0.redact_opt_str(opt.description.take(), count);
            }
        }
        if let Some(res) = &mut ev.interaction_resolution {
            res.choice = self.0.redact_opt_str(res.choice.take(), count);
        }
        ev
    }
}
