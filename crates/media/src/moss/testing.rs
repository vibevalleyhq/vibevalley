//! Adapter and progress contract verification helpers (Rust port of `@mossai/mosslive/testing`).
//!
//! Implement [`AdapterFixture`] or [`ProgressFixture`] in integration tests to verify that
//! any custom Rust [`TaskRunner`] obeys bounded output, prompt cancellation before settlement,
//! multi-fixture isolation, and non-spoken streaming progress.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use tokio::sync::Notify;
use v_core::core::fault::{ErrorClass, Reportable};
use v_core::sync::{CancellationToken, Mutex};
use v_core::task::{spawn, timeout as with_timeout};

use super::bridge::{BoxFuture, ResultSummarizer, RunContext, RunLimits, RunnerError, TaskRunner};
use super::delegation_protocol::{MAX_CONTENT_CHARS, Task};
use super::error::LiveError;
use super::progress::{MAX_PROGRESS_BYTES, ProgressOptions, ProgressSink, normalize_progress_text};

const DEFAULT_CONTRACT_TIMEOUT: Duration = Duration::from_secs(10);

/// Error returned by [`verify_adapter_contract`], [`verify_progress_contract`], and fixture assertions.
#[derive(Debug, thiserror::Error)]
pub enum ContractError {
    #[error(transparent)]
    Live(#[from] LiveError),
    #[error("adapter did not settle within test timeout")]
    AdapterTimeout,
    #[error("adapter returned error: {0}")]
    AdapterFailed(#[source] RunnerError),
    #[error("summarizer did not settle within test timeout")]
    SummarizerTimeout,
    #[error("summarizer failed: {0}")]
    SummarizerFailed(#[source] RunnerError),
    #[error("invalid progress text: {0}")]
    InvalidProgressText(String),
    #[error("final result must be 1..={max} chars, got {got}")]
    InvalidResultLength { max: usize, got: usize },
    #[error("long_task did not start within test timeout")]
    LongTaskStartTimeout,
    #[error("long_task fixture must remain active until cancelled")]
    LongTaskSettledEarly,
    #[error("cancelled runner did not settle within test timeout")]
    CancelSettleTimeout,
    #[error("concurrent fixtures did not settle within test timeout")]
    ConcurrentTimeout,
    #[error("fixture A failed: {0}")]
    FixtureAFailed(#[source] RunnerError),
    #[error("fixture B failed: {0}")]
    FixtureBFailed(#[source] RunnerError),
    #[error("progress was not observable before timeout")]
    ProgressTimeout,
    #[error("runner must report progress while work remains")]
    NoProgressBeforeSettlement,
    #[error("runner did not complete after release()")]
    ReleaseTimeout,
    #[error("runner task panicked: {0}")]
    RunnerPanicked(#[source] tokio::task::JoinError),
    #[error("runner returned error: {0}")]
    RunnerFailed(#[source] RunnerError),
    #[error("expected at least one progress update")]
    MissingProgress,
    #[error("automatic progress must not force speech (spoken = true)")]
    SpokenProgressNotAllowed,
    #[error("progress reported after completion")]
    ProgressAfterCompletion,
    #[error("{0}")]
    Assertion(String),
}

impl ContractError {
    pub fn assertion(message: impl Into<String>) -> Self {
        Self::Assertion(message.into())
    }
}

impl Reportable for ContractError {
    fn error_class(&self) -> ErrorClass {
        ErrorClass::Internal
    }
}

/// Test fixture driving [`verify_adapter_contract`] against a real [`TaskRunner`].
pub trait AdapterFixture: Send + Sync {
    fn runner(&self) -> Arc<dyn TaskRunner>;
    fn task(&self) -> Task;
    fn long_task(&self) -> Task;
    fn wait_started(&self) -> BoxFuture<()>;
    fn assert_completed(&self, result: &str) -> BoxFuture<Result<(), ContractError>>;
    fn assert_stopped(&self) -> BoxFuture<Result<(), ContractError>>;
    fn assert_isolated_from(&self, other: &Self) -> BoxFuture<Result<(), ContractError>>;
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
pub async fn verify_adapter_contract<F, Fut, Fix>(create_fixture: F, options: AdapterContractOptions) -> Result<(), ContractError>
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
                        *progress_bad.lock() = Some(text);
                    }
                    true
                },
                || true,
                max_progress_bytes,
            )?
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
        let check: Result<(), ContractError> = async {
            let mut result = run_res.map_err(|_| ContractError::AdapterTimeout)?.map_err(ContractError::AdapterFailed)?;
            if let Some(bad_text) = progress_bad.lock().take() {
                return Err(ContractError::InvalidProgressText(bad_text));
            }
            if result.chars().count() > MAX_CONTENT_CHARS
                && let Some(summarizer) = &options.summarize_result
            {
                result = with_timeout(timeout, summarizer(result, task, cancel.clone(), MAX_CONTENT_CHARS))
                    .await
                    .map_err(|_| ContractError::SummarizerTimeout)?
                    .map_err(ContractError::SummarizerFailed)?;
            }
            if result.trim().is_empty() || result.chars().count() > MAX_CONTENT_CHARS {
                return Err(ContractError::InvalidResultLength {
                    max: MAX_CONTENT_CHARS,
                    got: result.chars().count(),
                });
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
        let sink = ProgressSink::new(|_, _| true, || true, max_progress_bytes)?;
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

        let check: Result<(), ContractError> = async {
            with_timeout(timeout, fixture.wait_started())
                .await
                .map_err(|_| ContractError::LongTaskStartTimeout)?;
            if settled.load(Ordering::SeqCst) {
                return Err(ContractError::LongTaskSettledEarly);
            }
            cancel.cancel();
            let _ = with_timeout(timeout, handle).await.map_err(|_| ContractError::CancelSettleTimeout)?;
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
        let sink_a = ProgressSink::new(|_, _| true, || true, max_progress_bytes)?;
        let sink_b = ProgressSink::new(|_, _| true, || true, max_progress_bytes)?;

        let check: Result<(), ContractError> = async {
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
            .map_err(|_| ContractError::ConcurrentTimeout)?;
            ra.map_err(ContractError::FixtureAFailed)?;
            rb.map_err(ContractError::FixtureBFailed)?;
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
    fn assert_progress(&self, progress: &[String], result: &str) -> BoxFuture<Result<(), ContractError>>;
    fn cleanup(&self) -> BoxFuture<()>;
}

/// Verifies that progress arrives before completion, never forces `spoken = true`,
/// stays within byte/character limits, and never fires after settlement.
pub async fn verify_progress_contract<Fix: ProgressFixture>(fixture: &Fix, timeout: Duration) -> Result<(), ContractError> {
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
        )?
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

    let check: Result<(), ContractError> = async {
        // Wait for either first progress OR early completion.
        let saw_progress_first = with_timeout(timeout, async {
            let h = handle.as_mut().expect("runner handle present");
            tokio::select! {
                biased;
                () = first_progress.notified() => true,
                res = h => {
                    let _ = res;
                    false
                }
            }
        })
        .await
        .map_err(|_| ContractError::ProgressTimeout)?;

        if !saw_progress_first || settled.load(Ordering::SeqCst) {
            let _ = handle.take();
            return Err(ContractError::NoProgressBeforeSettlement);
        }

        fixture.release().await;
        let h = handle.take().expect("runner handle present");
        let result = with_timeout(timeout, h)
            .await
            .map_err(|_| ContractError::ReleaseTimeout)?
            .map_err(ContractError::RunnerPanicked)?
            .map_err(ContractError::RunnerFailed)?;

        let snapshot = seen.lock().clone();
        if snapshot.is_empty() {
            return Err(ContractError::MissingProgress);
        }
        let mut texts = Vec::with_capacity(snapshot.len());
        for (text, opts) in snapshot {
            if normalize_progress_text(&text, max_bytes).ok().flatten().is_none() {
                return Err(ContractError::InvalidProgressText(text));
            }
            if opts.spoken {
                return Err(ContractError::SpokenProgressNotAllowed);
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
        return Err(ContractError::ProgressAfterCompletion);
    }
    Ok(())
}
