#![allow(clippy::disallowed_types)]

use std::time::{Duration, Instant};

use nsh_core::element::Root;
use nsh_core::prelude::*;
use v_markdown::AdaptiveStreamPacer;
use vibevalley_rich::{
    IncrementalCodeHighlighter, StreamDocEngine, clear_code_highlight_cache, clear_diagram_cache, code_highlight_cache_stats, diagram_cache_stats,
    highlight_code, parse_vv_markdown, repair_streaming_prefix, vv_markdown,
};

use crate::support::{DIAGRAM_CACHE_TEST_LOCK, TestHarness};

/// Splits `text` into valid UTF-8 chunks of approximately `chunk_bytes` bytes (simulating LLM tokens).
pub(crate) fn utf8_stream_prefixes(text: &str, chunk_bytes: usize) -> Vec<usize> {
    let step = chunk_bytes.max(1);
    let mut ends = Vec::new();
    let mut pos = 0usize;
    while pos < text.len() {
        let mut next = (pos + step).min(text.len());
        while next < text.len() && !text.is_char_boundary(next) {
            next += 1;
        }
        ends.push(next);
        pos = next;
    }
    ends
}

pub(crate) fn mock_dataset_a_typical() -> String {
    r#"# Streaming Architecture Overview

In **VibeValley**, #188 tracks the streaming Markdown pipeline coordinated with @architect.
We want `VvMarkdown` to remain linear $O(n)$ while rendering diagrams progressively.

```mermaid
flowchart LR
  subgraph Before["Before (Monolithic)"]
    A["SSE Token"] --> B["Full Markdown Reparse"]
    B --> C["Remount Trailing Block"]
    C --> D["Full Shiki Re-Highlight"]
  end
  subgraph After["After (Incremental)"]
    E["32ms Frame Pacer"] --> F["StreamDocEngine O(n)"]
    F --> G["Frozen Prefix Blocks"]
    F --> H["LiveBlockSlot Signal"]
  end
```

```rust
pub struct FramePacer {
    window_ms: u64,
    pending: Option<String>,
    last_flush: std::time::Instant,
}

impl FramePacer {
    pub fn new(window_ms: u64) -> Self {
        Self {
            window_ms,
            pending: None,
            last_flush: std::time::Instant::now(),
        }
    }

    pub fn push(&mut self, next: String, force: bool) -> Option<String> {
        let elapsed = self.last_flush.elapsed().as_millis() as u64;
        if force || elapsed >= self.window_ms {
            self.last_flush = std::time::Instant::now();
            self.pending = None;
            return Some(next);
        }
        self.pending = Some(next);
        None
    }
}
```

- Zero **O(n^2)** full-document re-parsing during streaming.
- Completed fenced blocks lock in immediately when ` ``` ` closes.
- Intermediate frames bypass the global byte-bounded LRU caches.
"#
    .to_owned()
}

pub(crate) fn mock_dataset_b_architecture_report() -> String {
    let mut out = String::with_capacity(20_000);
    out.push_str("# Streaming Rich Markdown & Progressive DSL Benchmark Report\n\n");
    out.push_str("This realistic architecture reply combines prose, tables, alerts, **two Mermaid diagrams** (one early, one mid-stream), three syntax-highlighted code blocks, a KPI strip, and a bar chart.\n\n");

    out.push_str("## 1. Before / After Topology\n\n");
    out.push_str(
        r#"```mermaid
flowchart LR
  subgraph Before["Before (Monolithic Pipeline)"]
    IP1["IssuesPage"] --> CD["CloseDialog (879L) + closeFlow (414L)"]
    CD --> CH["model/changes.ts + issue.diff.get + issue.review"]
    IP1 --> IDV1["IssueDetailView"]
    IDV1 --> FD["FamilyDetail (455L DAG)"]
    IDV1 --> ID1["IssueDetail + ConflictFiles + failed-project-check"]
  end

  subgraph After["After (Decoupled Boundaries)"]
    IP2["IssuesPage + Pulse Radar + Active Filters"] -->|"Direct move + 5s Undo"| SM["sendMove(done/canceled)"]
    IP2 --> RD["ReopenDialog (45L)"]
    IP2 --> CV["CardView / IssueList + cardLivePulse"]
    IP2 --> IDV2["IssueDetailView"]
    IDV2 --> ID2["IssueDetail + Live Status Hero"]
    IDV2 --> TD["TodoDetail + SubIssuesSection"]
    CV -->|"Jump to live run"| RUN["/runs?session=..."]
  end
```

"#,
    );

    out.push_str("> [!IMPORTANT]\n> Notice that Diagram #1 closes at roughly **22%** of the total stream. Under a message-level `streaming` gate, the user waits through the remaining 78% before seeing it.\n\n");

    out.push_str("## 2. Complexity & Memory Budget\n\n");
    out.push_str("| Layer | Current | Target | Bound |\n");
    out.push_str("| :--- | :--- | :--- | :--- |\n");
    out.push_str("| Markdown parse | O(n^2) full rescan | O(n) frozen prefix + live tail | < 2x bytes |\n");
    out.push_str("| Code highlight | O(L^2) full block | O(L) StateStack line frontier | 0 mid-stream LRU |\n");
    out.push_str("| Mermaid render | Deferred until 100% | 160ms line-frontier progressive | O(1) last_good |\n");
    out.push_str("| Shadow tree | Remount trailing row | LiveBlockSlot signal update | 0 remounts |\n\n");

    out.push_str("## 3. Incremental Stream Engine Core (Rust)\n\n```rust\n");
    for i in 0..55 {
        out.push_str(&format!(
            "pub fn process_chunk_{i:02}(cursor: &mut usize, input: &str, out: &mut Vec<usize>) -> usize {{\n    let slice = &input[(*cursor).min(input.len())..];\n    let added = slice.lines().count();\n    out.push(added + {i});\n    *cursor = input.len();\n    added\n}}\n"
        ));
    }
    out.push_str("```\n\n");

    out.push_str("## 4. Live Sequence Protocol\n\n");
    out.push_str(
        r#"```mermaid
sequenceDiagram
  participant LLM as Model Stream
  participant Pacer as FramePacer (32ms)
  participant Doc as StreamDocEngine
  participant Slot as LiveBlockSlot
  participant Pele as v-pele Worker

  LLM->>Pacer: delta token chunks (60Hz)
  loop Every 32ms or fence boundary
    Pacer->>Doc: coalesced source
    Doc->>Doc: freeze completed prefix blocks
    alt Trailing open mermaid fence
      Doc->>Slot: update Signal(text, Open)
      Slot->>Pele: repair_streaming_prefix + render (160ms)
      Pele-->>Slot: swap last_good SVG
    else Fence closed
      Doc->>Slot: flip Signal(Closed)
      Slot->>Pele: final render + write global LRU
    end
  end
```

"#,
    );

    out.push_str("## 5. Live Metrics Strip & Bar Chart\n\n");
    out.push_str(
        r#"```kpi
{"items":[
  {"label":"Parse Amplification","value":"1.4x","delta":"-99.6%","tone":"leaf"},
  {"label":"Highlight Lines","value":"1x","delta":"O(L)","tone":"water"},
  {"label":"Mermaid TTFD","value":"180ms","delta":"live","tone":"accent"}
]}
```

```chart
{
  "type": "bar",
  "title": "Streaming Frame Cost (us)",
  "labels": ["Parse", "Highlight", "Mermaid", "Commit"],
  "series": [
    {"name": "Before", "data": [1800, 2400, 0, 950]},
    {"name": "After", "data": [120, 90, 260, 140]}
  ]
}
```

"#,
    );

    out.push_str("## 6. Client Adapter & Wiring (TypeScript)\n\n```typescript\n");
    for i in 0..45 {
        out.push_str(&format!(
            "export function handleStreamStep_{i:02}(seq: number, text: string, working: boolean): {{ seq: number; len: number; live: boolean }} {{\n  return {{ seq: seq + {i}, len: text.length, live: working && text.length > 0 }};\n}}\n"
        ));
    }
    out.push_str("```\n\n");

    out.push_str("## 7. Closing Verification Checklist\n\n");
    for i in 1..=12 {
        out.push_str(&format!(
            "- [x] Verification item {i}: ensure final `Document` AST at `streaming = false` matches full `parse_vv_markdown` byte-for-byte with zero stale overlays or leaked cache slots.\n"
        ));
    }
    out
}

pub(crate) fn mock_dataset_c_long_reasoning() -> String {
    let mut out = String::with_capacity(48_000);
    out.push_str("# Deep Reasoning & Multi-File Refactor Plan\n\n");
    for sec in 1..=6 {
        out.push_str(&format!("## Section {sec}: Subsystem Analysis & Patch\n\n"));
        for p in 1..=3 {
            out.push_str(&format!(
                "Paragraph {sec}.{p} explains how incremental block freezing avoids quadratic rescanning in long reasoning traces (#{}), preserving exact CommonMark semantics across tables, lists, inline code `stream_state_{sec}_{p}`, and **emphasized phrases**.\n\n",
                100 + sec * 10 + p
            ));
        }
        if sec == 2 || sec == 5 {
            out.push_str(&format!(
                "```mermaid\nflowchart TD\n  S{sec}A[\"Stage {sec} Input\"] --> S{sec}B[\"Repair Prefix\"]\n  S{sec}B --> S{sec}C[\"Incremental Layout\"]\n  S{sec}C --> S{sec}D[\"Swap Last-Good SVG\"]\n```\n\n"
            ));
        }
        out.push_str("```rust\n");
        for line in 0..70 {
            out.push_str(&format!(
                "fn stage_{sec}_op_{line:02}(buf: &mut Vec<u8>, n: usize) -> usize {{ buf.push((n & 0xff) as u8); buf.len() + {line} }}\n"
            ));
        }
        out.push_str("```\n\n");
    }
    out
}

fn percentile_us(sorted_us: &[u128], p: f64) -> u128 {
    if sorted_us.is_empty() {
        return 0;
    }
    let idx = (((sorted_us.len() - 1) as f64) * p).round() as usize;
    sorted_us[idx.min(sorted_us.len() - 1)]
}

fn bench_parse_baseline(name: &str, text: &str, chunk_bytes: usize) {
    let prefixes = utf8_stream_prefixes(text, chunk_bytes);
    let mut total_bytes_parsed: usize = 0;
    let mut tick_us = Vec::with_capacity(prefixes.len());

    let start_all = Instant::now();
    for &end in &prefixes {
        let prefix = &text[..end];
        total_bytes_parsed += prefix.len();
        let t0 = Instant::now();
        let doc = parse_vv_markdown(prefix, true, true);
        std::hint::black_box(&doc);
        tick_us.push(t0.elapsed().as_micros());
    }
    let total_ms = start_all.elapsed().as_secs_f64() * 1000.0;
    tick_us.sort_unstable();

    let amp = total_bytes_parsed as f64 / text.len().max(1) as f64;
    eprintln!(
        "[BEFORE][PARSE] {:<24} len={:>6}B ticks={:>4} parsed={:>10}B ({:>6.1}x) total={:>7.2}ms p50={:>5}us p95={:>5}us p99={:>5}us max={:>6}us",
        name,
        text.len(),
        prefixes.len(),
        total_bytes_parsed,
        amp,
        total_ms,
        percentile_us(&tick_us, 0.50),
        percentile_us(&tick_us, 0.95),
        percentile_us(&tick_us, 0.99),
        *tick_us.last().unwrap_or(&0),
    );
}

fn bench_code_highlight_baseline() {
    clear_code_highlight_cache();
    let mut code = String::new();
    for i in 0..60 {
        code.push_str(&format!(
            "pub fn stream_step_{i:02}(acc: &mut Vec<String>, chunk: &str) -> usize {{ acc.push(chunk.to_owned()); acc.len() + {i} }}\n"
        ));
    }
    let prefixes = utf8_stream_prefixes(&code, 24);
    let mut total_lines_tokenized: usize = 0;
    let mut tick_us = Vec::with_capacity(prefixes.len());

    let t_all = Instant::now();
    for &end in &prefixes {
        let prefix = &code[..end];
        total_lines_tokenized += prefix.lines().count().max(1);
        let t0 = Instant::now();
        let hi = highlight_code(prefix, Some("rust"), false);
        std::hint::black_box(&hi);
        tick_us.push(t0.elapsed().as_micros());
    }
    let total_ms = t_all.elapsed().as_secs_f64() * 1000.0;
    tick_us.sort_unstable();
    let stats = code_highlight_cache_stats();

    eprintln!(
        "[BEFORE][CODE ] rust_60_lines            len={:>6}B ticks={:>4} lines_tokenized={:>6} ({:>5.1}x) total={:>7.2}ms p95={:>5}us max={:>6}us lru_len={} lru_evict={}",
        code.len(),
        prefixes.len(),
        total_lines_tokenized,
        total_lines_tokenized as f64 / 60.0,
        total_ms,
        percentile_us(&tick_us, 0.95),
        *tick_us.last().unwrap_or(&0),
        stats.entries,
        stats.evictions,
    );
}

fn bench_mount_churn_baseline(text: &str) {
    let _guard = DIAGRAM_CACHE_TEST_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    clear_code_highlight_cache();
    clear_diagram_cache();

    // Sample 80 evenly spaced streaming updates across Dataset B (mirrors ~2.5s @ 30Hz).
    let step = (text.len() / 80).max(1);
    let prefixes = utf8_stream_prefixes(text, step);

    type BenchMsg = (SharedString, bool, usize);
    static BENCH_RX: std::sync::Mutex<Option<tokio::sync::mpsc::UnboundedReceiver<BenchMsg>>> = std::sync::Mutex::new(None);
    static BENCH_DELIVERED: std::sync::atomic::AtomicUsize = std::sync::atomic::AtomicUsize::new(0);

    let (tx, rx) = tokio::sync::mpsc::unbounded_channel::<BenchMsg>();
    *BENCH_RX.lock().unwrap_or_else(|p| p.into_inner()) = Some(rx);
    BENCH_DELIVERED.store(0, std::sync::atomic::Ordering::Release);

    #[component]
    fn StreamingBenchRoot() -> impl IntoElement {
        let txt = signal(SharedString::default());
        let st = signal(true);
        if let Some(mut rx) = BENCH_RX.lock().unwrap_or_else(|p| p.into_inner()).take() {
            spawn(async move {
                while let Some((next_text, next_streaming, seq)) = rx.recv().await {
                    txt.set(next_text);
                    st.set(next_streaming);
                    BENCH_DELIVERED.store(seq, std::sync::atomic::Ordering::Release);
                }
            });
        }
        view()
            .w(px(760.0))
            .child(vv_markdown().text(move || txt.get()).streaming(move || st.get()).mentions(true))
    }

    let mut harness = TestHarness::mount_with_size(Root::of::<StreamingBenchRoot>(), Size::new(px(800.0), px(900.0)));

    let t_start = Instant::now();
    let mut diagram_visible_at_35pct = 0usize;
    let mut diagram_visible_at_75pct = 0usize;
    let mut first_diagram_frame_pct: Option<f64> = None;

    for (idx, &end) in prefixes.iter().enumerate() {
        let seq = idx + 1;
        let pct = (seq as f64 / prefixes.len() as f64) * 100.0;
        let slice = SharedString::from(text[..end].to_owned());
        tx.send((slice, true, seq)).expect("send chunk");
        assert!(harness.wait_until(Duration::from_secs(2), |_| BENCH_DELIVERED.load(std::sync::atomic::Ordering::Acquire) >= seq));
        let imgs = harness.find_all_test_ids("diagram-image").len();
        if imgs > 0 && first_diagram_frame_pct.is_none() {
            first_diagram_frame_pct = Some(pct);
        }
        if seq * 100 / prefixes.len() >= 35 && diagram_visible_at_35pct == 0 {
            diagram_visible_at_35pct = imgs;
        }
        if seq * 100 / prefixes.len() >= 75 && diagram_visible_at_75pct == 0 {
            diagram_visible_at_75pct = imgs;
        }
    }

    // Finish stream -> streaming = false.
    let final_seq = prefixes.len() + 1;
    tx.send((SharedString::from(text.to_owned()), false, final_seq)).expect("send final");
    assert!(harness.wait_until(Duration::from_secs(5), |h| {
        BENCH_DELIVERED.load(std::sync::atomic::Ordering::Acquire) >= final_seq && h.find_all_test_ids("diagram-image").len() >= 2
    }));
    let final_imgs = harness.find_all_test_ids("diagram-image").len();
    if first_diagram_frame_pct.is_none() && final_imgs > 0 {
        first_diagram_frame_pct = Some(100.0);
    }
    let total_ms = t_start.elapsed().as_secs_f64() * 1000.0;
    let diag_stats = diagram_cache_stats();
    let code_stats = code_highlight_cache_stats();

    eprintln!(
        "[AFTER ][MOUNT] architecture_report      ticks={:>3} total={:>7.2}ms creates={:>5} deletes={:>5} texts={:>6} images={:>3} frames={:>6} | diag@35%={} diag@75%={} diag@100%={} ttfd={:.0}% | diag_lru={} code_lru={} code_evict={}",
        prefixes.len(),
        total_ms,
        harness.mount_creates,
        harness.mount_deletes,
        harness.mount_texts,
        harness.mount_images,
        harness.mount_frames,
        diagram_visible_at_35pct,
        diagram_visible_at_75pct,
        final_imgs,
        first_diagram_frame_pct.unwrap_or(100.0),
        diag_stats.entries,
        code_stats.entries,
        code_stats.evictions,
    );
}

fn bench_parse_after(name: &str, text: &str, chunk_bytes: usize) {
    let prefixes = utf8_stream_prefixes(text, chunk_bytes);
    let mut engine = StreamDocEngine::new(true, true);
    let mut tick_us = Vec::with_capacity(prefixes.len());

    let start_all = Instant::now();
    for &end in &prefixes {
        let prefix = &text[..end];
        let t0 = Instant::now();
        let upd = engine.update(prefix, true, true);
        std::hint::black_box(&upd.document);
        tick_us.push(t0.elapsed().as_micros());
    }
    let final_upd = engine.update(text, false, true);
    let total_ms = start_all.elapsed().as_secs_f64() * 1000.0;
    tick_us.sort_unstable();

    // Golden equivalence invariant: final AST must match full parse_vv_markdown byte-for-byte.
    let reference = parse_vv_markdown(text, true, false);
    assert_eq!(final_upd.document.blocks, reference.blocks, "{name}: final blocks diverged from full parse");
    assert_eq!(final_upd.document.footnotes, reference.footnotes, "{name}: final footnotes diverged");

    let total_bytes_parsed = engine.total_bytes_parsed();
    let amp = total_bytes_parsed as f64 / text.len().max(1) as f64;
    eprintln!(
        "[AFTER ][PARSE] {:<24} len={:>6}B ticks={:>4} parsed={:>10}B ({:>6.1}x) total={:>7.2}ms p50={:>5}us p95={:>5}us p99={:>5}us max={:>6}us",
        name,
        text.len(),
        prefixes.len(),
        total_bytes_parsed,
        amp,
        total_ms,
        percentile_us(&tick_us, 0.50),
        percentile_us(&tick_us, 0.95),
        percentile_us(&tick_us, 0.99),
        *tick_us.last().unwrap_or(&0),
    );
    assert!(amp < 12.0, "{name}: expected O(n) parse amplification (< 12x), got {amp:.1}x");
}

fn bench_code_highlight_after() {
    clear_code_highlight_cache();
    let mut code = String::new();
    for i in 0..60 {
        code.push_str(&format!(
            "pub fn stream_step_{i:02}(acc: &mut Vec<String>, chunk: &str) -> usize {{ acc.push(chunk.to_owned()); acc.len() + {i} }}\n"
        ));
    }
    let prefixes = utf8_stream_prefixes(&code, 24);
    let mut inc = IncrementalCodeHighlighter::new(Some("rust"), false);
    let mut tick_us = Vec::with_capacity(prefixes.len());

    let t_all = Instant::now();
    for &end in &prefixes {
        let prefix = &code[..end];
        let t0 = Instant::now();
        let hi = inc.update(prefix);
        std::hint::black_box(&hi);
        tick_us.push(t0.elapsed().as_micros());
    }
    let mid_stats = code_highlight_cache_stats();
    assert_eq!(mid_stats.entries, 0, "streaming code must not pollute global LRU");
    assert_eq!(mid_stats.evictions, 0, "streaming code must cause zero LRU evictions");

    let final_hi = inc.finish(&code);
    let total_ms = t_all.elapsed().as_secs_f64() * 1000.0;
    tick_us.sort_unstable();
    let end_stats = code_highlight_cache_stats();

    // Verify spans match full highlight_code cleanly.
    let reference = highlight_code(&code, Some("rust"), false);
    assert_eq!(final_hi.lines.len(), reference.lines.len());
    assert_eq!(final_hi.lines[0].spans, reference.lines[0].spans);
    assert_eq!(final_hi.lines[59].spans, reference.lines[59].spans);

    eprintln!(
        "[AFTER ][CODE ] rust_60_lines            len={:>6}B ticks={:>4} lines_tokenized={:>6} ({:>5.1}x) total={:>7.2}ms p95={:>5}us max={:>6}us lru_len={} lru_evict={}",
        code.len(),
        prefixes.len(),
        inc.total_lines_tokenized(),
        inc.total_lines_tokenized() as f64 / 60.0,
        total_ms,
        percentile_us(&tick_us, 0.95),
        *tick_us.last().unwrap_or(&0),
        end_stats.entries,
        end_stats.evictions,
    );
    assert_eq!(end_stats.entries, 1, "final promotion should write exactly 1 cache entry");
    assert_eq!(end_stats.evictions, 0);
}

fn bench_mermaid_progressive_growth() {
    let sample = r#"flowchart LR
  subgraph Before["Before (Monolithic)"]
    IP1["IssuesPage"] --> CD["CloseDialog (879L)"]
    CD --> CH["changes.ts"]
    IP1 --> IDV1["IssueDetailView"]
  end
  subgraph After["After (Decoupled)"]
    IP2["Pulse Radar"] --> SM["sendMove"]
    IP2 --> RD["ReopenDialog"]
  end
"#;
    let mut frames = 0usize;
    let mut errors = 0usize;
    let mut node_progression = Vec::new();
    let t0 = Instant::now();
    for (idx, _) in sample.match_indices('\n') {
        let prefix = &sample[..=idx];
        if let Some(repaired) = repair_streaming_prefix(prefix) {
            let opts = v_pele::RenderOptions {
                auto_direction: Some(false),
                ..v_pele::RenderOptions::default()
            };
            match v_pele::render(&repaired.source, &opts) {
                Ok(res) => {
                    frames += 1;
                    node_progression.push(res.hit_map.nodes.len());
                }
                Err(_) => errors += 1,
            }
        }
    }
    let total_ms = t0.elapsed().as_secs_f64() * 1000.0;
    eprintln!(
        "[AFTER ][MERM ] progressive_flowchart    frames={:>2} errors={} total={:>6.2}ms nodes_growth={:?}",
        frames, errors, total_ms, node_progression
    );
    assert!(frames >= 5, "expected >= 5 progressive Mermaid frames, got {frames}");
    assert_eq!(errors, 0, "repaired streaming Mermaid frames must have 0 parse errors");
}

fn bench_parse_after_paced(name: &str, text: &str, chunk_bytes: usize) {
    let prefixes = utf8_stream_prefixes(text, chunk_bytes);
    let mut engine = StreamDocEngine::new(true, true);
    let mut pacer = AdaptiveStreamPacer::default();
    let mut tick_us = Vec::with_capacity(prefixes.len());

    // Simulate a realistic 15ms/token (~66 tok/s) stream with occasional bursts.
    let mut virtual_ms = 0u64;
    let start_all = Instant::now();
    for (idx, &end) in prefixes.iter().enumerate() {
        let prefix = &text[..end];
        let t0 = Instant::now();
        let decision = pacer.pace(prefix, true, virtual_ms);
        if decision.should_emit {
            let visible = &prefix[..decision.visible_end];
            let upd = engine.update(visible, true, true);
            std::hint::black_box(&upd.document);
        }
        tick_us.push(t0.elapsed().as_micros());
        // Simulate bursty arrival: every 8th chunk is a 3-chunk burst (2ms apart), otherwise 15ms.
        virtual_ms += if idx % 8 < 2 { 2 } else { 15 };
    }
    let fin_decision = pacer.pace(text, false, virtual_ms + 15);
    assert_eq!(fin_decision.visible_end, text.len());
    let final_upd = engine.update(text, false, true);
    let total_ms = start_all.elapsed().as_secs_f64() * 1000.0;
    tick_us.sort_unstable();

    let reference = parse_vv_markdown(text, true, false);
    assert_eq!(final_upd.document.blocks, reference.blocks, "{name}: paced final blocks diverged");
    assert_eq!(final_upd.document.footnotes, reference.footnotes, "{name}: paced final footnotes diverged");

    let total_bytes_parsed = engine.total_bytes_parsed();
    let amp = total_bytes_parsed as f64 / text.len().max(1) as f64;
    eprintln!(
        "[PACED ][PARSE] {:<24} len={:>6}B ticks={:>4} emits={:>3} parsed={:>10}B ({:>5.2}x) total={:>7.2}ms p50={:>5}us p95={:>5}us p99={:>5}us max={:>6}us",
        name,
        text.len(),
        prefixes.len(),
        pacer.total_emits(),
        total_bytes_parsed,
        amp,
        total_ms,
        percentile_us(&tick_us, 0.50),
        percentile_us(&tick_us, 0.95),
        percentile_us(&tick_us, 0.99),
        *tick_us.last().unwrap_or(&0),
    );
    assert!(amp < 4.0, "{name}: expected paced O(n) parse amplification (< 4x), got {amp:.2}x");
}

fn bench_code_highlight_after_paced() {
    clear_code_highlight_cache();
    let mut code = String::new();
    for i in 0..60 {
        code.push_str(&format!(
            "pub fn stream_step_{i:02}(acc: &mut Vec<String>, chunk: &str) -> usize {{ acc.push(chunk.to_owned()); acc.len() + {i} }}\n"
        ));
    }
    let prefixes = utf8_stream_prefixes(&code, 24);
    let mut inc = IncrementalCodeHighlighter::new(Some("rust"), false);
    let mut pacer = AdaptiveStreamPacer::default();
    let mut tick_us = Vec::with_capacity(prefixes.len());

    let mut virtual_ms = 0u64;
    let t_all = Instant::now();
    for &end in &prefixes {
        let prefix = &code[..end];
        let t0 = Instant::now();
        let decision = pacer.pace(prefix, true, virtual_ms);
        if decision.should_emit {
            let visible = &prefix[..decision.visible_end];
            let hi = inc.update_with_tail_mode(visible, false);
            std::hint::black_box(&hi);
        }
        tick_us.push(t0.elapsed().as_micros());
        virtual_ms += 15;
    }
    let mid_stats = code_highlight_cache_stats();
    assert_eq!(mid_stats.entries, 0, "paced streaming code must not pollute global LRU");

    let final_hi = inc.finish(&code);
    let total_ms = t_all.elapsed().as_secs_f64() * 1000.0;
    tick_us.sort_unstable();
    let end_stats = code_highlight_cache_stats();

    let reference = highlight_code(&code, Some("rust"), false);
    assert_eq!(final_hi.lines.len(), reference.lines.len());
    assert_eq!(final_hi.lines[0].spans, reference.lines[0].spans);
    assert_eq!(final_hi.lines[59].spans, reference.lines[59].spans);

    eprintln!(
        "[PACED ][CODE ] rust_60_lines            len={:>6}B ticks={:>4} emits={:>3} lines_tokenized={:>4} ({:>4.2}x) total={:>7.2}ms p95={:>5}us max={:>6}us lru_len={} lru_evict={}",
        code.len(),
        prefixes.len(),
        pacer.total_emits(),
        inc.total_lines_tokenized(),
        inc.total_lines_tokenized() as f64 / 60.0,
        total_ms,
        percentile_us(&tick_us, 0.95),
        *tick_us.last().unwrap_or(&0),
        end_stats.entries,
        end_stats.evictions,
    );
    assert!(
        inc.total_lines_tokenized() <= 70,
        "expected <= 70 tokenized lines for 60-line block, got {}",
        inc.total_lines_tokenized()
    );
    assert_eq!(end_stats.entries, 1);
    assert_eq!(end_stats.evictions, 0);
}

#[test]
fn streaming_baseline_report() {
    let ds_a = mock_dataset_a_typical();
    let ds_b = mock_dataset_b_architecture_report();
    let ds_c = mock_dataset_c_long_reasoning();

    eprintln!("=== STREAMING RICH MARKDOWN COMPARISON (BEFORE vs AFTER vs PACED) ===");
    bench_parse_baseline("A:typical_reply", &ds_a, 12);
    bench_parse_after("A:typical_reply", &ds_a, 12);
    bench_parse_after_paced("A:typical_reply", &ds_a, 12);
    bench_parse_baseline("B:architecture_report", &ds_b, 24);
    bench_parse_after("B:architecture_report", &ds_b, 24);
    bench_parse_after_paced("B:architecture_report", &ds_b, 24);
    bench_parse_baseline("C:long_reasoning", &ds_c, 36);
    bench_parse_after("C:long_reasoning", &ds_c, 36);
    bench_parse_after_paced("C:long_reasoning", &ds_c, 36);
    bench_code_highlight_baseline();
    bench_code_highlight_after();
    bench_code_highlight_after_paced();
    bench_mermaid_progressive_growth();
    bench_mount_churn_baseline(&ds_b);
    eprintln!("=====================================================================");
}
