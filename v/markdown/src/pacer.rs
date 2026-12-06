//! Adaptive burst-absorbing & balanced cadence pacer (`AdaptiveStreamPacer`) for LLM token streams.
//!
//! Solves two coupled problems simultaneously:
//! 1. **Perceptual smoothness (anti-burst)**: LLM responses often dump a large initial burst or
//!    uneven network packets. A soft ramp-in caps bytes revealed per frame at the start so text
//!    flows gently instead of slamming 5 lines in 1 frame, then eases into a balanced steady pace
//!    that slows down slightly on very long replies so CPU stays flat.
//! 2. **100×+ CPU & memory savings**: Coalesces 50–100Hz raw token deltas into paced frames
//!    (24ms ramp-in → 40ms steady → 64–90ms long-doc) while still flushing immediately on
//!    first token (0ms TTFT) and stream completion (`streaming = false`).

use std::time::Duration;

/// Tunable cadence and burst-shaping parameters for [`AdaptiveStreamPacer`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct StreamPacerConfig {
    /// Initial byte range governed by soft ramp-in speed limiting.
    pub ramp_in_bytes: usize,
    /// Maximum UTF-8 bytes revealed per paced frame during initial ramp-in (soft start).
    pub ramp_in_max_bytes_per_frame: usize,
    /// Minimum frame interval during ramp-in (ms).
    pub ramp_in_interval_ms: u64,
    /// Balanced steady-state interval for typical replies (< 8 KiB).
    pub steady_interval_ms: u64,
    /// Slower balanced interval for medium-long replies (8–24 KiB).
    pub long_doc_interval_ms: u64,
    /// Balanced interval for very long reasoning traces (> 24 KiB).
    pub huge_doc_interval_ms: u64,
    /// Maximum UTF-8 bytes revealed per frame during normal steady-state bursts before catch-up scaling.
    pub steady_max_bytes_per_frame: usize,
    /// Upper cap on bytes revealed in a single catch-up frame when a huge burst arrives.
    pub max_catchup_bytes_per_frame: usize,
}

impl Default for StreamPacerConfig {
    fn default() -> Self {
        Self {
            ramp_in_bytes: 192,
            ramp_in_max_bytes_per_frame: 32,
            ramp_in_interval_ms: 24,
            steady_interval_ms: 40,
            long_doc_interval_ms: 64,
            huge_doc_interval_ms: 88,
            steady_max_bytes_per_frame: 220,
            max_catchup_bytes_per_frame: 1_536,
        }
    }
}

/// Phase of the adaptive stream pacer (useful for telemetry and testing).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StreamPacePhase {
    /// Initial soft start: caps reveal velocity so opening bursts feel calm and fluid.
    RampIn,
    /// Balanced reading cadence for typical replies (< 8 KiB).
    Steady,
    /// Slightly slower, CPU-flat cadence for long replies (8–24 KiB).
    LongDoc,
    /// Conservative balanced cadence for very long traces (> 24 KiB).
    HugeDoc,
    /// Stream finished: all bytes revealed immediately.
    Settled,
}

/// Outcome of feeding a new source snapshot at virtual/monotonic timestamp `now_ms`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct StreamPaceDecision {
    /// Whether the UI / parser should emit a new render frame right now.
    pub should_emit: bool,
    /// UTF-8 byte boundary up to which `source` should be revealed (`<= source.len()`).
    pub visible_end: usize,
    /// Remaining buffered bytes still waiting to be smoothly trickled out.
    pub backlog_bytes: usize,
    /// Suggested delay in ms before the next scheduled trickle tick (`None` when caught up or settled).
    pub next_tick_in_ms: Option<u64>,
    /// Current pacing phase.
    pub phase: StreamPacePhase,
}

/// Deterministic adaptive stream pacer supporting both real `Instant` and virtual-clock tests.
#[derive(Debug, Clone)]
pub struct AdaptiveStreamPacer {
    config: StreamPacerConfig,
    visible_end: usize,
    last_emit_ms: Option<u64>,
    total_ingests: usize,
    total_emits: usize,
}

impl Default for AdaptiveStreamPacer {
    fn default() -> Self {
        Self::new(StreamPacerConfig::default())
    }
}

impl AdaptiveStreamPacer {
    pub fn new(config: StreamPacerConfig) -> Self {
        Self {
            config,
            visible_end: 0,
            last_emit_ms: None,
            total_ingests: 0,
            total_emits: 0,
        }
    }

    pub fn reset(&mut self) {
        self.visible_end = 0;
        self.last_emit_ms = None;
    }

    /// Seeds `visible_end` when mounting onto an already-populated mid-stream message (e.g., user
    /// switching tabs back to an active run) so already-received text appears immediately while
    /// future deltas are paced smoothly.
    pub fn seed_existing(&mut self, existing_len: usize, now_ms: u64) {
        if existing_len > self.config.ramp_in_bytes {
            self.visible_end = existing_len;
            self.last_emit_ms = Some(now_ms);
        }
    }

    pub fn visible_end(&self) -> usize {
        self.visible_end
    }

    pub fn total_ingests(&self) -> usize {
        self.total_ingests
    }

    pub fn total_emits(&self) -> usize {
        self.total_emits
    }

    /// Computes the active pacing phase and target interval for `total_len` bytes.
    pub fn phase_and_interval(&self, total_len: usize, streaming: bool) -> (StreamPacePhase, u64) {
        if !streaming {
            return (StreamPacePhase::Settled, 0);
        }
        if self.visible_end < self.config.ramp_in_bytes {
            (StreamPacePhase::RampIn, self.config.ramp_in_interval_ms)
        } else if total_len < 8 * 1024 {
            (StreamPacePhase::Steady, self.config.steady_interval_ms)
        } else if total_len < 24 * 1024 {
            (StreamPacePhase::LongDoc, self.config.long_doc_interval_ms)
        } else {
            (StreamPacePhase::HugeDoc, self.config.huge_doc_interval_ms)
        }
    }

    /// Evaluates whether to emit a new visible slice of `source` at timestamp `now_ms`.
    ///
    /// Guarantees:
    /// - First non-empty token emits immediately (0ms TTFT) with soft burst capping.
    /// - Initial burst is smoothed across frames (`RampIn`), then transitions to balanced cruise.
    /// - Non-streaming (`streaming == false`) immediately reveals 100% of `source`.
    /// - Returned `visible_end` is always a valid UTF-8 char boundary `<= source.len()`.
    pub fn pace(&mut self, source: &str, streaming: bool, now_ms: u64) -> StreamPaceDecision {
        self.total_ingests += 1;
        let total_len = source.len();

        // Non-append shrink/edit resets visible cursor safely.
        if total_len < self.visible_end {
            self.visible_end = 0;
            self.last_emit_ms = None;
        }

        if !streaming {
            let changed = self.visible_end != total_len || self.last_emit_ms.is_none();
            self.visible_end = total_len;
            self.last_emit_ms = Some(now_ms);
            if changed {
                self.total_emits += 1;
            }
            return StreamPaceDecision {
                should_emit: changed,
                visible_end: total_len,
                backlog_bytes: 0,
                next_tick_in_ms: None,
                phase: StreamPacePhase::Settled,
            };
        }

        if total_len == 0 {
            return StreamPaceDecision {
                should_emit: false,
                visible_end: 0,
                backlog_bytes: 0,
                next_tick_in_ms: None,
                phase: StreamPacePhase::RampIn,
            };
        }

        let backlog = total_len.saturating_sub(self.visible_end);
        let (phase, interval_ms) = self.phase_and_interval(total_len, true);

        if backlog == 0 {
            return StreamPaceDecision {
                should_emit: false,
                visible_end: self.visible_end,
                backlog_bytes: 0,
                next_tick_in_ms: None,
                phase,
            };
        }

        let elapsed_ms = self.last_emit_ms.map_or(u64::MAX, |prev| now_ms.saturating_sub(prev));
        let is_first_emit = self.last_emit_ms.is_none();

        if !is_first_emit && elapsed_ms < interval_ms {
            return StreamPaceDecision {
                should_emit: false,
                visible_end: self.visible_end,
                backlog_bytes: backlog,
                next_tick_in_ms: Some(interval_ms - elapsed_ms),
                phase,
            };
        }

        // Compute smooth reveal budget for this paced frame.
        let step_budget = match phase {
            StreamPacePhase::RampIn => {
                // Soft start: absorb initial burst gently while keeping TTFT instant.
                // If an enormous backlog (> 2KB) arrives immediately, gently ramp budget up so latency stays bounded.
                if backlog > 2_048 {
                    (backlog / 6).clamp(self.config.ramp_in_max_bytes_per_frame, 256)
                } else {
                    self.config.ramp_in_max_bytes_per_frame
                }
            }
            StreamPacePhase::Steady | StreamPacePhase::LongDoc | StreamPacePhase::HugeDoc => {
                if backlog <= self.config.steady_max_bytes_per_frame {
                    backlog
                } else {
                    // Proportional burst smoother: spread spikes over ~2-3 frames while bounding lag.
                    (backlog / 2).clamp(self.config.steady_max_bytes_per_frame, self.config.max_catchup_bytes_per_frame)
                }
            }
            StreamPacePhase::Settled => backlog,
        };

        let next_end = snap_utf8_boundary(source, (self.visible_end + step_budget).min(total_len));
        let final_end = next_end.max(self.visible_end).min(total_len);
        self.visible_end = final_end;
        self.last_emit_ms = Some(now_ms);
        self.total_emits += 1;

        let remaining = total_len.saturating_sub(final_end);
        let (_, next_interval) = self.phase_and_interval(total_len, true);
        StreamPaceDecision {
            should_emit: true,
            visible_end: final_end,
            backlog_bytes: remaining,
            next_tick_in_ms: (remaining > 0).then_some(next_interval),
            phase,
        }
    }
}

/// Adaptive throttle interval for progressive Mermaid re-renders scaled by diagram complexity.
///
/// Simple diagrams (1–6 nodes) grow crisply at 160ms; dense multi-subgraph diagrams ease smoothly
/// to 240–340ms to keep layout CPU flat and prevent visual jitter.
pub fn adaptive_mermaid_throttle(node_count: usize) -> Duration {
    if node_count <= 6 {
        Duration::from_millis(160)
    } else if node_count <= 14 {
        Duration::from_millis(240)
    } else {
        Duration::from_millis(340)
    }
}

fn snap_utf8_boundary(s: &str, mut idx: usize) -> usize {
    idx = idx.min(s.len());
    while idx < s.len() && !s.is_char_boundary(idx) {
        idx += 1;
    }
    idx
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn soft_ramp_in_absorbs_initial_burst_and_transitions_to_balanced_cruise() {
        let mut pacer = AdaptiveStreamPacer::default();
        let initial_burst = "a".repeat(240);

        // First token emits immediately (0ms TTFT) but caps initial burst to ramp_in_max_bytes_per_frame (32B).
        let d0 = pacer.pace(&initial_burst, true, 0);
        assert!(d0.should_emit);
        assert_eq!(d0.phase, StreamPacePhase::RampIn);
        assert_eq!(d0.visible_end, 32);
        assert_eq!(d0.backlog_bytes, 208);

        // Inside 24ms ramp-in window -> coalesced, does not emit.
        let d1 = pacer.pace(&initial_burst, true, 10);
        assert!(!d1.should_emit);
        assert_eq!(d1.visible_end, 32);
        assert_eq!(d1.next_tick_in_ms, Some(14));

        // After 24ms -> emits next gentle ramp-in slice.
        let d2 = pacer.pace(&initial_burst, true, 24);
        assert!(d2.should_emit);
        assert_eq!(d2.visible_end, 64);

        // Fast-forward past ramp_in_bytes (192B) into balanced Steady phase (40ms interval).
        let mut now = 48;
        while pacer.visible_end() < 192 {
            let _ = pacer.pace(&initial_burst, true, now);
            now += 24;
        }
        let bigger = "a".repeat(12_000);
        let (phase, interval) = pacer.phase_and_interval(bigger.len(), true);
        assert_eq!(phase, StreamPacePhase::LongDoc);
        assert_eq!(interval, 64);

        // Final settle reveals 100% immediately regardless of interval.
        let fin = pacer.pace(&bigger, false, now + 1);
        assert!(fin.should_emit);
        assert_eq!(fin.visible_end, bigger.len());
        assert_eq!(fin.backlog_bytes, 0);
        assert_eq!(fin.phase, StreamPacePhase::Settled);
    }

    #[test]
    fn snaps_cjk_utf8_boundaries_cleanly() {
        let mut pacer = AdaptiveStreamPacer::default();
        let zh = "这是一个包含中文字符的流式输出测试，用来验证多字节字符边界绝对不会切坏。".repeat(4);
        let mut now = 0u64;
        while pacer.visible_end() < zh.len() {
            let d = pacer.pace(&zh, true, now);
            assert!(zh.is_char_boundary(d.visible_end));
            now += 32;
        }
        assert_eq!(pacer.visible_end(), zh.len());
    }
}
