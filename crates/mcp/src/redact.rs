//! Secret redaction helpers for MCP tool outputs and resource contents,
//! delegating to the unified [`vibevalley_kit::core::secret::Redactor`].

use crate::protocol::{ContentBlock, ResourceContent, ToolCallResult};

/// Replacement marker emitted whenever a known secret is scrubbed from output.
pub const REDACTED_MARKER: &str = vibevalley_kit::core::secret::REDACTED;

/// Replaces every non-empty secret in `secrets` with [`REDACTED_MARKER`].
///
/// Longer secrets are scrubbed before shorter ones so a prefix secret cannot
/// partially mangle a longer token before the full match is redacted.
pub fn scrub_secrets<S: AsRef<str>>(text: &str, secrets: &[S]) -> String {
    let redactor = vibevalley_kit::core::secret::Redactor::with_explicit_secrets(secrets);
    let mut count = 0u32;
    redactor.redact_explicit_only(text, &mut count).into_owned()
}

/// Scrubs all text blocks and embedded text resources inside `result` in place.
pub fn scrub_tool_result<S: AsRef<str>>(result: &mut ToolCallResult, secrets: &[S]) {
    let redactor = vibevalley_kit::core::secret::Redactor::with_explicit_secrets(secrets);
    let mut count = 0u32;
    for block in &mut result.content {
        match block {
            ContentBlock::Text { text } => {
                *text = redactor.redact_explicit_only(text, &mut count).into_owned();
            }
            ContentBlock::Resource { resource } => {
                scrub_resource_content_with(resource, &redactor, &mut count);
            }
            ContentBlock::Image { .. } => {}
        }
    }
}

/// Scrubs text inside a [`ResourceContent`] in place.
pub fn scrub_resource_content<S: AsRef<str>>(content: &mut ResourceContent, secrets: &[S]) {
    let redactor = vibevalley_kit::core::secret::Redactor::with_explicit_secrets(secrets);
    let mut count = 0u32;
    scrub_resource_content_with(content, &redactor, &mut count);
}

fn scrub_resource_content_with(content: &mut ResourceContent, redactor: &vibevalley_kit::core::secret::Redactor, count: &mut u32) {
    if let Some(text) = content.text.as_mut() {
        *text = redactor.redact_explicit_only(text, count).into_owned();
    }
}
