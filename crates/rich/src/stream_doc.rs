//! `nsh_base::text_view::Document` binding for the `O(n)` streaming Markdown scanner in
//! [`v_markdown::stream`].
//!
//! Freezes completed top-level [`Block`]s into an append-only `Vec<Block>` and delegates boundary
//! scanning and `O(delta)` open-fence tracking to `v-markdown`.

use std::sync::Arc;

use nsh_base::text_view::{Block, CustomNode, Document, MarkdownExtension, Parser};
use v_markdown::stream::{ActiveFenceCursor, FenceAdvance, TrailingOpenFence, contains_deferred_ref_def, scan_safe_boundary};

use crate::markdown_base::{vv_base_markdown_extensions, vv_markdown_extensions, vv_markdown_options};

/// Synthetic custom-node name inserted at the tail of a [`Document`] while a fenced block is still open.
pub(crate) const LIVE_FENCE_NODE_NAME: &str = "vv_live_fence";

/// Output of one incremental [`StreamDocEngine::update`] tick.
#[derive(Debug, Clone)]
pub struct StreamDocUpdate {
    /// Shared [`Document`] snapshot ready to hand to `nsh_base::text_view().document(...)`.
    pub document: Arc<Document>,
    /// `false` when the block structure did not change (e.g., streaming inside an already-open live fence).
    pub document_changed: bool,
    /// Trailing unclosed fence (if the active tail is currently inside an open fenced block).
    pub open_fence: Option<TrailingOpenFence>,
    /// Number of bytes parsed by `markdown-rs` during this tick (for telemetry & perf guards).
    pub bytes_parsed: usize,
}

/// Incremental `O(n)` streaming Markdown engine that freezes completed prefix blocks and tracks
/// open trailing fences in `O(delta)` time with zero AST cloning while inside a live fence.
pub struct StreamDocEngine {
    mentions: bool,
    allow_genui: bool,
    extensions: Vec<MarkdownExtension>,
    /// Exact copy of `source[..committed_end]` used to verify append-only continuity.
    committed_prefix: String,
    /// Immutable top-level blocks produced from `committed_prefix`.
    frozen_blocks: Vec<Block>,
    /// Active open fence cursor for `O(delta)` line scanning without re-scanning from fence start.
    active_fence: Option<ActiveFenceCursor>,
    last_source_len: usize,
    last_source_tail: [u8; 32],
    last_source_tail_len: usize,
    last_streaming: bool,
    last_doc: Arc<Document>,
    last_open_fence: Option<TrailingOpenFence>,
    /// Set when any line declares a Markdown link reference definition or footnote definition,
    /// triggering one final full-document parse on `streaming = false` for exact reference resolution.
    has_deferred_refs: bool,
    /// Cumulative bytes parsed by `markdown-rs` across the lifetime of this engine instance.
    total_bytes_parsed: usize,
}

impl StreamDocEngine {
    pub fn new(mentions: bool, allow_genui: bool) -> Self {
        let extensions = if allow_genui {
            vv_markdown_extensions(mentions)
        } else {
            vv_base_markdown_extensions(mentions)
        };
        Self {
            mentions,
            allow_genui,
            extensions,
            committed_prefix: String::new(),
            frozen_blocks: Vec::new(),
            active_fence: None,
            last_source_len: 0,
            last_source_tail: [0u8; 32],
            last_source_tail_len: 0,
            last_streaming: false,
            last_doc: Arc::new(Document::default()),
            last_open_fence: None,
            has_deferred_refs: false,
            total_bytes_parsed: 0,
        }
    }

    pub fn total_bytes_parsed(&self) -> usize {
        self.total_bytes_parsed
    }

    pub fn frozen_block_count(&self) -> usize {
        self.frozen_blocks.len()
    }

    pub fn reset(&mut self) {
        self.committed_prefix.clear();
        self.frozen_blocks.clear();
        self.active_fence = None;
        self.last_source_len = 0;
        self.last_source_tail_len = 0;
        self.last_streaming = false;
        self.last_doc = Arc::new(Document::default());
        self.last_open_fence = None;
        self.has_deferred_refs = false;
    }

    fn record_source_fingerprint(&mut self, source: &str, streaming: bool) {
        self.last_source_len = source.len();
        let bytes = source.as_bytes();
        let take = bytes.len().min(32);
        self.last_source_tail[..take].copy_from_slice(&bytes[bytes.len() - take..]);
        self.last_source_tail_len = take;
        self.last_streaming = streaming;
    }

    fn matches_last_source(&self, source: &str, streaming: bool) -> bool {
        if streaming != self.last_streaming || source.len() != self.last_source_len {
            return false;
        }
        let bytes = source.as_bytes();
        let take = bytes.len().min(32);
        take == self.last_source_tail_len && bytes[bytes.len() - take..] == self.last_source_tail[..take] && source.starts_with(&self.committed_prefix)
    }

    /// Reconfigures mention / GenUI flags, resetting frozen state only if the configuration changed.
    pub fn configure(&mut self, mentions: bool, allow_genui: bool) {
        if self.mentions != mentions || self.allow_genui != allow_genui {
            self.mentions = mentions;
            self.allow_genui = allow_genui;
            self.extensions = if allow_genui {
                vv_markdown_extensions(mentions)
            } else {
                vv_base_markdown_extensions(mentions)
            };
            self.reset();
        }
    }

    fn parse_chunk(&mut self, slice: &str, streaming: bool) -> Document {
        if slice.trim().is_empty() {
            return Document::default();
        }
        self.total_bytes_parsed += slice.len();
        let mut doc = Parser::new()
            .options(vv_markdown_options(streaming))
            .extensions(self.extensions.clone())
            .markdown(slice);
        crate::file_link::rewrite_document_file_links(&mut doc);
        doc
    }

    /// Updates the incremental document with the latest accumulated Markdown `source`.
    pub fn update(&mut self, source: &str, streaming: bool, use_live_fence_slot: bool) -> StreamDocUpdate {
        if self.matches_last_source(source, streaming) {
            return StreamDocUpdate {
                document: Arc::clone(&self.last_doc),
                document_changed: false,
                open_fence: self.last_open_fence.clone(),
                bytes_parsed: 0,
            };
        }

        let before_bytes = self.total_bytes_parsed;

        let normalized_owned;
        let text: &str = if source.contains('\r') {
            normalized_owned = source.replace("\r\n", "\n").replace('\r', "\n");
            &normalized_owned
        } else {
            source
        };

        // Non-streaming or final completion: guarantee 100% AST equivalence with full parse.
        if !streaming {
            self.active_fence = None;
            let doc = if !self.committed_prefix.is_empty() && !self.has_deferred_refs && text.starts_with(&self.committed_prefix) {
                let tail = &text[self.committed_prefix.len()..];
                if contains_deferred_ref_def(tail) {
                    self.has_deferred_refs = true;
                    self.parse_chunk(text, false)
                } else {
                    let tail_doc = self.parse_chunk(tail, false);
                    let mut blocks = self.frozen_blocks.clone();
                    blocks.extend(tail_doc.blocks);
                    let mut doc = Document::new(blocks);
                    doc.footnotes = tail_doc.footnotes;
                    doc
                }
            } else {
                self.parse_chunk(text, false)
            };

            self.committed_prefix.clear();
            self.committed_prefix.push_str(text);
            self.frozen_blocks.clone_from(&doc.blocks);
            let doc_arc = Arc::new(doc);
            self.last_doc = Arc::clone(&doc_arc);
            self.last_open_fence = None;
            self.record_source_fingerprint(source, false);
            return StreamDocUpdate {
                document: doc_arc,
                document_changed: true,
                open_fence: None,
                bytes_parsed: self.total_bytes_parsed - before_bytes,
            };
        }

        // Fast O(delta) path when appending inside an already-open live fence slot.
        if use_live_fence_slot
            && let Some(mut cursor) = self.active_fence.take()
            && text.len() >= cursor.scan_pos()
            && text.starts_with(&self.committed_prefix)
            && let FenceAdvance::StillOpen(fence) = cursor.advance(text)
        {
            self.active_fence = Some(cursor);
            self.last_open_fence = Some(fence.clone());
            self.record_source_fingerprint(source, true);
            return StreamDocUpdate {
                document: Arc::clone(&self.last_doc),
                document_changed: false,
                open_fence: Some(fence),
                bytes_parsed: 0,
            };
        }

        // Streaming mode: verify append-only continuity against committed prefix.
        if !text.starts_with(&self.committed_prefix) {
            self.committed_prefix.clear();
            self.frozen_blocks.clear();
            self.active_fence = None;
            self.has_deferred_refs = false;
        }

        let start = self.committed_prefix.len();
        let rem = &text[start..];
        let scan = scan_safe_boundary(rem, start);

        if scan.commit_rel > 0 {
            let newly_committed = &rem[..scan.commit_rel];
            if contains_deferred_ref_def(newly_committed) {
                self.has_deferred_refs = true;
            }
            let chunk_doc = self.parse_chunk(newly_committed, false);
            self.frozen_blocks.extend(chunk_doc.blocks);
            self.committed_prefix.push_str(newly_committed);
        }

        let tail_start = self.committed_prefix.len();
        let mut blocks = self.frozen_blocks.clone();
        let mut footnotes = Vec::new();
        let mut open_fence = None;

        if let Some((fence, cursor)) = scan.open_fence {
            if use_live_fence_slot {
                let mut node = CustomNode::new(LIVE_FENCE_NODE_NAME).with_attribute("slot", fence.fence_start.to_string());
                if let Some(lang) = &fence.language {
                    node = node.with_attribute("lang", lang.clone());
                }
                blocks.push(Block::Custom(node));
                self.active_fence = Some(cursor);
                open_fence = Some(fence);
            } else {
                let tail_doc = self.parse_chunk(&text[tail_start..], true);
                blocks.extend(tail_doc.blocks);
                footnotes = tail_doc.footnotes;
                self.active_fence = None;
                open_fence = Some(fence);
            }
        } else {
            self.active_fence = None;
            let tail = &text[tail_start..];
            if !tail.trim().is_empty() {
                let tail_doc = self.parse_chunk(tail, true);
                blocks.extend(tail_doc.blocks);
                footnotes = tail_doc.footnotes;
            }
        }

        let mut doc = Document::new(blocks);
        doc.footnotes = footnotes;
        let doc_arc = Arc::new(doc);
        self.last_doc = Arc::clone(&doc_arc);
        self.last_open_fence = open_fence.clone();
        self.record_source_fingerprint(source, true);

        StreamDocUpdate {
            document: doc_arc,
            document_changed: true,
            open_fence,
            bytes_parsed: self.total_bytes_parsed - before_bytes,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::markdown_base::parse_vv_markdown;

    #[test]
    fn stream_doc_engine_achieves_linear_bytes_and_exact_final_equivalence() {
        let doc_text = r#"# Streaming Test

Intro paragraph with **bold** and #42.

```mermaid
flowchart LR
  A[Start] --> B[End]
```

Second paragraph after closed mermaid fence.

```rust
fn main() {
    println!("hello");
}
```

- Item 1
- Item 2

Final paragraph.
"#;

        let mut engine = StreamDocEngine::new(true, true);
        let mut saw_frozen_mermaid_while_streaming = false;
        let mut saw_live_fence_slot = false;

        let mut pos = 0usize;
        while pos < doc_text.len() {
            let mut next = (pos + 17).min(doc_text.len());
            while next < doc_text.len() && !doc_text.is_char_boundary(next) {
                next += 1;
            }
            let upd = engine.update(&doc_text[..next], true, true);
            if upd.open_fence.is_some() {
                saw_live_fence_slot = true;
            }
            if next > doc_text.find("Second paragraph").unwrap()
                && upd
                    .document
                    .blocks
                    .iter()
                    .any(|b| matches!(b, Block::Custom(c) if c.name == crate::markdown_base::CustomNodeKind::Mermaid.as_name()))
            {
                saw_frozen_mermaid_while_streaming = true;
            }
            pos = next;
        }

        let final_upd = engine.update(doc_text, false, true);
        let reference = parse_vv_markdown(doc_text, true, false);
        assert_eq!(final_upd.document.blocks, reference.blocks, "final blocks must equal full parse");
        assert_eq!(final_upd.document.footnotes, reference.footnotes);
        assert!(saw_live_fence_slot, "must emit live fence slot while streaming open fences");
        assert!(saw_frozen_mermaid_while_streaming, "closed mermaid fence must freeze before message ends");
        assert!(
            engine.total_bytes_parsed() < doc_text.len() * 6,
            "expected near-linear parsed bytes, got {} vs doc len {}",
            engine.total_bytes_parsed(),
            doc_text.len()
        );
    }

    #[test]
    fn stream_doc_engine_preserves_reference_links_at_final_flush() {
        let doc_text = "See [VibeValley][vv] for details.\n\nMiddle paragraph.\n\n[vv]: https://vibevalley.dev\n";
        let mut engine = StreamDocEngine::new(true, true);
        let _ = engine.update(&doc_text[..40], true, true);
        let final_upd = engine.update(doc_text, false, true);
        let reference = parse_vv_markdown(doc_text, true, false);
        assert_eq!(final_upd.document.blocks, reference.blocks);
    }
}
