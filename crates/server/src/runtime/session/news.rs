use std::sync::Arc;

use super::engine::SessionEngine;
use crate::runtime::Step;

#[derive(Clone)]
pub enum News {
    Step { session: String, cwd: String, step: Step },
}

pub(super) type Listener = Arc<dyn Fn(&News) + Send + Sync>;

impl SessionEngine {
    pub fn on_news(&self, listener: impl Fn(&News) + Send + Sync + 'static) {
        self.0.listeners.lock().push(Arc::new(listener));
    }

    pub(super) fn announce(&self, news: News) {
        let listeners = self.0.listeners.lock().clone();
        for listener in listeners {
            listener(&news);
        }
    }

    pub(super) async fn record_async(&self, session: &str, step: Step) {
        let has_listeners = !self.0.listeners.lock().is_empty();
        let needs_cwd = has_listeners
            || matches!(
                &step,
                Step::Agent(vibevalley_runtime::oar::Event {
                    kind: vibevalley_runtime::oar::EventKind::ToolCallStarted { .. },
                    ..
                })
            );
        let cwd = if needs_cwd { self.session_cwd_async(session).await } else { String::new() };
        if has_listeners {
            if let Some(tr) = &self.0.trajectory {
                tr.step_async(session, &cwd, step.clone()).await;
            }
            self.announce(News::Step {
                session: session.into(),
                cwd,
                step,
            });
        } else if let Some(tr) = &self.0.trajectory {
            tr.step_async(session, &cwd, step).await;
        }
    }
}
