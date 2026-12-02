use std::future::Future;
use std::time::Duration;

use tokio::task::JoinHandle;
use tokio_util::sync::CancellationToken;
use tracing::Instrument as _;

use crate::Kit;
use crate::task::Ticker;
use crate::task::cron::{CronError, CronExpr, Zone};

/// Handle to a background scheduled loop spawned via [`Schedule`].
pub struct ScheduledHandle {
    cancel: CancellationToken,
    handle: JoinHandle<()>,
}

impl ScheduledHandle {
    pub(crate) fn from_parts(cancel: CancellationToken, handle: JoinHandle<()>) -> Self {
        Self { cancel, handle }
    }

    pub fn cancel(&self) {
        self.cancel.cancel();
    }

    pub fn cancel_token(&self) -> &CancellationToken {
        &self.cancel
    }

    pub async fn stop(self) {
        self.cancel.cancel();
        let _ = self.handle.await;
    }

    pub async fn stop_timeout(self, timeout: Duration) {
        self.cancel.cancel();
        let _ = tokio::time::timeout(timeout, self.handle).await;
    }

    pub fn into_parts(self) -> (CancellationToken, JoinHandle<()>) {
        (self.cancel, self.handle)
    }
}

/// Fluent builder configuring a fixed-interval periodic task on [`Schedule`].
pub struct ScheduledTaskBuilder {
    kit: Kit,
    name: &'static str,
    interval: Duration,
    immediate: bool,
    span: Option<tracing::Span>,
}

impl ScheduledTaskBuilder {
    /// Fires the first tick immediately upon startup instead of waiting one full `interval`.
    pub fn immediate(mut self) -> Self {
        self.immediate = true;
        self
    }

    /// Overrides the default `kit.schedule` tracing span wrapping the scheduled task.
    pub fn instrument(mut self, span: tracing::Span) -> Self {
        self.span = Some(span);
        self
    }

    /// Spawns the periodic task onto [`Kit`]'s `TaskGroup` with mid-tick cancellation support.
    ///
    /// Returning `false` from `tick` stops the loop cleanly.
    pub fn spawn<F, Fut>(self, mut tick: F) -> ScheduledHandle
    where
        F: FnMut() -> Fut + Send + 'static,
        Fut: Future<Output = bool> + Send + 'static,
    {
        let cancel = self.kit.task.child_token();
        let task_cancel = cancel.clone();
        let span = self.span.unwrap_or_else(|| tracing::debug_span!("kit.schedule", task = self.name));
        let interval = self.interval;
        let immediate = self.immediate;
        let handle = self.kit.task.spawn(
            async move {
                let mut timer = if immediate {
                    Ticker::periodic(interval)
                } else {
                    Ticker::periodic_delayed(interval)
                };
                loop {
                    tokio::select! {
                        biased;
                        () = task_cancel.cancelled() => return,
                        _ = timer.tick() => {}
                    }
                    if task_cancel.is_cancelled() {
                        return;
                    }
                    let keep_going = tokio::select! {
                        biased;
                        () = task_cancel.cancelled() => return,
                        cont = tick() => cont,
                    };
                    if !keep_going {
                        return;
                    }
                }
            }
            .instrument(span),
        );
        ScheduledHandle { cancel, handle }
    }
}

/// Fluent task scheduler bound to [`Kit`] (`laravel::schedule` counterpart).
#[derive(Clone)]
pub struct Schedule {
    kit: Kit,
}

impl Schedule {
    pub fn new(kit: Kit) -> Self {
        Self { kit }
    }

    /// Configures a periodic task running every `interval` (delayed first tick by default).
    pub fn every(&self, name: &'static str, interval: Duration) -> ScheduledTaskBuilder {
        ScheduledTaskBuilder {
            kit: self.kit.clone(),
            name,
            interval,
            immediate: false,
            span: None,
        }
    }

    /// Spawns a 5-field Cron task evaluated in `zone` against [`Kit`]'s clock, re-evaluating immediately on system wake.
    pub fn cron_in_zone<F, Fut>(&self, name: &'static str, expr: &str, zone: Zone, mut tick: F) -> Result<ScheduledHandle, CronError>
    where
        F: FnMut() -> Fut + Send + 'static,
        Fut: Future<Output = bool> + Send + 'static,
    {
        let parsed = CronExpr::parse(expr)?;
        let cancel = self.kit.task.child_token();
        let task_cancel = cancel.clone();
        let clock = self.kit.clock.clone();
        let mut wake_rx = self.kit.task.subscribe_wake();
        let span = tracing::debug_span!("kit.schedule.cron", task = name, expr);
        let handle = self.kit.task.spawn(
            async move {
                let mut last_fired_ms = clock.now_ms();
                loop {
                    let now_ms = clock.now_ms().max(last_fired_ms);
                    let Some(next_ms) = parsed.next_after(now_ms, &zone) else {
                        return;
                    };
                    let wait_ms = (next_ms - clock.now_ms()).max(0) as u64;
                    if wait_ms > 0 {
                        tokio::select! {
                            biased;
                            () = task_cancel.cancelled() => return,
                            Ok(()) = wake_rx.changed() => continue,
                            () = tokio::time::sleep(Duration::from_millis(wait_ms)) => {}
                        }
                    }
                    if clock.now_ms() < next_ms {
                        continue;
                    }
                    last_fired_ms = next_ms;
                    let keep_going = tokio::select! {
                        biased;
                        () = task_cancel.cancelled() => return,
                        cont = tick() => cont,
                    };
                    if !keep_going {
                        return;
                    }
                }
            }
            .instrument(span),
        );
        Ok(ScheduledHandle { cancel, handle })
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use super::*;
    use crate::core::ManualClock;

    #[tokio::test(start_paused = true)]
    async fn schedule_every_ticks_and_cancels_in_flight_work_on_stop() {
        let kit = Kit::new();
        let count = Arc::new(AtomicUsize::new(0));
        let c = count.clone();
        let handle = kit.schedule().every("demo.poll", Duration::from_secs(5)).spawn(move || {
            let c = c.clone();
            async move {
                c.fetch_add(1, Ordering::SeqCst);
                tokio::time::sleep(Duration::from_secs(30)).await;
                true
            }
        });

        tokio::task::yield_now().await;
        tokio::time::advance(Duration::from_secs(5)).await;
        tokio::task::yield_now().await;
        assert_eq!(count.load(Ordering::SeqCst), 1);

        handle.stop().await;
        assert_eq!(count.load(Ordering::SeqCst), 1);
    }

    #[tokio::test(start_paused = true)]
    async fn schedule_cron_fires_when_clock_reaches_due_minute() {
        let clock = Arc::new(ManualClock::new(1_700_000_010_000));
        let kit = Kit::with_clock(clock.clone());
        let fired = Arc::new(AtomicUsize::new(0));
        let f = fired.clone();
        let handle = kit
            .schedule()
            .cron_in_zone("demo.cron", "* * * * *", Zone::UTC, move || {
                let f = f.clone();
                async move {
                    f.fetch_add(1, Ordering::SeqCst);
                    false
                }
            })
            .unwrap();

        tokio::task::yield_now().await;
        clock.advance(Duration::from_secs(50));
        tokio::time::advance(Duration::from_secs(50)).await;
        let (_, join) = handle.into_parts();
        join.await.unwrap();
        assert_eq!(fired.load(Ordering::SeqCst), 1);
    }
}
