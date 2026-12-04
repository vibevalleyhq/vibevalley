//! Adapter and progress contract verification helpers (Rust port of `@mossai/mosslive/testing`).
//!
//! Implement [`AdapterFixture`] or [`ProgressFixture`] in integration tests to verify that
//! any custom Rust [`TaskRunner`] obeys bounded output, prompt cancellation before settlement,
//! multi-fixture isolation, and non-spoken streaming progress.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use tokio::sync::Notify;
use vibevalley_kit::sync::{CancellationToken, Mutex};
use vibevalley_kit::task::{spawn, timeout as with_timeout};

use super::bridge::{BoxFuture, ResultSummarizer, RunContext, RunLimits, TaskRunner};
use super::progress::{MAX_PROGRESS_BYTES, ProgressOptions, ProgressSink, normalize_progress_text};
use super::protocol::{MAX_CONTENT_CHARS, Task};

const DEFAULT_CONTRACT_TIMEOUT: Duration = Duration::from_secs(10);

/// Test fixture driving [`verify_adapter_contract`] against a real [`TaskRunner`].
pub trait AdapterFixture: Send + Sync {
    fn runner(&self) -> Arc<dyn TaskRunner>;
    fn task(&self) -> Task;
    fn long_task(&self) -> Task;
    fn wait_started(&self) -> BoxFuture<()>;
    fn assert_completed(&self, result: &str) -> BoxFuture<Result<(), String>>;
    fn assert_stopped(&self) -> BoxFuture<Result<(), String>>;
    fn assert_isolated_from(&self, other: &Self) -> BoxFuture<Result<(), String>>;
    fn cleanup(&self) -> BoxFuture<()>;
}

/// Options for [`verify_adapter_contract`].
pub struct AdapterContractOptions {
    pub timeout: Duration,
    pub max_progress_bytes: usize,
    pub summarize_result: Option<ResultSummarizer>,
}

impl Default for AdapterContractOptions {
    fn default() -> Self {
        Self {
            timeout: DEFAULT_CONTRACT_TIMEOUT,
            max_progress_bytes: MAX_PROGRESS_BYTES,
            summarize_result: None,
        }
    }
}

/// Runs the three `@mossai/mosslive/testing` adapter contract assertions:
/// 1. Returns a non-empty final answer within 2000 chars and emits only valid bounded progress.
/// 2. Cancellation stops owned work before the returned future settles.
/// 3. Separate fixtures execute concurrently without sharing state.
pub async fn verify_adapter_contract<F, Fut, Fix>(create_fixture: F, options: AdapterContractOptions) -> Result<(), String>
where
    F: Fn() -> Fut,
    Fut: std::future::Future<Output = Fix>,
    Fix: AdapterFixture,
{
    let timeout = options.timeout;
    let max_progress_bytes = options.max_progress_bytes;
    let limits = RunLimits {
        max_progress_bytes,
        max_result_chars: MAX_CONTENT_CHARS,
    };

    // 1. Bounded final answer + valid progress.
    {
        let fixture = create_fixture().await;
        let cancel = CancellationToken::new();
        let progress_bad = Arc::new(Mutex::new(None::<String>));
        let sink = {
            let progress_bad = progress_bad.clone();
            ProgressSink::new(
                move |text, _| {
                    if normalize_progress_text(&text, max_progress_bytes).ok().flatten().is_none() {
                        *progress_bad.lock() = Some(format!("invalid progress text: {text}"));
                    }
                    true
                },
                || true,
                max_progress_bytes,
            )
            .map_err(|e| e.to_string())?
        };
        let task = fixture.task();
        let run_res = with_timeout(
            timeout,
            fixture.runner().run(
                task.clone(),
                RunContext {
                    cancel: cancel.clone(),
                    limits,
                    progress: sink,
                },
            ),
        )
        .await;
        let check: Result<(), String> = async {
            let mut result = run_res
                .map_err(|_| "adapter did not settle within test timeout".to_owned())?
                .map_err(|e| format!("adapter returned error: {e}"))?;
            if let Some(err) = progress_bad.lock().take() {
                return Err(err);
            }
            if result.chars().count() > MAX_CONTENT_CHARS
                && let Some(summarizer) = &options.summarize_result
            {
                result = with_timeout(timeout, summarizer(result, task, cancel.clone(), MAX_CONTENT_CHARS))
                    .await
                    .map_err(|_| "summarizer did not settle within test timeout".to_owned())?
                    .map_err(|e| format!("summarizer failed: {e}"))?;
            }
            if result.trim().is_empty() || result.chars().count() > MAX_CONTENT_CHARS {
                return Err(format!("final result must be 1..={MAX_CONTENT_CHARS} chars, got {}", result.chars().count()));
            }
            fixture.assert_completed(&result).await
        }
        .await;
        cancel.cancel();
        let _ = with_timeout(timeout, fixture.cleanup()).await;
        check?;
    }

    // 2. Cancellation stops owned work before settlement.
    {
        let fixture = create_fixture().await;
        let cancel = CancellationToken::new();
        let settled = Arc::new(AtomicBool::new(false));
        let sink = ProgressSink::new(|_, _| true, || true, max_progress_bytes).map_err(|e| e.to_string())?;
        let fut = fixture.runner().run(
            fixture.long_task(),
            RunContext {
                cancel: cancel.clone(),
                limits,
                progress: sink,
            },
        );
        let settled_bg = settled.clone();
        let handle = spawn(async move {
            let res = fut.await;
            settled_bg.store(true, Ordering::SeqCst);
            res
        });

        let check: Result<(), String> = async {
            with_timeout(timeout, fixture.wait_started())
                .await
                .map_err(|_| "long_task did not start within test timeout".to_owned())?;
            if settled.load(Ordering::SeqCst) {
                return Err("long_task fixture must remain active until cancelled".to_owned());
            }
            cancel.cancel();
            let _ = with_timeout(timeout, handle)
                .await
                .map_err(|_| "cancelled runner did not settle within test timeout".to_owned())?;
            fixture.assert_stopped().await
        }
        .await;
        cancel.cancel();
        let _ = with_timeout(timeout, fixture.cleanup()).await;
        check?;
    }

    // 3. Separate fixtures do not share execution state.
    {
        let a = create_fixture().await;
        let b = create_fixture().await;
        let ca = CancellationToken::new();
        let cb = CancellationToken::new();
        let sink_a = ProgressSink::new(|_, _| true, || true, max_progress_bytes).map_err(|e| e.to_string())?;
        let sink_b = ProgressSink::new(|_, _| true, || true, max_progress_bytes).map_err(|e| e.to_string())?;

        let check: Result<(), String> = async {
            let (ra, rb) = with_timeout(timeout, async {
                tokio::join!(
                    a.runner().run(
                        a.task(),
                        RunContext {
                            cancel: ca.clone(),
                            limits,
                            progress: sink_a,
                        },
                    ),
                    b.runner().run(
                        b.task(),
                        RunContext {
                            cancel: cb.clone(),
                            limits,
                            progress: sink_b,
                        },
                    ),
                )
            })
            .await
            .map_err(|_| "concurrent fixtures did not settle within test timeout".to_owned())?;
            ra.map_err(|e| format!("fixture A failed: {e}"))?;
            rb.map_err(|e| format!("fixture B failed: {e}"))?;
            a.assert_isolated_from(&b).await
        }
        .await;
        ca.cancel();
        cb.cancel();
        let _ = with_timeout(timeout, async { tokio::join!(a.cleanup(), b.cleanup()) }).await;
        check?;
    }

    Ok(())
}

/// Test fixture driving [`verify_progress_contract`] against a streaming [`TaskRunner`].
pub trait ProgressFixture: Send + Sync {
    fn runner(&self) -> Arc<dyn TaskRunner>;
    fn task(&self) -> Task;
    fn max_progress_bytes(&self) -> usize {
        MAX_PROGRESS_BYTES
    }
    /// Unblocks final completion after at least one progress milestone has been observed.
    fn release(&self) -> BoxFuture<()>;
    /// Verifies observed progress strings and final output against fixture evidence.
    fn assert_progress(&self, progress: &[String], result: &str) -> BoxFuture<Result<(), String>>;
    fn cleanup(&self) -> BoxFuture<()>;
}

/// Verifies that progress arrives before completion, never forces `spoken = true`,
/// stays within byte/character limits, and never fires after settlement.
pub async fn verify_progress_contract<Fix: ProgressFixture>(fixture: &Fix, timeout: Duration) -> Result<(), String> {
    let max_bytes = fixture.max_progress_bytes();
    let cancel = CancellationToken::new();
    let seen = Arc::new(Mutex::new(Vec::<(String, ProgressOptions)>::new()));
    let settled = Arc::new(AtomicBool::new(false));
    let late = Arc::new(AtomicBool::new(false));
    let first_progress = Arc::new(Notify::new());

    let sink = {
        let seen = seen.clone();
        let settled = settled.clone();
        let late = late.clone();
        let first_progress = first_progress.clone();
        ProgressSink::new(
            move |text, opts| {
                if settled.load(Ordering::SeqCst) {
                    late.store(true, Ordering::SeqCst);
                }
                seen.lock().push((text, opts));
                first_progress.notify_waiters();
                true
            },
            || true,
            max_bytes,
        )
        .map_err(|e| e.to_string())?
    };

    let fut = fixture.runner().run(
        fixture.task(),
        RunContext {
            cancel: cancel.clone(),
            limits: RunLimits {
                max_progress_bytes: max_bytes,
                max_result_chars: MAX_CONTENT_CHARS,
            },
            progress: sink,
        },
    );
    let settled_bg = settled.clone();
    let mut handle = Some(spawn(async move {
        let res = fut.await;
        settled_bg.store(true, Ordering::SeqCst);
        res
    }));

    let check: Result<(), String> = async {
        // Wait for either first progress OR early completion.
        let saw_progress_first = with_timeout(timeout, async {
            let h = handle.as_mut().expect("runner handle present");
            tokio::select! {
                biased;
                () = first_progress.notified() => Ok(true),
                res = h => {
                    let _ = res;
                    Ok::<bool, String>(false)
                }
            }
        })
        .await
        .map_err(|_| "progress was not observable before timeout".to_owned())??;

        if !saw_progress_first || settled.load(Ordering::SeqCst) {
            let _ = handle.take();
            return Err("runner must report progress while work remains".to_owned());
        }

        fixture.release().await;
        let h = handle.take().expect("runner handle present");
        let result = with_timeout(timeout, h)
            .await
            .map_err(|_| "runner did not complete after release()".to_owned())?
            .map_err(|e| format!("runner task panicked: {e}"))?
            .map_err(|e| format!("runner returned error: {e}"))?;

        let snapshot = seen.lock().clone();
        if snapshot.is_empty() {
            return Err("expected at least one progress update".to_owned());
        }
        let mut texts = Vec::with_capacity(snapshot.len());
        for (text, opts) in snapshot {
            if normalize_progress_text(&text, max_bytes).ok().flatten().is_none() {
                return Err(format!("invalid progress text: {text}"));
            }
            if opts.spoken {
                return Err("automatic progress must not force speech (spoken = true)".to_owned());
            }
            texts.push(text);
        }
        fixture.assert_progress(&texts, &result).await
    }
    .await;

    cancel.cancel();
    fixture.release().await;
    if let Some(h) = handle.take() {
        let _ = with_timeout(timeout, h).await;
    }
    fixture.cleanup().await;

    check?;
    if late.load(Ordering::SeqCst) {
        return Err("progress reported after completion".to_owned());
    }
    Ok(())
}
