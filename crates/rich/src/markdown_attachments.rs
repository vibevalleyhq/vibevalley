//! VibeValley `/api/v1/attachment/` adapter over [`v_markdown::attachments`].

use nsh_core::prelude::{JsObject, SharedString};
use v_markdown::attachments::{MarkdownImageRef, MarkdownImageSegment, extract_image_id_with_prefix, split_prefix_images};

const ATTACHMENT_PREFIX: &str = "/api/v1/attachment/";

/// One extracted inline attachment image returned by [`crate::VvCore::split_attachment_images`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMarkdownAttachmentImage {
    /// Attachment ID decoded from `/api/v1/attachment/<id>`.
    pub id: SharedString,
    /// Trimmed, unescaped alt text.
    pub alt: SharedString,
    /// Original URL token from the Markdown or HTML image tag.
    pub raw_url: SharedString,
}

/// One segment produced by [`crate::VvCore::split_attachment_images`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMarkdownSegment {
    /// Segment kind (`"markdown"` or `"images"`).
    pub kind: SharedString,
    /// Markdown text when `kind == "markdown"`.
    pub text: Option<SharedString>,
    /// Consecutive attachment images when `kind == "images"`.
    pub items: Vec<VvMarkdownAttachmentImage>,
}

impl From<MarkdownImageRef> for VvMarkdownAttachmentImage {
    fn from(image: MarkdownImageRef) -> Self {
        Self {
            id: image.id.into(),
            alt: image.alt.into(),
            raw_url: image.raw_url.into(),
        }
    }
}

impl From<MarkdownImageSegment> for VvMarkdownSegment {
    fn from(segment: MarkdownImageSegment) -> Self {
        match segment {
            MarkdownImageSegment::Markdown(text) => Self {
                kind: SharedString::from("markdown"),
                text: Some(text.into()),
                items: Vec::new(),
            },
            MarkdownImageSegment::Images(items) => Self {
                kind: SharedString::from("images"),
                text: None,
                items: items.into_iter().map(VvMarkdownAttachmentImage::from).collect(),
            },
        }
    }
}

/// Extracts a VibeValley attachment ID from `/api/v1/attachment/<id>` or
/// `http(s)://<host>/api/v1/attachment/<id>`.
pub fn extract_attachment_id(raw_url: &str) -> Option<String> {
    extract_image_id_with_prefix(raw_url, ATTACHMENT_PREFIX)
}

/// Splits Markdown text into alternating `"markdown"` and `"images"` segments for inline
/// `/api/v1/attachment/<id>` images outside fenced and inline code blocks.
pub fn split_attachment_images(text: &str) -> Vec<VvMarkdownSegment> {
    split_prefix_images(text, ATTACHMENT_PREFIX).into_iter().map(VvMarkdownSegment::from).collect()
}
