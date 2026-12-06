//! Pure-Rust Markdown streaming & parsing primitives (`v-markdown`).
//!
//! Zero UI or product dependencies. Combines:
//! - [`stream`]: `O(n)` top-level block commitment scanner and `O(delta)` open-fence cursor.
//! - [`pacer`]: 3-phase adaptive burst-absorbing cadence pacer for token streams.
//! - [`partial_json`]: best-effort streaming JSON prefix repairer for live rich blocks.
//! - [`inline`]: single-pass CommonMark-style inline span & wikilink tokenizer.
//! - [`attachments`]: `O(n)` Markdown/HTML prefix-image extractor and segmenter.

pub mod attachments;
pub mod inline;
pub mod pacer;
pub mod partial_json;
pub mod stream;

pub use attachments::{MarkdownImageRef, MarkdownImageSegment, extract_image_id_with_prefix, split_prefix_images};
pub use inline::{InlineMark, InlineRef, InlineRefKind, InlineSpan, parse_inline_spans};
pub use pacer::{AdaptiveStreamPacer, StreamPaceDecision, StreamPacePhase, StreamPacerConfig, adaptive_mermaid_throttle};
pub use partial_json::repair_partial_json;
pub use stream::{
    ActiveFenceCursor, BoundaryScan, FenceAdvance, TrailingOpenFence, contains_deferred_ref_def, is_closing_fence, is_partial_closing_fence,
    parse_opening_fence, scan_safe_boundary,
};
