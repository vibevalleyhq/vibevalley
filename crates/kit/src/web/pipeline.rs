//! Composable async middleware pipeline (`Middleware` + `Pipeline` + `Next`) for cross-transport request handling.

use std::fmt;
use std::future::Future;
use std::pin::Pin;

/// Boxed `Send` future returned by [`Middleware`] stages and [`Pipeline`] runs.
pub type BoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

type HandlerFn<'a, Req, Res> = Box<dyn FnOnce(Req) -> BoxFuture<'a, Res> + Send + 'a>;

/// Async onion-style middleware stage operating on shared state `S`, request `Req`, and response `Res`.
pub trait Middleware<S, Req, Res>: Send + Sync {
    fn handle<'a>(&'a self, state: &'a S, req: Req, next: Next<'a, S, Req, Res>) -> BoxFuture<'a, Res>;
}

/// Continuation invoking the remaining middleware stack or the terminal handler.
pub struct Next<'a, S, Req, Res> {
    rest: &'a [Box<dyn Middleware<S, Req, Res>>],
    handler: HandlerFn<'a, Req, Res>,
}

impl<S, Req, Res> fmt::Debug for Next<'_, S, Req, Res> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Next").field("remaining", &self.rest.len()).finish()
    }
}

impl<'a, S, Req, Res> Next<'a, S, Req, Res> {
    /// Invokes the next middleware in the stack, or the terminal handler if none remain.
    pub fn run(self, state: &'a S, req: Req) -> BoxFuture<'a, Res> {
        match self.rest.split_first() {
            Some((head, tail)) => head.handle(
                state,
                req,
                Next {
                    rest: tail,
                    handler: self.handler,
                },
            ),
            None => (self.handler)(req),
        }
    }
}

/// Ordered stack of [`Middleware`] stages wrapping a terminal async handler.
pub struct Pipeline<S, Req, Res> {
    stages: Vec<Box<dyn Middleware<S, Req, Res>>>,
}

impl<S, Req, Res> fmt::Debug for Pipeline<S, Req, Res> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Pipeline").field("stages", &self.stages.len()).finish()
    }
}

impl<S, Req, Res> Default for Pipeline<S, Req, Res> {
    fn default() -> Self {
        Self::new()
    }
}

impl<S, Req, Res> Pipeline<S, Req, Res> {
    pub fn new() -> Self {
        Self { stages: Vec::new() }
    }

    pub fn pipe<M: Middleware<S, Req, Res> + 'static>(mut self, m: M) -> Self {
        self.stages.push(Box::new(m));
        self
    }

    pub fn len(&self) -> usize {
        self.stages.len()
    }

    pub fn is_empty(&self) -> bool {
        self.stages.is_empty()
    }

    pub fn run<'a, F, Fut>(&'a self, state: &'a S, req: Req, handler: F) -> BoxFuture<'a, Res>
    where
        F: FnOnce(Req) -> Fut + Send + 'a,
        Fut: Future<Output = Res> + Send + 'a,
    {
        if self.stages.is_empty() {
            return Box::pin(handler(req));
        }
        let next = Next {
            rest: &self.stages,
            handler: Box::new(move |r| Box::pin(handler(r))),
        };
        next.run(state, req)
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;

    use parking_lot::Mutex;

    use super::*;

    struct TraceState {
        log: Mutex<Vec<&'static str>>,
    }

    impl TraceState {
        fn new() -> Self {
            Self { log: Mutex::new(Vec::new()) }
        }

        fn push(&self, entry: &'static str) {
            self.log.lock().push(entry);
        }

        fn entries(&self) -> Vec<&'static str> {
            self.log.lock().clone()
        }
    }

    struct RecordStage {
        before: &'static str,
        after: &'static str,
    }

    impl Middleware<TraceState, String, String> for RecordStage {
        fn handle<'a>(&'a self, state: &'a TraceState, req: String, next: Next<'a, TraceState, String, String>) -> BoxFuture<'a, String> {
            Box::pin(async move {
                state.push(self.before);
                let res = next.run(state, req).await;
                state.push(self.after);
                res
            })
        }
    }

    struct ShortCircuit {
        label: &'static str,
        reply: &'static str,
    }

    impl Middleware<TraceState, String, String> for ShortCircuit {
        fn handle<'a>(&'a self, state: &'a TraceState, _req: String, _next: Next<'a, TraceState, String, String>) -> BoxFuture<'a, String> {
            Box::pin(async move {
                state.push(self.label);
                self.reply.to_owned()
            })
        }
    }

    struct MutateStage {
        req_prefix: &'static str,
        res_suffix: &'static str,
    }

    impl Middleware<(), String, String> for MutateStage {
        fn handle<'a>(&'a self, state: &'a (), req: String, next: Next<'a, (), String, String>) -> BoxFuture<'a, String> {
            Box::pin(async move {
                let req = format!("{}{}", self.req_prefix, req);
                let res = next.run(state, req).await;
                format!("{}{}", res, self.res_suffix)
            })
        }
    }

    #[tokio::test]
    async fn onion_ordering_runs_before_handler_then_after_in_reverse() {
        let state = TraceState::new();
        let pipeline = Pipeline::new()
            .pipe(RecordStage {
                before: "m1:before",
                after: "m1:after",
            })
            .pipe(RecordStage {
                before: "m2:before",
                after: "m2:after",
            });
        assert_eq!(pipeline.len(), 2);
        assert!(!pipeline.is_empty());

        let state_ref = &state;
        let out = pipeline
            .run(state_ref, "ping".to_owned(), |req| async move {
                state_ref.push("handler");
                format!("ok:{req}")
            })
            .await;

        assert_eq!(out, "ok:ping");
        assert_eq!(state.entries(), vec!["m1:before", "m2:before", "handler", "m2:after", "m1:after"]);
    }

    #[tokio::test]
    async fn short_circuit_skips_downstream_stages_and_handler() {
        let state = TraceState::new();
        let pipeline = Pipeline::new()
            .pipe(RecordStage {
                before: "m1:before",
                after: "m1:after",
            })
            .pipe(ShortCircuit {
                label: "auth:denied",
                reply: "403",
            })
            .pipe(RecordStage {
                before: "m3:before",
                after: "m3:after",
            });

        let state_ref = &state;
        let out = pipeline
            .run(state_ref, "secret".to_owned(), |_req| async move {
                state_ref.push("handler");
                "200".to_owned()
            })
            .await;

        assert_eq!(out, "403");
        assert_eq!(state.entries(), vec!["m1:before", "auth:denied", "m1:after"]);
    }

    #[tokio::test]
    async fn request_and_response_mutation_flows_through_stages() {
        let pipeline = Pipeline::new()
            .pipe(MutateStage {
                req_prefix: "[m1:",
                res_suffix: ":m1]",
            })
            .pipe(MutateStage {
                req_prefix: "[m2:",
                res_suffix: ":m2]",
            });

        let out = pipeline.run(&(), "body".to_owned(), |req| async move { format!("handled({req})") }).await;

        assert_eq!(out, "handled([m2:[m1:body):m2]:m1]");
    }

    #[tokio::test]
    async fn empty_pipeline_invokes_handler_directly() {
        let pipeline: Pipeline<(), i32, i32> = Pipeline::default();
        assert!(pipeline.is_empty());
        assert_eq!(pipeline.len(), 0);

        let out = pipeline.run(&(), 21, |n| async move { n * 2 }).await;
        assert_eq!(out, 42);
    }

    #[tokio::test]
    async fn pipeline_future_is_send_and_spawnable() {
        let pipeline = Arc::new(
            Pipeline::new()
                .pipe(RecordStage {
                    before: "s1:before",
                    after: "s1:after",
                })
                .pipe(RecordStage {
                    before: "s2:before",
                    after: "s2:after",
                }),
        );
        let state = Arc::new(TraceState::new());

        let p = Arc::clone(&pipeline);
        let s = Arc::clone(&state);
        let handle = tokio::spawn(async move {
            let s_ref = s.as_ref();
            p.run(s_ref, "spawned".to_owned(), |req| async move {
                s_ref.push("handler");
                req.to_uppercase()
            })
            .await
        });

        let res = handle.await.expect("spawned task should succeed");
        assert_eq!(res, "SPAWNED");
        assert_eq!(state.entries(), vec!["s1:before", "s2:before", "handler", "s2:after", "s1:after"]);
    }
}
