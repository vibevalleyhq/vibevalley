use std::sync::Arc;

use crate::ai::ModelClient;
use crate::ai::types::{ChatRequest, Message};
use crate::compaction::Level;
use crate::compaction::file_ops::{FileOps, render_file_ops};
use crate::durable::{self, Entry, Error};
use v_oar::BoxFuture;

const SUMMARIZE_SYSTEM: &str = "\
You summarize an agent conversation for lossless continuation.
Produce a concise, factual Markdown summary with exactly these sections:
## Goal
## Decisions
## Progress
## Remaining
## User Constraints
Keep file paths, symbol names, command outcomes, and unresolved items exact. Do not invent facts.";

pub trait Summarizer: Send + Sync {
    fn summarize<'a>(&'a self, level: Level, entries: &'a [Entry], file_ops: &'a FileOps) -> BoxFuture<'a, durable::Result<String>>;
}

pub struct LlmSummarizer {
    pub client: Arc<dyn ModelClient>,
    pub model: String,
}

const DEFAULT_SUMMARIZER_CONTEXT_TOKENS: usize = 128_000;
const MAX_SINGLE_ENTRY_CHARS: usize = 8_000;
const MIN_SUMMARIZER_CHAR_BUDGET: usize = 16_000;

fn summarizer_char_budget(model: &str) -> usize {
    let window = crate::ai::models::find_model(model)
        .map(|spec| spec.context_window)
        .unwrap_or(DEFAULT_SUMMARIZER_CONTEXT_TOKENS);
    // Reserve ~40% for system prompt, output summary, and tokenizer variance (conservative ~2.5 chars/token).
    (window.saturating_mul(3) / 2).max(MIN_SUMMARIZER_CHAR_BUDGET)
}

fn format_bounded_entry(entry: &Entry, max_chars: usize) -> String {
    let raw = format!("[#{}] {}: {}\n", entry.seq, entry.kind, entry.payload);
    if raw.chars().count() <= max_chars {
        return raw;
    }
    let truncated: String = raw.chars().take(max_chars.saturating_sub(32)).collect();
    format!("{truncated}...[truncated]\n")
}

fn build_bounded_transcript(level: Level, entries: &[Entry], char_budget: usize) -> String {
    let header = format!("Compaction level: {}\n\n", level.name());
    let mut remaining = char_budget.saturating_sub(header.chars().count());
    let mut kept_tail: Vec<String> = Vec::new();
    let mut omitted = 0usize;

    // Prefer keeping the most recent entries within budget so `Level::Overflow` never re-overflows.
    for entry in entries.iter().rev() {
        let line = format_bounded_entry(entry, MAX_SINGLE_ENTRY_CHARS.min(remaining.max(256)));
        let len = line.chars().count();
        if len <= remaining {
            remaining -= len;
            kept_tail.push(line);
        } else {
            omitted += 1;
        }
    }
    kept_tail.reverse();

    let mut out = header;
    if omitted > 0 {
        out.push_str(&format!("[... {omitted} earlier entries omitted to stay within context budget ...]\n\n"));
    }
    for line in kept_tail {
        out.push_str(&line);
    }
    out
}

fn fallback_summary(level: Level, entries: &[Entry], file_ops: &FileOps) -> String {
    let first = entries.first().map_or(0, |e| e.seq);
    let last = entries.last().map_or(0, |e| e.seq);
    let mut summary = format!(
        "Conversation compacted ({}, {} entries, seq {}..{}) after context overflow.",
        level.name(),
        entries.len(),
        first,
        last
    );
    let ops_block = render_file_ops(file_ops);
    if !ops_block.is_empty() {
        summary.push_str("\n\n");
        summary.push_str(&ops_block);
    }
    summary
}

impl Summarizer for LlmSummarizer {
    fn summarize<'a>(&'a self, level: Level, entries: &'a [Entry], file_ops: &'a FileOps) -> BoxFuture<'a, durable::Result<String>> {
        Box::pin(async move {
            let mut budget = summarizer_char_budget(&self.model);
            let mut last_err = None;
            for attempt in 0..2 {
                let transcript = build_bounded_transcript(level, entries, budget);
                let req = ChatRequest {
                    model: self.model.clone(),
                    messages: vec![Message::system(SUMMARIZE_SYSTEM), Message::user(transcript)],
                    ..Default::default()
                };
                let mut noop = |_| {};
                match self.client.complete(&req, &mut noop).await {
                    Ok(response) => {
                        let mut summary = response.message.content.unwrap_or_default().trim().to_string();
                        let ops_block = render_file_ops(file_ops);
                        if !ops_block.is_empty() {
                            if !summary.is_empty() {
                                summary.push_str("\n\n");
                            }
                            summary.push_str(&ops_block);
                        }
                        return Ok(summary);
                    }
                    Err(crate::BrainError::ContextOverflow(_)) if attempt == 0 => {
                        budget = (budget / 2).max(MIN_SUMMARIZER_CHAR_BUDGET);
                    }
                    Err(crate::BrainError::ContextOverflow(_)) => {
                        return Ok(fallback_summary(level, entries, file_ops));
                    }
                    Err(e) => {
                        last_err = Some(e);
                        break;
                    }
                }
            }
            Err(Error::Invalid(format!(
                "compaction summarization failed: {}",
                last_err.map(|e| e.to_string()).unwrap_or_else(|| "unknown error".into())
            )))
        })
    }
}

/// Deterministic offline placeholder summarizer for unit tests without a `ModelClient`.
pub struct DeterministicSummarizer;

impl Summarizer for DeterministicSummarizer {
    fn summarize<'a>(&'a self, level: Level, entries: &'a [Entry], file_ops: &'a FileOps) -> BoxFuture<'a, durable::Result<String>> {
        let first = entries.first().map_or(0, |e| e.seq);
        let last = entries.last().map_or(0, |e| e.seq);
        let mut text = format!("[compaction:{} seq={}..{}]", level.name(), first, last);
        for e in entries {
            text.push_str(&format!("\n{}:{}={}", e.seq, e.kind, e.payload));
        }
        let ops_block = render_file_ops(file_ops);
        if !ops_block.is_empty() {
            text.push_str("\n\n");
            text.push_str(&ops_block);
        }
        Box::pin(std::future::ready(Ok(text)))
    }
}
